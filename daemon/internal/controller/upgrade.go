package controller

import (
	"bytes"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"time"

	"unifi-unplugged/daemon/internal/firmware"
	"unifi-unplugged/daemon/internal/snapshot"
	"unifi-unplugged/daemon/internal/store"
)

const (
	// fetchWithin is how long a switch may take to come for its file.
	fetchWithin = 3 * time.Minute
	// upgradeFor is how long the whole upgrade may take (spec 6.4.1).
	upgradeFor = 10 * time.Minute
	// settledFor is how long a switch must have been up before an upgrade.
	settledFor = 60

	firmwarePath = "/fw/"
)

var (
	ErrUpgrading     = errors.New("firmware upgrade in progress")
	ErrUpgradeBehind = errors.New("firmware upgrade in progress on a switch behind this one")
	ErrOtherFirst    = errors.New("another switch is being upgraded. One at a time.")
	ErrJustStarted   = errors.New("switch has just started. Retry in 1 min.")
	ErrNotSettled    = errors.New("switch has not confirmed its config yet")
	ErrInUse         = errors.New("firmware in use by an upgrade")
	errNoFirmware    = errors.New("firmware upgrades not available here")
)

// Step is how far an upgrade has got.
type Step string

const (
	UpgradeWaiting Step = "waiting" // for the next check-in
	UpgradeSent    Step = "sent"    // told, but it has not fetched the file
	UpgradeFetched Step = "fetched" // it has the file, and should restart
	UpgradeDone    Step = "done"
	UpgradeFailed  Step = "failed"
)

// Upgrade is an upgrade as shown to the user. Going back to an older version
// counts as one too.
type Upgrade struct {
	Version string `json:"version"`
	From    string `json:"from"`
	Step    Step   `json:"step"`
	Error   string `json:"error,omitempty"`
}

// upgradeState is what is known of an upgrade. A real Flex Mini fetches its file
// twice: first the running firmware, then, it seems, the loader that writes it. So
// the file is offered until the switch has checked in again, however long that
// takes, and also after a restart of the daemon (store.Upgrade).
type upgradeState struct {
	release firmware.Release
	image   []byte // while it is offered
	from    string
	step    Step
	err     string
	by      time.Time
	sent    time.Time
	uptime  int // when it was sent
	served  int // bytes
}

func (u *upgradeState) view() *Upgrade {
	if u == nil {
		return nil
	}
	return &Upgrade{u.release.Version, u.from, u.step, u.err}
}

func (u *upgradeState) active() bool {
	return u != nil && (u.step == UpgradeWaiting || u.step == UpgradeSent || u.step == UpgradeFetched)
}

// upgrading reports whether one is under way. Call with mu held.
func (c *Controller) upgrading(d *device) bool {
	c.checkUpgrade(d)
	return d.upgrade.active()
}

// upgradingBehind reports whether the upgrade of another switch depends on this
// one staying up: it fetches its file through it. Call with mu held.
func (c *Controller) upgradingBehind(d *device) bool {
	return slices.ContainsFunc(c.others(d), func(o *device) bool { return d.seesBelow(o.MAC) && c.upgrading(o) })
}

func (c *Controller) anyUpgrading() bool {
	for _, d := range c.devices {
		if c.upgrading(d) {
			return true
		}
	}
	return false
}

// Upgrade installs a version that is on the router, at the next check-in. It
// may be older than the one the switch has, or the same.
func (c *Controller) Upgrade(mac, version string) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.queue != nil {
		return ErrOtherFirst
	}
	return c.beginUpgrade(mac, version)
}

func (c *Controller) beginUpgrade(mac, version string) error {
	d, err := c.ready(mac)
	if err != nil {
		return err
	}
	c.dropLate(d)
	up := d.uptime + int(c.cfg.Now().Sub(d.uptimeAt).Seconds())
	switch {
	case c.cfg.Firmware == nil:
		return errNoFirmware
	case d.pending != nil:
		return ErrBusy
	case c.anyUpgrading():
		return ErrOtherFirst
	case d.uptime >= 0 && up < settledFor || c.rebooting(d):
		return ErrJustStarted
	case !d.inSync:
		return ErrNotSettled
	}
	if err := d.supported(); err != nil {
		return err
	}
	r, b, err := c.cfg.Firmware.Read(d.Model, version)
	if err != nil {
		return err
	}
	d.upgrade = &upgradeState{release: r, image: b, from: d.Firmware, step: UpgradeWaiting, by: c.cfg.Now().Add(applyWithin)}
	c.cfg.Log.Info("firmware upgrade waiting for the next check-in", "mac", d.MAC, "version", version)
	return nil
}

func (c *Controller) upgradeEnded(d *device, why string) {
	u := d.upgrade
	u.step, u.err = UpgradeDone, why
	if u.sent.IsZero() {
		u.image = nil // the switch was never told
	}
	if why != "" {
		u.step = UpgradeFailed
		c.cfg.Log.Warn("firmware upgrade failed", "mac", d.MAC, "version", u.release.Version, "why", why)
		return
	}
	d.inSync = false // until it says which config it has now
	c.cfg.Log.Info("firmware upgraded", "mac", d.MAC, "from", u.from, "version", u.release.Version)
}

// withdraw stops offering the file: the switch is running, so its loader does not
// need it any more. Call with mu held.
func (c *Controller) withdraw(d *device) {
	d.upgrade.image = nil
	if d.Device.Upgrade == nil {
		return
	}
	if err := c.saveChange(d, func() { d.Device.Upgrade = nil }); err != nil {
		c.cfg.Log.Error("recording the end of an upgrade", "mac", d.MAC, "err", err)
	}
}

// resumeUpgrade carries on with an upgrade from before the daemon started.
func (c *Controller) resumeUpgrade(d *device) {
	p := d.Device.Upgrade
	if p == nil || c.cfg.Firmware == nil {
		return
	}
	r, b, err := c.cfg.Firmware.Read(d.Model, p.Version)
	d.upgrade = &upgradeState{release: r, image: b, from: p.From, step: UpgradeSent, sent: c.cfg.Now(), uptime: p.Uptime}
	d.upgrade.release.Version = p.Version
	if err != nil {
		c.upgradeEnded(d, err.Error())
		return
	}
	if p.GaveUp {
		d.upgrade.step, d.upgrade.err = UpgradeFailed, notBack // but its loader may still want the file
		return
	}
	c.cfg.Log.Info("carrying on with a firmware upgrade", "mac", d.MAC, "version", p.Version)
}

// checkUpgrade gives up on one that takes too long. Call with mu held.
func (c *Controller) checkUpgrade(d *device) {
	u, now := d.upgrade, c.cfg.Now()
	switch {
	case !u.active():
	case u.step == UpgradeWaiting:
		if now.After(u.by) {
			c.upgradeEnded(d, "no check-in from switch")
		}
	case u.step == UpgradeSent && now.Sub(u.sent) >= fetchWithin && u.served == 0 && c.reachable(d):
		c.upgradeEnded(d, "switch did not fetch the file")
	case now.Sub(u.sent) < upgradeFor:
	case c.reachable(d):
		c.upgradeEnded(d, "switch still on "+u.from)
	default:
		c.upgradeEnded(d, notBack)
		if d.Device.Upgrade != nil {
			// Or it would hold up everything again after each restart.
			given := *d.Device.Upgrade
			given.GaveUp = true
			if err := c.saveChange(d, func() { d.Device.Upgrade = &given }); err != nil {
				c.cfg.Log.Error("recording that an upgrade failed", "mac", d.MAC, "err", err)
			}
		}
	}
}

const notBack = "switch has not come back"

// upgradeReport takes in the version at a check-in. Call it before the uptime
// is taken in, and with mu held.
func (c *Controller) upgradeReport(d *device, version string, up *seconds) {
	c.checkUpgrade(d)
	u := d.upgrade
	if u == nil || u.sent.IsZero() || u.image == nil && u.step == UpgradeDone {
		return
	}
	// As in readUptime: a restart may be too quick to be seen as offline.
	restarted := up != nil && *up >= 0 && u.uptime >= 0 && int(*up) < u.uptime+int(c.cfg.Now().Sub(u.sent).Seconds())-5
	switch {
	case version == u.release.Version && (version != u.from || restarted && u.image != nil):
		c.upgradeEnded(d, "") // even if we had given up on it
	case u.active() && restarted:
		c.upgradeEnded(d, "switch restarted on "+version)
	}
	if !u.active() {
		c.withdraw(d)
	}
}

// upgradeReply is what to answer during an upgrade: the command, once, and then
// nothing that could disturb the switch. Call with mu held.
func (c *Controller) upgradeReply(d *device) map[string]any {
	u := d.upgrade
	if !c.upgrading(d) {
		return nil
	}
	if u.step != UpgradeWaiting {
		return map[string]any{"_type": "noop", "interval": int(noopInterval.Seconds())}
	}
	if d.want != nil && d.wantErr == nil {
		if err := c.cfg.Snapshots.Add(d.MAC, snapshot.Note{Reason: "before firmware upgrade", ClockUnset: !c.clockSet()}, d.current()); err != nil {
			c.upgradeEnded(d, "snapshot not saved: "+err.Error())
			return nil
		}
	}
	if err := c.saveChange(d, func() { d.Device.Upgrade = &store.Upgrade{Version: u.release.Version, From: u.from, Uptime: d.uptime} }); err != nil {
		c.upgradeEnded(d, err.Error())
		return nil
	}
	u.step, u.sent, u.uptime = UpgradeSent, c.cfg.Now(), d.uptime
	c.cfg.Log.Info("sending the firmware upgrade", "mac", d.MAC, "from", u.from, "version", u.release.Version)
	return map[string]any{
		"_type":   "upgrade",
		"version": u.release.Version,
		"md5sum":  u.release.MD5,
		"url":     strings.TrimSuffix(c.cfg.InformURL, "/inform") + u.path(d.Model),
	}
}

func (u *upgradeState) path(model string) string {
	return firmwarePath + model + "/" + u.release.Version + ".bin"
}

// ServeFirmware answers a request for the file of an upgrade that has not ended
// with the switch checking in. It reports false for any other.
func (c *Controller) ServeFirmware(w http.ResponseWriter, r *http.Request) bool {
	if !strings.HasPrefix(r.URL.Path, firmwarePath) || r.Method != http.MethodGet && r.Method != http.MethodHead {
		return false
	}
	c.mu.Lock()
	var mac string
	var u *upgradeState
	var image []byte
	for _, o := range c.devices {
		c.checkUpgrade(o)
		// One that is under way comes before one that failed.
		if o.upgrade != nil && o.upgrade.image != nil && o.upgrade.step != UpgradeWaiting && o.upgrade.path(o.Model) == r.URL.Path && (u == nil || !u.active()) {
			mac, u, image = o.MAC, o.upgrade, o.upgrade.image
		}
	}
	c.mu.Unlock()
	if u == nil {
		return false
	}
	c.cfg.Log.Info("the switch is fetching its firmware", "mac", mac, "from", r.RemoteAddr, "agent", fmt.Sprintf("%.64s", r.UserAgent()))
	http.NewResponseController(w).SetWriteDeadline(time.Now().Add(fetchWithin)) // it writes to flash as it reads
	w.Header().Set("Content-Type", "application/octet-stream")
	count := &countingWriter{ResponseWriter: w}
	http.ServeContent(count, r, "", time.Time{}, bytes.NewReader(image))

	c.mu.Lock()
	defer c.mu.Unlock()
	u.served += count.n
	if u.step == UpgradeSent && u.served >= u.release.Size {
		u.step = UpgradeFetched
		c.cfg.Log.Info("the switch has fetched its firmware", "mac", mac)
	}
	return true
}

type countingWriter struct {
	http.ResponseWriter
	n int
}

func (w *countingWriter) Write(b []byte) (int, error) {
	n, err := w.ResponseWriter.Write(b)
	w.n += n
	return n, err
}

// FirmwareView lists the versions there are.
func (c *Controller) FirmwareView() (firmware.View, error) {
	if c.cfg.Firmware == nil {
		return firmware.View{}, errNoFirmware
	}
	return c.cfg.Firmware.View(), nil
}

// CheckFirmware asks Ubiquiti for new versions.
func (c *Controller) CheckFirmware() error {
	if c.cfg.Firmware == nil {
		return errNoFirmware
	}
	return c.cfg.Firmware.Check()
}

// GetFirmware downloads a version to the router.
func (c *Controller) GetFirmware(model, version string) error {
	if c.cfg.Firmware == nil {
		return errNoFirmware
	}
	return c.cfg.Firmware.Download(model, version)
}

// UploadFirmware takes part of a file. The last one gives the version.
func (c *Controller) UploadFirmware(model string, offset int, part []byte, last bool) (string, error) {
	if c.cfg.Firmware == nil {
		return "", errNoFirmware
	}
	return c.cfg.Firmware.Upload(model, offset, part, last)
}

// DeleteFirmware takes a version off the router.
func (c *Controller) DeleteFirmware(model, version string) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.cfg.Firmware == nil {
		return errNoFirmware
	}
	for _, d := range c.devices {
		if d.Model == model && (c.upgrading(d) && d.upgrade.release.Version == version || c.queue != nil && c.queue.version[d.MAC] == version) {
			return ErrInUse
		}
	}
	return c.cfg.Firmware.Delete(model, version)
}
