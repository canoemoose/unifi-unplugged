package controller

import (
	"errors"
	"slices"
	"time"

	"unifi-unplugged/daemon/internal/firmware"
)

// turnWithin is how long a switch may take to be ready for its turn, and to
// confirm its config afterwards.
const turnWithin = 3 * time.Minute

var ErrNoUpdates = errors.New("no online switch has an update on router")

// How the update of a switch goes, on the settings page.
const (
	updateQueued  = "queued"
	updateRunning = "updating"
	updateFailed  = "failed"
)

// upgradeQueue is an update of all switches that is under way. It is not saved:
// after a restart of the daemon, only the one that had begun carries on.
type upgradeQueue struct {
	todo    []string          // MACs, the furthest from the router first
	version map[string]string // by MAC
	begun   bool              // the first of todo was told
	by      time.Time         // when the first of todo has to be ready
}

// update is the newest version there is for a switch, if that is newer than its
// own. One on the router is preferred, because it works offline. Call with mu
// held.
func (c *Controller) update(d *device) (version string, ready bool) {
	if c.cfg.Firmware == nil || d.Firmware == "" {
		return "", false
	}
	kept, newest := c.cfg.Firmware.Newest(d.Model)
	switch {
	case kept != "" && firmware.Compare(kept, d.Firmware) > 0:
		return kept, true
	case newest != "" && firmware.Compare(newest, d.Firmware) > 0:
		return newest, false
	}
	return "", false
}

// UpgradeAll updates every online switch that has an update on the router, one
// at a time. The furthest goes first, so that a switch is never cut off from the
// router while it fetches its file. If one fails, the rest are left alone.
func (c *Controller) UpgradeAll() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.queue != nil || c.anyUpgrading() {
		return ErrUpgrading
	}
	q := &upgradeQueue{version: map[string]string{}}
	var left []*device
	for _, d := range c.others(nil) {
		if v, ready := c.update(d); ready && d.Adopted && !d.reset && c.reachable(d) && !c.wiping(d) && d.supported() == nil {
			left = append(left, d)
			q.version[d.MAC] = v
		}
	}
	if len(left) == 0 {
		return ErrNoUpdates
	}
	for len(left) > 0 {
		i := slices.IndexFunc(left, func(d *device) bool {
			return !slices.ContainsFunc(left, func(o *device) bool { return o != d && d.seesBelow(o.MAC) })
		})
		i = max(i, 0) // two that each see the other below: cables were just moved
		q.todo = append(q.todo, left[i].MAC)
		left = slices.Delete(left, i, i+1)
	}
	q.by = c.cfg.Now().Add(turnWithin)
	c.queue = q
	c.cfg.Log.Info("updating all switches", "order", q.todo)
	return nil
}

// nextUpgrade moves the queue on. Call with mu held.
func (c *Controller) nextUpgrade() {
	q := c.queue
	if q == nil {
		return
	}
	d, late := c.devices[q.todo[0]], c.cfg.Now().After(q.by)
	stop := func(why string) {
		c.cfg.Log.Warn("updating all switches stopped", "mac", q.todo[0], "why", why, "left", len(q.todo)-1)
		c.queue = nil
	}
	switch {
	case d == nil:
		stop("switch forgotten")
	case !q.begun:
		err := c.beginUpgrade(d.MAC, q.version[d.MAC])
		if err == nil {
			q.begun = true
		} else if late {
			d.upgrade = &upgradeState{release: firmware.Release{Version: q.version[d.MAC]}, from: d.Firmware}
			c.upgradeEnded(d, err.Error())
			stop(err.Error())
		}
	case c.upgrading(d):
		q.by = c.cfg.Now().Add(turnWithin)
	case d.upgrade == nil || d.upgrade.step != UpgradeDone:
		stop("upgrade failed")
	case d.inSync && c.reachable(d):
		q.todo, q.begun, q.by = q.todo[1:], false, c.cfg.Now().Add(turnWithin)
		if len(q.todo) == 0 {
			c.cfg.Log.Info("all switches updated")
			c.queue = nil
		}
	case late:
		stop(ErrNotSettled.Error())
	}
}

// updateState describes the update of a switch. Call with mu held.
func (c *Controller) updateState(d *device) (state, why string) {
	switch {
	case c.upgrading(d):
		return updateRunning, ""
	case c.queue != nil && slices.Contains(c.queue.todo, d.MAC):
		if c.queue.begun && c.queue.todo[0] == d.MAC {
			return updateRunning, ""
		}
		return updateQueued, ""
	case d.upgrade != nil && d.upgrade.step == UpgradeFailed:
		return updateFailed, d.upgrade.err
	}
	return "", ""
}
