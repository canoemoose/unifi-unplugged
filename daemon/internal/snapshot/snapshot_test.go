package snapshot

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"unifi-unplugged/daemon/internal/desired"
	"unifi-unplugged/daemon/internal/store"
)

const mac = "00:00:5e:00:53:10"

func TestFile(t *testing.T) {
	dir := t.TempDir()
	f := NewFile(dir)
	clock := time.Date(2026, 12, 28, 12, 0, 0, 0, time.UTC)
	f.now = func() time.Time { return clock }
	if l, err := f.List(mac); err != nil || len(l) != 0 {
		t.Fatalf("none yet: %v, %v", l, err)
	}
	for n := 1; n <= Keep+3; n++ {
		c := desired.Default()
		c.Ports[1].Mode, c.Ports[1].VLAN = desired.Access, n
		if err := f.Add(mac, Note{Reason: "before apply"}, c); err != nil {
			t.Fatal(err)
		}
		clock = clock.Add(-time.Hour) // the order must not come from the clock
	}
	l, err := f.List(mac)
	if err != nil || len(l) != Keep {
		t.Fatalf("%d kept, %v", len(l), err)
	}
	for i, s := range l {
		if want := i + 4; s.Seq != want || s.Config.Ports[1].VLAN != want {
			t.Errorf("place %d holds %d with VLAN %d, want %d", i, s.Seq, s.Config.Ports[1].VLAN, want)
		}
	}
	if s := l[0]; s.Reason != "before apply" || s.Time.IsZero() || s.BootID == "" || s.Uptime <= 0 {
		t.Errorf("details are missing: %+v", s)
	}
	if _, err := f.Get(mac, 1); !errors.Is(err, ErrNone) {
		t.Errorf("a dropped snapshot: %v", err)
	}

	os.WriteFile(filepath.Join(dir, "snapshots", "00005e005310", "13.json"), []byte("{"), 0o600)
	if l, err := f.List(mac); err != nil || len(l) != Keep || !l[Keep-1].Damaged {
		t.Errorf("a damaged one must be listed as such: %v", err)
	}
	if _, err := f.Get(mac, 13); err == nil {
		t.Error("a damaged one was read")
	}
	if err := f.Add(mac, Note{}, desired.Default()); err != nil {
		t.Fatal(err)
	}
	if _, err := f.Get(mac, 14); err != nil {
		t.Errorf("a number was used again: %v", err)
	}

	if err := f.Delete(mac); err != nil {
		t.Fatal(err)
	}
	if left, _ := os.ReadDir(filepath.Join(dir, "snapshots")); len(left) != 0 {
		t.Error("files are left")
	}
}

func TestNamedOnesStay(t *testing.T) {
	f := NewFile(t.TempDir())
	add := func(name string) error { return f.Add(mac, Note{Reason: "r", Name: name}, desired.Default()) }
	if err := add("Show day"); err != nil {
		t.Fatal(err)
	}
	for range Keep + 5 {
		if err := add(""); err != nil {
			t.Fatal(err)
		}
	}
	l, _ := f.List(mac)
	if len(l) != Keep+1 || l[0].Name != "Show day" {
		t.Fatalf("%d left, the first is %+v", len(l), l[0])
	}
	for range KeepNamed - 1 {
		if err := add("more"); err != nil {
			t.Fatal(err)
		}
	}
	if err := add("one too many"); !errors.Is(err, ErrTooMany) {
		t.Errorf("got %v", err)
	}
	if err := f.Remove(mac, 1); err != nil {
		t.Fatal(err)
	}
	if err := f.Remove(mac, 1); !errors.Is(err, ErrNone) {
		t.Errorf("removed twice: %v", err)
	}
	if err := add("fits now"); err != nil {
		t.Error(err)
	}
}

func TestFixTimes(t *testing.T) {
	dir := t.TempDir()
	f := NewFile(dir)
	if err := f.FixTimes(); err != nil {
		t.Errorf("none at all: %v", err)
	}
	wrong := time.Date(2026, 12, 17, 9, 0, 0, 0, time.UTC)
	f.now = func() time.Time { return wrong }
	for _, n := range []Note{{Reason: "guess", ClockUnset: true}, {Reason: "another run", ClockUnset: true}, {Reason: "sure"}} {
		if err := f.Add(mac, n, desired.Default()); err != nil {
			t.Fatal(err)
		}
	}
	s, _ := f.Get(mac, 1)
	s.Uptime -= 3600 // an hour ago
	store.WriteJSON(f.path(mac, 1), s)
	s, _ = f.Get(mac, 2)
	s.BootID = "before"
	store.WriteJSON(f.path(mac, 2), s)

	right := time.Date(2026, 12, 29, 12, 0, 0, 0, time.UTC)
	f.now = func() time.Time { return right }
	if err := f.FixTimes(); err != nil {
		t.Fatal(err)
	}
	l, _ := f.List(mac)
	if d := l[0].Time.Sub(right.Add(-time.Hour)).Abs(); d > 5*time.Second || l[0].ClockUnset {
		t.Errorf("the guess became %v", l[0])
	}
	if !l[1].Time.Equal(wrong) || !l[1].ClockUnset {
		t.Error("a time from another run cannot be known")
	}
	if !l[2].Time.Equal(wrong) {
		t.Error("a time that was right was changed")
	}
}
