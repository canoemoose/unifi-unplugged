package controller

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"time"

	"unifi-unplugged/daemon/internal/desired"
	"unifi-unplugged/daemon/internal/snapshot"
	"unifi-unplugged/daemon/internal/vlans"
)

const (
	// applyWithin is how long a switch may be quiet and still be given
	// something new. It is shorter than onlineFor because a change must not
	// land by itself when a switch comes back later.
	applyWithin = 30 * time.Second
	locateFor   = 2 * time.Minute
)

var (
	ErrOffline = errors.New("switch offline (no check-in for 30 s), nothing changed")
	ErrBusy    = errors.New("another change is pending. Retry in 10 s.")
	ErrNoPorts = errors.New("switch has not reported its ports yet. Retry in 10 s.")
	ErrConfirm = errors.New("confirmation needed")
)

// Change is how far the last apply got.
type Change string

const (
	ChangeWaiting Change = "waiting" // for the switch's next check-in
	ChangeSent    Change = "sent"    // saved and sent, not confirmed yet
	ChangeApplied Change = "applied" // the switch reports it
	ChangeFailed  Change = "failed"  // sent, but never confirmed
	ChangeDropped Change = "dropped" // not saved and not sent
)

// pendingChange is a config that has been asked for but not saved.
type pendingChange struct {
	config   desired.Config
	confirm  bool
	reason   string // for the snapshot taken before it
	staged   bool   // it came from the staged edits
	ledOnly  bool   // nothing but the LED: no snapshot
	deadline time.Time
}

// informExtras is the part of an inform we can do without for one round.
type informExtras struct {
	Ports    []portReport `json:"port_table"`
	Locating *bool        `json:"locating"`
	Uptime   *seconds     `json:"uptime"`
	LLDP     []neighbour  `json:"lldp_table"`
}

func (c *Controller) readExtras(mac string, payload []byte) informExtras {
	var x informExtras
	if err := json.Unmarshal(payload, &x); err != nil {
		c.cfg.Log.Debug("could not read the ports in an inform", "mac", mac, "err", err)
		return informExtras{}
	}
	return x
}

// managementPort works out which port leads to the router: the one that sees
// the router's MAC, then the one the switch calls its uplink, then before.
func (c *Controller) managementPort(ports []portReport, before int) int {
	uplink, sees := 0, 0
	for _, p := range ports {
		if p.Idx < 1 || p.Idx > desired.Ports {
			continue
		}
		if p.IsUplink {
			uplink = p.Idx
		}
		// If two ports see it, one of them may be out of date: trust the
		// switch's own idea of its uplink.
		if c.routerMAC != "" && p.sees(c.routerMAC) && (sees == 0 || p.IsUplink) {
			sees = p.Idx
		}
	}
	for _, n := range []int{sees, uplink, before} {
		if n != 0 {
			return n
		}
	}
	return 1
}

// readPorts keeps what the switch says about its ports. The first inform after
// a config has no port table, which does not mean it has no ports.
func (c *Controller) readPorts(d *device, x informExtras) {
	if len(x.Ports) == 0 {
		return
	}
	d.ports, d.portsStale, d.neighbours = x.Ports, false, x.LLDP
	if n := c.managementPort(x.Ports, d.MgmtPort); n != d.MgmtPort {
		c.cfg.Log.Info("the port that leads to the router", "mac", d.MAC, "port", n, "before", d.MgmtPort)
		d.MgmtPort = n // saved with whatever is saved next: not worth a flash write
	}
}

func (d *device) mgmtPort() int { return max(d.MgmtPort, 1) }

// current is the config the switch should have now.
func (d *device) current() desired.Config {
	if d.want == nil {
		return desired.Default()
	}
	return *d.want
}

// configText builds what the switch should be sent, without the bench lines.
func (c *Controller) configText(d *device, version string) (system, mgmt string) {
	return d.driver().SystemConfig(c.host, d.want, d.mgmtPort()),
		d.driver().MgmtConfig(version, c.cfg.InformURL, "", d.current().LED)
}

// configHash covers every line but the version.
func (c *Controller) configHash(d *device) string {
	system, mgmt := c.configText(d, "")
	h := sha256.Sum256([]byte(system + "\x00" + mgmt))
	return hex.EncodeToString(h[:])
}

// canBuild reports whether the config can safely be sent. A saved config must
// not go out before the switch has shown, under its own key, which port leads
// to the router: after a reset it may have been plugged in another way round.
func (d *device) canBuild() bool {
	return d.wantErr == nil && (d.want == nil || len(d.ports) > 0)
}

// checkChange reports why cfg cannot be applied. Call with mu held.
func (c *Controller) checkChange(d *device, cfg desired.Config, confirm bool) error {
	if err := cfg.Check(); err != nil {
		return err
	}
	if len(d.ports) == 0 {
		return ErrNoPorts
	}
	mgmt := d.mgmtPort()
	if err := cfg.CheckManagement(mgmt); err != nil {
		return err
	}
	if err := c.checkVLANs(d, cfg, confirm); err != nil {
		return err
	}
	if confirm {
		return nil
	}
	now := d.current()
	for _, p := range d.ports {
		if p.Idx < 1 || p.Idx > desired.Ports || p.Idx == mgmt || slices.Equal(d.linkLines(now, p.Idx, mgmt), d.linkLines(cfg, p.Idx, mgmt)) {
			continue
		}
		for _, other := range slices.Sorted(maps.Keys(c.devices)) {
			if o := c.devices[other]; o != d && o.stored && p.sees(other) {
				return fmt.Errorf("%w: port %d links to switch %s (%s). Change could cut it off, with no automatic rollback.", ErrConfirm, p.Idx, o.title(), other)
			}
		}
	}
	return nil
}

// linkLines are the settings of a port that could break a link through it:
// all but its name and isolation.
func (d *device) linkLines(cfg desired.Config, n, mgmt int) []string {
	cfg.Ports = slices.Clone(cfg.Ports)
	cfg.Ports[n-1].Name, cfg.Ports[n-1].Isolated = "", false
	return d.driver().PortLines(cfg, n, mgmt)
}

// ready finds an adopted switch that is checking in. Call with mu held.
func (c *Controller) ready(mac string) (*device, error) {
	d, err := c.adopted(mac)
	if err != nil {
		return nil, err
	}
	if !c.reachable(d) {
		return nil, ErrOffline
	}
	return d, nil
}

func (c *Controller) reachable(d *device) bool {
	return d.seen && c.cfg.Now().Sub(d.lastSeen) <= applyWithin
}

// Apply asks for a whole new config. It is only held in memory: at the next
// check-in it is saved and sent, and if there is none within 30 seconds it is
// dropped. confirm allows changes to a port that leads to another switch.
//
// It returns things worth knowing about the config, in plain words.
func (c *Controller) Apply(mac string, cfg desired.Config, confirm bool) ([]string, error) {
	return c.apply(mac, cfg, confirm, "before apply")
}

func (c *Controller) apply(mac string, cfg desired.Config, confirm bool, reason string) ([]string, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	d, err := c.ready(mac)
	if err != nil {
		return nil, err
	}
	if err := c.hold(d, pendingChange{config: cfg, confirm: confirm, reason: reason}); err != nil {
		return nil, err
	}

	var notes []string
	if m := cfg.Mirror; m != nil {
		notes = append(notes, fmt.Sprintf("port %d: %s", m.Dest, mirrorNote(cfg, c.vlans())))
	}
	return notes, nil
}

// hold checks a change and keeps it for the next check-in. Call with mu held.
func (c *Controller) hold(d *device, p pendingChange) error {
	c.dropLate(d)
	if d.pending != nil {
		return ErrBusy
	}
	if err := c.checkHeld(d, p); err != nil {
		return err
	}
	p.deadline = c.cfg.Now().Add(applyWithin)
	d.pending, d.ledOnly, d.change, d.changeNote = &p, p.ledOnly, ChangeWaiting, ""
	c.cfg.Log.Info("change waiting for the next check-in", "mac", d.MAC)
	return nil
}

// checkHeld lets the LED through whatever the ports are like: their saved
// settings do not change.
func (c *Controller) checkHeld(d *device, p pendingChange) error {
	if p.ledOnly {
		if len(d.ports) == 0 {
			return ErrNoPorts
		}
		return nil
	}
	return c.checkChange(d, p.config, p.confirm)
}

// drop gives up on a change that has not been saved. Call with mu held.
func (c *Controller) drop(d *device, why string) {
	d.pending, d.change, d.changeNote = nil, ChangeDropped, "last change dropped, nothing saved: "+why
	c.cfg.Log.Warn("change dropped", "mac", d.MAC, "why", why)
}

// dropLate drops a change that has waited too long. Call with mu held.
func (c *Controller) dropLate(d *device) {
	if d.pending != nil && c.cfg.Now().After(d.pending.deadline) {
		c.drop(d, "no check-in from switch within 30 s")
	}
}

// takePending saves a waiting change, at a check-in. The old config goes into
// a snapshot first. If the power fails after the new one is saved, its hash no
// longer matches, so it is sent after the restart. Call with mu held.
func (c *Controller) takePending(d *device) {
	c.dropLate(d)
	p := d.pending
	if p == nil {
		return
	}
	// Checked again, because a cable may have moved since.
	if err := c.checkHeld(d, *p); err != nil {
		c.drop(d, err.Error())
		return
	}
	if d.want == nil || !d.want.Equal(p.config) {
		if p.ledOnly {
			// no snapshot, see SetLED
		} else if d.wantErr != nil {
			c.cfg.Log.Warn("no snapshot: the old config could not be read", "mac", d.MAC, "err", d.wantErr)
		} else if err := c.cfg.Snapshots.Add(d.MAC, snapshot.Note{Reason: p.reason, ClockUnset: !c.clockSet()}, d.current()); err != nil {
			c.drop(d, "snapshot not saved: "+err.Error())
			return
		}
		if err := c.cfg.Desired.Save(d.MAC, p.config); err != nil {
			c.drop(d, "config not saved: "+err.Error())
			return
		}
		if !p.ledOnly {
			c.noteLinks(d, p.config)
		}
		cfg := p.config
		d.want, d.wantErr, d.inSync = &cfg, nil, false
	}
	if p.staged {
		d.edits = nil
	}
	d.pending, d.change = nil, ChangeSent
	d.failed, d.sends = false, 0 // applying again is how to retry
}

// loadWanted reads the saved config. One that cannot be read must not stop the
// daemon, so that switch just keeps what it has. Call with mu held.
func (c *Controller) loadWanted(d *device) {
	d.name, _ = c.cfg.Desired.Name(d.MAC)
	d.want, d.wantErr = c.cfg.Desired.Load(d.MAC)
	if d.wantErr != nil {
		c.cfg.Log.Error("the saved config cannot be used, so the switch is left as it is", "mac", d.MAC, "err", d.wantErr)
	}
}

// Wanted returns the saved config, or the default and false if there is none.
func (c *Controller) Wanted(mac string) (cfg desired.Config, saved bool, err error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	d, err := c.stored(mac)
	if err != nil {
		return cfg, false, err
	}
	if d.wantErr != nil {
		return cfg, false, d.wantErr
	}
	return d.current().Clone(), d.want != nil, nil
}

// Snapshots lists the old configs of a switch, oldest first.
func (c *Controller) Snapshots(mac string) ([]snapshot.Snapshot, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	d, err := c.stored(mac)
	if err != nil {
		return nil, err
	}
	return c.cfg.Snapshots.List(d.MAC)
}

// Restore applies an old config, under the same rules as any other.
func (c *Controller) Restore(mac string, seq int, confirm bool) ([]string, error) {
	mac, err := normMAC(mac)
	if err != nil {
		return nil, err
	}
	s, err := c.cfg.Snapshots.Get(mac, seq)
	if err != nil {
		return nil, err
	}
	return c.apply(mac, s.Config, confirm, fmt.Sprintf("before restoring %d", seq))
}

// locateState is the flashing light. It is never saved. A switch that turns
// out to be flashing for no known reason is given the usual time and stopped,
// which covers a restart of the daemon.
type locateState struct {
	startBy  time.Time // set while the start is waiting to be sent
	until    time.Time // set while it should be flashing
	locating bool      // as last reported
}

// Locate starts or stops the flashing light at the next check-in.
func (c *Controller) Locate(mac string, on bool) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	d, err := c.ready(mac)
	if err != nil {
		return err
	}
	now := c.cfg.Now()
	switch l := &d.locate; {
	case !on:
		l.startBy = time.Time{}
		if !l.until.IsZero() {
			l.until = now
		}
	case l.locating:
		l.until = now.Add(locateFor)
	default:
		l.startBy = now.Add(applyWithin)
	}
	return nil
}

// locateReport takes in what the switch says about its light.
func (c *Controller) locateReport(d *device, locating *bool) {
	if locating == nil {
		return
	}
	l := &d.locate
	l.locating = *locating
	switch {
	case !l.locating:
		l.until = time.Time{}
	case l.until.IsZero():
		l.until = c.cfg.Now().Add(locateFor)
	}
}

// locateReply is the command to send now, if any. A stop is repeated until the
// switch says it has stopped.
func (c *Controller) locateReply(d *device) map[string]any {
	l, now, cmd := &d.locate, c.cfg.Now(), ""
	switch {
	case !l.startBy.IsZero():
		late := now.After(l.startBy)
		l.startBy = time.Time{}
		if late {
			c.cfg.Log.Warn("locate dropped: the switch did not check in within 30 seconds", "mac", d.MAC)
			return nil
		}
		cmd, l.until = "set-locate", now.Add(locateFor)
	case !l.until.IsZero() && !now.Before(l.until):
		cmd = "unset-locate"
	default:
		return nil
	}
	c.cfg.Log.Info("locate", "mac", d.MAC, "cmd", cmd)
	return map[string]any{"_type": "cmd", "cmd": cmd}
}

// warnings are things the user should know about a switch, in plain words.
// Call with mu held.
func (c *Controller) warnings(d *device) []string {
	var out []string
	if d.changeNote != "" {
		out = append(out, d.changeNote)
	}
	if d.wipeNote != "" {
		out = append(out, d.wipeNote)
	} else if !d.wipe.sent.IsZero() && !c.wiping(d) {
		out = append(out, "factory reset sent, but switch is not back yet")
	}
	if u := d.upgrade; u != nil && u.step == UpgradeFailed {
		out = append(out, "firmware "+u.release.Version+" not installed: "+u.err)
	}
	if d.wantErr != nil {
		out = append(out, "saved config unusable, switch left as is: "+d.wantErr.Error())
	}
	if !d.reboot.sent.IsZero() && !c.rebooting(d) {
		out = append(out, "reboot command sent, but switch does not seem to have restarted")
	}
	if d.want == nil || !d.Adopted || d.reset {
		return out
	}
	if t := c.vlans(); t.Layout != vlans.Unknown {
		for _, p := range d.want.Ports {
			if p.Port != d.mgmtPort() && gone(t, p) {
				out = append(out, fmt.Sprintf("port %d uses VLAN %d, no longer on router. Switch keeps it until changed.", p.Port, p.VLAN))
			}
		}
	}
	if err := d.want.CheckManagement(d.mgmtPort()); err != nil {
		out = append(out, "some saved config not used: "+err.Error())
	}
	if !d.inSync || d.portsStale {
		return out // the report is from before the last config
	}
	for _, p := range d.ports {
		if p.Idx < 1 || p.Idx > desired.Ports || p.Enable == nil {
			continue
		}
		want := d.want.Ports[p.Idx-1].Enabled || p.Idx == d.mgmtPort()
		if *p.Enable != want {
			out = append(out, fmt.Sprintf("port %d should be %s, but switch reports %s", p.Idx, onOff(want), onOff(*p.Enable)))
		}
	}
	return out
}

func onOff(b bool) string {
	if b {
		return "on"
	}
	return "off"
}

// Reload takes in settings that were edited by hand. An edit goes out at the
// switch's next check-in, however long that takes: it counts as sending the
// saved config again, not as applying something new. It reports whether there
// was an edit.
func (c *Controller) Reload() (bool, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	changed, err := c.cfg.Desired.Changed()
	if err != nil || !changed {
		return false, err
	}
	c.cfg.Log.Info("the settings file was edited, reading it again")
	for _, mac := range slices.Sorted(maps.Keys(c.devices)) {
		if d := c.devices[mac]; d.stored {
			c.loadWanted(d)
		}
	}
	return true, nil
}

// Healthy returns once the controller is free to work. If it is stuck, so is
// the caller, which is what the watchdog looks for.
func (c *Controller) Healthy() {
	c.mu.Lock()
	defer c.mu.Unlock()
}

// locatePending reports whether a start or stop has not taken effect yet.
func (c *Controller) locatePending(d *device) bool {
	l, now := d.locate, c.cfg.Now()
	return !l.startBy.IsZero() && !now.After(l.startBy) ||
		!l.until.IsZero() && l.locating != now.Before(l.until)
}
