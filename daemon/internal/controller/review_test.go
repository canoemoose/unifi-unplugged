package controller

import (
	"errors"
	"testing"
	"time"

	"unifi-unplugged/daemon/internal/flexminitest"
)

// What a review found on 31 Dec 2026, so that it does not come back.

var errDead = errors.New("no")

// If forgetting a switch that is offline stops half way, the switch must not get
// a default config when it comes back: that turns its access ports into trunks.
func TestForgetHalfWay(t *testing.T) {
	b, f := adoptedSwitch(t)
	b.apply(access(2, 20))
	b.settle(f)
	b.tick(40 * time.Second)
	b.st.err = errors.New("flash full")
	if b.Forget(mac1, true) == nil {
		t.Fatal("the failure was hidden")
	}
	b.st.err = nil
	b.settle(f)
	if p := f.Port(2); p.PVID != 20 {
		t.Errorf("port 2 is now %+v", p)
	}
}

// A switch that died during its upgrade holds nothing up after a restart, but its
// file is still there for it.
func TestUpgradeOfADeadSwitch(t *testing.T) {
	b, f := upgradeBench(t)
	g := flexminitest.New(t, mac2)
	b.adopt(g)
	g.Uptime = 3600
	b.checkIn(g)
	f.Fetch = func(string) ([]byte, error) { return nil, errDead }
	b.ok(b.Upgrade(mac1, newer))
	b.checkIn(f)
	b.tick(11 * time.Minute)
	b.wantStep(UpgradeFailed)

	saves := b.st.saves
	b.wantStep(UpgradeFailed)
	if b.st.saves != saves {
		t.Error("it is saved again and again")
	}
	r := newBenchIn(t, b.st, b.dir)
	r.wantStep(UpgradeFailed)
	if _, err := r.fetch("/fw/USMINI/" + newer + ".bin"); err != nil {
		t.Error("the file is gone")
	}
	r.checkIn(g)
	r.checkIn(g)
	r.ok(r.Upgrade(mac2, newer))
	r.ok(r.Forget(mac1, true))
}

func TestReadoptingEndsTheUpgrade(t *testing.T) {
	b, f := upgradeBench(t)
	f.Fetch = func(string) ([]byte, error) { return nil, errDead }
	b.ok(b.Upgrade(mac1, newer))
	b.checkIn(f)
	f.Reset()
	b.adopt(f)
	if u := b.st.saved[0].Upgrade; u != nil {
		t.Errorf("still on disk: %+v", u)
	}
}

func TestNothingCutsOffAnUpgrade(t *testing.T) {
	b, a, m, z := chain(t)
	m.Fetch = func(string) ([]byte, error) { return nil, errDead }
	b.ok(b.Upgrade(mac1, newer))
	b.checkIn(m)
	for name, f := range map[string]func(string) error{"reboot": b.Reboot, "reset": b.FactoryReset, "forget": func(mac string) error { return b.Forget(mac, false) }} {
		if err := f(mac3); !errors.Is(err, ErrUpgradeBehind) {
			t.Errorf("%s of the one before it: %v", name, err)
		}
	}
	b.ok(b.Reboot(mac2)) // the one behind it does no harm
	_, _ = a, z
}

// A change that is applied to a queued switch goes out before the upgrade, and the
// next switch has to wait until the one before has confirmed its config.
func TestUpgradeWaitsForTheConfig(t *testing.T) {
	b, f := upgradeBench(t)
	b.ok(b.UpgradeAll())
	b.apply(access(2, 20))
	if r := b.checkIn(f); r != "setparam" {
		t.Errorf("got %s first", r)
	}
	for range 6 {
		b.tick(10 * time.Second)
		f.Uptime += 10
		b.checkIn(f)
	}
	if f.Version != newer || f.Port(2).PVID != 20 {
		t.Errorf("%s, %+v", f.Version, f.Port(2))
	}
	b.want(mac1, InSync)
}

func TestAdoptAfterFailedAndReset(t *testing.T) {
	b, f := newBench(t, &memStore{}), flexminitest.New(t, mac1)
	f.KeepCfg = true
	b.checkIn(f)
	b.ok(b.Adopt(mac1))
	for range 8 {
		b.checkIn(f)
	}
	b.want(mac1, Failed)
	f.Reset()
	f.KeepCfg = false
	b.adopt(f)
}

// With the flash full, everything that needs no file still works.
func TestFullFlashAfterANewVersion(t *testing.T) {
	b, f := adoptedSwitch(t)
	b.st.err = errors.New("flash full")
	f.Version = "2.1.7.1"
	b.ok(b.Reboot(mac1))
	b.checkIn(f)
	if f.Restarts != 1 {
		t.Error("the reboot was not sent")
	}
	if s := b.status(); s.Firmware != "2.1.7.1" {
		t.Errorf("shown on %s", s.Firmware)
	}
}

// "unplugged all forget" must never be about one switch.
func TestCommandWordsAreNoNames(t *testing.T) {
	b, f := adoptedSwitch(t)
	if b.Rename(mac1, "All") == nil {
		t.Error("renamed")
	}
	b.checkIn(flexminitest.New(t, mac2))
	if b.AdoptAs(mac2, "firmware", "") == nil {
		t.Error("adopted")
	}
	b.ok(b.Rename(mac1, "Allotment"))
	_ = f
}
