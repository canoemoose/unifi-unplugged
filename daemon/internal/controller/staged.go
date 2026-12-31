package controller

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"unifi-unplugged/daemon/internal/desired"
	"unifi-unplugged/daemon/internal/snapshot"
)

var (
	ErrMoved   = errors.New("config changed since edits began. Discard and redo.")
	ErrNothing = errors.New("nothing to apply")
	ErrHasOwn  = errors.New("switch has saved config, restored on adoption")
)

// stagedEdits are changes nobody has applied yet. They are only in memory, one
// set for each switch, so that every open page shows the same ones.
type stagedEdits struct {
	base   desired.Config // the saved config when the first edit was made
	config desired.Config // its LED means nothing: see led
	led    *bool          // only from a snapshot; otherwise the LED is not staged
}

// staged is what would be applied. Call with mu held.
func (d *device) staged() desired.Config {
	cfg := d.current()
	if s := d.edits; s != nil {
		led := cfg.LED
		if s.led != nil {
			led = *s.led
		}
		cfg = s.config
		cfg.LED = led
	}
	return cfg
}

// moved reports whether the saved config is no longer the one the edits were
// made to. The LED has its own button and does not count.
func (d *device) moved() bool {
	if d.edits == nil {
		return false
	}
	now := d.current()
	now.LED = d.edits.base.LED
	return !now.Equal(d.edits.base)
}

// Edit changes one port, or the mirror. What is left out stays as it is.
type Edit struct {
	Port     int           `json:"port"`
	Name     *string       `json:"name"`
	Mode     *desired.Mode `json:"mode"`
	VLAN     *int          `json:"vlan"`
	Manual   bool          `json:"manual"` // with VLAN: it need not be on the router
	Enabled  *bool         `json:"enabled"`
	Isolated *bool         `json:"isolated"`
	// Mirror with no ports in it turns mirroring off.
	Mirror *desired.Mirror `json:"mirror"`
}

// Stage makes an edit that is only sent once it is applied.
func (c *Controller) Stage(mac string, e Edit) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	d, err := c.editable(mac)
	if err != nil {
		return err
	}
	if d.edits == nil && d.wantErr != nil {
		return fmt.Errorf("saved config unusable: %w", d.wantErr)
	}
	cfg := d.staged().Clone()
	if e.Port != 0 || e.Mirror == nil {
		if e.Port < 1 || e.Port > desired.Ports {
			return fmt.Errorf("port %d out of range (1 to %d)", e.Port, desired.Ports)
		}
		p := &cfg.Ports[e.Port-1]
		if e.Name != nil {
			p.Name = *e.Name
		}
		if e.Mode != nil && *e.Mode != p.Mode {
			p.Mode, p.VLAN, p.Manual = *e.Mode, 0, false
			if p.Mode == desired.Access {
				p.VLAN, p.Manual = startVLAN(d.current().Ports[e.Port-1])
			}
		}
		if e.VLAN != nil {
			p.VLAN = *e.VLAN
			p.Manual = e.Manual && c.vlans().Find(p.VLAN) == nil
		}
		if e.Enabled != nil {
			p.Enabled = *e.Enabled
		}
		if e.Isolated != nil {
			p.Isolated = *e.Isolated
		}
	}
	if m := e.Mirror; m != nil {
		cfg.Mirror = &desired.Mirror{Source: m.Source, Dest: m.Dest}
		if *m == (desired.Mirror{}) {
			cfg.Mirror = nil
		}
	}
	if err := cfg.Check(); err != nil {
		return err
	}
	// Only what this edit touches: something saved earlier may be in the way
	// because a cable has moved, and must be possible to put right.
	if err := cfg.CheckManagement(d.mgmtPort()); err != nil && d.staged().CheckManagement(d.mgmtPort()) == nil {
		return err
	}
	if d.edits == nil {
		d.edits = &stagedEdits{base: d.current().Clone()}
	}
	d.edits.config = cfg
	d.forgetEmptyEdits()
	d.clearOutcome()
	return nil
}

// startVLAN is what a port gets when it is made an access port: what it had, or
// the network the router sends untagged.
func startVLAN(saved desired.Port) (vlan int, manual bool) {
	if saved.Mode == desired.Access {
		return saved.VLAN, saved.Manual
	}
	return 1, false
}

func (d *device) forgetEmptyEdits() {
	if !d.moved() && d.staged().Equal(d.current()) {
		d.edits = nil
	}
}

// clearOutcome takes away the result of the last change once a new one begins.
func (d *device) clearOutcome() {
	if d.pending == nil && d.change != ChangeSent && d.change != ChangeFailed {
		d.change, d.changeNote = "", ""
	}
}

// editable finds an adopted switch with no change on its way. Call with mu held.
func (c *Controller) editable(mac string) (*device, error) {
	d, err := c.adopted(mac)
	if err != nil {
		return nil, err
	}
	c.dropLate(d)
	if d.pending != nil {
		return nil, ErrBusy
	}
	return d, nil
}

// Discard forgets the staged edits.
func (c *Controller) Discard(mac string) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	d, err := c.editable(mac)
	if err != nil {
		return err
	}
	d.edits = nil
	d.clearOutcome()
	return nil
}

// StageSnapshot loads an old config as staged edits, in place of any others.
func (c *Controller) StageSnapshot(mac string, seq int) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	d, err := c.editable(mac)
	if err != nil {
		return err
	}
	s, err := c.cfg.Snapshots.Get(d.MAC, seq)
	if err != nil {
		return err
	}
	d.stageAll(s.Config)
	return nil
}

// StageConfig puts a whole config in place of any edits, to look at and apply.
func (c *Controller) StageConfig(mac string, cfg desired.Config) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	d, err := c.editable(mac)
	if err != nil {
		return err
	}
	if err := cfg.Check(); err != nil {
		return err
	}
	if err := cfg.CheckManagement(d.mgmtPort()); err != nil {
		return err
	}
	d.stageAll(cfg)
	return nil
}

func (d *device) stageAll(cfg desired.Config) {
	d.edits = &stagedEdits{base: d.current().Clone(), config: cfg}
	if led := cfg.LED; led != d.current().LED {
		d.edits.led = &led
	}
	if d.wantErr == nil {
		d.forgetEmptyEdits()
	}
	d.clearOutcome()
}

// ApplyStaged applies the staged edits, under the same rules as Apply. They
// stay until they are saved, so nothing is lost if the switch goes quiet. With
// nothing staged it sends a config again that the switch did not confirm.
func (c *Controller) ApplyStaged(mac string, confirm bool) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	d, err := c.ready(mac)
	if err != nil {
		return err
	}
	if d.edits == nil {
		if !d.failed {
			return ErrNothing
		}
		d.failed, d.sends, d.change, d.changeNote = false, 0, ChangeSent, ""
		return nil
	}
	if d.moved() {
		return ErrMoved
	}
	return c.hold(d, pendingChange{config: d.staged().Clone(), confirm: confirm, reason: "before apply", staged: true})
}

// SetLED changes the light by itself and leaves staged edits as they are. It
// takes no snapshot: a few clicks would push out ones that matter.
func (c *Controller) SetLED(mac string, on bool) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	d, err := c.ready(mac)
	if err != nil {
		return err
	}
	if d.wantErr != nil {
		return fmt.Errorf("saved config unusable: %w", d.wantErr)
	}
	cfg := d.current().Clone()
	cfg.LED = on
	if err := c.hold(d, pendingChange{config: cfg, ledOnly: true}); err != nil {
		return err
	}
	if d.edits != nil {
		d.edits.led = nil
	}
	return nil
}

// commandWords begin a command of the command line. "unplugged all forget" must
// never be about one switch.
var commandWords = []string{"all", "adopt", "firmware", "help", "list", "log", "reload", "vlans"}

func checkSwitchName(name string) error {
	if slices.Contains(commandWords, strings.ToLower(name)) {
		return fmt.Errorf("%q is a command, choose another name", name)
	}
	return desired.CheckName(name)
}

// Rename changes what a switch is called here. The switch is not told.
func (c *Controller) Rename(mac, name string) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	d, err := c.stored(mac)
	if err != nil {
		return err
	}
	return c.rename(d, name)
}

func (c *Controller) rename(d *device, name string) error {
	if name == defaultName(d.MAC) {
		name = ""
	}
	if name == d.name {
		return nil
	}
	if err := checkSwitchName(name); err != nil {
		return err
	}
	if err := c.cfg.Desired.SaveName(d.MAC, name); err != nil {
		return err
	}
	d.name = name
	return nil
}

// AdoptAs adopts a switch under a name, with the settings of another switch if
// copyFrom is not empty. One with saved settings gets those back instead.
func (c *Controller) AdoptAs(mac, name, copyFrom string) error {
	if err := checkSwitchName(name); err != nil {
		return err
	}
	mac, err := normMAC(mac)
	if err != nil {
		return err
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	d, err := c.canAdopt(mac)
	if err != nil || d == nil {
		return err
	}
	var copied *desired.Config
	if copyFrom != "" {
		from, err := c.stored(copyFrom)
		switch {
		case err != nil:
			return fmt.Errorf("source switch: %w", err)
		case from.wantErr != nil:
			return fmt.Errorf("source switch: %w", from.wantErr)
		case d.want != nil || d.wantErr != nil:
			return ErrHasOwn
		}
		cfg := from.current().Clone()
		copied = &cfg
	}
	// The settings go first. If the rest fails the switch still waits, and is
	// shown as having them.
	if copied != nil {
		if err := c.cfg.Desired.Save(mac, *copied); err != nil {
			return fmt.Errorf("saving config: %w", err)
		}
		d.want = copied
	}
	if name != "" {
		if err := c.rename(d, name); err != nil {
			return fmt.Errorf("saving name: %w", err)
		}
	}
	return c.startAdoption(d)
}

// rebootState is a restart that was asked for. It is never saved.
type rebootState struct {
	by     time.Time // set while the command is waiting to be sent
	sent   time.Time // set until the switch is back
	uptime int       // when it was sent
}

// rebootFor is how long a restart may take before we say it did not happen. A
// Flex Mini is back after about 15 seconds.
const rebootFor = 2 * time.Minute

// Reboot restarts a switch at its next check-in.
func (c *Controller) Reboot(mac string) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	d, err := c.ready(mac)
	if err != nil {
		return err
	}
	if c.upgradingBehind(d) {
		return ErrUpgradeBehind
	}
	if !c.rebooting(d) {
		d.reboot = rebootState{by: c.cfg.Now().Add(applyWithin)}
	}
	return nil
}

func (c *Controller) rebooting(d *device) bool {
	now := c.cfg.Now()
	return !d.reboot.by.IsZero() && !now.After(d.reboot.by) || !d.reboot.sent.IsZero() && now.Sub(d.reboot.sent) < rebootFor
}

// rebootReply is the command to send now, if any. Call with mu held.
func (c *Controller) rebootReply(d *device) map[string]any {
	r, now := &d.reboot, c.cfg.Now()
	if r.by.IsZero() {
		return nil
	}
	late := now.After(r.by)
	r.by = time.Time{}
	if late {
		c.cfg.Log.Warn("reboot dropped: the switch did not check in within 30 seconds", "mac", d.MAC)
		return nil
	}
	r.sent, r.uptime = now, d.uptime
	c.cfg.Log.Info("rebooting the switch", "mac", d.MAC)
	return map[string]any{"_type": "reboot", "reboot_type": "soft"}
}

// readUptime takes in how long the switch has been up. It is back from a
// restart too quickly to be seen as offline, so this is the only sign.
func (c *Controller) readUptime(d *device, up *seconds) {
	if up == nil || *up < 0 {
		return
	}
	d.uptime, d.uptimeAt = int(*up), c.cfg.Now()
	if r := &d.reboot; !r.sent.IsZero() && d.uptime < r.uptime+int(d.uptimeAt.Sub(r.sent).Seconds())-5 {
		c.cfg.Log.Info("the switch has restarted", "mac", d.MAC)
		*r = rebootState{}
	}
}

// SaveSnapshot keeps the saved config under a name.
func (c *Controller) SaveSnapshot(mac, name string) error {
	if name == "" {
		return errors.New("snapshot name missing")
	}
	if err := desired.CheckName(name); err != nil {
		return err
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	d, err := c.stored(mac)
	if err != nil {
		return err
	}
	if d.wantErr != nil {
		return fmt.Errorf("saved config unusable: %w", d.wantErr)
	}
	return c.cfg.Snapshots.Add(d.MAC, snapshot.Note{Reason: "taken by hand", Name: name, ClockUnset: !c.clockSet()}, d.current())
}

// RemoveSnapshot deletes one.
func (c *Controller) RemoveSnapshot(mac string, seq int) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	d, err := c.stored(mac)
	if err != nil {
		return err
	}
	return c.cfg.Snapshots.Remove(d.MAC, seq)
}
