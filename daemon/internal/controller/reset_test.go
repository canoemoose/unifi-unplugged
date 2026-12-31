package controller

import (
	"errors"
	"slices"
	"testing"
	"time"

	"unifi-unplugged/daemon/internal/flexminitest"
)

func (b *bench) of(mac string) Status {
	b.t.Helper()
	for _, s := range b.Status() {
		if s.MAC == mac {
			return s
		}
	}
	b.t.Fatalf("no %s", mac)
	return Status{}
}

func TestFactoryReset(t *testing.T) {
	b, f := pagesBench(t, routerHas(20))
	b.ok(b.Rename(mac1, "FOH"))
	b.change(f, onVLAN(2, 20))
	b.ok(b.FactoryReset(mac1))
	if !b.status().Resetting || f.Resets != 0 {
		t.Error("it has to wait for a check-in")
	}
	for name, err := range map[string]error{"stage": b.Stage(mac1, onVLAN(3, 20)), "LED": b.SetLED(mac1, false), "again": b.FactoryReset(mac1), "reboot": b.Reboot(mac1)} {
		if !errors.Is(err, ErrResetting) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if r := b.checkIn(f); r != "setdefault" || f.Resets != 1 {
		t.Fatalf("got %s", r)
	}
	b.checkIn(f)
	s := b.status()
	if s.State != Waiting || s.Resetting || !s.HasSaved || s.Name != "FOH" {
		t.Errorf("%+v", s)
	}
	if len(b.st.saved) != 0 {
		t.Error("the key was kept")
	}
	if f.Port(2).PVID != 0 {
		t.Error("the port was not reset")
	}

	// Adopting it again puts everything back.
	b.ok(b.Adopt(mac1))
	b.settle(f)
	if f.Port(2).PVID != 20 || b.status().Name != "FOH" {
		t.Error("the settings did not come back")
	}
	list, err := b.Snapshots(mac1)
	b.ok(err)
	if list[len(list)-1].Reason != "before factory reset" {
		t.Errorf("%+v", list)
	}

	// Or it is forgotten, settings and all.
	b.ok(b.FactoryReset(mac1))
	b.checkIn(f)
	b.checkIn(f)
	if l := b.Settings().Saved.List; len(l) != 1 || l[0].State != "saved" || l[0].Name != "FOH" {
		t.Errorf("%+v", l)
	}
	b.ok(b.Forget(mac1, false))
	b.checkIn(f)
	if b.status().HasSaved || len(b.Settings().Saved.List) != 0 {
		t.Error("settings left behind")
	}
}

func TestFactoryResetThatFails(t *testing.T) {
	b, f := adoptedSwitch(t)
	f.KeepCfg = true
	b.ok(b.FactoryReset(mac1))
	for range maxSends {
		if r := b.checkIn(f); r != "setdefault" {
			t.Fatalf("got %s", r)
		}
	}
	if r := b.checkIn(f); r != "noop" {
		t.Errorf("after giving up: %s", r)
	}
	b.wantWarning("still has its config")

	b.ok(b.FactoryReset(mac1)) // no check-in in time
	b.tick(31 * time.Second)
	b.wantWarning("no check-in")
	if r := b.checkIn(f); r != "noop" {
		t.Errorf("a late one: %s", r)
	}

	b.ok(b.FactoryReset(mac1)) // sent, then nothing for a long time
	b.checkIn(f)
	b.tick(time.Hour)
	b.wantWarning("not back yet")
	if r := b.checkIn(f); r != "noop" {
		t.Errorf("an hour later: %s", r)
	}
}

func TestForgetResetsTheSwitch(t *testing.T) {
	for _, force := range []bool{false, true} { // forced or not: it is there, so it is reset
		b, f := adoptedSwitch(t)
		b.ok(b.Rename(mac1, "FOH"))
		b.ok(b.Forget(mac1, force))
		b.wantAll("resetting ")
		if r := b.checkIn(f); r != "setdefault" {
			t.Fatalf("got %s", r)
		}
		b.checkIn(f)
		if s := b.status(); s.State != Waiting || s.HasSaved || s.Name == "FOH" || len(b.st.saved) != 0 || len(b.Settings().Saved.List) != 0 {
			t.Errorf("%+v", s)
		}
		if l, _ := b.Snapshots(mac1); len(l) != 0 {
			t.Errorf("%d snapshots left", len(l))
		}
	}
}

// A switch that was reset has no record, only settings. If it is not there
// after a restart, those can still be found and deleted.
func TestForgetOneThatIsNotThere(t *testing.T) {
	b, f := adoptedSwitch(t)
	b.ok(b.Rename(mac1, "FOH"))
	b.ok(b.FactoryReset(mac1))
	b.checkIn(f)
	b.checkIn(f)
	delete(b.devices, mac1)
	if l := b.Settings().Saved.List; len(l) != 1 || l[0] != (SavedSwitch{MAC: mac1, Name: "FOH", State: "saved"}) {
		t.Fatalf("%+v", l)
	}
	b.ok(b.Forget(mac1, false))
	if l := b.Settings().Saved.List; len(l) != 0 {
		t.Errorf("%+v", l)
	}
	if err := b.Forget(mac1, false); !errors.Is(err, ErrNoRecords) {
		t.Errorf("got %v", err)
	}
}

func (b *bench) wantAll(want ...string) {
	b.t.Helper()
	got := []string{}
	for _, s := range b.Settings().Saved.List {
		got = append(got, s.State+" "+s.Result)
	}
	if !slices.Equal(got, want) {
		b.t.Errorf("got %q, want %q", got, want)
	}
}

func TestResetAll(t *testing.T) {
	for _, forget := range []bool{false, true} {
		b, a, z := linked(t)
		b.ok(b.Rename(mac1, "FOH"))
		b.ok(b.Rename(mac2, "MON"))
		off := flexminitest.New(t, mac3)
		b.adopt(off)
		b.tick(31 * time.Second)
		b.checkIn(a)
		b.checkIn(z)
		b.wantAll("online ", "online ", "offline ")
		b.ok(b.ResetAll(forget))
		b.wantAll("online waiting", "online waiting", "offline skipped")
		if r := b.checkIn(a); r != "noop" {
			t.Errorf("the first got %s before the one behind it", r)
		}
		b.checkIn(z)
		b.checkIn(a)
		b.checkIn(a)
		after := map[bool]string{false: "saved done", true: "none done"}[forget]
		b.wantAll(after, "online waiting", "offline skipped") // cut off until the first is back
		b.tick(40 * time.Second)
		b.checkIn(z)
		b.wantAll(after, after, "offline skipped")
		if len(b.st.saved) != 1 || (b.of(mac1).Name == "FOH") == forget {
			t.Errorf("forget %v: %d keys, named %s", forget, len(b.st.saved), b.of(mac1).Name)
		}
		b.checkIn(off)
		b.want(mac3, InSync)
		b.tick(allShown)
		if forget {
			b.wantAll("offline ")
		} else {
			b.wantAll("saved ", "saved ", "offline ")
		}
		if err := b.ResetAll(false); !errors.Is(err, ErrNoneOnline) {
			t.Errorf("got %v", err)
		}
		if !forget { // those that were reset before are forgotten too
			b.ok(b.ResetAll(true))
			b.wantAll("none done", "none done", "offline skipped")
		}
	}
}

func TestResetAllWithOneThatDoesNotComeBack(t *testing.T) {
	b, a, _ := linked(t)
	b.ok(b.ResetAll(true))
	b.tick(31 * time.Second) // it is not waited for
	b.checkIn(a)
	b.checkIn(a)
	b.tick(allWithin + time.Second)
	b.wantAll("none done", "offline failed")
}

// A switch that nobody adopted is only waiting while it checks in.
func TestWaitingSwitchThatLeaves(t *testing.T) {
	b, f := newBench(t, &memStore{}), flexminitest.New(t, mac1)
	b.checkIn(f)
	if s := b.Status(); len(s) != 1 || s[0].State != Waiting {
		t.Fatalf("%+v", s)
	}
	b.tick(10 * time.Minute)
	if s := b.Status(); len(s) != 0 {
		t.Errorf("still listed: %+v", s)
	}
	b.checkIn(f)
	if s := b.Status(); len(s) != 1 || s[0].State != Waiting {
		t.Errorf("not listed again: %+v", s)
	}
}
