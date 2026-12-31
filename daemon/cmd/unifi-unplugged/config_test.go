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

// says runs a command that must work, and returns what it printed.
func (r *rig) says(args ...string) string {
	r.t.Helper()
	out, err := r.output(args...)
	if err != nil {
		r.t.Fatalf("%q: %v\n%s", args, err, out)
	}
	return out
}

// refused runs a command that must fail for a reason.
func (r *rig) refused(why string, args ...string) {
	r.t.Helper()
	if out, err := r.output(args...); err == nil || !strings.Contains(err.Error(), why) {
		r.t.Errorf("%q: got %v, want %q\n%s", args, err, why, out)
	}
}

func contains(t *testing.T, out string, want ...string) {
	t.Helper()
	for _, w := range want {
		if !strings.Contains(out, w) {
			t.Errorf("no %q in:\n%s", w, out)
		}
	}
}

func answer(t *testing.T, text string) {
	old := stdin
	stdin = strings.NewReader(text)
	t.Cleanup(func() { stdin = old })
}

// The command line, socket, files, daemon and a fake switch together.
func TestCommandLine(t *testing.T) {
	r := newRig(t)
	r.start()
	contains(t, r.says(), "no switches")
	f := flexminitest.New(t, mac1)
	unplug := r.plugIn(f)
	r.until("the switch to be seen", func() bool { return r.state(mac1) == controller.Waiting })
	contains(t, r.says(), "waiting for adoption")
	r.says("adopt", "5310", "FOH desk")
	r.waitFor(mac1, controller.InSync)
	r.until("the ports", func() bool { return strings.Contains(r.says("FOH desk"), "1G") })
	contains(t, r.says(), "FOH desk", mac1, "online")
	contains(t, r.says("list"), "FOH desk", mac1, "online")

	// Edits wait, several to a line, until they are applied.
	contains(t, r.says("foh DESK", "port", "2", "access", "20", "name", "Sound desk", "isolate", "on"), "Port 2", "Sound desk", "Not applied yet", "unplugged 'FOH desk' apply")
	r.says("5310", "mirror", "5", "3")
	contains(t, r.says("5310", "changes"), "Port 2", "Port 3: mirrors port 5")
	if f.Port(2).PVID != 0 {
		t.Fatal("it was sent before it was applied")
	}
	contains(t, r.says(), "changes not applied")
	contains(t, r.says("5310", "apply"), "applied, switch confirmed", "still has access")
	if got := f.Port(2); got.PVID != 20 || got.Name != "Sound desk" {
		t.Errorf("port 2 is %+v", got)
	}
	contains(t, r.says("5310"), "access 20 (show), isolated", "trunk, mirrors 5", "Sound desk")
	r.refused("nothing to apply", "5310", "apply")

	r.says("5310", "port", "4", "off")
	contains(t, r.says("5310", "discard"), "discarded")
	contains(t, r.says("5310", "changes"), "no changes")
	contains(t, r.says("5310", "port", "4", "access", "99"), "VLAN 99 is not on router")
	r.says("5310", "discard")
	r.refused("uplink to router", "5310", "port", "1", "off")
	r.refused("out of range", "5310", "port", "9", "off")

	// Out to a file, and back.
	file := filepath.Join(t.TempDir(), "config.json")
	cfg, err := desired.Parse([]byte(r.says("5310", "export")))
	if err != nil {
		t.Fatal(err)
	}
	write := func(c desired.Config) {
		b, _ := json.Marshal(c)
		put(t, file, string(b), 0o600)
	}
	cfg.Ports[3].Name = "Spare"
	write(cfg)
	contains(t, r.says("5310", "import", file), "Port 4", "Spare", "Not applied yet")
	r.says("5310", "apply")
	bad := desired.Default()
	bad.Ports[0].Enabled = false
	write(bad)
	r.refused("uplink to router", "5310", "import", file)

	// Snapshots outlive the daemon.
	contains(t, r.says("5310", "snapshot", "Show day"), "taken")
	unplug()
	r.stop()
	r.start()
	unplug = r.plugIn(f)
	r.waitFor(mac1, controller.InSync)
	contains(t, r.says("5310", "snapshots"), "before apply", "Show day")
	contains(t, r.says("5310", "restore", "1"), "Port 2", "Not applied yet")
	r.until("the restore to be allowed", func() bool {
		_, err := r.output("5310", "apply")
		return err == nil
	})
	if got := f.Port(2); got != (flexminitest.Port{}) {
		t.Errorf("after the restore port 2 is %+v", got)
	}
	r.says("5310", "snapshots", "delete", "3")
	if strings.Contains(r.says("5310", "snapshots"), "Show day") {
		t.Error("the snapshot is still there")
	}

	r.says("5310", "locate")
	r.until("locate", f.Locating)
	r.says("5310", "locate", "off")
	r.until("locate off", func() bool { return !f.Locating() })
	r.says("5310", "led", "off")
	contains(t, r.says("5310"), "LED off")
	r.says("5310", "rename", "MON")
	contains(t, r.says("vlans"), "20", "show", "untagged")
	r.says("log", "level", "debug")

	// What cannot be undone asks first.
	for _, no := range []string{"", "n\n", "what\n"} {
		answer(t, no)
		r.refused("cancelled", "MON", "reboot")
		r.refused("cancelled", "MON", "forget")
	}
	r.refused("cancelled", "all", "forget")
	if f.Restarts+f.Resets != 0 {
		t.Fatal("it did so without a yes")
	}
	answer(t, "y\n")
	r.says("MON", "reboot")
	r.until("the restart", func() bool { return f.Restarts == 1 })
	r.until("it to be back", func() bool { return strings.Contains(r.says(), "online") })
	r.says("-y", "MON", "reset")
	r.waitFor(mac1, controller.Waiting)
	r.says("adopt", "MON")
	r.waitFor(mac1, controller.InSync)
	r.says("MON", "forget", "-y")
	r.waitFor(mac1, controller.Waiting)
	unplug()
	if f.Resets != 2 {
		t.Errorf("%d resets", f.Resets)
	}
	filepath.WalkDir(r.dir, func(p string, _ os.DirEntry, _ error) error {
		if strings.Contains(p, "00005e005310") {
			t.Errorf("%s is left", p)
		}
		return nil
	})
}

// A change to a port with another switch on it asks first.
func TestCommandLineAsksBeforeCuttingOff(t *testing.T) {
	r := newRig(t)
	r.start()
	f, g := flexminitest.New(t, mac1), flexminitest.New(t, mac2)
	f.Neighbours = map[int][]string{5: {mac2}}
	r.plugIn(f)
	r.plugIn(g)
	r.adopt(mac1)
	r.adopt(mac2)
	r.waitFor(mac1, controller.InSync)
	r.waitFor(mac2, controller.InSync)
	r.until("the ports", func() bool { return strings.Contains(r.says("5310"), "(switch)") })
	contains(t, r.says("5310", "port", "5", "access", "20"), "may cut it off")
	answer(t, "n\n")
	r.refused("cancelled", "5310", "apply")
	if f.Port(5).PVID != 0 {
		t.Fatal("it was sent")
	}
	answer(t, "y\n")
	contains(t, r.says("5310", "apply"), "applied")

	// Both end in the same digits only as far as 53.
	r.refused("no switch", "53")
	r.says("5310", "rename", "Twin")
	r.says("5311", "rename", "twin")
	r.refused("use MAC", "TWIN")
	contains(t, r.says("twin"), mac2)
	// One is called what the other's MAC ends in, or all of it.
	r.says(mac2, "rename", "5310")
	r.refused("use MAC", "5310")
	contains(t, r.says(mac1), mac1)
	r.says(mac2, "rename", mac1)
	contains(t, r.says(mac1), "Twin")
	r.says("-y", "all", "reset")
	r.waitFor(mac1, controller.Waiting)
	r.waitFor(mac2, controller.Waiting)
}

func TestCommandLineFirmware(t *testing.T) {
	r := newRig(t)
	flexminitest.PutFirmware(t, r.dir, "2.0.1.500", true)
	image := flexminitest.PutFirmware(t, r.dir, "2.9.0.950", false)
	// This one is said to be on this PC, where nothing answers.
	flexminitest.PutFirmware(t, r.dir, "2.9.1.951", false)
	facts := filepath.Join(r.dir, "firmware/USMINI/2.9.1.951.json")
	b, _ := os.ReadFile(facts)
	put(t, facts, strings.Replace(string(b), "fw-download.ubnt.com", "127.0.0.1:1", 1), 0o600)
	r.start()
	f := flexminitest.New(t, mac1)
	f.Uptime = 3600
	r.plugIn(f)
	r.adopt(mac1)
	r.waitFor(mac1, controller.InSync)

	r.refused("not on router", "5310", "upgrade", "2.9.0")
	file := filepath.Join(t.TempDir(), "fw.bin")
	put(t, file, string(image)+strings.Repeat("more", 1e6), 0o600)
	contains(t, r.says("firmware", "add", file), "firmware 2.9.0.950 on router")
	contains(t, r.says("firmware"), "2.9.0.950  2026-12-01  yes", "2.1.3.755  2025-05-21  -")
	r.refused("no answer from Ubiquiti server", "firmware", "get", "2.9.1")
	contains(t, r.says("firmware"), "2.9.1.951")
	put(t, file, "holiday photo", 0o600)
	r.refused("not a firmware file", "firmware", "add", file)
	// Newer than anything that is known.
	put(t, file, string(flexminitest.Image("2.8.0.940")), 0o600)
	contains(t, r.says("firmware", "add", file), "firmware 2.8.0.940 on router")
	contains(t, r.says("firmware"), "2.8.0.940  -           yes        no", "2.1.6.762  2025-08-25  -          yes")

	answer(t, "n\n")
	r.refused("cancelled", "5310", "upgrade")
	contains(t, r.says("-y", "5310", "upgrade"), "note: firmware 2.9.0.950 not tested", "done, switch on 2.9.0.950") // the newest there is
	contains(t, r.says("5310"), "firmware 2.9.0.950")
	r.refused("just started", "-y", "5310", "upgrade", "2.0.1")
	r.refused("no online switch has an update", "-y", "all", "upgrade")
	contains(t, r.says("firmware", "delete", "2.0.1"), "2.0.1.500 deleted")
	for _, a := range [][]string{{"firmware", "x"}, {"firmware", "delete"}, {"firmware", "delete", "2.0"}, {"firmware", "delete", "2.0.1"}, {"firmware", "add"}, {"5310", "upgrade", "2.0.1"}} {
		if out, err := r.output(a...); err == nil {
			t.Errorf("%q was accepted: %s", a, out)
		}
	}
}

func TestCommandLineRefusesNonsense(t *testing.T) {
	r := newRig(t)
	r.start()
	f := flexminitest.New(t, mac1)
	r.plugIn(f)
	r.adopt(mac1)
	r.waitFor(mac1, controller.InSync)
	file := filepath.Join(t.TempDir(), "x.json")
	put(t, file, "{", 0o600)
	for _, a := range [][]string{
		{"nobody"}, {"list", "x"}, {"adopt"}, {"adopt", "nobody"}, {"adopt", mac1}, {"adopt", mac1, "a", "b"}, {"all"}, {"all", "reboot"}, {"vlans", "x"}, {"log", "level", "loud"},
		{mac1, "what"}, {mac1, "port"}, {mac1, "port", "x"}, {mac1, "port", "9"}, {mac1, "port", "2", "acess"}, {mac1, "port", "2", "name"}, {mac1, "port", "2", "isolate"},
		{mac1, "port", "2", "access", "5000"}, {mac1, "port", "2", "trunk", "20"}, {mac1, "mirror"}, {mac1, "mirror", "0", "0"}, {mac1, "mirror", "a", "b"}, {mac1, "mirror", "2", "2"},
		{mac1, "import"}, {mac1, "import", file}, {mac1, "import", "/nowhere"}, {mac1, "restore"}, {mac1, "restore", "x"}, {mac1, "restore", "9"}, {mac1, "restore", "1", "2"},
		{mac1, "led"}, {mac1, "locate", "maybe"}, {mac1, "rename"}, {mac1, "snapshot"}, {mac1, "snapshots", "delete", "x"}, {mac1, "revert"}, {mac1, "apply"}, {mac1, "apply", "now"},
	} {
		if out, err := r.output(a...); err == nil {
			t.Errorf("%q was accepted: %s", a, out)
		}
	}
	contains(t, r.says(mac1, "changes"), "no changes")
	contains(t, r.says("help"), "usage: unplugged")
}

// Every example in the documentation and the help is run, in order, on fake
// switches: each must work, and leave what the next one needs.
func TestDocumentedExamples(t *testing.T) {
	r := newRig(t)
	image := flexminitest.PutFirmware(t, r.dir, "2.1.3.999", false) // newer than the real 2.1.3
	r.start()
	for _, mac := range []string{mac1, mac2, "00:00:5e:00:53:12"} {
		f := flexminitest.New(t, mac)
		f.Uptime = 3600
		r.plugIn(f)
	}
	r.until("three switches", func() bool { return strings.Count(r.says("list"), "waiting") == 3 })
	page, err := os.ReadFile("../../../docs/command-line.md")
	if err != nil {
		t.Fatal(err)
	}
	_, examples, ok := strings.Cut(string(page), "## Examples")
	if !ok {
		t.Fatal("there are none")
	}
	_, help, _ := strings.Cut(usage().Error(), "examples:")
	ran, files := 0, t.TempDir()
	put(t, filepath.Join(files, "USMINI.multi_2.1.3.bin"), string(image), 0o600)
	ready := func(name string) func() bool {
		return func() bool {
			out, err := r.output(name)
			return err == nil && strings.Contains(out, "  online  ") && strings.Contains(out, "1G")
		}
	}
	run := func(line string) {
		line, to, _ := strings.Cut(line, " > ")
		words := []string{}
		for i, part := range strings.Split(line, "\"") {
			if i%2 == 1 {
				words = append(words, part)
			} else {
				words = append(words, strings.Fields(part)...)
			}
		}
		for i, w := range words {
			if strings.HasPrefix(w, "/tmp/") {
				words[i] = filepath.Join(files, filepath.Base(w))
			}
		}
		if len(words) == 3 && words[1] == "restore" {
			words[2] = "1" // there are not as many here
		}
		if len(words) == 3 && words[1] == "import" {
			// Otherwise it may have that config already.
			r.says(words[0], "port", "3", "name", "Old name")
			r.says(words[0], "apply")
		}
		answer(t, "y\n")
		out, err := r.output(words...)
		if err != nil || strings.Contains(out, "no changes") {
			t.Fatalf("%s: %v\n%s", line, err, out)
		}
		ran++
		if to != "" {
			put(t, filepath.Join(files, filepath.Base(to)), out, 0o600)
		}
		switch {
		case words[0] == "adopt":
			r.until(words[2]+" to be ready", ready(words[2]))
		case len(words) > 1 && words[1] == "forget":
			r.until("it to be forgotten", func() bool { _, err := r.output(words[0]); return err != nil })
		}
	}
	for _, line := range strings.Split(examples, "\n") {
		line = strings.TrimPrefix(strings.TrimPrefix(line, "$ "), "ssh root@192.168.8.1 ")
		if cmd, ok := strings.CutPrefix(line, "unplugged "); ok {
			run(cmd)
		}
	}
	if ran < 25 {
		t.Errorf("only %d were found", ran)
	}
	// Those in the help start from nothing.
	r.says("-y", "all", "forget")
	r.until("all to be forgotten", func() bool { return strings.Count(r.says("list"), "waiting") == 3 })
	for _, line := range strings.Split(help, "\n") {
		if cmd, ok := strings.CutPrefix(strings.TrimSpace(line), "unplugged "); ok {
			run(cmd)
		}
	}
}

func TestCommandLineCleansNames(t *testing.T) {
	if got := clean("a\x1b[31mb\nc é"); got != "a?[31mb?c é" {
		t.Errorf("%q", got)
	}
	for in, want := range map[string]string{"FOH": "FOH", "Stage left": "'Stage left'", "it's": `'it'\''s'`, "": ""} {
		if got := quote(in); got != want {
			t.Errorf("%q gives %s", in, got)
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
