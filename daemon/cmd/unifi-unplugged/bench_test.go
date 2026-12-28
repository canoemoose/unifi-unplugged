package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"unifi-unplugged/daemon/internal/controller"
	"unifi-unplugged/daemon/internal/flexminitest"
)

func (r *rig) cli(args ...string) error {
	return cli(append([]string{"-socket", filepath.Join(r.dir, "sock")}, args...))
}

// The command line, socket, daemon and a fake switch together.
func TestEndToEndBench(t *testing.T) {
	r, informs := newRig(t), t.TempDir()
	r.start("-bench", "-bench-dir", informs)
	// Driven by hand, because the fleet would wait 10 s between check-ins.
	f := flexminitest.New(t, mac1)
	checkInUntil := func(what string, ok func() bool) {
		t.Helper()
		r.until(what, func() bool { f.Post(r.url()); return ok() })
	}
	inSync := func() bool { return r.state(mac1) == controller.InSync }
	has := func(line string) func() bool {
		return func() bool { return strings.Contains(f.SystemCfg, line) }
	}
	f.Post(r.url())
	r.adopt(mac1)
	checkInUntil("adoption", inSync)

	if err := r.cli("bench", "config", "-undo", "1s", "-undo-line", "switch.port.5.pvid=1", mac1, "switch.port.5.pvid=20"); err != nil {
		t.Fatal(err)
	}
	checkInUntil("the trial", has("switch.port.5.pvid=20\n"))
	checkInUntil("the undo", has("switch.port.5.pvid=1\n"))
	checkInUntil("the undo to be confirmed", inSync)

	for _, a := range [][]string{{"cmd", mac1, "set-locate"}, {"interval", mac1, "1"}} {
		if err := r.cli(append([]string{"bench"}, a...)...); err != nil {
			t.Errorf("%v: %v", a, err)
		}
	}
	if _, reply := f.Post(r.url()); reply != "cmd" {
		t.Errorf("the command was not sent: %s", reply)
	}
	if f.Post(r.url()); !strings.Contains(f.Reply, `"interval":1,`) {
		t.Errorf("the interval was not sent: %s", f.Reply)
	}
	for _, a := range [][]string{{"config", mac1, "switch.port.1.pvid=20"}, {"cmd", mac1, "upgrade"}, {"cmd", mac1, "{"}, {"interval", mac1, "x"}, {}} {
		if err := r.cli(append([]string{"bench"}, a...)...); err == nil {
			t.Errorf("%v was accepted", a)
		}
	}

	files, _ := filepath.Glob(filepath.Join(informs, "*.json"))
	if len(files) == 0 {
		t.Fatal("no informs were saved")
	}
	key := r.saved(mac1).Key
	for _, f := range files {
		if b, err := os.ReadFile(f); err == nil && strings.Contains(string(b), key) {
			t.Fatal("a saved inform holds the key")
		}
	}
}

func TestBenchIsOffByDefault(t *testing.T) {
	r := newRig(t)
	r.start()
	r.fleet(mac1)
	r.adopt(mac1)
	r.waitFor(mac1, controller.InSync)
	for _, a := range [][]string{{"config", mac1}, {"cmd", mac1, "reboot"}, {"interval", mac1, "1"}} {
		if err := r.cli(append([]string{"bench"}, a...)...); err == nil || !strings.Contains(err.Error(), "-bench") {
			t.Errorf("%v: %v", a, err)
		}
	}
}

func TestBenchCommandNames(t *testing.T) {
	for in, want := range map[string]string{
		"set-locate":                `{"_type":"cmd","cmd":"set-locate"}`,
		"reboot":                    `{"_type":"reboot","reboot_type":"soft"}`,
		`{"_type":"cmd","cmd":"x"}`: `{"_type":"cmd","cmd":"x"}`,
	} {
		if got, err := benchCommand(in); err != nil || string(got) != want {
			t.Errorf("%s: %s %v", in, got, err)
		}
	}
}
