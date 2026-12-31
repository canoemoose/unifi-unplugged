package controller

import (
	"errors"
	"testing"
	"time"

	"unifi-unplugged/daemon/internal/firmware"
	"unifi-unplugged/daemon/internal/flexminitest"
)

// chain is three switches, a - b - z with a at the router, given the MACs in an
// order that is not theirs.
func chain(t *testing.T) (b *bench, a, m, z *flexminitest.Switch) {
	b, m = pagesBench(t, routerHas(20))
	z, a = flexminitest.New(t, mac2), flexminitest.New(t, mac3)
	b.adopt(z)
	b.adopt(a)
	flexminitest.PutFirmware(t, b.dir, newer, true)
	b.cfg.Firmware = firmware.New(b.dir, b.cfg.Log)
	m.Neighbours = map[int][]string{5: {mac2}}
	a.Neighbours = map[int][]string{5: {mac1, mac2}}
	for _, f := range []*flexminitest.Switch{a, m, z} {
		f.Uptime, f.Fetch = 3600, b.fetch
		b.checkIn(f)
	}
	return b, a, m, z
}

func (b *bench) updates() (out [3]string) {
	for i, s := range b.Settings().Saved.List {
		out[i] = s.Updating
		if s.Update != "" {
			out[i] += " +"
		}
	}
	return out
}

func TestUpgradeAll(t *testing.T) {
	b, a, m, z := chain(t)
	b.ok(b.UpgradeAll())
	if got := b.updates(); got != [3]string{"queued +", "updating +", "queued +"} {
		t.Errorf("%q", got)
	}
	for name, err := range map[string]error{"again": b.UpgradeAll(), "reset all": b.ResetAll(false)} {
		if !errors.Is(err, ErrUpgrading) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if err := b.Upgrade(mac1, newer); !errors.Is(err, ErrOtherFirst) {
		t.Errorf("one of them: %v", err)
	}
	if err := b.DeleteFirmware("USMINI", newer); !errors.Is(err, ErrInUse) {
		t.Errorf("deleting the file: %v", err)
	}
	var order []string
	for range 40 {
		b.tick(10 * time.Second)
		for _, f := range []*flexminitest.Switch{a, m, z} {
			f.Uptime += 10
			if b.checkIn(f) == "upgrade" {
				order = append(order, f.MAC.String())
				for i, s := range b.updates() {
					if s == "updating +" && []string{mac1, mac2, mac3}[i] != f.MAC.String() {
						t.Error("two at once")
					}
				}
			}
		}
	}
	if len(order) != 3 || order[0] != mac2 || order[1] != mac1 || order[2] != mac3 {
		t.Errorf("order %v", order)
	}
	if got := b.updates(); got != [3]string{} || a.Version != newer || m.Version != newer || z.Version != newer {
		t.Errorf("%q", got)
	}
	if err := b.UpgradeAll(); !errors.Is(err, ErrNoUpdates) {
		t.Errorf("nothing to do: %v", err)
	}
	b.ok(b.Upgrade(mac1, newer)) // the queue is gone
}

func TestUpgradeAllStopsAtAFailure(t *testing.T) {
	b, a, m, z := chain(t)
	z.Fetch = func(string) ([]byte, error) { return nil, errors.New("no") }
	b.ok(b.UpgradeAll())
	for range 40 {
		b.tick(10 * time.Second)
		for _, f := range []*flexminitest.Switch{a, m, z} {
			f.Uptime += 10
			b.checkIn(f)
		}
	}
	if got := b.updates(); got != [3]string{" +", "failed +", " +"} {
		t.Errorf("%q", got)
	}
	if a.Restarts+m.Restarts != 0 {
		t.Error("it went on")
	}
}

// The next in line is unplugged while it waits.
func TestUpgradeAllWithOneThatLeaves(t *testing.T) {
	b, a, _, _ := chain(t)
	b.ok(b.UpgradeAll())
	for range 25 {
		b.tick(10 * time.Second)
		a.Uptime += 10
		b.checkIn(a)
	}
	if got := b.updates(); got != [3]string{" +", "failed +", " +"} || a.Restarts != 0 {
		t.Errorf("%q", got)
	}
}

func TestUpdateThatIsNotOnTheRouter(t *testing.T) {
	b, f := adoptedSwitch(t)
	f.Version = "2.1.3.755"
	b.checkIn(f)
	b.cfg.Firmware = firmware.New(b.dir, b.cfg.Log)
	if s := b.Settings().Saved.List[0]; s.Update != "2.1.6.762" || s.UpdateReady || s.Firmware != "2.1.3.755" {
		t.Errorf("%+v", s)
	}
	if err := b.UpgradeAll(); !errors.Is(err, ErrNoUpdates) {
		t.Errorf("got %v", err)
	}
}
