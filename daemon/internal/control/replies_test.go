package control

import (
	"bytes"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"unifi-unplugged/daemon/internal/clock"
	"unifi-unplugged/daemon/internal/controller"
	"unifi-unplugged/daemon/internal/desired"
	"unifi-unplugged/daemon/internal/firmware"
	"unifi-unplugged/daemon/internal/flexminitest"
	"unifi-unplugged/daemon/internal/hosttools"
	"unifi-unplugged/daemon/internal/names"
	"unifi-unplugged/daemon/internal/snapshot"
	"unifi-unplugged/daemon/internal/store"
	"unifi-unplugged/daemon/internal/vlans"
)

// The page's tests run on replies saved in luci/test/replies. This test makes
// them afresh and compares, so that they stay what the daemon really sends.
// After a change that is meant:
//
//	go test ./internal/control -update
var update = flag.Bool("update", false, "write the saved replies for the page's tests")

const (
	replies = "../../../luci/test/replies"

	macA, macB, macC, macD, macE = "00:00:5e:00:53:10", "00:00:5e:00:53:11", "00:00:5e:00:53:12", "00:00:5e:00:53:13", "00:00:5e:00:53:14"
)

const leases = "1 00:00:5e:00:53:21 192.0.2.21 foh-laptop *\n1 00:00:5e:00:53:22 192.0.2.22 <img/src=x/onerror=alert(1)> *\n1 00:00:5e:00:53:23 192.0.2.23 * *\n"

type stage struct {
	t   *testing.T
	c   *controller.Controller
	dir string
	now time.Time
}

type noSync struct{}

func (noSync) State() clock.State  { return clock.Unset }
func (noSync) Set(time.Time) error { return nil }

func newStage(t *testing.T, network string) *stage {
	hosttools.UCI(t, hosttools.Releases[0])
	s := &stage{t: t, dir: t.TempDir(), now: time.Now()}
	b, err := os.ReadFile("../../../test/golden/network/" + network + ".network")
	if err != nil {
		t.Fatal(err)
	}
	s.put("network", string(b))
	s.put("leases", leases)
	flexminitest.PutFirmware(t, s.dir, "2.9.0.950", true)
	settings, err := desired.NewUCI(s.dir, "unplugged")
	if err != nil {
		t.Fatal(err)
	}
	st, err := store.NewFile(s.dir)
	if err != nil {
		t.Fatal(err)
	}
	s.c, err = controller.New(controller.Config{Store: st, Desired: settings, Snapshots: snapshot.NewFile(s.dir),
		InformURL: "http://unifi:8080/inform", RouterMAC: flexminitest.RouterMAC, Log: slog.New(slog.NewTextHandler(io.Discard, nil)),
		Now: func() time.Time { return s.now }, VLANs: vlans.NewReader(s.dir, "lan", ""),
		Names: names.New(s.dir, filepath.Join(s.dir, "leases"), ""), Clock: noSync{}, RouterName: "GL-MG1300", GL: true, LogLevel: &slog.LevelVar{},
		Firmware: firmware.New(s.dir, slog.New(slog.NewTextHandler(io.Discard, nil))),
		Setup:    controller.Setup{Interface: "lan", Listen: "192.0.2.1:8088"}})
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func (s *stage) put(name, text string) {
	s.t.Helper()
	if err := os.WriteFile(filepath.Join(s.dir, name), []byte(text), 0o600); err != nil {
		s.t.Fatal(err)
	}
}

func (s *stage) checkIn(f *flexminitest.Switch) {
	if r := s.c.Inform(f.Packet()); r != nil {
		f.Receive(r)
	}
}

func (s *stage) rpc(method string, args map[string]any) []byte {
	s.t.Helper()
	b, _ := json.Marshal(args)
	w := httptest.NewRecorder()
	Handler(s.c, false).ServeHTTP(w, httptest.NewRequest("POST", "/rpc/"+method, bytes.NewReader(b)))
	return w.Body.Bytes()
}

func (s *stage) do(method string, args map[string]any) {
	s.t.Helper()
	if b := s.rpc(method, args); string(b) != "{\"ok\":true}\n" {
		s.t.Fatalf("%s %v: %s", method, args, b)
	}
}

func (s *stage) adopt(mac, name string) *flexminitest.Switch {
	s.t.Helper()
	f := flexminitest.New(s.t, mac)
	f.Uptime = 273600
	s.checkIn(f)
	s.do("adopt", map[string]any{"mac": mac, "name": name})
	for range 5 {
		s.checkIn(f)
	}
	return f
}

func (s *stage) apply(f *flexminitest.Switch, edits ...map[string]any) {
	s.t.Helper()
	s.stageEdits(f, edits...)
	s.do("apply", map[string]any{"mac": f.MAC.String(), "confirm": true})
	for range 4 {
		s.checkIn(f)
	}
}

func (s *stage) stageEdits(f *flexminitest.Switch, edits ...map[string]any) {
	s.t.Helper()
	for _, e := range edits {
		s.do("stage", map[string]any{"mac": f.MAC.String(), "edit": e})
	}
}

// save compares a reply with the saved one, less what is different every time.
func (s *stage) save(name string, reply []byte) {
	s.t.Helper()
	var v any
	if err := json.Unmarshal(reply, &v); err != nil {
		s.t.Fatalf("%s: %v in %s", name, err, reply)
	}
	fix(v)
	b, _ := json.MarshalIndent(v, "", "  ")
	b = append(b, '\n')
	path := filepath.Join(replies, name+".json")
	if *update {
		if err := os.WriteFile(path, b, 0o644); err != nil {
			s.t.Fatal(err)
		}
		return
	}
	was, err := os.ReadFile(path)
	if err != nil || !bytes.Equal(was, b) {
		s.t.Errorf("%s.json is not what the daemon sends now (%v). If the change is meant: go test ./internal/control -update, then run the page's tests\n%s", name, err, b)
	}
}

func fix(v any) {
	switch v := v.(type) {
	case []any:
		for _, x := range v {
			fix(x)
		}
	case map[string]any:
		for k, x := range v {
			switch k {
			case "run":
				v[k] = "0a1b2c3d"
			case "time":
				v[k] = 1797498720
			default:
				fix(x)
			}
		}
	}
}

func access(port, vlan int, name string) map[string]any {
	return map[string]any{"port": port, "mode": "access", "vlan": vlan, "name": name}
}

func TestSavedReplies(t *testing.T) {
	mac := func(m string) map[string]any { return map[string]any{"mac": m} }

	s := newStage(t, "gl-page-vlans")
	s.save("status-none", s.rpc("status", nil))
	a, b, c := s.adopt(macA, "Flex-A"), s.adopt(macB, "Flex-B"), s.adopt(macC, "")
	a.Neighbours = map[int][]string{2: {"00:00:5e:00:53:21", "00:00:5e:00:53:22", "00:00:5e:00:53:23"}, 3: {"00:00:5e:00:53:24"}, 5: {macB, "00:00:5e:00:53:25"}}
	s.checkIn(a)
	s.save("switch-new", s.rpc("switch", mac(macC)))
	s.apply(a, map[string]any{"port": 1, "name": "Uplink"}, access(2, 20, "FOH"), access(3, 30, "Lighting desk"),
		map[string]any{"port": 4, "name": "Spare", "enabled": false}, map[string]any{"port": 5, "name": "To Flex-B"})
	s.do("snapshot_save", map[string]any{"mac": macA, "name": "Show day"})
	s.apply(a, map[string]any{"port": 3, "isolated": true})
	s.now = s.now.Add(2 * time.Hour) // the third one has been unplugged
	a.Uptime, b.Uptime = 280800, 280800
	s.checkIn(a)
	s.checkIn(b)
	s.checkIn(flexminitest.New(t, macD))
	s.now = s.now.Add(3 * time.Second)
	s.save("status", s.rpc("status", nil))
	s.save("switch", s.rpc("switch", mac(macA)))
	s.save("switch-offline", s.rpc("switch", mac(macC)))
	s.save("snapshots", s.rpc("snapshots", mac(macA)))
	s.save("settings", s.rpc("settings", nil))
	s.save("firmware", s.rpc("firmware", nil))
	s.save("not-adopted", s.rpc("switch", mac(macD)))

	s.stageEdits(a, access(2, 30, "FOH"), map[string]any{"port": 5, "mode": "access", "vlan": 20}, map[string]any{"mirror": map[string]int{"source": 1, "dest": 3}})
	s.save("switch-staged", s.rpc("switch", mac(macA)))
	s.save("needs-confirm", s.rpc("apply", mac(macA)))
	s.do("apply", map[string]any{"mac": macA, "confirm": true})
	s.save("switch-sending", s.rpc("switch", mac(macA)))
	a.KeepCfg = true
	for range 5 {
		s.checkIn(a)
	}
	s.save("switch-failed", s.rpc("switch", mac(macA)))

	// Long names, a mirror, and a factory reset of a switch with settings.
	long := func(n int) string { return strings.Repeat(string(rune('A'+n)), 31) + "é" }
	edits := []map[string]any{{"port": 1, "name": long(0)}, {"mirror": map[string]int{"source": 2, "dest": 5}}}
	for n := 2; n <= 5; n++ {
		edits = append(edits, access(n, 20, long(n)))
	}
	s.apply(b, edits...)
	s.do("rename", map[string]any{"mac": macB, "name": long(9)})
	s.save("switch-long", s.rpc("switch", mac(macB)))
	b.Reset()
	s.checkIn(b)
	s.save("status-reset", s.rpc("status", nil))
	_ = c

	// A switch that a change to its link has cut off.
	s = newStage(t, "gl-page-vlans")
	a, _ = s.adopt(macA, "Flex-A"), s.adopt(macB, "Flex-B")
	a.Neighbours = map[int][]string{5: {macB}}
	s.checkIn(a)
	s.apply(a, map[string]any{"port": 5, "mode": "access", "vlan": 20})
	s.now = s.now.Add(31 * time.Second)
	s.checkIn(a)
	s.save("status-lost", s.rpc("status", nil))
	s.save("switch-lost", s.rpc("switch", mac(macA)))

	// An upgrade under way, then one that failed.
	s = newStage(t, "gl-page-vlans")
	a = s.adopt(macA, "Flex-A")
	a.Fetch = func(string) ([]byte, error) { return nil, io.EOF }
	s.do("upgrade", map[string]any{"mac": macA, "version": "2.9.0.950"})
	s.checkIn(a)
	s.save("switch-upgrading", s.rpc("switch", mac(macA)))
	s.now = s.now.Add(3 * time.Minute)
	a.Uptime += 180
	s.checkIn(a)
	s.save("switch-upgrade-failed", s.rpc("switch", mac(macA)))

	// Two new switches on the wrong VLANs, one of them plugged into the router.
	s = newStage(t, "gl-page-vlans")
	a = s.adopt(macA, "Flex-A")
	a.Neighbours = map[int][]string{2: {macE}}
	s.checkIn(a)
	s.put("leases", "1 "+macE+" 192.0.2.52 USW-Flex-Mini *\n1 00:00:5e:00:53:15 192.0.2.67 USW-Flex-Mini *\n")
	s.save("status-misplaced", s.rpc("status", nil))

	// The router's untagged network is the wrong one, then a mix, then nothing we know.
	for name, network := range map[string]string{"blocked": "gl-page-vlans", "mixed": "gl-mixed", "unknown": ""} {
		text := "config interface 'other'\n"
		if network != "" {
			g, _ := os.ReadFile("../../../test/golden/network/" + network + ".network")
			text = string(g)
		}
		if name == "blocked" {
			text = strings.NewReplacer("list ports 'lan'", "list ports 'lan.1'", "list ports 'lan.20'", "list ports 'lan'").Replace(text)
		}
		s = newStage(t, "gl-page-vlans")
		f := s.adopt(macA, "Flex-A")
		s.apply(f, access(2, 20, "FOH"))
		s.put("network", text)
		s.save("switch-"+name, s.rpc("switch", mac(macA)))
	}

	s.save("down", NewClient(filepath.Join(t.TempDir(), "none")).RPC("status", nil))

	// Nothing may be saved that no test here makes.
	files, _ := filepath.Glob(filepath.Join(replies, "*.json"))
	if len(files) != 24 {
		t.Errorf("%d saved replies, want 24: %s", len(files), fmt.Sprint(files))
	}
}
