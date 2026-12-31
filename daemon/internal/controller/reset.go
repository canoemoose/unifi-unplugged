package controller

import (
	"cmp"
	"errors"
	"maps"
	"slices"
	"time"

	"unifi-unplugged/daemon/internal/firmware"
	"unifi-unplugged/daemon/internal/snapshot"
	"unifi-unplugged/daemon/internal/store"
)

const (
	// resetFor is how long a switch may take to come back from a reset. A Flex
	// Mini needs about 30 seconds after its button is pressed.
	resetFor = 2 * time.Minute
	// allWithin is longer than applyWithin: when all are reset, one waits
	// for those behind it to be told first.
	allWithin = 3 * time.Minute
	// allShown is how long the result of a release is shown.
	allShown = 10 * time.Minute
)

var (
	ErrResetting  = errors.New("factory reset in progress")
	ErrNoneOnline = errors.New("no switches online, nothing reset")
)

// wipeState is a factory reset that was asked for. It is never saved: after a
// restart of the daemon, a switch that comes back is treated as if its button
// had been pressed.
type wipeState struct {
	by    time.Time // set while the command is waiting to be sent
	sent  time.Time // set from the first time it was sent
	sends int
	// forget means that nothing about the switch is to be kept.
	forget bool
}

// wiping reports whether one is under way. Call with mu held.
func (c *Controller) wiping(d *device) bool {
	now := c.cfg.Now()
	return !d.wipe.by.IsZero() && !now.After(d.wipe.by) || !d.wipe.sent.IsZero() && now.Sub(d.wipe.sent) < resetFor
}

// FactoryReset resets a switch at its next check-in. Its settings are kept, and
// go back out if it is adopted again.
func (c *Controller) FactoryReset(mac string) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	d, err := c.ready(mac)
	if err != nil {
		return err
	}
	if c.upgradingBehind(d) {
		return ErrUpgradeBehind
	}
	c.dropLate(d)
	if d.pending != nil {
		return ErrBusy
	}
	c.startWipe(d, applyWithin, false)
	return nil
}

func (c *Controller) startWipe(d *device, within time.Duration, forget bool) {
	d.wipe, d.wipeNote, d.reboot = wipeState{by: c.cfg.Now().Add(within), forget: forget}, "", rebootState{}
	c.cfg.Log.Info("factory reset waiting for the next check-in", "mac", d.MAC)
}

func (c *Controller) wipeFailed(d *device, why string) {
	d.wipe, d.wipeNote = wipeState{}, "factory reset failed: "+why
	if c.all != nil && c.all.result[d.MAC] == allWaiting {
		c.all.result[d.MAC] = allFailed
	}
	c.cfg.Log.Warn("factory reset failed", "mac", d.MAC, "why", why)
}

// checkWipe gives up on a reset that never went out. Call with mu held.
func (c *Controller) checkWipe(d *device) {
	if w := d.wipe; !w.by.IsZero() && c.cfg.Now().After(w.by) {
		c.wipeFailed(d, "no check-in from switch")
	}
}

// wipeReply is the command to send now, if any. A check-in under its own key
// shows that the switch has not been reset, so it is told again. Call with mu
// held.
func (c *Controller) wipeReply(d *device) map[string]any {
	c.checkWipe(d)
	w := &d.wipe
	switch {
	case !w.by.IsZero():
		if c.wipesBehind(d) {
			return nil
		}
		if !w.forget && d.want != nil && d.wantErr == nil {
			if err := c.cfg.Snapshots.Add(d.MAC, snapshot.Note{Reason: "before factory reset", ClockUnset: !c.clockSet()}, d.current()); err != nil {
				c.wipeFailed(d, "snapshot not saved: "+err.Error())
				return nil
			}
		}
		w.by, w.sent = time.Time{}, c.cfg.Now()
	case w.sent.IsZero():
		return nil
	case w.sends >= maxSends || c.cfg.Now().Sub(w.sent) >= resetFor: // a late one would come as a surprise
		c.wipeFailed(d, "switch still has its config")
		return nil
	}
	w.sends++
	c.cfg.Log.Info("resetting the switch to factory state", "mac", d.MAC, "attempt", w.sends)
	return map[string]any{"_type": "setdefault"}
}

// wipesBehind reports whether a switch behind this one has yet to be told to
// reset. It goes first, or it would be cut off by this one. Call with mu held.
func (c *Controller) wipesBehind(d *device) bool {
	return slices.ContainsFunc(c.others(d), func(o *device) bool {
		return !o.wipe.by.IsZero() && c.reachable(o) && d.seesBelow(o.MAC)
	})
}

// wiped takes in that a reset worked. The key is of no use any more, so the
// record goes; the settings stay, unless it is to be forgotten. Call with mu
// held.
func (c *Controller) wiped(d *device) {
	before := *d
	*d = device{Device: store.Device{MAC: d.MAC, Model: d.Model, Firmware: d.Firmware, LastIP: d.LastIP, MgmtPort: d.MgmtPort},
		seen: d.seen, lastSeen: d.lastSeen, greeted: true, uptime: -1}
	if err := c.save(); err != nil {
		*d = before
		d.wipe = wipeState{} // it is then like any switch whose button was pressed
		c.cfg.Log.Error("dropping the key of a switch that was reset", "mac", d.MAC, "err", err)
	} else {
		if before.wipe.forget {
			if err := c.deleteSaved(d.MAC); err != nil {
				c.cfg.Log.Error("forgetting a switch", "mac", d.MAC, "err", err)
			}
		}
		c.loadWanted(d)
	}
	if c.all != nil && c.all.result[d.MAC] != "" {
		c.all.result[d.MAC] = allDone
	}
	c.cfg.Log.Info("the switch is back in factory state, as asked", "mac", d.MAC)
}

// How a switch fared when all were reset.
const (
	allWaiting = "waiting"
	allDone    = "done"
	allFailed  = "failed"
	allSkipped = "skipped" // it was offline
)

// allState is the last time that all switches were reset.
type allState struct {
	at     time.Time
	forget bool
	result map[string]string // by MAC
	names  map[string]string // as they were: a forgotten switch has none
}

// What the router has of a switch.
const (
	savedOnline  = "online"
	savedOffline = "offline"
	savedWiping  = "resetting" // only in a view, and not when all are
	savedConfig  = "saved"     // only its settings: it was reset
	savedNothing = "none"      // it was forgotten, or had no settings
)

// SavedSwitch is a switch that the router has something of, seen or not.
type SavedSwitch struct {
	MAC   string `json:"mac"`
	Name  string `json:"name"`
	State string `json:"state"`
	// Result is how it fared when all were last reset, if that was not long ago.
	Result string `json:"result,omitempty"`

	Model    string `json:"model,omitempty"`
	Firmware string `json:"firmware,omitempty"`
	// Update is a newer version, and UpdateReady whether it is on the router.
	Update      string `json:"update,omitempty"`
	UpdateReady bool   `json:"update_ready,omitempty"`
	// UpdateUntested is set if this project has not tried that version.
	UpdateUntested bool `json:"update_untested,omitempty"`
	// Updating is "queued", "updating" or "failed", and UpdateError why it failed.
	Updating    string `json:"updating,omitempty"`
	UpdateError string `json:"update_error,omitempty"`
}

// SavedView is the switches on the settings page.
type SavedView struct {
	List []SavedSwitch `json:"list"`
	// Forgetting is about the last time that all were reset: whether they were
	// also to be forgotten.
	Forgetting bool `json:"forgetting"`
}

// saved lists the switches that the router has a key or settings of. Call with
// mu held.
func (c *Controller) saved() []SavedSwitch {
	names, err := c.cfg.Desired.Saved()
	if err != nil {
		c.cfg.Log.Error("listing the saved switches", "err", err)
		names = map[string]string{}
	}
	state := map[string]string{}
	for mac, name := range names {
		names[mac], state[mac] = cmp.Or(name, defaultName(mac)), savedConfig
	}
	for _, d := range c.others(nil) {
		c.checkWipe(d)
		names[d.MAC] = d.title()
		switch {
		case d.reset:
			state[d.MAC] = savedConfig
		case c.reachable(d) || c.wiping(d) || c.upgrading(d):
			state[d.MAC] = savedOnline
		default:
			state[d.MAC] = savedOffline
		}
	}
	out := []SavedSwitch{}
	for _, mac := range slices.Sorted(maps.Keys(state)) {
		out = append(out, SavedSwitch{MAC: mac, Name: names[mac], State: state[mac]})
	}
	return out
}

// savedView describes them. Call with mu held.
func (c *Controller) savedView() SavedView {
	c.nextUpgrade()
	v := SavedView{List: c.saved()}
	for i := range v.List {
		s := &v.List[i]
		if d := c.devices[s.MAC]; d != nil && (s.State == savedOnline || s.State == savedOffline) {
			s.Model, s.Firmware = d.Model, d.Firmware
			s.Update, s.UpdateReady = c.update(d)
			s.UpdateUntested = s.Update != "" && firmware.Untested(d.Model, s.Update)
			s.Updating, s.UpdateError = c.updateState(d)
		}
	}
	defer func() {
		for i, s := range v.List {
			if s.State == savedOnline && s.Result == "" && c.wiping(c.devices[s.MAC]) {
				v.List[i].State = savedWiping
			}
		}
	}()
	r := c.all
	if r == nil || c.cfg.Now().Sub(r.at) > allShown {
		return v
	}
	v.Forgetting = r.forget
	for mac, result := range r.result {
		// Told to reset, but not back in time. It may still come.
		if d := c.devices[mac]; result == allWaiting && (d == nil || !c.wiping(d)) {
			result = allFailed
		}
		i := slices.IndexFunc(v.List, func(s SavedSwitch) bool { return s.MAC == mac })
		if i < 0 {
			i = len(v.List)
			v.List = append(v.List, SavedSwitch{MAC: mac, Name: r.names[mac], State: savedNothing})
		}
		v.List[i].Result = result
	}
	slices.SortFunc(v.List, func(a, b SavedSwitch) int { return cmp.Compare(a.MAC, b.MAC) })
	return v
}

// ResetAll resets every adopted switch that is online. With forget, nothing is
// kept about those, nor about any that were reset before: that is for handing
// them on, or before the package is removed. Those that are offline are left
// alone, as they could not be managed again without a press of their button.
func (c *Controller) ResetAll(forget bool) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	r := &allState{at: c.cfg.Now(), forget: forget, result: map[string]string{}, names: map[string]string{}}
	var online []*device
	some := false
	if c.queue != nil || c.anyUpgrading() {
		return ErrUpgrading
	}
	for _, s := range c.saved() {
		d := c.devices[s.MAC]
		switch {
		case s.State == savedOffline:
			r.result[s.MAC] = allSkipped
		case s.State == savedOnline && d.Adopted:
			r.result[s.MAC] = allWaiting
			online = append(online, d)
			some = true
		case s.State == savedConfig && forget:
			if err := c.forgetNow(s.MAC); err != nil {
				return err
			}
			r.result[s.MAC] = allDone
			some = true
		default:
			continue
		}
		r.names[s.MAC] = s.Name
	}
	if !some {
		return ErrNoneOnline
	}
	c.all = r
	for _, d := range online {
		if d.pending != nil {
			c.drop(d, "all switches being reset")
		}
		if !c.wiping(d) {
			c.startWipe(d, allWithin, forget)
		}
		d.wipe.forget = d.wipe.forget || forget
	}
	return nil
}
