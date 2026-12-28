package controller

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"unifi-unplugged/daemon/internal/flexminitest"
)

func newAdopted(t *testing.T) (*bench, *flexminitest.Switch) {
	t.Helper()
	b, f := newBench(t, &memStore{}), flexminitest.New(t, mac1)
	b.adopt(f)
	return b, f
}

func (b *bench) try(ch BenchChange) []string {
	b.t.Helper()
	leftOut, err := b.BenchConfig(mac1, ch)
	if err != nil {
		b.t.Fatal(err)
	}
	return leftOut
}

func hasLine(cfg, line string) bool { return strings.Contains("\n"+cfg, "\n"+line+"\n") }

func TestBenchConfigReachesSwitchAndIsNotSaved(t *testing.T) {
	b, f := newAdopted(t)
	saves, normal := b.st.saves, f.SystemCfg
	b.try(BenchChange{Settings: Settings{System: []string{"switch.port.2.pvid=20"}, Mgmt: []string{"led_enabled=false"}}})
	b.want(mac1, Provisioning)
	if r := b.checkIn(f); r != "setparam" {
		t.Fatalf("got %s", r)
	}
	if f.SystemCfg != normal+"switch.port.2.pvid=20\n" {
		t.Errorf("system_cfg:\n%s", f.SystemCfg)
	}
	if !hasLine(f.MgmtCfg, "led_enabled=false") || strings.Contains(f.MgmtCfg, "led_enabled=true") {
		t.Errorf("mgmt_cfg:\n%s", f.MgmtCfg)
	}
	b.adoptFully(f)
	if b.st.saves != saves {
		t.Error("a bench config was written to flash")
	}

	b.try(BenchChange{}) // no lines: back to normal
	b.adoptFully(f)
	if f.SystemCfg != normal || !hasLine(f.MgmtCfg, "led_enabled=true") {
		t.Error("the normal config did not come back")
	}

	b.try(BenchChange{Settings: Settings{System: []string{"switch.port.2.pvid=20"}}})
	b.adoptFully(f)
	b = newBench(t, b.st) // a restart also goes back to normal
	b.adoptFully(f)
	if f.SystemCfg != normal {
		t.Error("the restarted daemon left the bench config on the switch")
	}
}

func TestBenchUndo(t *testing.T) {
	b, f := newAdopted(t)
	b.try(BenchChange{Settings: Settings{System: []string{"switch.port.2.name=keep"}}})
	b.adoptFully(f)

	leftOut := b.try(BenchChange{
		Settings:    Settings{System: []string{"switch.port.5.status=disabled", "switch.port.5.pvid=20"}},
		UndoSeconds: 60, UndoSystem: []string{"switch.port.5.pvid=1"},
	})
	if len(leftOut) != 1 || leftOut[0] != "switch.port.5.status=disabled" {
		t.Errorf("left out: %q", leftOut)
	}
	b.now = b.now.Add(5 * time.Minute) // the clock starts when it is sent, not when asked
	b.adoptFully(f)
	if !hasLine(f.SystemCfg, "switch.port.5.pvid=20") {
		t.Fatal("undone before it was sent")
	}
	b.now = b.now.Add(59 * time.Second)
	if r := b.checkIn(f); r != "noop" {
		t.Fatalf("undone early: %s", r)
	}
	b.now = b.now.Add(2 * time.Second)
	if r := b.checkIn(f); r != "setparam" {
		t.Fatalf("not undone: %s", r)
	}
	for line, want := range map[string]bool{
		"switch.port.2.name=keep": true, "switch.port.5.pvid=1": true,
		"switch.port.5.pvid=20": false, "switch.port.5.status=disabled": false,
	} {
		if hasLine(f.SystemCfg, line) != want {
			t.Errorf("after the undo, %s: want present=%v", line, want)
		}
	}
	b.adoptFully(f)
	b.now = b.now.Add(time.Hour)
	if r := b.checkIn(f); r != "noop" {
		t.Errorf("undone twice: %s", r)
	}
}

// A switch that rejects a trial still gets the undo.
func TestBenchUndoAfterRejection(t *testing.T) {
	b, f := newAdopted(t)
	f.KeepCfg = true
	b.try(BenchChange{Settings: Settings{System: []string{"switch.port.4.pvid=x"}}, UndoSeconds: 30})
	for range 5 {
		b.checkIn(f)
	}
	b.want(mac1, Failed)
	f.KeepCfg = false
	b.now = b.now.Add(31 * time.Second)
	b.checkIn(f)
	b.want(mac1, Sending)
	b.adoptFully(f)
	if strings.Contains(f.SystemCfg, "port.4") {
		t.Error("the trial is still there")
	}
}

// Replacing one timed trial with another must not make the first permanent.
func TestBenchUndoGoesBackPastSeveralTrials(t *testing.T) {
	b, f := newAdopted(t)
	normal := f.SystemCfg
	for _, v := range []string{"20", "30"} {
		b.try(BenchChange{Settings: Settings{System: []string{"switch.port.5.pvid=" + v}}, UndoSeconds: 60})
		b.adoptFully(f)
	}
	b.now = b.now.Add(61 * time.Second)
	b.adoptFully(f)
	if f.SystemCfg != normal {
		t.Errorf("system_cfg:\n%s", f.SystemCfg)
	}

	b.try(BenchChange{Settings: Settings{System: []string{"switch.port.5.pvid=20"}}, UndoSeconds: 60})
	b.try(BenchChange{Settings: Settings{System: []string{"switch.port.5.pvid=40"}}}) // no undo: it stays
	b.adoptFully(f)
	b.now = b.now.Add(time.Hour)
	b.adoptFully(f)
	if !hasLine(f.SystemCfg, "switch.port.5.pvid=40") {
		t.Error("a trial with no undo was undone")
	}
}

func TestBenchConfigRefusals(t *testing.T) {
	b, f := newAdopted(t)
	for _, l := range []string{
		"switch.port.1.pvid=20", "switch.port.01.pvid=20", "switch.vlan.2.port.1.mode=exclude", "switch.vlan.2.port.1=x",
		"switch.managementvlan=20", "switch.vlan.1.id=1", "switch.port.3.mirror_port=1", "switch.port.6.pvid=1",
		"dhcpc.status=disabled", "netconf.1.up=disabled", "switch.port.2.pvid", "=1", "",
		"switch.port.2.name=a\nswitch.port.1.status=disabled", "Switch.port.1.pvid=2", "switch.port.2.pvid=é", "switch.port.2.name=a\u2028b", " switch.port.1.pvid=2",
	} {
		if _, err := b.BenchConfig(mac1, BenchChange{Settings: Settings{System: []string{l}}}); err == nil {
			t.Errorf("%q was accepted", l)
		}
		if _, err := b.BenchConfig(mac1, BenchChange{UndoSeconds: 9, UndoSystem: []string{l}}); err == nil {
			t.Errorf("%q was accepted as an undo line", l)
		}
	}
	for _, l := range []string{"authkey=00", "cfgversion=1", "inform_url=ftp://x/inform", "inform_url=http://x:8080/", "led_enabled=true\nauthkey=0"} {
		if _, err := b.BenchConfig(mac1, BenchChange{Settings: Settings{Mgmt: []string{l}}}); err == nil {
			t.Errorf("mgmt %q was accepted", l)
		}
	}
	for _, ch := range []BenchChange{{UndoSeconds: -1}, {UndoSeconds: 3601}, {UndoSystem: []string{"switch.port.2.pvid=1"}}} {
		if _, err := b.BenchConfig(mac1, ch); err == nil {
			t.Errorf("%+v was accepted", ch)
		}
	}
	if r := b.checkIn(f); r != "noop" {
		t.Errorf("a refused config changed something: %s", r)
	}

	// What the P2 tests need must get through.
	b.try(BenchChange{Settings: Settings{System: []string{
		"switch.port.2.name=Stage left", "switch.port.4.name=Café", "switch.port.3.status=disabled", "switch.port.2.isolation=enabled",
		"switch.port.3.opmode=mirror", "switch.port.3.mirror_port=5",
		"switch.vlan.2.id=30", "switch.vlan.2.status=enabled", "switch.vlan.2.port.2.mode=exclude",
	}, Mgmt: []string{"inform_url=http://192.168.8.1:8088/inform"}}})
}

func TestBenchNeedsAnAdoptedSwitch(t *testing.T) {
	b, f := newBench(t, &memStore{}), flexminitest.New(t, mac1)
	if _, err := b.BenchConfig(mac1, BenchChange{}); !errors.Is(err, ErrUnknown) {
		t.Errorf("unknown switch: %v", err)
	}
	b.checkIn(f)
	if _, err := b.BenchConfig(mac1, BenchChange{}); !errors.Is(err, ErrNotAdopted) {
		t.Errorf("waiting switch: %v", err)
	}
	if err := b.BenchCommand(mac1, json.RawMessage(`{"_type":"reboot"}`)); !errors.Is(err, ErrNotAdopted) {
		t.Errorf("command: %v", err)
	}
	if err := b.BenchInterval(mac1, 5); !errors.Is(err, ErrNotAdopted) {
		t.Errorf("interval: %v", err)
	}
}

func TestBenchCommand(t *testing.T) {
	b, f := newAdopted(t)
	locate := json.RawMessage(`{"_type":"cmd","cmd":"set-locate"}`)
	if err := b.BenchCommand(mac1, locate); err != nil {
		t.Fatal(err)
	}
	if err := b.BenchCommand(mac1, locate); !errors.Is(err, ErrCmdWaiting) {
		t.Errorf("second command: %v", err)
	}
	if r := b.checkIn(f); r != "cmd" || !strings.Contains(f.Reply, `"cmd":"set-locate"`) {
		t.Errorf("got %s", f.Reply)
	}
	if r := b.checkIn(f); r != "noop" {
		t.Errorf("sent twice: %s", r)
	}
	for _, bad := range []string{
		`{"_type":"upgrade","url":"http://x/"}`, `{"_type":"cmd","cmd":"upgrade2"}`, `{"_type":"cmd","cmd":"x","CMD":"Upgrade"}`,
		`{"_type":"setparam","system_cfg":"switch.port.1.status=disabled"}`, `{"_type":"setstate"}`, `{"_type":"cmd"}`, `{}`, `null`, `[]`, `"reboot"`,
		`{"_type":"cmd","cmd":"set-adopt","key":"00"}`, `{"_type":"cmd","cmd":"set-adopt","uri":"nowhere"}`,
	} {
		if err := b.BenchCommand(mac1, json.RawMessage(bad)); err == nil {
			t.Errorf("%s was accepted", bad)
		}
	}
	if r := b.checkIn(f); r != "noop" {
		t.Errorf("a refused command was sent: %s", r)
	}
}

func TestBenchInterval(t *testing.T) {
	b, f := newAdopted(t)
	for _, c := range []struct {
		set  int
		want string
	}{{2, `"interval":2,`}, {0, `"interval":10,`}} {
		if err := b.BenchInterval(mac1, c.set); err != nil {
			t.Fatal(err)
		}
		b.checkIn(f)
		if !strings.Contains(f.Reply, c.want) {
			t.Errorf("set to %d, got %s", c.set, f.Reply)
		}
	}
	for _, n := range []int{-1, 61} {
		if b.BenchInterval(mac1, n) == nil {
			t.Errorf("%d was accepted", n)
		}
	}
}

func TestKeysAreTakenOutOfSavedInforms(t *testing.T) {
	d := &device{}
	d.Key, d.PrevKey = "00aabbccddeeff00", "11aabbccddeeff11"
	got := string(withoutKeys(d, []byte(`{"a":"00aabbccddeeff00","b":"11AABBCCDDEEFF11","c":1}`)))
	if got != `{"a":"<redacted>","b":"<redacted>","c":1}` {
		t.Error(got)
	}
}
