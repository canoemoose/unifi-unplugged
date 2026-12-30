package controller

import (
	"errors"
	"io/fs"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"unifi-unplugged/daemon/internal/desired"
	"unifi-unplugged/daemon/internal/flexminitest"
)

const mac3 = "00:00:5e:00:53:12"

// adoptedSwitch returns a switch that has also reported its ports.
func adoptedSwitch(t *testing.T) (*bench, *flexminitest.Switch) {
	t.Helper()
	b, f := newAdopted(t)
	b.checkIn(f)
	return b, f
}

// with returns the default config after an edit.
func with(edit func(*desired.Config)) desired.Config {
	c := desired.Default()
	edit(&c)
	return c
}

func access(port, vlan int) desired.Config {
	return with(func(c *desired.Config) { c.Ports[port-1].Mode, c.Ports[port-1].VLAN = desired.Access, vlan })
}

func (b *bench) apply(c desired.Config) {
	b.t.Helper()
	if _, err := b.Apply(mac1, c, false); err != nil {
		b.t.Fatal(err)
	}
}

// settle lets a switch take whatever is waiting and report its ports again.
func (b *bench) settle(f *flexminitest.Switch) {
	b.t.Helper()
	for range 4 {
		b.checkIn(f)
	}
	b.want(f.MAC.String(), InSync)
}

func (b *bench) status() Status {
	b.t.Helper()
	for _, s := range b.Status() {
		if s.MAC == mac1 {
			return s
		}
	}
	b.t.Fatal("the switch is not listed")
	return Status{}
}

func (b *bench) wantChange(c Change) {
	b.t.Helper()
	if s := b.status(); s.Change != c {
		b.t.Fatalf("the change is %q, want %q: %q", s.Change, c, s.Warnings)
	}
}

func (b *bench) wantWarning(part string) {
	b.t.Helper()
	w := strings.Join(b.status().Warnings, "\n")
	if part == "" && w != "" || !strings.Contains(w, part) {
		b.t.Errorf("warnings are %q, want %q", w, part)
	}
}

// files lists every file in the state folder with its content.
func (b *bench) files() map[string]string {
	out := map[string]string{}
	filepath.WalkDir(b.dir, func(p string, e fs.DirEntry, err error) error {
		if err == nil && !e.IsDir() {
			c, _ := os.ReadFile(p)
			out[p] = string(c)
		}
		return nil
	})
	return out
}

// edit changes the settings file the way a person would, over SSH.
func (b *bench) edit(old, new string) {
	b.t.Helper()
	p := filepath.Join(b.dir, settingsFile)
	was, err := os.ReadFile(p)
	if err != nil {
		b.t.Fatal(err)
	}
	now := strings.Replace(string(was), old, new, 1)
	if now == string(was) {
		b.t.Fatalf("%q is not in the settings:\n%s", old, was)
	}
	if err := os.WriteFile(p, []byte(now), 0o600); err != nil {
		b.t.Fatal(err)
	}
}

func (b *bench) reload(want bool) {
	b.t.Helper()
	if got, err := b.Reload(); err != nil || got != want {
		b.t.Fatalf("reload: %v, %v, want %v", got, err, want)
	}
}

func TestReload(t *testing.T) {
	b, f := adoptedSwitch(t)
	b.reload(false)
	b.apply(access(2, 20))
	b.settle(f)
	b.reload(false) // our own save
	version := b.st.saved[0].CfgVersion

	b.edit("'20'", "'30'")
	b.settle(f)
	if f.Port(2).PVID != 20 {
		t.Error("an edit was used before anyone asked for a reload")
	}
	b.reload(true)
	b.reload(false)
	b.settle(f)
	if f.Port(2).PVID != 30 || b.st.saved[0].CfgVersion == version {
		t.Error("the edit was not sent under a new version")
	}

	b.edit("option mode 'access'", "option mode 'acces'")
	b.reload(true)
	for range 4 {
		if r := b.checkIn(f); r != "noop" {
			t.Fatalf("a bad edit: the switch got %s", r)
		}
	}
	b.wantWarning("unusable")
	b.edit("option mode 'acces'", "option mode 'access'")
	b.reload(true)
	b.settle(f)
	b.wantWarning("")

	// Offline: nothing is queued as a change, but the saved config goes out
	// when the switch is back (decided for M3).
	b.now = b.now.Add(time.Hour)
	b.edit("'30'", "'40'")
	b.reload(true)
	if s := b.status(); s.State == Sending || s.Change == ChangeWaiting {
		t.Errorf("an edit to an offline switch shows as %q, %q", s.State, s.Change)
	}
	b.settle(f)
	if f.Port(2).PVID != 40 {
		t.Error("the edit was not sent when the switch came back")
	}
}

// A hand edit nobody has announced yet must not be hidden by our own save.
func TestReloadAfterSavingOverAnEdit(t *testing.T) {
	b, f := adoptedSwitch(t)
	b.apply(access(2, 20))
	b.settle(f)
	b.edit("option led '1'", "option led '1'\n\toption name 'Rack'")
	b.apply(access(2, 30))
	b.settle(f)
	b.reload(true)
	if !strings.Contains(b.files()[filepath.Join(b.dir, settingsFile)], "'Rack'") {
		t.Error("the edit was lost")
	}
}

func TestApply(t *testing.T) {
	b, f := adoptedSwitch(t)
	full := with(func(c *desired.Config) {
		c.LED = false
		c.Mirror = &desired.Mirror{Source: 1, Dest: 3}
		c.Ports[0].Name = "Uplink"
		c.Ports[1] = desired.Port{Port: 2, Name: "FOH", Mode: desired.Access, VLAN: 1, Enabled: true, Isolated: true}
		c.Ports[3].Enabled = false
		c.Ports[4].Mode, c.Ports[4].VLAN = desired.Access, 20
	})
	full.Ports[2].Mode, full.Ports[2].VLAN = desired.Access, 30 // the mirror port keeps its VLAN
	saves, before := b.st.saves, len(b.files())
	b.apply(full)
	b.want(mac1, Sending)
	b.wantChange(ChangeWaiting)
	if b.st.saves != saves || len(b.files()) != before {
		t.Error("something was saved before the switch checked in")
	}
	if r := b.checkIn(f); r != "setparam" {
		t.Fatalf("got %s", r)
	}
	b.want(mac1, Sending)
	b.wantChange(ChangeSent)
	for n, want := range map[int]flexminitest.Port{
		1: {Name: "Uplink"}, 2: {Name: "FOH", PVID: 1, Isolated: true}, 3: {MirrorOf: 1, PVID: 30}, 4: {Off: true}, 5: {PVID: 20},
	} {
		if got := f.Port(n); got != want {
			t.Errorf("port %d is %+v, want %+v", n, got, want)
		}
	}
	if err := flexminitest.CheckSystemCfg(f.SystemCfg); err != nil {
		t.Error(err)
	}
	if !hasLine(f.MgmtCfg, "led_enabled=false") {
		t.Error("the LED setting was not sent")
	}
	if r := b.checkIn(f); r != "noop" { // the short inform, with no port table
		t.Fatalf("got %s", r)
	}
	b.wantChange(ChangeApplied)
	b.wantWarning("")
	b.settle(f)
	b.wantWarning("")

	b.apply(desired.Default())
	b.settle(f)
	for n := 1; n <= desired.Ports; n++ {
		if got := f.Port(n); got != (flexminitest.Port{}) {
			t.Errorf("port %d did not go back to normal: %+v", n, got)
		}
	}
	if !hasLine(f.MgmtCfg, "led_enabled=true") {
		t.Error("the LED did not go back on")
	}
}

func TestRoutineCheckInsWriteNothingAndNoKeyLeaks(t *testing.T) {
	b, f := adoptedSwitch(t)
	b.apply(access(2, 20))
	b.settle(f)
	saves, files := b.st.saves, b.files()
	for range 10 {
		b.now = b.now.Add(10 * time.Second)
		b.checkIn(f)
	}
	if err := b.Locate(mac1, true); err != nil {
		t.Fatal(err)
	}
	b.checkIn(f)
	after := b.files()
	if b.st.saves != saves || len(after) != len(files) {
		t.Error("routine check-ins caused flash writes")
	}
	if len(after) < 2 {
		t.Errorf("only %d files: the test looked in the wrong place", len(after))
	}
	for p, c := range after {
		if c != files[p] {
			t.Errorf("%s changed", p)
		}
		if strings.Contains(c, f.Key()) {
			t.Errorf("%s holds the key", p)
		}
	}
	if strings.Contains(b.log.String(), f.Key()) {
		t.Error("the key reached the log")
	}
}

func TestNothingIsAppliedToAnOfflineSwitch(t *testing.T) {
	b, f := adoptedSwitch(t)
	b.apply(access(2, 20))
	b.settle(f)
	try := func(want error) {
		t.Helper()
		_, apply := b.Apply(mac1, desired.Default(), true)
		_, led := b.Apply(mac1, with(func(c *desired.Config) { c.LED = false }), true)
		_, restore := b.Restore(mac1, 1, true)
		for what, err := range map[string]error{"apply": apply, "LED": led, "restore": restore,
			"locate": b.Locate(mac1, true), "locate off": b.Locate(mac1, false)} {
			if !errors.Is(err, want) {
				t.Errorf("%s: %v, want %v", what, err, want)
			}
		}
	}
	b.now = b.now.Add(31 * time.Second)
	try(ErrOffline)
	b = newBenchIn(t, b.st, b.dir) // not seen since the restart
	try(ErrOffline)
	b.checkIn(f)
	b.checkIn(f)
	if f.Port(2).PVID != 20 || f.Locating() {
		t.Error("a refused change reached the switch")
	}
	f.Reset()
	b.checkIn(f)
	try(ErrNotAdopted)
}

func TestSwitchGoesQuietAfterApply(t *testing.T) {
	for name, look := range map[string]bool{"status asked for": true, "nobody looked": false} {
		t.Run(name, func(t *testing.T) {
			b, f := adoptedSwitch(t)
			b.apply(access(2, 20))
			b.settle(f)
			files := b.files()
			b.apply(access(2, 30))
			if _, err := b.Apply(mac1, access(2, 40), false); !errors.Is(err, ErrBusy) {
				t.Errorf("a second change: %v", err)
			}
			b.now = b.now.Add(31 * time.Second)
			if look {
				b.wantChange(ChangeDropped)
			}
			if r := b.checkIn(f); r != "noop" {
				t.Errorf("the switch came back and got %s", r)
			}
			b.wantChange(ChangeDropped)
			b.wantWarning("nothing saved")
			b.settle(f)
			if f.Port(2).PVID != 20 {
				t.Errorf("port 2 is on %d", f.Port(2).PVID)
			}
			if cfg, _, _ := b.Wanted(mac1); cfg.Ports[1].VLAN != 20 {
				t.Error("the old config is no longer the saved one")
			}
			if len(b.files()) != len(files) {
				t.Error("something was saved")
			}
		})
	}
}

// The power fails after the config is saved but before devices.json is.
func TestRestartBetweenSavingAndSending(t *testing.T) {
	b, f := adoptedSwitch(t)
	b.apply(access(2, 20))
	b.st.err = errors.New("power cut")
	if r := b.checkIn(f); r == "setparam" {
		t.Fatal("sent under a version that is not saved")
	}
	b.st.err = nil
	b = newBenchIn(t, b.st, b.dir)
	b.settle(f)
	if f.Port(2).PVID != 20 {
		t.Error("the saved config never reached the switch")
	}
}

func TestSentButNeverReceived(t *testing.T) {
	b, f := adoptedSwitch(t)
	b.apply(access(2, 20))
	b.Inform(f.Packet()) // the reply is lost, and the daemon restarts
	b = newBenchIn(t, b.st, b.dir)
	b.settle(f)
	if f.Port(2).PVID != 20 {
		t.Error("the config was not sent again")
	}
}

// A config edited by hand, or built differently by a new version of the daemon.
func TestResendsWhenTheLinesChange(t *testing.T) {
	b, f := adoptedSwitch(t)
	b.apply(access(2, 20))
	b.settle(f)
	version := b.st.saved[0].CfgVersion
	b.edit("'20'", "'30'")
	b = newBenchIn(t, b.st, b.dir)
	b.settle(f)
	if f.Port(2).PVID != 30 || b.st.saved[0].CfgVersion == version {
		t.Error("the edit was not sent under a new version")
	}
}

func TestUnusableSavedConfigLeavesTheSwitchAlone(t *testing.T) {
	b, f := adoptedSwitch(t)
	b.apply(access(2, 20))
	b.settle(f)
	b.edit("option enabled '1'", "option enable '1'")
	b = newBenchIn(t, b.st, b.dir)
	for range 4 {
		if r := b.checkIn(f); r != "noop" {
			t.Fatalf("got %s", r)
		}
	}
	b.wantWarning("unusable")
	if _, _, err := b.Wanted(mac1); err == nil {
		t.Error("the damage was hidden")
	}
	b.apply(access(2, 40)) // a new one replaces it
	b.settle(f)
	if f.Port(2).PVID != 40 {
		t.Error("the new config was not sent")
	}
	b.wantWarning("")
}

func TestManagementPort(t *testing.T) {
	forbidden := func(n int) []desired.Config {
		return []desired.Config{access(n, 1),
			with(func(c *desired.Config) { c.Ports[n-1].Enabled = false }),
			with(func(c *desired.Config) { c.Ports[n-1].Isolated = true }),
			with(func(c *desired.Config) { c.Mirror = &desired.Mirror{Source: n%5 + 1, Dest: n} })}
	}
	// The fake switch fails the test if a forbidden line reaches its uplink.
	for uplink := 1; uplink <= desired.Ports; uplink++ {
		b, f := newBench(t, &memStore{}), flexminitest.New(t, mac1)
		f.Uplink = uplink
		b.adopt(f)
		b.checkIn(f)
		if s := b.status(); s.MgmtPort != uplink {
			t.Fatalf("found port %d, want %d", s.MgmtPort, uplink)
		}
		for n := 1; n <= desired.Ports; n++ {
			for i, c := range forbidden(n) {
				_, err := b.Apply(mac1, c, false)
				if (err != nil) != (n == uplink) {
					t.Errorf("uplink %d, port %d, case %d: %v", uplink, n, i, err)
				}
				if err == nil {
					b.settle(f)
				}
			}
		}
	}
}

func TestManagementPortDetection(t *testing.T) {
	b := newBench(t, &memStore{})
	report := func(n int, uplink bool, macs ...string) portReport {
		p := portReport{Idx: n, IsUplink: uplink}
		for _, m := range macs {
			hw, _ := net.ParseMAC(m)
			p.MACTable = append(p.MACTable, [6]byte(hw))
		}
		return p
	}
	router := strings.ToUpper(flexminitest.RouterMAC)
	for name, tc := range map[string]struct {
		ports        []portReport
		before, want int
	}{
		"the router's MAC wins": {[]portReport{report(1, true), report(4, false, mac2, router)}, 2, 4},
		"seen on two ports":     {[]portReport{report(2, false, router), report(4, true, router), report(5, false, router)}, 1, 4},
		"then is_uplink":        {[]portReport{report(1, false, mac2), report(3, true)}, 2, 3},
		"then the one before":   {[]portReport{report(1, false), report(3, false)}, 2, 2},
		"then port 1":           {[]portReport{report(3, false)}, 0, 1},
		"nonsense port":         {[]portReport{report(9, true, router)}, 0, 1},
	} {
		if got := b.managementPort(tc.ports, tc.before); got != tc.want {
			t.Errorf("%s: port %d, want %d", name, got, tc.want)
		}
	}
}

// The cable to the router moves to a port with settings that would cut it off.
func TestUplinkMovesOntoAConfiguredPort(t *testing.T) {
	b, f := adoptedSwitch(t)
	b.apply(access(4, 20))
	b.settle(f)

	b.apply(with(func(c *desired.Config) { c.Ports[2].Enabled = false }))
	f.Uplink = 3 // between the apply and the check-in
	b.checkIn(f)
	b.wantChange(ChangeDropped)
	b.wantWarning("uplink to router")

	f.Uplink = 4
	f.Reset() // so it could be adopted there, on a port saved as VLAN 20
	b.adopt(f)
	b.settle(f)
	b.wantWarning("not used")
	if f.Port(4) != (flexminitest.Port{}) {
		t.Errorf("port 4 is %+v", f.Port(4))
	}
	f.Uplink = 1
	b.settle(f)
	if f.Port(4).PVID != 20 {
		t.Error("the setting did not come back with the cable")
	}
}

func TestPortThatLeadsToAnotherSwitchNeedsConfirming(t *testing.T) {
	b, f := adoptedSwitch(t)
	other := flexminitest.New(t, mac2)
	b.adopt(other)
	f.Neighbours = map[int][]string{5: {mac3, strings.ToUpper(mac2)}, 4: {mac3}}
	b.checkIn(f)

	harmless := with(func(c *desired.Config) {
		c.Ports[4].Name, c.Ports[4].Isolated, c.Ports[3].Enabled = "To Flex-B", true, false
	})
	b.apply(harmless)
	b.settle(f)
	for name, edit := range map[string]func(*desired.Config){
		"mode":   func(c *desired.Config) { c.Ports[4].Mode, c.Ports[4].VLAN = desired.Access, 1 },
		"off":    func(c *desired.Config) { c.Ports[4].Enabled = false },
		"mirror": func(c *desired.Config) { c.Mirror = &desired.Mirror{Source: 2, Dest: 5} },
	} {
		if _, err := b.Apply(mac1, with(edit), false); !errors.Is(err, ErrConfirm) || !strings.Contains(err.Error(), mac2) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if _, err := b.Apply(mac1, access(5, 20), true); err != nil {
		t.Fatal(err)
	}
	b.settle(f)
	if _, err := b.Apply(mac1, access(5, 30), false); !errors.Is(err, ErrConfirm) {
		t.Errorf("VLAN: %v", err)
	}
	b.apply(access(5, 20)) // no change to the link
}

func TestNeverConfirmed(t *testing.T) {
	b, f := adoptedSwitch(t)
	f.KeepCfg = true
	b.checkIn(f)
	b.apply(access(2, 20))
	for range maxSends + 1 {
		b.checkIn(f)
	}
	b.want(mac1, Failed)
	b.wantChange(ChangeFailed)
	b.wantWarning("Apply again")

	f.KeepCfg = false
	snaps, _ := b.Snapshots(mac1)
	b.apply(access(2, 20))
	if r := b.checkIn(f); r != "setparam" {
		t.Errorf("the retry got %s", r)
	}
	b.settle(f)
	b.wantChange(ChangeApplied)
	if again, _ := b.Snapshots(mac1); len(again) != len(snaps) {
		t.Error("a retry used up a snapshot")
	}
}

func TestWarnsWhenAPortIsNotAsAsked(t *testing.T) {
	b, f := adoptedSwitch(t)
	b.apply(with(func(c *desired.Config) { c.Ports[2].Enabled = false }))
	b.settle(f)
	b.wantWarning("")
	d := b.devices[mac1]
	on := true
	d.ports[2].Enable = &on
	b.wantWarning("port 3 should be off, but switch reports on")
}

func TestSnapshots(t *testing.T) {
	b, f := adoptedSwitch(t)
	b.apply(access(2, 20))
	b.settle(f)
	b.apply(access(2, 30))
	b.settle(f)
	list, err := b.Snapshots(mac1)
	if err != nil || len(list) != 2 {
		t.Fatalf("%d snapshots, %v", len(list), err)
	}
	if !list[0].Config.Equal(desired.Default()) || list[1].Config.Ports[1].VLAN != 20 {
		t.Error("a snapshot must hold the config from before")
	}
	if _, err := b.Restore(mac1, 2, false); err != nil {
		t.Fatal(err)
	}
	b.settle(f)
	if f.Port(2).PVID != 20 {
		t.Error("not restored")
	}
	if list, _ = b.Snapshots(mac1); len(list) != 3 || list[2].Reason != "before restoring 2" || list[2].Config.Ports[1].VLAN != 30 {
		t.Error("restoring must take a snapshot too")
	}
	if _, err := b.Restore(mac1, 99, false); err == nil {
		t.Error("a snapshot that does not exist was restored")
	}
}

func TestFactoryResetGetsSavedConfigBack(t *testing.T) {
	b, f := adoptedSwitch(t)
	b.apply(access(2, 20))
	b.settle(f)
	f.Reset()
	for range 5 {
		if r := b.checkIn(f); r != "404" {
			t.Fatalf("re-adopted by itself: %s", r)
		}
	}
	b.want(mac1, Waiting)
	b.adopt(f)
	b.settle(f)
	if f.Port(2).PVID != 20 {
		t.Error("the saved config did not come back")
	}
}

func TestForgottenSwitchStartsAfresh(t *testing.T) {
	b, f := adoptedSwitch(t)
	b.apply(access(2, 20))
	b.settle(f)
	if len(b.files()) != 2 {
		t.Fatalf("%d files, want a config and a snapshot", len(b.files()))
	}
	b.tick(31 * time.Second) // offline, so that it is dropped at once
	b.ok(b.Forget(mac1, true))
	if left := b.files(); len(left) != 1 || strings.Contains(left[filepath.Join(b.dir, settingsFile)], mac1) || len(b.st.saved) != 0 {
		t.Errorf("something is left: %v", left)
	}
	f.Reset()
	b.checkIn(f)
	b.adopt(f)
	b.settle(f)
	if strings.Contains(f.SystemCfg, "switch.port.") {
		t.Error("old settings came back")
	}
	if _, saved, _ := b.Wanted(mac1); saved {
		t.Error("it still has a saved config")
	}
}

func TestLocate(t *testing.T) {
	b, f := adoptedSwitch(t)
	step := func() string { b.now = b.now.Add(10 * time.Second); return b.checkIn(f) }
	on := func() {
		t.Helper()
		if err := b.Locate(mac1, true); err != nil {
			t.Fatal(err)
		}
		if r := step(); r != "cmd" || !f.Locating() {
			t.Fatalf("got %s", r)
		}
	}

	on()
	for n := range 11 {
		if r := step(); r != "noop" || !f.Locating() {
			t.Fatalf("after %d s: %s", (n+1)*10, r)
		}
	}
	if !b.status().Locating {
		t.Error("status does not show it")
	}
	if r := step(); r != "cmd" || f.Locating() {
		t.Fatalf("not stopped after 2 minutes: %s", r)
	}
	if r := step(); r != "noop" {
		t.Errorf("stopped twice: %s", r)
	}

	on()
	b.Locate(mac1, false) // before the switch has even reported it
	step()
	if f.Locating() {
		t.Error("not stopped when asked")
	}
	step()

	b.Locate(mac1, true)
	b.now = b.now.Add(31 * time.Second)
	if b.checkIn(f); f.Locating() {
		t.Error("started late, on a switch that had gone quiet")
	}

	on()
	b.now = b.now.Add(time.Hour) // offline while flashing
	if b.checkIn(f); f.Locating() {
		t.Error("the stop was not sent when it came back")
	}
	step()

	on()
	b = newBenchIn(t, b.st, b.dir)
	b.checkIn(f)
	b.now = b.now.Add(locateFor)
	if b.checkIn(f); f.Locating() {
		t.Error("a restart left it flashing")
	}
}

// Bench lines go on top of the wanted config and outlive a change to it.
func TestBenchOnTopOfWantedConfig(t *testing.T) {
	b, f := adoptedSwitch(t)
	b.apply(access(2, 20))
	b.settle(f)
	b.try(BenchChange{Settings: Settings{System: []string{"switch.port.3.pvid=30"}}})
	b.settle(f)
	b.apply(access(2, 40))
	b.settle(f)
	if f.Port(2).PVID != 40 || f.Port(3).PVID != 30 {
		t.Errorf("port 2 on %d, port 3 on %d", f.Port(2).PVID, f.Port(3).PVID)
	}
	b.try(BenchChange{})
	b.settle(f)
	if f.Port(2).PVID != 40 || f.Port(3).PVID != 0 {
		t.Error("the end of the trial must leave the wanted config")
	}
}
