package controller

import (
	"errors"
	"fmt"
	"log/slog"
	"net"
	"slices"
	"strings"
	"testing"
	"time"

	"unifi-unplugged/daemon/internal/clock"
	"unifi-unplugged/daemon/internal/desired"
	"unifi-unplugged/daemon/internal/flexminitest"
	"unifi-unplugged/daemon/internal/names"
	"unifi-unplugged/daemon/internal/snapshot"
	"unifi-unplugged/daemon/internal/vlans"
)

// These tests cover what the web pages use.

type fakeVLANs struct{ t vlans.Table }

func (f *fakeVLANs) Table() vlans.Table { return f.t }

func routerHas(numbers ...int) *fakeVLANs {
	t := vlans.Table{Port: "lan", Layout: vlans.GL, Networks: []vlans.Network{{VLAN: 1, Name: "lan"}}, Problems: []vlans.Problem{}}
	for _, n := range numbers {
		t.Networks = append(t.Networks, vlans.Network{VLAN: n, Name: map[int]string{20: "show", 30: "lighting"}[n], Tagged: true})
	}
	return &fakeVLANs{t}
}

func (f *fakeVLANs) problem(c vlans.Code) {
	f.t.Problems = []vlans.Problem{{Code: c, Text: "it is " + string(c)}}
}

type fakeClock struct {
	state clock.State
	set   time.Time
}

func (f *fakeClock) State() clock.State { return f.state }
func (f *fakeClock) Set(t time.Time) error {
	f.state, f.set = clock.Browser, t
	return nil
}

type fakeNames map[string]names.Device

func (f fakeNames) Table() map[string]names.Device { return f }

func pagesBench(t *testing.T, v *fakeVLANs) (*bench, *flexminitest.Switch) {
	t.Helper()
	b, f := adoptedSwitch(t)
	b.cfg.VLANs = v
	return b, f
}

func (b *bench) ok(err error) {
	b.t.Helper()
	if err != nil {
		b.t.Fatal(err)
	}
}

func (b *bench) view() View {
	b.t.Helper()
	v, err := b.View(mac1)
	b.ok(err)
	return v
}

func ptr[T any](v T) *T { return &v }

func onVLAN(port, vlan int) Edit { return Edit{Port: port, Mode: ptr(desired.Access), VLAN: &vlan} }

func text(l []Line) string {
	var out []string
	for _, x := range l {
		out = append(out, fmt.Sprintf("%d:%s", x.Port, x.Text))
	}
	return strings.Join(out, "\n")
}

// ---- the checks table in docs/development/m5-scope.md ----

func TestVLANChecks(t *testing.T) {
	v := routerHas(20, 30)
	b, f := pagesBench(t, v)
	b.apply(access(2, 20))
	b.settle(f)

	if _, err := b.Apply(mac1, access(2, 40), true); err == nil || !strings.Contains(err.Error(), "VLAN 40 not on router") {
		t.Errorf("a VLAN the router does not have: %v", err)
	}

	// The same one typed in is fine, and is no reason to warn, even when it has
	// been on the router for a while.
	manual := access(2, 40)
	manual.Ports[1].Manual = true
	b.apply(manual)
	b.settle(f)
	if f.Port(2).PVID != 40 {
		t.Error("a VLAN that was typed in did not reach the switch")
	}
	b.wantWarning("")
	v.t = routerHas(20, 30, 40).t
	b.wantWarning("")
	v.t = routerHas(20, 30).t
	b.wantWarning("")
	b.apply(access(2, 20))
	b.settle(f)

	// VLAN 20 goes from the router.
	v.t = routerHas(30).t
	b.wantWarning("port 2 uses VLAN 20, no longer on router")
	other := access(2, 20)
	other.Ports[2].Mode, other.Ports[2].VLAN = desired.Access, 30
	b.apply(other)
	b.settle(f)
	if f.Port(2).PVID != 20 || f.Port(3).PVID != 30 {
		t.Error("another port could not be changed, or the switch lost its config")
	}
	b.wantWarning("no longer on router")

	for _, code := range []vlans.Code{vlans.UntaggedOther, vlans.NoUntagged, vlans.Tagged1} {
		v.t = routerHas(20, 30).t
		v.problem(code)
		for what, edit := range map[string]func(*desired.Config){
			"VLAN": func(c *desired.Config) { c.Ports[1].VLAN = 30 }, "off": func(c *desired.Config) { c.Ports[3].Enabled = false },
			"mirror": func(c *desired.Config) { c.Mirror = &desired.Mirror{Source: 2, Dest: 5} }} {
			c := other.Clone()
			edit(&c)
			if _, err := b.Apply(mac1, c, true); err == nil || !strings.Contains(err.Error(), string(code)) {
				t.Errorf("%s, %s: %v", code, what, err)
			}
		}
		// Never blocked: names, LED, Locate, Reboot, and the switch's own name.
		b.ok(b.Rename(mac1, "Rack "+string(code)))
		named := other.Clone()
		named.Ports[1].Name = string(code)
		b.apply(named)
		b.settle(f)
		b.ok(b.SetLED(mac1, false))
		b.settle(f)
		b.ok(b.SetLED(mac1, true))
		b.settle(f)
		b.ok(b.Locate(mac1, true))
		b.ok(b.Reboot(mac1))
	}

	for _, code := range []vlans.Code{vlans.MixedLayouts, vlans.NotUnderstood} {
		v.t = routerHas(20, 30).t
		v.problem(code)
		c := b.view().Config
		c.Ports[4].Isolated = !c.Ports[4].Isolated
		if _, err := b.Apply(mac1, c, false); !errors.Is(err, ErrConfirm) || !strings.Contains(err.Error(), string(code)) {
			t.Errorf("%s: %v", code, err)
		}
		if _, err := b.Apply(mac1, c, true); err != nil {
			t.Errorf("%s, confirmed: %v", code, err)
		}
		b.settle(f)
	}

	// If nothing is understood, a VLAN that is not in the table may still be right.
	v.t = vlans.Table{Layout: vlans.Unknown}
	v.problem(vlans.NotUnderstood)
	if _, err := b.Apply(mac1, access(2, 77), true); err != nil {
		t.Error(err)
	}
	b.settle(f)
	b.wantWarning("")

	v.t = routerHas().t
	v.problem(vlans.NoneTagged) // a note only
	b.apply(with(func(c *desired.Config) { c.Ports[1].Enabled = false }))
	b.settle(f)
}

// Ports hold numbers, so a new name must not reach a switch.
func TestRenamedNetworkChangesNothingOnTheSwitch(t *testing.T) {
	v := routerHas(20)
	b, f := pagesBench(t, v)
	b.apply(access(2, 20))
	b.settle(f)
	version := b.st.saved[0].CfgVersion
	v.t.Networks[1].Name = "video"
	for range 5 {
		if r := b.checkIn(f); r != "noop" {
			t.Fatalf("got %s", r)
		}
	}
	if b.st.saved[0].CfgVersion != version || b.view().VLANs.Find(20).Name != "video" {
		t.Error("the version changed, or the page has the old name")
	}
}

// ---- staged edits ----

func TestStaging(t *testing.T) {
	b, f := pagesBench(t, routerHas(20, 30))
	second := flexminitest.New(t, mac2)
	b.adopt(second)
	b.checkIn(second)
	files, saves := b.files(), b.st.saves

	b.ok(b.Stage(mac1, onVLAN(2, 20)))
	b.ok(b.Stage(mac1, Edit{Port: 2, Name: ptr("FOH")}))
	b.ok(b.Stage(mac1, Edit{Port: 4, Enabled: ptr(false)}))
	b.ok(b.Stage(mac1, Edit{Mirror: &desired.Mirror{Source: 2, Dest: 5}}))
	for range 3 {
		if r := b.checkIn(f); r != "noop" {
			t.Fatalf("staging alone sent %s", r)
		}
	}
	after := b.files()
	if len(after) != len(files) || b.st.saves != saves {
		t.Error("staging alone wrote to flash")
	}
	v := b.view()
	want := "2:Port 2: named \"FOH\"\n2:Port 2: from trunk to access on show (VLAN 20)\n4:Port 4: turned off\n5:Port 5: mirrors port 2"
	if v.Staged == nil || text(v.Staged.Changes) != want || v.Switch.Staged != 4 {
		t.Errorf("%d changes, want 4:\n%+v\nwant\n%s", v.Switch.Staged, v.Staged, want)
	}
	if v.Config.Ports[1].Mode != desired.Trunk {
		t.Error("the saved config shows the edits")
	}
	if o, _ := b.View(mac2); o.Staged != nil {
		t.Error("the other switch has them too")
	}

	b.ok(b.ApplyStaged(mac1, false))
	if err := b.Stage(mac1, onVLAN(3, 30)); !errors.Is(err, ErrBusy) {
		t.Errorf("an edit while sending: %v", err)
	}
	b.settle(f)
	if f.Port(2) != (flexminitest.Port{Name: "FOH", PVID: 20}) || !f.Port(4).Off || f.Port(5).MirrorOf != 2 {
		t.Errorf("%+v, %+v, %+v", f.Port(2), f.Port(4), f.Port(5))
	}
	if v = b.view(); v.Staged != nil || v.Switch.Change != ChangeApplied {
		t.Errorf("after applying: %+v, %s", v.Staged, v.Switch.Change)
	}
	if err := b.ApplyStaged(mac1, false); !errors.Is(err, ErrNothing) {
		t.Errorf("nothing staged: %v", err)
	}

	// An edit that is put back is no edit.
	b.ok(b.Stage(mac1, onVLAN(2, 30)))
	if b.status().Change != "" {
		t.Error("the last result is still shown")
	}
	b.ok(b.Stage(mac1, onVLAN(2, 20)))
	b.ok(b.Stage(mac1, Edit{Mirror: &desired.Mirror{}}))
	b.ok(b.Stage(mac1, Edit{Mirror: &desired.Mirror{Source: 2, Dest: 5}}))
	if b.view().Staged != nil {
		t.Error("nothing is different, but something is staged")
	}

	b.ok(b.Stage(mac1, onVLAN(2, 30)))
	b.ok(b.Discard(mac1))
	if b.view().Staged != nil {
		t.Error("not discarded")
	}
}

func TestBadEditsAreRefused(t *testing.T) {
	b, _ := pagesBench(t, routerHas(20))
	for name, e := range map[string]Edit{
		"no port": {}, "port 6": {Port: 6}, "VLAN 5000": onVLAN(2, 5000), "a VLAN on a trunk": {Port: 2, VLAN: ptr(20)},
		"line break": {Port: 2, Name: ptr("a\nb")}, "mode": {Port: 2, Mode: ptr(desired.Mode("both"))},
		"uplink off": {Port: 1, Enabled: ptr(false)}, "uplink access": onVLAN(1, 1), "copy to itself": {Mirror: &desired.Mirror{Source: 2, Dest: 2}},
		"copy to the uplink": {Mirror: &desired.Mirror{Source: 2, Dest: 1}},
	} {
		if err := b.Stage(mac1, e); err == nil {
			t.Errorf("%s was accepted", name)
		}
	}
	if b.view().Staged != nil {
		t.Error("something was staged all the same")
	}
	b.ok(b.Stage(mac1, Edit{Port: 1, Name: ptr("Uplink")}))
	b.ok(b.Stage(mac1, Edit{Port: 3, Mode: ptr(desired.Access)}))
	if p := b.view().Staged.Config.Ports[2]; p.VLAN != 1 {
		t.Errorf("a new access port starts on %d", p.VLAN)
	}
}

func TestLEDLeavesStagedEditsAlone(t *testing.T) {
	b, f := pagesBench(t, routerHas(20))
	b.ok(b.Stage(mac1, onVLAN(2, 20)))
	b.ok(b.SetLED(mac1, false))
	if s := b.status(); s.LED || !s.LEDPending || s.Change != "" || s.Staged != 1 {
		t.Errorf("while waiting: %+v", s)
	}
	b.settle(f)
	if s := b.status(); s.LED || s.LEDPending || s.Staged != 1 || !hasLine(f.MgmtCfg, "led_enabled=false") || f.Port(2).PVID != 0 {
		t.Errorf("after: %+v", s)
	}
	if l, _ := b.Snapshots(mac1); len(l) != 0 {
		t.Error("the LED took a snapshot")
	}
	b.ok(b.ApplyStaged(mac1, false))
	b.settle(f)
	if f.Port(2).PVID != 20 || !hasLine(f.MgmtCfg, "led_enabled=false") {
		t.Error("the edits were lost, or turned the LED back on")
	}
}

func TestStagedEditsAreRefusedIfTheSavedSettingsMove(t *testing.T) {
	b, f := pagesBench(t, routerHas(20, 30))
	b.ok(b.Stage(mac1, onVLAN(2, 20)))
	b.apply(access(3, 30)) // from the command line
	b.settle(f)
	if v := b.view(); v.Staged == nil || !v.Staged.Moved {
		t.Error("the page is not told")
	}
	if err := b.ApplyStaged(mac1, true); !errors.Is(err, ErrMoved) {
		t.Errorf("got %v", err)
	}
	b.settle(f)
	if f.Port(2).PVID != 0 || f.Port(3).PVID != 30 {
		t.Error("they were applied all the same")
	}
	b.ok(b.Discard(mac1))
	b.ok(b.Stage(mac1, onVLAN(2, 20)))
	run := b.view().Run
	b = newBenchIn(t, b.st, b.dir) // a restart
	b.checkIn(f)
	if v := b.view(); v.Staged != nil || v.Run == run {
		t.Error("the edits outlived a restart, or the page cannot tell there was one")
	}
}

func TestStagedEditsSurviveADroppedChange(t *testing.T) {
	b, f := pagesBench(t, routerHas(20))
	b.ok(b.Stage(mac1, onVLAN(2, 20)))
	files := len(b.files())
	b.ok(b.ApplyStaged(mac1, false))
	b.now = b.now.Add(31 * time.Second)
	if s := b.status(); s.Change != ChangeDropped || s.Staged != 1 || len(b.files()) != files {
		t.Errorf("%+v", s)
	}
	if err := b.ApplyStaged(mac1, false); !errors.Is(err, ErrOffline) {
		t.Errorf("offline: %v", err)
	}
	b.checkIn(f)
	b.ok(b.ApplyStaged(mac1, false))
	b.settle(f)
	if f.Port(2).PVID != 20 {
		t.Error("the second try did not work")
	}
}

func TestRetryAfterFailure(t *testing.T) {
	b, f := pagesBench(t, routerHas(20))
	f.KeepCfg = true
	b.ok(b.Stage(mac1, onVLAN(2, 20)))
	b.ok(b.ApplyStaged(mac1, false))
	for range maxSends + 1 {
		b.checkIn(f)
	}
	b.wantChange(ChangeFailed)
	f.KeepCfg = false
	b.ok(b.ApplyStaged(mac1, false)) // Retry
	b.settle(f)
	b.wantChange(ChangeApplied)
}

func TestRestoreOnlyStages(t *testing.T) {
	b, f := pagesBench(t, routerHas(20, 30))
	b.apply(with(func(c *desired.Config) { c.LED = false; c.Ports[1].Name = "FOH" }))
	b.settle(f)
	b.ok(b.SaveSnapshot(mac1, "Show day"))
	b.apply(access(2, 30))
	b.settle(f)
	list, err := b.SnapshotViews(mac1)
	if err != nil || len(list) != 3 || list[1].Name != "Show day" {
		t.Fatalf("%+v, %v", list, err)
	}
	if got := text(list[0].Changes); !strings.Contains(got, "0:LED on") || !strings.Contains(got, "from trunk to access on lighting (VLAN 30)") {
		t.Errorf("what changed after it: %s", got)
	}
	if len(list[1].Changes) != 0 {
		t.Errorf("nothing was changed between these two: %+v", list[1].Changes)
	}
	b.ok(b.StageSnapshot(mac1, list[1].Seq))
	if r := b.checkIn(f); r != "noop" || f.Port(2).PVID != 30 {
		t.Fatalf("restoring sent %s", r)
	}
	if got := text(b.view().Staged.Changes); !strings.Contains(got, "0:LED off") || !strings.Contains(got, "2:Port 2: named \"FOH\"") {
		t.Errorf("staged: %s", got)
	}
	b.now = b.now.Add(31 * time.Second)
	if err := b.ApplyStaged(mac1, true); !errors.Is(err, ErrOffline) {
		t.Errorf("offline: %v", err)
	}
	b.checkIn(f)
	b.ok(b.ApplyStaged(mac1, false))
	b.settle(f)
	if f.Port(2) != (flexminitest.Port{Name: "FOH"}) || !hasLine(f.MgmtCfg, "led_enabled=false") {
		t.Errorf("%+v", f.Port(2))
	}
	b.ok(b.RemoveSnapshot(mac1, list[1].Seq))
	if err := b.RemoveSnapshot(mac1, list[1].Seq); err == nil {
		t.Error("removed twice")
	}
	if b.SaveSnapshot(mac1, "") == nil {
		t.Error("a snapshot by hand needs a name")
	}
}

func TestDamagedSettingsCanBeRestoredButNotEdited(t *testing.T) {
	b, f := pagesBench(t, routerHas(20))
	b.apply(access(2, 20))
	b.settle(f)
	b.ok(b.SaveSnapshot(mac1, "good"))
	b.edit("option enabled '1'", "option enable '1'")
	b.reload(true)
	b.checkIn(f)
	if b.Stage(mac1, onVLAN(3, 20)) == nil || b.SetLED(mac1, false) == nil {
		t.Error("an edit would have replaced settings nobody could read")
	}
	b.ok(b.StageSnapshot(mac1, 2))
	b.ok(b.ApplyStaged(mac1, false))
	b.settle(f)
	b.wantWarning("")
}

// ---- cautions ----

func TestCautions(t *testing.T) {
	b, f := pagesBench(t, routerHas(20, 30))
	other := flexminitest.New(t, mac2)
	b.adopt(other)
	b.ok(b.Rename(mac2, "Flex-B"))
	f.Neighbours = map[int][]string{2: {mac3, "00:00:5e:00:53:13"}, 4: {mac3}, 5: {mac2}}
	b.checkIn(f)
	b.apply(access(2, 20))
	b.settle(f)
	for name, tc := range map[string]struct {
		edits []Edit
		want  string
	}{
		"VLAN with devices":  {[]Edit{onVLAN(2, 30)}, "2:Drops 2 devices"},
		"nothing there":      {[]Edit{onVLAN(3, 30)}, "3:Port drops for about 3 s"},
		"off":                {[]Edit{{Port: 4, Enabled: ptr(false)}}, "4:Drops 1 device"},
		"new trunk":          {[]Edit{{Port: 2, Mode: ptr(desired.Trunk)}}, "2:Drops 2 devices"},
		"link to a switch":   {[]Edit{onVLAN(5, 20)}, "5:Link to switch Flex-B: change may cut it off\n5:Port drops for about 3 s"},
		"mirror, access":     {[]Edit{{Mirror: &desired.Mirror{Source: 1, Dest: 2}}}, "2:Mirror destination still has access to show (VLAN 20)"},
		"mirror, trunk":      {[]Edit{{Mirror: &desired.Mirror{Source: 1, Dest: 3}}}, "3:Mirror destination still has access to all VLANs"},
		"a name is harmless": {[]Edit{{Port: 5, Name: ptr("x")}}, ""},
		"no such VLAN":       {[]Edit{onVLAN(3, 40)}, "3:Port drops for about 3 s"},
	} {
		for _, e := range tc.edits {
			b.ok(b.Stage(mac1, e))
		}
		if got := text(b.view().Cautions); got != tc.want {
			t.Errorf("%s:\n got %s\nwant %s", name, got, tc.want)
		}
		b.ok(b.Discard(mac1))
	}
	b.ok(b.Stage(mac1, onVLAN(5, 20)))
	if err := b.ApplyStaged(mac1, false); !errors.Is(err, ErrConfirm) || !strings.Contains(err.Error(), "Flex-B") {
		t.Errorf("got %v", err)
	}
	b.ok(b.ApplyStaged(mac1, true))
}

// ---- connected devices ----

func (b *bench) connected(mac string, port int) Connected {
	b.t.Helper()
	v, err := b.View(mac)
	b.ok(err)
	return v.Switch.Ports[port-1].Connected
}

func TestConnectedDevices(t *testing.T) {
	b, f := pagesBench(t, routerHas(20))
	b.cfg.RouterName = "Mango2"
	b.cfg.Names = fakeNames{"00:00:5e:00:53:21": {Name: "foh-laptop", IP: "192.0.2.21"}, "00:00:5e:00:53:22": {IP: "192.0.2.22"}}
	var many []string
	for i := range 300 {
		many = append(many, net.HardwareAddr{2, 0, 0, 0, byte(i >> 8), byte(i)}.String())
	}
	f.Neighbours = map[int][]string{1: {mac3}, 2: {"00:00:5e:00:53:22", "00:00:5E:00:53:21", "00:00:5e:00:53:21"}, 3: many, 4: many}
	b.apply(func() desired.Config {
		c := access(2, 20)
		c.Ports[3].Mode, c.Ports[3].VLAN = desired.Access, 20
		return c
	}())
	b.settle(f)

	if c := b.connected(mac1, 1); c.Kind != ToRouter || c.Name != "Mango2" || len(c.Devices) != 0 {
		t.Errorf("router: %+v", c)
	}
	c := b.connected(mac1, 2)
	want := []Device{{"00:00:5e:00:53:21", "foh-laptop", "192.0.2.21"}, {"00:00:5e:00:53:22", "", "192.0.2.22"}}
	if c.Kind != Devices || c.Count != 2 || !slices.Equal(c.Devices, want) {
		t.Errorf("access: %+v", c)
	}
	if c := b.connected(mac1, 3); c.Kind != Devices || c.Count != 300 || len(c.Devices) != maxListed {
		t.Errorf("trunk: %d of %d, %v", len(c.Devices), c.Count, c.Kind)
	}
	if c := b.connected(mac1, 4); c.Kind != Devices || c.Count != 300 || len(c.Devices) != maxListed {
		t.Errorf("more than the cap: %d of %d", len(c.Devices), c.Count)
	}
	if c := b.connected(mac1, 5); c.Kind != Nothing {
		t.Errorf("nothing: %+v", c)
	}
	s := b.status()
	if s.Devices != 602 || len(s.Ports) != 5 || s.Ports[1].Connected.Devices != nil {
		t.Errorf("the list counts %d", s.Devices)
	}
	if p := s.Ports[1]; !p.Up || p.Speed != 1000 || p.RxBytes != 10_000_000_000 || p.TxBytes != 3000 || p.Errors != 1 {
		t.Errorf("counters: %+v", p)
	}
	// The short inform after a config has no ports: the last known ones stay.
	b.apply(access(2, 20))
	b.checkIn(f)
	b.checkIn(f)
	if !b.status().Ports[1].Up {
		t.Error("the ports were forgotten after a config")
	}
}

// Router - A - B - C, and what each port should show.
func TestSwitchesInARow(t *testing.T) {
	for _, lldp := range []bool{false, true} {
		b, fa := adoptedSwitch(t)
		fb, fc := flexminitest.New(t, mac2), flexminitest.New(t, mac3)
		b.adopt(fb)
		b.adopt(fc)
		for mac, n := range map[string]string{mac1: "A", mac2: "B", mac3: "C"} {
			b.ok(b.Rename(mac, n))
		}
		fa.Neighbours = map[int][]string{5: {mac3, mac2, "00:00:5e:00:53:99"}}
		fb.Neighbours = map[int][]string{4: {mac3}}
		if lldp {
			fa.LLDP, fc.LLDP = map[int]string{5: mac2}, map[int]string{1: mac2}
		}
		for _, f := range []*flexminitest.Switch{fa, fb, fc} {
			b.checkIn(f)
		}
		for _, tc := range []struct {
			mac  string
			port int
			want string
		}{{mac1, 1, "router Router"}, {mac1, 5, "switch B"}, {mac2, 1, "switch A"}, {mac2, 4, "switch C"}, {mac3, 1, "switch B"}} {
			if c := b.connected(tc.mac, tc.port); string(c.Kind)+" "+c.Name != tc.want {
				t.Errorf("LLDP %v, %s port %d: %+v, want %s", lldp, tc.mac, tc.port, c, tc.want)
			}
		}
	}
}

// ---- names, adoption, reboot ----

func TestRename(t *testing.T) {
	b, f := pagesBench(t, routerHas(20))
	if n := b.status().Name; n != "USW-Flex-Mini 5310" {
		t.Errorf("the default name is %q", n)
	}
	b.now = b.now.Add(time.Hour) // offline is fine: the switch is not told
	b.ok(b.Rename(mac1, "Flex Café"))
	b = newBenchIn(t, b.st, b.dir)
	if n := b.status().Name; n != "Flex Café" {
		t.Errorf("after a restart: %q", n)
	}
	b.checkIn(f)
	if r := b.checkIn(f); r != "noop" {
		t.Errorf("the switch got %s", r)
	}
	if b.Rename(mac1, "a\nb") == nil || b.Rename(mac2, "x") == nil {
		t.Error("a bad name, or a switch that is not here")
	}
	b.ok(b.Rename(mac1, ""))
	if n := b.status().Name; n != "USW-Flex-Mini 5310" {
		t.Errorf("without a name: %q", n)
	}
}

func TestAdoptWithANameAndACopy(t *testing.T) {
	b, f := pagesBench(t, routerHas(20))
	b.apply(access(2, 20))
	b.settle(f)
	g := flexminitest.New(t, mac2)
	b.checkIn(g)
	if err := b.AdoptAs(mac2, "Flex-B", mac3); err == nil {
		t.Error("copied a switch that is not here")
	}
	b.want(mac2, Waiting)
	b.ok(b.AdoptAs(mac2, "Flex-B", mac1))
	b.settle(g)
	if v, _ := b.View(mac2); v.Switch.Name != "Flex-B" || g.Port(2).PVID != 20 {
		t.Errorf("%q, %+v", v.Switch.Name, g.Port(2))
	}
	// Its own settings win after a reset.
	g.Reset()
	b.checkIn(g)
	for _, s := range b.Status() {
		if s.HasSaved != (s.MAC == mac2) || s.MAC == mac2 && (s.Name != "Flex-B" || s.Adopted) {
			t.Errorf("%+v", s)
		}
	}
	if err := b.AdoptAs(mac2, "", mac1); !errors.Is(err, ErrHasOwn) {
		t.Errorf("got %v", err)
	}
	b.ok(b.AdoptAs(mac2, "Flex-C", ""))
	b.settle(g)
	if v, _ := b.View(mac2); v.Switch.Name != "Flex-C" || g.Port(2).PVID != 20 {
		t.Errorf("%q, %+v", v.Switch.Name, g.Port(2))
	}
}

func TestReboot(t *testing.T) {
	b, f := adoptedSwitch(t)
	f.Uptime = 5000
	b.checkIn(f)
	b.now = b.now.Add(4 * time.Second)
	if u := b.status().Uptime; u != 5004 {
		t.Errorf("uptime %d", u)
	}
	b.ok(b.Reboot(mac1))
	if !b.status().Rebooting {
		t.Error("not shown while it waits")
	}
	if r := b.checkIn(f); r != "reboot" || f.Restarts != 1 {
		t.Fatalf("got %s", r)
	}
	if !b.status().Rebooting {
		t.Error("not shown while it restarts")
	}
	b.now = b.now.Add(15 * time.Second)
	f.Uptime = 9
	if r := b.checkIn(f); r != "noop" {
		t.Errorf("after the restart: %s", r)
	}
	if s := b.status(); s.Rebooting || s.Uptime != 9 {
		t.Errorf("%+v", s)
	}
	// One that has only just started, asked to do it again.
	b.ok(b.Reboot(mac1))
	b.checkIn(f)
	b.now, f.Uptime = b.now.Add(15*time.Second), 9
	b.checkIn(f)
	if b.status().Rebooting {
		t.Error("a second restart was not noticed")
	}
	// The switch ignores it.
	b.ok(b.Reboot(mac1))
	f.Uptime = 100
	b.checkIn(f)
	f.Uptime = 100 // the fake took it: put that back
	for i := range 13 {
		b.now, f.Uptime = b.now.Add(10*time.Second), 110+i*10
		b.checkIn(f)
	}
	b.wantWarning("does not seem to have")
	// Late.
	b, f = adoptedSwitch(t)
	b.ok(b.Reboot(mac1))
	b.now = b.now.Add(31 * time.Second)
	if r := b.checkIn(f); r != "noop" {
		t.Errorf("rebooted late: %s", r)
	}
	b.now = b.now.Add(31 * time.Second)
	if err := b.Reboot(mac1); !errors.Is(err, ErrOffline) {
		t.Errorf("offline: %v", err)
	}
}

// ---- clock and settings ----

func TestSnapshotTimesFollowTheClock(t *testing.T) {
	b, f := adoptedSwitch(t)
	c := &fakeClock{state: clock.Unset}
	b.cfg.Clock, b.clockWasSet = c, false
	b.apply(access(2, 20))
	b.settle(f)
	unset := func() (n int) {
		l, err := b.SnapshotViews(mac1)
		b.ok(err)
		for _, s := range l {
			if s.ClockUnset {
				n++
			}
		}
		return n
	}
	if unset() != 1 || b.Overview().Clock.State != clock.Unset {
		t.Error("the guess is not marked")
	}
	b.ok(b.SetClock(time.Unix(1_800_000_000, 0)))
	if unset() != 0 || !c.set.Equal(time.Unix(1_800_000_000, 0)) || b.Overview().Clock.State != clock.Browser {
		t.Error("not set, or the snapshot was not corrected")
	}
	b.apply(access(2, 30))
	b.settle(f)
	if unset() != 0 {
		t.Error("a new one is marked although the clock is set")
	}

	// The internet comes back instead, with nobody looking.
	b, f = adoptedSwitch(t)
	c = &fakeClock{state: clock.Unset}
	b.cfg.Clock, b.clockWasSet = c, false
	b.apply(access(2, 20))
	b.settle(f)
	c.state = clock.NTP
	b.Status()
	b.Overview()
	if unset() != 0 {
		t.Error("NTP did not correct it")
	}
}

func TestLogLevel(t *testing.T) {
	b, _ := adoptedSwitch(t)
	l := &slog.LevelVar{}
	b.cfg.LogLevel = l
	if b.SetLogLevel("loud") == nil {
		t.Error("nonsense was accepted")
	}
	b.ok(b.SetLogLevel("debug"))
	if l.Level() != slog.LevelDebug || b.Settings().LogLevel != "debug" || !strings.Contains(fmt.Sprint(b.files()), "option log_level 'debug'") {
		t.Errorf("%v, %+v", l.Level(), b.Settings())
	}
	b.reload(false) // our own save
}

func TestNamedSnapshotsDoNotPushOutOthers(t *testing.T) {
	b, _ := adoptedSwitch(t)
	for range snapshot.KeepNamed {
		b.ok(b.SaveSnapshot(mac1, "x"))
	}
	if err := b.SaveSnapshot(mac1, "x"); !errors.Is(err, snapshot.ErrTooMany) {
		t.Errorf("got %v", err)
	}
}

func TestTypedVLANs(t *testing.T) {
	v := routerHas(20, 30)
	b, f := pagesBench(t, v)
	port := func() desired.Port { return b.view().Staged.Config.Ports[1] }
	typed := func(vlan int) Edit { return Edit{Port: 2, VLAN: &vlan, Manual: true} }

	b.ok(b.Stage(mac1, Edit{Port: 2, Mode: ptr(desired.Access)}))
	b.ok(b.Stage(mac1, typed(30)))
	if p := port(); p.VLAN != 30 || p.Manual {
		t.Errorf("one that is on the router counts as manual: %+v", p)
	}
	b.ok(b.Stage(mac1, typed(40)))
	if p := port(); p.VLAN != 40 || !p.Manual {
		t.Errorf("typed: %+v", p)
	}
	if got := text(b.view().Cautions); strings.Contains(got, "not on router") {
		t.Errorf("a caution about a VLAN that was meant: %s", got)
	}
	b.ok(b.ApplyStaged(mac1, false))
	b.settle(f)
	if f.Port(2).PVID != 40 {
		t.Errorf("the switch has %+v", f.Port(2))
	}
	// To trunk and back gives the same again.
	b.ok(b.Stage(mac1, Edit{Port: 2, Mode: ptr(desired.Trunk)}))
	b.ok(b.Stage(mac1, Edit{Port: 2, Mode: ptr(desired.Access)}))
	if b.view().Staged != nil {
		t.Errorf("not what it was: %+v", b.view().Staged)
	}

	// One that went from the router can be kept on purpose. The switch has
	// nothing to change, but the warning goes.
	b.ok(b.Stage(mac1, onVLAN(2, 20)))
	b.ok(b.ApplyStaged(mac1, false))
	b.settle(f)
	v.t = routerHas(30).t
	b.wantWarning("VLAN 20, no longer on router")
	b.ok(b.Stage(mac1, typed(20)))
	if got := text(b.view().Staged.Changes); got != "2:Port 2: VLAN 20 set manually" {
		t.Errorf("changes: %s", got)
	}
	b.ok(b.ApplyStaged(mac1, false))
	b.settle(f)
	if s := b.status(); s.State != InSync || s.Change != ChangeApplied {
		t.Errorf("state %s, change %s", s.State, s.Change)
	}
	b.wantWarning("")
}
