package main

import (
	"context"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	emu "oddparts.dev/unifi-emu"
	"oddparts.dev/unifi-emu/inform"

	"unifi-unplugged/daemon/internal/control"
	"unifi-unplugged/daemon/internal/controller"
	"unifi-unplugged/daemon/internal/flexmini"
	"unifi-unplugged/daemon/internal/flexminitest"
	"unifi-unplugged/daemon/internal/hosttools"
	"unifi-unplugged/daemon/internal/store"
)

const (
	mac1 = "00:00:5e:00:53:10"
	mac2 = "00:00:5e:00:53:11"
)

// rig is one real daemon: real HTTP, real socket, state in a temp folder.
type rig struct {
	t         *testing.T
	dir, addr string
	*control.Client
	stop func()
}

func newRig(t *testing.T) *rig {
	hosttools.UCI(t, hosttools.Releases[0])
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	r := &rig{t: t, dir: t.TempDir(), addr: l.Addr().String()}
	b, err := os.ReadFile("../../../test/golden/network/gl-page-vlans.network")
	if err != nil {
		t.Fatal(err)
	}
	put(t, filepath.Join(r.dir, "network"), string(b), 0o600)
	return r
}

func (r *rig) url() string { return "http://" + r.addr + "/inform" }

func (r *rig) start(extra ...string) {
	r.t.Helper()
	sock := filepath.Join(r.dir, "sock")
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() {
		done <- daemon(ctx, append([]string{"-listen", r.addr, "-inform-url", r.url(), "-state-dir", r.dir, "-config-dir", r.dir, "-socket", sock, "-leases", "", "-clock-file", filepath.Join(r.dir, "clock")}, extra...))
	}()
	stopped := false
	r.stop = func() {
		if stopped {
			return
		}
		stopped = true
		cancel()
		if err := <-done; err != nil {
			r.t.Errorf("daemon: %v", err)
		}
	}
	r.t.Cleanup(r.stop)
	r.Client = control.NewClient(sock)
	r.until("daemon to answer", func() bool { _, err := r.Status(); return err == nil })
}

func (r *rig) until(what string, ok func() bool) {
	r.t.Helper()
	for end := time.Now().Add(10 * time.Second); time.Now().Before(end); time.Sleep(5 * time.Millisecond) {
		if ok() {
			return
		}
	}
	s, _ := r.Status()
	r.t.Fatalf("timed out waiting for %s; status: %+v", what, s)
}

func (r *rig) state(mac string) controller.State {
	list, _ := r.Status()
	for _, s := range list {
		if s.MAC == mac {
			return s.State
		}
	}
	return ""
}

func (r *rig) waitFor(mac string, s controller.State) {
	r.t.Helper()
	r.until(mac+" to be "+string(s), func() bool { return r.state(mac) == s })
}

func (r *rig) saved(mac string) store.Device {
	r.t.Helper()
	b, err := os.ReadFile(filepath.Join(r.dir, "devices.json"))
	if err != nil {
		r.t.Fatal(err)
	}
	var list []store.Device
	if err := json.Unmarshal(b, &list); err != nil {
		r.t.Fatal(err)
	}
	for _, d := range list {
		if d.MAC == mac {
			return d
		}
	}
	r.t.Fatalf("%s is not saved", mac)
	return store.Device{}
}

// adopt adopts a switch once it has checked in.
func (r *rig) adopt(mac string) {
	r.t.Helper()
	r.waitFor(mac, controller.Waiting)
	if err := r.Adopt(mac); err != nil {
		r.t.Fatal(err)
	}
}

// fleet starts unifi-emu's fake Flex Minis. Their own view of the adoption is
// written to the returned folder.
func (r *rig) fleet(macs ...string) (dir string, stop func()) {
	r.t.Helper()
	dir = r.t.TempDir()
	e := emu.New(r.url(), emu.WithInformInterval(20*time.Millisecond), emu.WithStateDir(dir))
	for _, m := range macs {
		if err := e.Add(emu.DeviceSpec{MAC: m, Model: "USMINI", IP: "192.0.2.141"}); err != nil {
			r.t.Fatal(err)
		}
	}
	if err := e.Start(context.Background()); err != nil {
		r.t.Fatal(err)
	}
	r.t.Cleanup(e.Stop)
	return dir, e.Stop
}

func (r *rig) deviceSide(dir, mac string) (s inform.SessionState) {
	r.t.Helper()
	b, err := os.ReadFile(filepath.Join(dir, strings.ReplaceAll(mac, ":", "")+".json"))
	if err != nil {
		r.t.Fatal(err)
	}
	if err := json.Unmarshal(b, &s); err != nil {
		r.t.Fatal(err)
	}
	return s
}

func TestEndToEndAdoption(t *testing.T) {
	r := newRig(t)
	r.start()
	dir, _ := r.fleet(mac1, mac2)
	r.waitFor(mac1, controller.Waiting)
	r.waitFor(mac2, controller.Waiting)
	if err := r.Adopt(mac1); err != nil {
		t.Fatal(err)
	}
	r.waitFor(mac1, controller.InSync)

	ours, theirs := r.saved(mac1), r.deviceSide(dir, mac1)
	if theirs.Key != ours.Key || theirs.Key == inform.DefaultKey || !theirs.Adopted {
		t.Error("the switch is not on the key we saved")
	}
	if theirs.CfgVersion != ours.CfgVersion || !theirs.UseAESGCM {
		t.Errorf("cfgversion: switch has %q, we sent %q", theirs.CfgVersion, ours.CfgVersion)
	}
	if err := flexminitest.CheckSystemCfg(theirs.SystemCfg); err != nil || theirs.SystemCfg == "" {
		t.Errorf("system_cfg: %v", err)
	}
	time.Sleep(100 * time.Millisecond) // several more check-ins from the other switch
	if s := r.state(mac2); s != controller.Waiting {
		t.Errorf("the switch nobody adopted is %q", s)
	}
}

func TestEndToEndRestartBeforeKeyIsUsed(t *testing.T) {
	r := newRig(t)
	r.start()
	_, unplug := r.fleet(mac1)
	r.waitFor(mac1, controller.Waiting)
	unplug() // so the new key cannot reach it before the restart
	if err := r.Adopt(mac1); err != nil {
		t.Fatal(err)
	}
	key := r.saved(mac1).Key
	r.stop()

	r.start()
	if s := r.state(mac1); s != controller.Adopting {
		t.Fatalf("after the restart it is %q", s)
	}
	dir, _ := r.fleet(mac1)
	r.waitFor(mac1, controller.InSync)
	if r.deviceSide(dir, mac1).Key != key {
		t.Error("the restart changed the key")
	}
}

// Path B: the switch only learns our address through port 22.
func TestEndToEndHandoff(t *testing.T) {
	r := newRig(t)
	r.start()
	f := flexminitest.New(t, mac1)
	addr, urls := f.ServeHandoff()
	if _, err := flexmini.Handoff(context.Background(), addr, f.MAC, r.url()); err != nil {
		t.Fatal(err)
	}
	var url string
	select {
	case url = <-urls:
	case <-time.After(5 * time.Second):
		t.Fatal("the switch did not accept the message")
	}
	f.Post(url)
	r.adopt(mac1)
	for range 3 {
		f.Post(url)
	}
	if s := r.state(mac1); s != controller.InSync {
		t.Errorf("after the handoff it is %q", s)
	}
}

func TestSecondDaemonIsRefused(t *testing.T) {
	r := newRig(t)
	r.start()
	err := daemon(context.Background(), []string{"-listen", "127.0.0.1:0", "-state-dir", r.dir, "-socket", filepath.Join(r.dir, "sock"), "-leases", ""})
	if err == nil || !strings.Contains(err.Error(), "already using") {
		t.Errorf("got %v", err)
	}
	if _, err := r.Status(); err != nil {
		t.Errorf("the first daemon stopped answering: %v", err)
	}
}

// LuCI and a switch share the port, as they will on GL firmware.
func TestEndToEndSharedWithLuCI(t *testing.T) {
	luci := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, "LuCI "+r.URL.Path) }))
	defer luci.Close()
	r := newRig(t)
	r.start("-luci", luci.URL)
	r.fleet(mac1)
	r.adopt(mac1)
	r.waitFor(mac1, controller.InSync)
	resp, err := http.Get("http://" + r.addr + "/cgi-bin/luci/")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if b, _ := io.ReadAll(resp.Body); string(b) != "LuCI /cgi-bin/luci/" {
		t.Errorf("got %q", b)
	}
}

func TestLuCILoopIsRefused(t *testing.T) {
	d := t.TempDir()
	err := daemon(context.Background(), []string{"-listen", "127.0.0.1:8080", "-luci", "http://127.0.0.1:8080", "-state-dir", d, "-socket", filepath.Join(d, "sock"), "-leases", ""})
	if err == nil || !strings.Contains(err.Error(), "circles") {
		t.Errorf("got %v", err)
	}
}

// A connection that is opened and never used must not make stopping fail.
func TestStopsWithAnUnusedConnection(t *testing.T) {
	r := newRig(t)
	r.start()
	c, err := net.Dial("tcp", r.addr)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	time.Sleep(50 * time.Millisecond) // for the daemon to accept it
	r.stop()                          // reports an error itself
}

func TestConnectionsAreLimited(t *testing.T) {
	inner, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer inner.Close()
	l := limitConns(inner, 1)
	got := make(chan net.Conn)
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			got <- c
		}
	}()
	for range 2 {
		c, err := net.Dial("tcp", inner.Addr().String())
		if err != nil {
			t.Fatal(err)
		}
		defer c.Close()
	}
	first := <-got
	select {
	case <-got:
		t.Fatal("a second one was let in")
	case <-time.After(100 * time.Millisecond):
	}
	first.Close()
	first.Close() // must not free a second slot
	select {
	case <-got:
	case <-time.After(5 * time.Second):
		t.Fatal("the next one was never let in")
	}
}
