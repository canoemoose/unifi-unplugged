package controller

import (
	"errors"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"unifi-unplugged/daemon/internal/firmware"
	"unifi-unplugged/daemon/internal/flexminitest"
)

const older, newer = "2.0.1.500", "2.9.0.950"

// upgradeBench has two made-up versions, and one adopted switch that has been
// up for an hour and fetches its file from the controller.
func upgradeBench(t *testing.T) (*bench, *flexminitest.Switch) {
	b, f := adoptedSwitch(t)
	flexminitest.PutFirmware(t, b.dir, older, true)
	flexminitest.PutFirmware(t, b.dir, newer, true)
	b.cfg.Firmware = firmware.New(b.dir, b.cfg.Log)
	f.Uptime = 3600
	b.checkIn(f)
	f.Fetch = b.fetch
	return b, f
}

func (b *bench) fetch(url string) ([]byte, error) {
	w := httptest.NewRecorder()
	if !b.ServeFirmware(w, httptest.NewRequest("GET", url, nil)) {
		return nil, errors.New("not found")
	}
	return w.Body.Bytes(), nil
}

func (b *bench) wantStep(s Step) {
	b.t.Helper()
	if u := b.status().Upgrade; u == nil || u.Step != s {
		b.t.Fatalf("got %+v, want %s", u, s)
	}
}

func TestUpgrade(t *testing.T) {
	b, f := upgradeBench(t)
	name := "FOH"
	b.change(f, Edit{Port: 2, Name: &name})
	version := f.MgmtCfg
	for _, v := range []string{newer, older} {
		restarts := f.Restarts
		b.ok(b.Upgrade(mac1, v))
		b.wantStep(UpgradeWaiting)
		for name, err := range map[string]error{"stage": b.Stage(mac1, onVLAN(3, 20)), "reboot": b.Reboot(mac1), "reset": b.FactoryReset(mac1),
			"forget": b.Forget(mac1, true), "reset all": b.ResetAll(false), "again": b.Upgrade(mac1, v)} {
			if !errors.Is(err, ErrUpgrading) {
				t.Errorf("%s: %v", name, err)
			}
		}
		if err := b.DeleteFirmware("USMINI", v); !errors.Is(err, ErrInUse) {
			t.Errorf("deleting it: %v", err)
		}
		if r := b.checkIn(f); r != "upgrade" {
			t.Fatalf("got %s", r)
		}
		if !strings.Contains(f.Reply, `"url":"http://unifi:8080/fw/USMINI/`+v+`.bin"`) {
			t.Error(f.Reply)
		}
		b.wantStep(UpgradeFetched)
		b.tick(20 * time.Second)
		if r := b.checkIn(f); r != "noop" || f.Restarts != restarts+1 {
			t.Fatalf("got %s", r)
		}
		b.wantStep(UpgradeDone)
		if s := b.status(); s.Firmware != v || s.State != InSync || len(s.Warnings) != 0 || b.st.saved[0].Firmware != v {
			t.Errorf("%+v", s)
		}
		f.Uptime = 3600
		b.checkIn(f)
	}
	if f.MgmtCfg != version {
		t.Error("the config was sent again")
	}
	list, err := b.Snapshots(mac1)
	b.ok(err)
	if len(list) != 3 || list[2].Reason != "before firmware upgrade" {
		t.Errorf("%+v", list)
	}
	if _, err := b.fetch("http://unifi:8080/fw/USMINI/" + older + ".bin"); err == nil {
		t.Error("the file is still served")
	}
}

// Installing the version it has only counts once it has restarted.
func TestUpgradeToTheSameVersion(t *testing.T) {
	b, f := upgradeBench(t)
	f.Version = newer
	b.checkIn(f)
	b.ok(b.Upgrade(mac1, newer))
	f.Fetch = func(string) ([]byte, error) { return nil, errors.New("later") }
	b.checkIn(f)
	b.tick(10 * time.Second)
	f.Uptime += 10
	b.checkIn(f)
	b.wantStep(UpgradeSent)
	if _, err := b.fetch("http://unifi:8080/fw/USMINI/" + newer + ".bin"); err != nil {
		t.Fatal(err)
	}
	b.wantStep(UpgradeFetched)
	b.tick(20 * time.Second)
	f.Uptime = 5
	b.checkIn(f)
	b.wantStep(UpgradeDone)
}

func TestUpgradesThatFail(t *testing.T) {
	silent := func(string) ([]byte, error) { return nil, errors.New("no") }
	for name, c := range map[string]struct {
		do   func(b *bench, f *flexminitest.Switch)
		want string
	}{
		"no check-in": {func(b *bench, f *flexminitest.Switch) { b.tick(31 * time.Second) }, "no check-in"},
		"ignored": {func(b *bench, f *flexminitest.Switch) {
			f.Fetch = silent
			b.checkIn(f)
			for range 18 {
				b.tick(10 * time.Second)
				f.Uptime += 10
				if r := b.checkIn(f); f.Restarts > 0 || r == "upgrade" || r == "setparam" {
					b.t.Fatalf("got %s", r)
				}
			}
		}, "did not fetch"},
		"restarts as it was": {func(b *bench, f *flexminitest.Switch) {
			f.BadFlash = true
			b.checkIn(f)
			b.tick(20 * time.Second)
			b.checkIn(f)
		}, "restarted on 2.1.6.762"},
		"never comes back": {func(b *bench, f *flexminitest.Switch) {
			b.checkIn(f)
			b.tick(10 * time.Minute)
		}, "has not come back"},
		"fetched and carries on": {func(b *bench, f *flexminitest.Switch) {
			f.Fetch = func(url string) ([]byte, error) { b.fetch(url); return nil, errors.New("no") }
			b.checkIn(f)
			for range 60 {
				b.tick(10 * time.Second)
				f.Uptime += 10
				b.checkIn(f)
			}
		}, "still on 2.1.6.762"},
	} {
		t.Run(name, func(t *testing.T) {
			b, f := upgradeBench(t)
			b.ok(b.Upgrade(mac1, newer))
			c.do(b, f)
			if _, err := b.fetch("http://unifi:8080/fw/USMINI/" + newer + ".bin"); (err == nil) != (name == "never comes back") {
				t.Errorf("fetching the file afterwards: %v", err)
			}
			b.wantStep(UpgradeFailed)
			b.wantWarning(c.want)
			// Nothing goes out late, and the switch can be used again.
			f.Uptime += 200
			if r := b.checkIn(f); r != "noop" {
				t.Errorf("afterwards: %s", r)
			}
			b.ok(b.Stage(mac1, onVLAN(3, 20)))
		})
	}
}

// The router loses power after the switch has begun: the file is still there for
// the loader, and the result is still noticed.
func TestUpgradeOutlivesARestart(t *testing.T) {
	const file = "http://unifi:8080/fw/USMINI/" + newer + ".bin"
	for _, from := range []string{"2.1.6.762", newer} {
		b, f := upgradeBench(t)
		f.Version = from
		b.checkIn(f)
		b.ok(b.Upgrade(mac1, newer))
		b.checkIn(f)
		old := b
		b = newBenchIn(t, old.st, old.dir)
		if _, err := b.fetch(file); err != nil {
			t.Fatal("the file is gone")
		}
		if err := b.Forget(mac1, true); !errors.Is(err, ErrUpgrading) {
			t.Errorf("forgetting it: %v", err)
		}
		// Even after we gave up waiting, and another restart.
		b.tick(11 * time.Minute)
		b.wantStep(UpgradeFailed)
		b.wantWarning("not come back")
		if _, err := b.fetch(file); err != nil {
			t.Error("the file is gone after 11 minutes")
		}
		b = newBenchIn(t, old.st, old.dir)
		b.wantStep(UpgradeFailed)
		b.checkIn(f)
		b.wantStep(UpgradeDone)
		if s := b.status(); s.Firmware != newer || b.st.saved[0].Upgrade != nil {
			t.Errorf("%+v %+v", s, b.st.saved)
		}
		if _, err := b.fetch(file); err == nil {
			t.Error("the file is still offered")
		}
		b = newBenchIn(t, old.st, old.dir)
		if b.status().Upgrade != nil {
			t.Error("it was taken up again")
		}
	}
}

// After a restart, one that never took any notice ends as a failure.
func TestIgnoredUpgradeAfterARestart(t *testing.T) {
	b, f := upgradeBench(t)
	f.Fetch = func(string) ([]byte, error) { return nil, errors.New("no") }
	b.ok(b.Upgrade(mac1, newer))
	b.checkIn(f)
	b = newBenchIn(t, b.st, b.dir)
	for range 18 {
		b.tick(10 * time.Second)
		f.Uptime += 10
		b.checkIn(f)
	}
	b.wantStep(UpgradeFailed)
	b.checkIn(f)
	if b.st.saved[0].Upgrade != nil {
		t.Error("it would be taken up again")
	}
}

// The command must not go out if it cannot be remembered.
func TestUpgradeThatCannotBeSaved(t *testing.T) {
	b, f := upgradeBench(t)
	b.ok(b.Upgrade(mac1, newer))
	b.st.err = errors.New("disk full")
	if r := b.checkIn(f); r == "upgrade" {
		t.Error("it was sent")
	}
	b.wantStep(UpgradeFailed)
}

// One that comes back after we gave up on it was upgraded all the same.
func TestLateUpgrade(t *testing.T) {
	b, f := upgradeBench(t)
	b.ok(b.Upgrade(mac1, newer))
	b.checkIn(f)
	b.tick(11 * time.Minute)
	b.wantStep(UpgradeFailed)
	b.checkIn(f)
	b.wantStep(UpgradeDone)
}

// If it loses its config on the way, it can be adopted again at once.
func TestUpgradeThatResets(t *testing.T) {
	b, f := upgradeBench(t)
	b.ok(b.Upgrade(mac1, newer))
	b.checkIn(f)
	f.Reset()
	b.tick(20 * time.Second)
	b.checkIn(f)
	b.want(mac1, Waiting)
	b.adopt(f)
	if s := b.status(); s.Firmware != newer || s.Upgrade != nil {
		t.Errorf("%+v", s)
	}
}

// Anyone can say that they are this switch in factory state. The file must stay
// there for the real one, which may be writing it to flash.
func TestForgedInformDuringUpgrade(t *testing.T) {
	b, f := upgradeBench(t)
	b.ok(b.Upgrade(mac1, newer))
	f.BadFlash = true // it fetches the file and does not run it yet
	b.checkIn(f)
	b.tick(5 * time.Second)
	forged := flexminitest.New(t, mac1)
	forged.Version = newer
	b.checkIn(forged)
	b.wantStep(UpgradeFetched)
	if _, err := b.fetch("/fw/USMINI/" + newer + ".bin"); err != nil {
		t.Error("the file was withdrawn")
	}
}

func TestUpgradeRefused(t *testing.T) {
	b, f := upgradeBench(t)
	g := flexminitest.New(t, mac2)
	g.Uptime = 3600
	b.adopt(g)
	for v, want := range map[string]error{"2.1.3.755": firmware.ErrNotKept, "9.9.9.9": firmware.ErrUnknown, "../x": firmware.ErrUnknown} {
		if err := b.Upgrade(mac1, v); !errors.Is(err, want) {
			t.Errorf("%s: %v", v, err)
		}
	}
	b.ok(b.Upgrade(mac1, newer))
	if err := b.Upgrade(mac2, newer); !errors.Is(err, ErrOtherFirst) {
		t.Errorf("two at once: %v", err)
	}
	b.checkIn(f)
	b.checkIn(f)
	if err := b.Upgrade(mac1, older); !errors.Is(err, ErrJustStarted) {
		t.Errorf("just started: %v", err)
	}
	b.ok(b.Upgrade(mac2, newer))
	b.tick(31 * time.Second)
	if err := b.Upgrade(mac2, newer); !errors.Is(err, ErrOffline) {
		t.Errorf("offline: %v", err)
	}
}
