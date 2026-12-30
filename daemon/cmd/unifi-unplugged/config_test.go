package main

import (
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"unifi-unplugged/daemon/internal/controller"
	"unifi-unplugged/daemon/internal/desired"
	"unifi-unplugged/daemon/internal/flexminitest"
)

// output runs a command and returns what it printed.
func (r *rig) output(args ...string) (string, error) {
	r.t.Helper()
	old := os.Stdout
	rd, w, err := os.Pipe()
	if err != nil {
		r.t.Fatal(err)
	}
	os.Stdout = w
	cliErr := r.cli(args...)
	os.Stdout = old
	w.Close()
	b, _ := io.ReadAll(rd)
	return string(b), cliErr
}

// plugIn makes a switch check in every few milliseconds until the test ends or
// the returned function is called.
func (r *rig) plugIn(f *flexminitest.Switch) (unplug func()) {
	stop, done := make(chan struct{}), make(chan struct{})
	go func() {
		defer close(done)
		for {
			select {
			case <-stop:
				return
			case <-time.After(5 * time.Millisecond):
				f.Post(r.url())
			}
		}
	}()
	stopped := false
	unplug = func() {
		if !stopped {
			stopped = true
			close(stop)
			<-done
		}
	}
	r.t.Cleanup(unplug)
	return unplug
}

// The command line, socket, files, daemon and a fake switch together: apply,
// restart, restore, locate and forget.
func TestEndToEndConfig(t *testing.T) {
	r := newRig(t)
	r.start()
	f := flexminitest.New(t, mac1)
	unplug := r.plugIn(f)
	r.adopt(mac1)
	r.waitFor(mac1, controller.InSync)

	out, err := r.output("config", "show", mac1)
	if err != nil {
		t.Fatal(err)
	}
	cfg, err := desired.Parse([]byte(out))
	if err != nil || !cfg.Equal(desired.Default()) {
		t.Fatalf("show must print something apply takes: %v\n%s", err, out)
	}

	file := filepath.Join(t.TempDir(), "config.json")
	write := func(c desired.Config) {
		t.Helper()
		b, _ := json.Marshal(c)
		if err := os.WriteFile(file, b, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	cfg.Ports[1] = desired.Port{Port: 2, Name: "FOH", Mode: desired.Access, VLAN: 20, Enabled: true}
	cfg.Mirror = &desired.Mirror{Source: 5, Dest: 3}
	write(cfg)
	r.until("the switch to report its ports", func() bool {
		out, err = r.output("config", "apply", mac1, file)
		return err == nil || !strings.Contains(err.Error(), "not reported its ports")
	})
	if err != nil || !strings.Contains(out, "applied") || !strings.Contains(out, "still has access") {
		t.Fatalf("%v\n%s", err, out)
	}
	if got := f.Port(2); got.PVID != 20 || got.Name != "FOH" {
		t.Errorf("port 2 is %+v", got)
	}

	bad := desired.Default()
	bad.Ports[0].Enabled = false
	write(bad)
	if _, err := r.output("config", "apply", "-confirm", mac1, file); err == nil || !strings.Contains(err.Error(), "uplink to router") {
		t.Errorf("turning off the uplink: %v", err)
	}

	unplug()
	r.stop()
	r.start()
	unplug = r.plugIn(f)
	r.waitFor(mac1, controller.InSync)
	if out, err := r.output("snapshot", "list", mac1); err != nil || !strings.Contains(out, "before apply") {
		t.Errorf("%v\n%s", err, out)
	}
	r.until("the restore to be allowed", func() bool {
		_, err := r.output("snapshot", "restore", mac1, "1")
		return err == nil
	})
	if got := f.Port(2); got != (flexminitest.Port{}) {
		t.Errorf("after the restore port 2 is %+v", got)
	}

	for _, on := range []string{"on", "off"} {
		if err := r.cli("locate", mac1, on); err != nil {
			t.Fatal(err)
		}
		r.until("locate "+on, func() bool { return f.Locating() == (on == "on") })
	}

	if err := r.cli("forget", mac1); err != nil {
		t.Fatal(err)
	}
	r.waitFor(mac1, controller.Waiting)
	unplug()
	if f.Resets != 1 {
		t.Error("the switch was not reset")
	}
	filepath.WalkDir(r.dir, func(p string, _ os.DirEntry, _ error) error {
		if strings.Contains(p, "00005e005310") {
			t.Errorf("%s is left", p)
		}
		return nil
	})
}

func TestConfigCommandsRefuseNonsense(t *testing.T) {
	r := newRig(t)
	r.start()
	file := filepath.Join(t.TempDir(), "x.json")
	os.WriteFile(file, []byte("{"), 0o600)
	for _, a := range [][]string{
		{"config"}, {"config", "show"}, {"config", "show", mac1}, {"config", "apply", mac1}, {"config", "apply", mac1, file},
		{"config", "apply", mac1, "/nowhere"}, {"snapshot"}, {"snapshot", "list", mac1}, {"snapshot", "restore", mac1, "x"},
		{"snapshot", "restore", mac1, "1"}, {"locate", mac1}, {"locate", mac1, "maybe"}, {"locate", mac1, "on"},
	} {
		if _, err := r.output(a...); err == nil {
			t.Errorf("%v was accepted", a)
		}
	}
}

func TestRouterMAC(t *testing.T) {
	for _, listen := range []string{"127.0.0.1:8080", "0.0.0.0:8080", ":8080", "192.0.2.1:8080", "junk"} {
		if m := routerMAC(listen); m != "" {
			t.Errorf("%s: %s", listen, m)
		}
	}
}
