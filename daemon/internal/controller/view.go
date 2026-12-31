package controller

import (
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"slices"
	"strings"
	"time"

	"unifi-unplugged/daemon/internal/clock"
	"unifi-unplugged/daemon/internal/desired"
	"unifi-unplugged/daemon/internal/firmware"
	"unifi-unplugged/daemon/internal/names"
	"unifi-unplugged/daemon/internal/vlans"
)

// VLANs is where the router's VLANs come from.
type VLANs interface{ Table() vlans.Table }

// Names is where the names of devices come from, by MAC.
type Names interface {
	Table() map[string]names.Device
}

// Clock is the router's.
type Clock interface {
	State() clock.State
	Set(time.Time) error
}

// VLANs returns what the router has. Call without mu held.
func (c *Controller) VLANs() vlans.Table {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.vlans()
}

// vlans is empty and not understood if nothing was given to read them, and then
// checkVLANs does not run at all. Call with mu held.
func (c *Controller) vlans() vlans.Table {
	if c.cfg.VLANs == nil {
		return vlans.Table{Layout: vlans.Unknown, Networks: []vlans.Network{}, Problems: []vlans.Problem{}}
	}
	return c.cfg.VLANs.Table()
}

// checkVLANs applies the rules in spec 5.5.2 to a change. Call with mu held.
func (c *Controller) checkVLANs(d *device, cfg desired.Config, confirm bool) error {
	now := d.current()
	touched := !sameMirror(now.Mirror, cfg.Mirror)
	for i, p := range cfg.Ports {
		was := now.Ports[i]
		p.Name, was.Name = "", ""
		touched = touched || p != was
	}
	if c.cfg.VLANs == nil || !touched {
		return nil
	}
	t := c.cfg.VLANs.Table()
	if p := t.Blocked(); p != nil {
		return fmt.Errorf("ports not changed: %s", p.Text)
	}
	for i, p := range cfg.Ports {
		was := now.Ports[i]
		if t.Layout != vlans.Unknown && gone(t, p) && (was.Mode != p.Mode || was.VLAN != p.VLAN || was.Manual) {
			return fmt.Errorf("port %d: VLAN %d not on router", p.Port, p.VLAN)
		}
	}
	if p := t.Unsure(); p != nil && !confirm {
		return fmt.Errorf("%w: %s", ErrConfirm, p.Text)
	}
	return nil
}

// clockSet reports whether the time can be trusted. The first time it can, the
// times guessed earlier in this run are corrected. Call with mu held.
func (c *Controller) clockSet() bool {
	if c.cfg.Clock == nil || c.clockWasSet {
		return true
	}
	if c.cfg.Clock.State() == clock.Unset {
		return false
	}
	c.clockWasSet = true
	if err := c.cfg.Snapshots.FixTimes(); err != nil {
		c.cfg.Log.Warn("some snapshot times could not be corrected", "err", err)
	}
	return true
}

// SetClock sets the router's clock from a browser's.
func (c *Controller) SetClock(t time.Time) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.cfg.Clock == nil {
		return errors.New("clock cannot be set here")
	}
	if err := c.cfg.Clock.Set(t); err != nil {
		return err
	}
	c.cfg.Log.Info("the router's clock was set from a browser")
	c.clockWasSet = false // a second correction is worth passing on too
	c.clockSet()
	return nil
}

// ClockInfo is for the banner that offers to set the clock.
type ClockInfo struct {
	State clock.State `json:"state"`
	Time  int64       `json:"time"` // seconds since 1970, as the router has it
	RTC   bool        `json:"rtc"`  // it has a clock that runs while it is off
}

func (c *Controller) clockInfo() ClockInfo {
	i := ClockInfo{State: clock.NTP, Time: time.Now().Unix(), RTC: c.cfg.RTC}
	if c.cfg.Clock != nil {
		c.clockSet()
		i.State = c.cfg.Clock.State()
	}
	return i
}

// Overview is everything the first page shows.
type Overview struct {
	// Run is different each time the daemon starts, which is when staged edits
	// are lost.
	Run string `json:"run"`
	// GL is set on GL firmware, whichever page is asking.
	GL       bool            `json:"gl"`
	Clock    ClockInfo       `json:"clock"`
	Problems []vlans.Problem `json:"problems"`
	Networks []vlans.Network `json:"networks"`
	Switches []Status        `json:"switches"`
	// Misplaced are new switches that cannot be adopted where they are.
	Misplaced []Misplaced `json:"misplaced"`
}

// Overview returns the state of everything.
func (c *Controller) Overview() Overview {
	list := c.Status()
	c.mu.Lock()
	defer c.mu.Unlock()
	t := c.vlans()
	return Overview{c.run, c.cfg.GL, c.clockInfo(), t.Problems, t.Networks, list, c.misplaced(t)}
}

// Staged are edits that have not been applied.
type Staged struct {
	Config  desired.Config `json:"config"`
	Changes []Line         `json:"changes"`
	// Moved means the saved config has changed underneath, so that these can
	// only be discarded.
	Moved bool `json:"moved"`
}

// View is one switch in full.
type View struct {
	Run      string         `json:"run"`
	GL       bool           `json:"gl"`
	Clock    ClockInfo      `json:"clock"`
	Switch   Status         `json:"switch"`
	Config   desired.Config `json:"config"` // as saved, or the default
	Staged   *Staged        `json:"staged,omitempty"`
	Cautions []Line         `json:"cautions"` // about the staged config, or the saved one
	VLANs    vlans.Table    `json:"vlans"`
	Firmware []string       `json:"firmware"`           // on the router for this model
	Untested []string       `json:"untested,omitempty"` // those of them that this project has not tried
}

// View returns one adopted switch, with the names of what is plugged in.
func (c *Controller) View(mac string) (View, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	d, err := c.stored(mac)
	if err != nil {
		return View{}, err
	}
	known := map[string]names.Device{}
	if c.cfg.Names != nil {
		known = c.cfg.Names.Table()
	}
	t := c.vlans()
	v := View{Run: c.run, GL: c.cfg.GL, Clock: c.clockInfo(), Switch: c.status(d), Config: d.current().Clone(), Cautions: c.cautions(d, d.staged(), t), VLANs: t}
	v.Switch.Ports, v.Firmware = c.portStatus(d, known), []string{}
	if c.cfg.Firmware != nil {
		v.Firmware = c.cfg.Firmware.Kept(d.Model)
		for _, version := range v.Firmware {
			if firmware.Untested(d.Model, version) {
				v.Untested = append(v.Untested, version)
			}
		}
	}
	if d.edits != nil {
		v.Staged = &Staged{Config: d.staged().Clone(), Changes: changes(d.current(), d.staged(), t), Moved: d.moved()}
	}
	return v, nil
}

// SnapshotView is a snapshot with what was changed after it.
type SnapshotView struct {
	Seq        int       `json:"seq"`
	Reason     string    `json:"reason"`
	Name       string    `json:"name,omitempty"`
	Time       time.Time `json:"-"`
	Unix       int64     `json:"time"`
	ClockUnset bool      `json:"clock_unsynced"`
	Damaged    bool      `json:"damaged"`
	Changes    []Line    `json:"changes"`
}

// SnapshotViews lists the snapshots of a switch, newest first.
func (c *Controller) SnapshotViews(mac string) ([]SnapshotView, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	d, err := c.stored(mac)
	if err != nil {
		return nil, err
	}
	c.clockSet()
	list, err := c.cfg.Snapshots.List(d.MAC)
	if err != nil {
		return nil, err
	}
	t, next, out := c.vlans(), d.current(), []SnapshotView{}
	for _, s := range slices.Backward(list) {
		v := SnapshotView{Seq: s.Seq, Reason: s.Reason, Name: s.Name, ClockUnset: s.ClockUnset, Damaged: s.Damaged, Changes: []Line{}}
		if !s.Damaged {
			v.Unix = s.Time.Unix()
			v.Changes = changes(s.Config, next, t)
			next = s.Config
		}
		out = append(out, v)
	}
	return out, nil
}

// Setup is what the daemon was started with, for the settings page.
type Setup struct {
	Interface string `json:"interface"`
	Listen    string `json:"listen"`
	InformURL string `json:"inform_url"`
}

// SettingsView is the settings page.
type SettingsView struct {
	Setup
	GL       bool        `json:"gl"`
	LogLevel string      `json:"log_level"`
	Clock    ClockInfo   `json:"clock"`
	VLANs    vlans.Table `json:"vlans"`
	Saved    SavedView   `json:"saved"`
}

// Settings returns what the settings page shows.
func (c *Controller) Settings() SettingsView {
	c.mu.Lock()
	defer c.mu.Unlock()
	v := SettingsView{Setup: c.cfg.Setup, GL: c.cfg.GL, LogLevel: "info", Clock: c.clockInfo(), VLANs: c.vlans(), Saved: c.savedView()}
	v.InformURL = c.cfg.InformURL
	if c.cfg.LogLevel != nil {
		v.LogLevel = strings.ToLower(c.cfg.LogLevel.Level().String())
	}
	return v
}

// SetLogLevel changes how much is logged, now and after a restart.
func (c *Controller) SetLogLevel(level string) error {
	levels := map[string]slog.Level{"debug": slog.LevelDebug, "info": slog.LevelInfo, "warn": slog.LevelWarn, "error": slog.LevelError}
	l, ok := levels[level]
	if !ok || c.cfg.LogLevel == nil {
		return fmt.Errorf("log level must be one of %s", strings.Join(slices.Sorted(maps.Keys(levels)), ", "))
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if err := c.cfg.Desired.SaveMain("log_level", level); err != nil {
		return err
	}
	c.cfg.LogLevel.Set(l)
	return nil
}
