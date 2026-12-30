package clock

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestClock(t *testing.T) {
	file := filepath.Join(t.TempDir(), "clock")
	synced, set := false, time.Time{}
	open := func() *Clock {
		return With(file, func() bool { return synced }, func(t time.Time) error { set = t; return nil })
	}
	c := open()
	want := func(s State) {
		t.Helper()
		if got := c.State(); got != s {
			t.Errorf("state %s, want %s", got, s)
		}
	}
	want(Unset)
	for _, y := range []int{1970, 2025, 2040} {
		if err := c.Set(time.Date(y, 6, 1, 0, 0, 0, 0, time.UTC)); !errors.Is(err, ErrTime) {
			t.Errorf("%d: %v", y, err)
		}
	}
	now := time.Date(2026, 12, 29, 12, 0, 0, 0, time.UTC)
	if err := c.Set(now); err != nil || !set.Equal(now) {
		t.Errorf("%v, %v", err, set)
	}
	want(Browser)
	c = open() // the daemon restarts
	want(Browser)
	synced = true
	want(NTP)
	synced = false // the internet has gone, but the time is still good
	want(NTP)
	if err := c.Set(now); !errors.Is(err, ErrNTP) {
		t.Errorf("over NTP: %v", err)
	}
	if err := With(filepath.Join(file, "no/folder"), func() bool { return false }, func(time.Time) error { return errors.New("no") }).Set(now); err == nil {
		t.Error("a failure was hidden")
	}
	kernelSynced() // must not change anything, so all there is to see is that it runs
}

func TestHasRTC(t *testing.T) {
	dir := t.TempDir()
	if hasRTC(dir) || hasRTC(filepath.Join(dir, "none")) {
		t.Error("there is none")
	}
	if err := os.Mkdir(filepath.Join(dir, "rtc0"), 0o700); err != nil {
		t.Fatal(err)
	}
	if !hasRTC(dir) {
		t.Error("not found")
	}
}
