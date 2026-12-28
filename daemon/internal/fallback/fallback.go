// Package fallback is Path B (spec 6.2). Path A needs nothing from us: the
// switch finds the router by the name "unifi". If a Flex Mini has a DHCP lease
// but has not checked in after a while, this tells it where to go.
package fallback

import (
	"context"
	"log/slog"
	"os"
	"strings"
	"time"
)

const (
	// Hostname is what a Flex Mini calls itself when asking for a lease.
	Hostname = "USW-Flex-Mini"

	wait     = 60 * time.Second // spec 6.2
	retry    = 5 * time.Minute
	maxTries = 3
)

type attempt struct {
	next  time.Time
	tries int
}

// Watcher checks the lease file. Its fields must be set before use.
type Watcher struct {
	LeaseFile string // dnsmasq format: expiry MAC IP hostname client-id
	Knows     func(mac string) bool
	Send      func(ctx context.Context, ip, mac string) error
	Log       *slog.Logger

	pending map[string]*attempt
}

// Run checks every 10 seconds until ctx ends.
func (w *Watcher) Run(ctx context.Context) {
	t := time.NewTicker(10 * time.Second)
	defer t.Stop()
	for {
		w.Check(ctx, time.Now())
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

// Check does one pass. now is a parameter so tests need not wait.
func (w *Watcher) Check(ctx context.Context, now time.Time) {
	b, err := os.ReadFile(w.LeaseFile)
	if err != nil {
		return // no DHCP server here, so nothing to look for
	}
	still := map[string]*attempt{}
	for line := range strings.Lines(string(b)) {
		f := strings.Fields(line)
		if len(f) < 4 || f[3] != Hostname {
			continue
		}
		mac, ip := strings.ToLower(f[1]), f[2]
		if w.Knows(mac) {
			continue
		}
		a := w.pending[mac]
		if a == nil {
			a = &attempt{next: now.Add(wait)}
		}
		still[mac] = a
		if a.tries >= maxTries || now.Before(a.next) {
			continue
		}
		a.tries++
		a.next = now.Add(retry)
		if err := w.Send(ctx, ip, mac); err != nil {
			w.Log.Warn("port 22 handoff failed", "mac", mac, "ip", ip, "err", err)
		} else {
			w.Log.Info("switch had not checked in, sent it our address over port 22", "mac", mac, "ip", ip)
		}
	}
	w.pending = still
}
