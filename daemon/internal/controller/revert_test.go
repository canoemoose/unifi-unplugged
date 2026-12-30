package controller

import (
	"errors"
	"testing"
	"time"

	"unifi-unplugged/daemon/internal/desired"
	"unifi-unplugged/daemon/internal/flexminitest"
)

// linked is two switches, the second behind port 5 of the first.
func linked(t *testing.T) (b *bench, a, z *flexminitest.Switch) {
	b, a = pagesBench(t, routerHas(20, 30))
	z = flexminitest.New(t, mac2)
	b.adopt(z)
	a.Neighbours = map[int][]string{5: {mac2}}
	b.checkIn(a)
	return b, a, z
}

func (b *bench) change(f *flexminitest.Switch, edits ...Edit) {
	b.t.Helper()
	for _, e := range edits {
		b.ok(b.Stage(mac1, e))
	}
	b.ok(b.ApplyStaged(mac1, true))
	b.settle(f)
}

func (b *bench) tick(d time.Duration) { b.now = b.now.Add(d) }

func (b *bench) lostCount() int { b.t.Helper(); return len(b.status().Lost) }

func TestRevertALink(t *testing.T) {
	b, a, z := linked(t)
	b.change(a, onVLAN(2, 30), onVLAN(5, 20), Edit{Port: 5, Name: ptr("To Z")})
	if b.lostCount() != 0 {
		t.Error("blamed before it had time to check in")
	}
	b.tick(31 * time.Second)
	b.checkIn(a)
	if l := b.status().Lost; len(l) != 1 || l[0].Port != 5 || l[0].MAC != mac2 {
		t.Fatalf("lost: %+v", l)
	}

	// A second wrong try must not become what is gone back to.
	b.change(a, onVLAN(5, 30))
	if b.lostCount() != 1 {
		t.Fatal("forgotten after another try")
	}
	b.ok(b.Stage(mac1, Edit{Port: 3, Name: ptr("x")}))
	if err := b.Revert(mac1); !errors.Is(err, ErrUnsaved) {
		t.Errorf("with unsaved changes: %v", err)
	}
	b.ok(b.Discard(mac1))
	b.ok(b.Revert(mac1))
	b.settle(a)
	cfg := b.view().Config
	if p := cfg.Ports[4]; p.Mode != desired.Trunk || p.VLAN != 0 || p.Name != "To Z" {
		t.Errorf("port 5 is %+v", p)
	}
	if cfg.Ports[1].VLAN != 30 {
		t.Error("another port was put back too")
	}
	if b.lostCount() != 0 {
		t.Error("still offered after it was done")
	}
	if b.Revert(mac1) == nil {
		t.Error("reverted twice")
	}
	b.checkIn(z)
}

func TestRevertIsNotOffered(t *testing.T) {
	for name, do := range map[string]func(b *bench, a, z *flexminitest.Switch){
		"it came back": func(b *bench, a, z *flexminitest.Switch) {
			b.change(a, onVLAN(5, 20))
			b.tick(31 * time.Second)
			b.checkIn(z)
		},
		"it went much later": func(b *bench, a, z *flexminitest.Switch) {
			b.change(a, onVLAN(5, 20))
			b.tick(61 * time.Second)
			b.checkIn(z)
			b.tick(5 * time.Minute)
		},
		"it was offline before": func(b *bench, a, z *flexminitest.Switch) {
			b.tick(2 * time.Minute)
			b.checkIn(a)
			b.change(a, onVLAN(5, 20))
			b.tick(31 * time.Second)
		},
		"another port": func(b *bench, a, z *flexminitest.Switch) {
			b.change(a, onVLAN(2, 20), Edit{Port: 5, Name: ptr("x")})
			b.tick(31 * time.Second)
		},
		"put back by hand": func(b *bench, a, z *flexminitest.Switch) {
			b.change(a, onVLAN(5, 20))
			b.tick(31 * time.Second)
			b.checkIn(a)
			b.change(a, Edit{Port: 5, Mode: ptr(desired.Trunk)})
		},
		"forgotten": func(b *bench, a, z *flexminitest.Switch) {
			b.change(a, onVLAN(5, 20))
			b.tick(31 * time.Second)
			b.ok(b.Forget(mac2, true))
		},
	} {
		b, a, z := linked(t)
		do(b, a, z)
		b.checkIn(a)
		if n := b.lostCount(); n != 0 {
			t.Errorf("%s: offered", name)
		}
	}
}

func TestRevertOtherWaysToBreakALink(t *testing.T) {
	for name, e := range map[string]Edit{
		"off":    {Port: 5, Enabled: ptr(false)},
		"mirror": {Mirror: &desired.Mirror{Source: 2, Dest: 5}},
	} {
		b, a, _ := linked(t)
		b.change(a, e)
		b.tick(31 * time.Second)
		b.checkIn(a)
		if b.lostCount() != 1 {
			t.Fatalf("%s: not offered", name)
		}
		b.ok(b.Revert(mac1))
		b.settle(a)
		if cfg := b.view().Config; !cfg.Ports[4].Enabled || cfg.Mirror != nil {
			t.Errorf("%s: %+v", name, cfg)
		}
	}
}

// What is said about a switch must not contradict itself.
func TestALostSwitchIsOffline(t *testing.T) {
	b, a, _ := linked(t)
	b.change(a, onVLAN(5, 20))
	for range 12 {
		b.tick(5 * time.Second)
		b.checkIn(a)
		for _, s := range b.Status() {
			if s.MAC == mac2 && s.Online == (b.lostCount() == 1) {
				t.Fatalf("online %v, lost %d, after %d s", s.Online, b.lostCount(), s.SecondsAgo)
			}
		}
	}
	if b.lostCount() != 1 {
		t.Error("never lost")
	}
}
