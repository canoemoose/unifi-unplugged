// Package flexminitest is a fake Flex Mini for tests. unifi-emu supplies the
// adoption behaviour; this adds what P1 saw on the real switch: uncompressed
// packets, alternating GCM and CBC, and the TLS listener on port 22.
package flexminitest

import (
	"bytes"
	"crypto/tls"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	"oddparts.dev/unifi-emu/inform"

	"unifi-unplugged/daemon/internal/wire"
)

// Switch is one fake Flex Mini in factory state.
type Switch struct {
	MAC net.HardwareAddr

	t  testing.TB
	mu sync.Mutex
	s  *inform.Session
	n  int

	// SystemCfg is the last system_cfg received.
	SystemCfg string
	// MgmtCfg is the last mgmt_cfg received.
	MgmtCfg string
	// Reply is the last reply received, as JSON.
	Reply string
	// KeepCfg makes it ignore config, like a switch that rejects it.
	KeepCfg bool
	lastCfg string
}

// New returns a factory switch.
func New(t testing.TB, mac string) *Switch {
	hw, err := net.ParseMAC(mac)
	if err != nil {
		t.Fatal(err)
	}
	f := &Switch{MAC: hw, t: t}
	f.Reset()
	return f
}

// Reset is the reset button.
func (f *Switch) Reset() {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.s = inform.NewSession(inform.Descriptor{
		MAC: f.MAC.String(), Model: "USMINI", ModelDisplay: "USMINI", Type: "usw",
		Version: "2.1.6.762", IP: "192.0.2.141", Hostname: "USW-Flex-Mini",
	}, "http://unifi:8080/inform", time.Now())
	f.lastCfg = "?"
}

// Key is the key it is using now.
func (f *Switch) Key() string { return f.s.AuthKey() }

// Packet builds its next inform.
func (f *Switch) Packet() []byte {
	f.mu.Lock()
	defer f.mu.Unlock()
	var m map[string]any
	if err := json.Unmarshal(f.s.BuildPayload(time.Now()), &m); err != nil {
		f.t.Fatal(err)
	}
	delete(m, "x_authkey") // the real switch does not send it
	if f.KeepCfg || !f.s.Adopted() {
		m["cfgversion"] = f.lastCfg
	}
	b, err := json.Marshal(m)
	if err != nil {
		f.t.Fatal(err)
	}
	f.n++
	p, err := wire.Seal(f.MAC, b, f.s.AuthKey(), f.n%2 == 1)
	if err != nil {
		f.t.Fatal(err)
	}
	return p
}

// Receive takes the controller's reply and returns its _type.
func (f *Switch) Receive(reply []byte) string {
	f.mu.Lock()
	defer f.mu.Unlock()
	p, err := inform.Decode(reply, f.s.AuthKey())
	if err != nil {
		f.t.Errorf("the switch cannot read the reply: %v", err)
		return ""
	}
	var r struct {
		Type      string `json:"_type"`
		SystemCfg string `json:"system_cfg"`
		MgmtCfg   string `json:"mgmt_cfg"`
	}
	if err := json.Unmarshal(p.Payload, &r); err != nil {
		f.t.Errorf("bad reply JSON: %v", err)
	}
	if r.SystemCfg != "" {
		f.SystemCfg = r.SystemCfg
	}
	if r.MgmtCfg != "" {
		f.MgmtCfg = r.MgmtCfg
	}
	f.Reply = string(p.Payload)
	f.s.Apply(time.Now(), p.Payload)
	return r.Type
}

// Post sends one inform over HTTP and returns the status and reply type.
func (f *Switch) Post(url string) (int, string) {
	resp, err := http.Post(url, "application/x-binary", bytes.NewReader(f.Packet()))
	if err != nil {
		f.t.Error(err)
		return 0, ""
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != http.StatusOK {
		return resp.StatusCode, ""
	}
	return resp.StatusCode, f.Receive(b)
}

// ServeHandoff opens the port-22 channel on a free local port. The inform URL
// from an accepted adopt message arrives on the channel.
func (f *Switch) ServeHandoff() (addr string, urls <-chan string) {
	cert := httptest.NewTLSServer(nil) // only for its self-signed certificate
	f.t.Cleanup(cert.Close)
	l, err := tls.Listen("tcp", "127.0.0.1:0", &tls.Config{Certificates: cert.TLS.Certificates})
	if err != nil {
		f.t.Fatal(err)
	}
	f.t.Cleanup(func() { l.Close() })
	out := make(chan string, 1)
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			c.SetDeadline(time.Now().Add(5 * time.Second))
			var m struct{ Type, MAC, Username, Password, URL, AuthKey string }
			if json.NewDecoder(c).Decode(&m) == nil && m.Type == "adopt" && m.MAC == f.MAC.String() &&
				m.Username == "ubnt" && m.Password == "ubnt" && m.AuthKey == inform.DefaultKey {
				out <- m.URL
			}
			c.Close() // the real switch sends nothing back
		}
	}()
	return l.Addr().String(), out
}

// Switch settings found in firmware 2.1.6 by Flex Direct, plus three that its
// builder sends and spec 6.3 lists.
var knownSwitchKey = regexp.MustCompile(`^switch\.(managementvlan|jumboframes|mtu|port\.[1-5]\.(name|autoneg|duplex|egress_rate_limit_kbps|flowctrl|isolation|mirror_port|opmode|pvid|speed|status|stormctrl\.(bcast|mcast|ucast)))$`)

// CheckSystemCfg reports the first line a Flex Mini would not understand.
func CheckSystemCfg(cfg string) error {
	for line := range strings.Lines(cfg) {
		k, _, ok := strings.Cut(strings.TrimSpace(line), "=")
		if !ok || strings.HasPrefix(k, "switch.") && !knownSwitchKey.MatchString(k) {
			return fmt.Errorf("the Flex Mini does not know %q", strings.TrimSpace(line))
		}
	}
	return nil
}
