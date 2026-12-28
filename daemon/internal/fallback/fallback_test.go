package fallback

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestWatcher(t *testing.T) {
	leases := filepath.Join(t.TempDir(), "leases")
	os.WriteFile(leases, []byte(`1 00:00:5E:00:53:10 192.0.2.141 USW-Flex-Mini 01
1 00:00:5e:00:53:20 192.0.2.10 laptop *
1 00:00:5e:00:53:11 192.0.2.142 USW-Flex-Mini 01
bad line
`), 0o600)
	var sent []string
	w := &Watcher{LeaseFile: leases, Log: slog.New(slog.NewTextHandler(io.Discard, nil)),
		Knows: func(mac string) bool { return mac == "00:00:5e:00:53:11" }, // this one checked in by itself
		Send: func(_ context.Context, ip, mac string) error {
			sent = append(sent, mac+" "+ip)
			return errors.New("no answer")
		}}
	at := func(d time.Duration) int {
		w.Check(context.Background(), time.Unix(0, 0).Add(d))
		return len(sent)
	}
	for _, s := range []struct {
		at   time.Duration
		want int
	}{{0, 0}, {59 * time.Second, 0}, {60 * time.Second, 1}, {2 * time.Minute, 1}, {6 * time.Minute, 2}, {11 * time.Minute, 3}, {time.Hour, 3}} {
		if n := at(s.at); n != s.want {
			t.Errorf("after %v: %d messages, want %d", s.at, n, s.want)
		}
	}
	if sent[0] != "00:00:5e:00:53:10 192.0.2.141" {
		t.Errorf("sent to %q", sent[0])
	}

	w.LeaseFile += ".missing"
	at(2 * time.Hour) // no lease file: must do nothing
}
