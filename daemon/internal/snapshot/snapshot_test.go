package snapshot

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"unifi-unplugged/daemon/internal/desired"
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
		if err := f.Add(mac, "before apply", c); err != nil {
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
	if err := f.Add(mac, "x", desired.Default()); err != nil {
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
