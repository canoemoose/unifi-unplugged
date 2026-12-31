// Package flexminitest is a fake Flex Mini for tests. unifi-emu supplies the
// adoption behaviour; this adds what P1 and P2 saw on the real switch:
// uncompressed packets, alternating GCM and CBC, the TLS listener on port 22,
// and what each port setting does.
package flexminitest

import (
	"bytes"
	"crypto/md5"
	"crypto/tls"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"net"
	"net/http"
	"net/http/httptest"
	"regexp"
	"slices"
	"strconv"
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

	// Uplink is the port that leads to the router. Config that could cut the
	// switch off there fails the test.
	Uplink int
	// Neighbours are the MACs seen on each port, beside the router's.
	Neighbours map[int][]string
	// LLDP is what it says it is plugged into, by port.
	LLDP map[int]string
	// Uptime is in seconds. The test moves it on; a reboot puts it back to 0.
	Uptime int
	// Restarts counts the reboots.
	Restarts int
	// Resets counts the factory resets it was told to do.
	Resets int
	// Version is its firmware. An upgrade changes it, and restarts the switch.
	Version string
	// Fetch gets the file of an upgrade; nil means over HTTP. That the real
	// switch upgrades like this has not been seen yet.
	Fetch func(url string) ([]byte, error)
	// BadFlash makes it fetch the file and restart as it was.
	BadFlash bool
	ports    [Ports]Port
	short    bool // the next inform has no port_table
}

// RouterMAC is the router's address, as seen on the Uplink port.
const RouterMAC = "00:00:5e:00:53:01"

// Ports is how many ports it has.
const Ports = 5

// Port is how one port behaves, worked out from the config as in P2.
type Port struct {
	Name     string
	PVID     int // 0 means no pvid line: a trunk
	Off      bool
	Isolated bool
	MirrorOf int // the port being copied to this one, 0 for none
}

// New returns a factory switch.
func New(t testing.TB, mac string) *Switch {
	hw, err := net.ParseMAC(mac)
	if err != nil {
		t.Fatal(err)
	}
	f := &Switch{MAC: hw, t: t, Uplink: 1, Version: "2.1.6.762"}
	f.Reset()
	return f
}

// Reset is the reset button.
func (f *Switch) Reset() {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.reset()
}

func (f *Switch) reset() {
	f.s = inform.NewSession(inform.Descriptor{
		MAC: f.MAC.String(), Model: "USMINI", ModelDisplay: "USMINI", Type: "usw",
		Version: "2.1.6.762", IP: "192.0.2.141", Hostname: "USW-Flex-Mini",
	}, "http://unifi:8080/inform", time.Now())
	f.lastCfg = "?"
	f.ports, f.short = [Ports]Port{}, false
}

// Port returns how port n behaves now.
func (f *Switch) Port(n int) Port {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.ports[n-1]
}

// Locating reports whether its light is flashing.
func (f *Switch) Locating() bool { return f.s.Locating() }

// portTable is what an inform says about the ports. Call with mu held.
func (f *Switch) portTable() []map[string]any {
	var out []map[string]any
	for i, p := range f.ports {
		n, macs := i+1, []map[string]any{}
		for _, m := range f.Neighbours[n] {
			macs = append(macs, map[string]any{"mac": m, "static": false, "vlan": 1})
		}
		if n == f.Uplink {
			macs = append(macs, map[string]any{"mac": RouterMAC, "static": false, "vlan": 1})
		}
		row := map[string]any{"port_idx": n, "enable": !p.Off, "is_uplink": n == f.Uplink, "up": len(macs) > 0 && !p.Off}
		if row["up"] == true {
			row["speed"], row["full_duplex"] = 1000, true
			row["rx_bytes"], row["tx_bytes"], row["rx_errors"], row["tx_dropped"] = int64(5_000_000_000)*int64(n), 1500*n, n-1, 0
		}
		if len(macs) > 0 { // the real one leaves out an empty table
			row["mac_table"] = macs
		}
		out = append(out, row)
	}
	return out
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
	if !f.s.Adopted() {
		m["cfgversion"] = f.lastCfg
	}
	m["version"] = f.Version
	m["uptime"] = strconv.Itoa(f.Uptime) // text, like the real one
	delete(m, "port_table")
	if f.short {
		// Only the missing port_table was noted in P2. Leaving this out too
		// is the harsher case.
		delete(m, "locating")
	} else {
		m["port_table"] = f.portTable()
		lldp := []map[string]any{}
		for _, n := range slices.Sorted(maps.Keys(f.LLDP)) {
			lldp = append(lldp, map[string]any{"chassis_id": f.LLDP[n], "local_port_idx": n})
		}
		m["lldp_table"] = lldp
	}
	f.short = false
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
		Version   string `json:"version"`
		MD5       string `json:"md5sum"`
		URL       string `json:"url"`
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
	if r.Type == "setdefault" {
		if !f.KeepCfg {
			f.Uptime, f.Resets = 0, f.Resets+1
			f.reset()
		}
		return r.Type
	}
	if r.Type == "reboot" {
		f.Uptime, f.Restarts = 0, f.Restarts+1
		return r.Type
	}
	if r.Type == "upgrade" {
		f.install(r.URL, r.MD5, r.Version)
		return r.Type
	}
	if r.Type == "setparam" {
		f.short = true
	}
	if r.SystemCfg != "" {
		if err := CheckUplink(r.SystemCfg, f.Uplink); err != nil {
			f.t.Error(err)
		}
		if !f.KeepCfg {
			f.ports = readPorts(r.SystemCfg)
		}
	}
	if r.SystemCfg == "" || !f.KeepCfg {
		f.s.Apply(time.Now(), p.Payload)
	}
	return r.Type
}

// install fetches a file and restarts with it, unless it is not the right one.
func (f *Switch) install(url, md5sum, version string) {
	fetch := f.Fetch
	if fetch == nil {
		fetch = func(url string) ([]byte, error) {
			resp, err := http.Get(url)
			if err != nil {
				return nil, err
			}
			defer resp.Body.Close()
			if resp.StatusCode != http.StatusOK {
				return nil, errors.New(resp.Status)
			}
			return io.ReadAll(resp.Body)
		}
	}
	b, err := fetch(url)
	if err != nil {
		return // it stays as it is, and says nothing
	}
	if sum := md5.Sum(b); hex.EncodeToString(sum[:]) != md5sum {
		f.t.Errorf("the switch got a file with the wrong checksum from %s", url)
		return
	}
	f.Uptime, f.Restarts = 0, f.Restarts+1
	if !f.BadFlash {
		f.Version = version
	}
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

// readPorts works out what each port does. A setting whose line is left out
// goes back to normal, and a line it does not know is ignored without a word.
func readPorts(cfg string) (ports [Ports]Port) {
	mirror := [Ports]bool{}
	for line := range strings.Lines(cfg) {
		k, v, _ := strings.Cut(strings.TrimSuffix(line, "\n"), "=")
		var n int
		var key string
		if _, err := fmt.Sscanf(k, "switch.port.%d.%s", &n, &key); err != nil || n < 1 || n > Ports {
			continue
		}
		p := &ports[n-1]
		switch key {
		case "name":
			p.Name = v
		case "pvid":
			p.PVID, _ = strconv.Atoi(v)
		case "status":
			p.Off = v == "disabled"
		case "isolation":
			p.Isolated = v == "enabled"
		case "opmode":
			mirror[n-1] = v == "mirror"
		case "mirror_port":
			p.MirrorOf, _ = strconv.Atoi(v)
		}
	}
	for i := range ports {
		if !mirror[i] {
			ports[i].MirrorOf = 0
		}
	}
	return ports
}

// CheckUplink reports a line that must never be sent for the port that leads
// to the router.
func CheckUplink(cfg string, port int) error {
	pre := fmt.Sprintf("switch.port.%d.", port)
	for line := range strings.Lines(cfg) {
		line = strings.TrimSpace(line)
		rest, ok := strings.CutPrefix(line, pre)
		if !ok {
			continue
		}
		k, v, _ := strings.Cut(rest, "=")
		if k == "pvid" || k == "status" || k == "isolation" || k == "mirror_port" || k == "opmode" && v != "switch" {
			return fmt.Errorf("%q was sent for the port that leads to the router", line)
		}
	}
	return nil
}
