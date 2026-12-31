// Package controller tracks switches and decides what to answer each inform.
// The adoption sequence is spec 6.2, steps 1 to 5.
package controller

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"net"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"

	"unifi-unplugged/daemon/internal/desired"
	"unifi-unplugged/daemon/internal/firmware"
	"unifi-unplugged/daemon/internal/snapshot"
	"unifi-unplugged/daemon/internal/store"
	"unifi-unplugged/daemon/internal/vlans"
	"unifi-unplugged/daemon/internal/wire"
)

const (
	noopInterval = 10 * time.Second
	// onlineFor covers two missed check-ins at the factory rate of 30 seconds.
	// An adopted switch checks in every 10, so applyWithin is enough for it.
	onlineFor = 90 * time.Second
	// maxSends is how often a config is sent before giving up (spec 6.3).
	maxSends = 3
	// maxStrangers bounds the memory unadopted MACs can use.
	maxStrangers = 64
	// adoptingCfgVersion goes with the new key. It must never equal a real
	// config version, or the switch would look in sync before it had one.
	adoptingCfgVersion = "0123456789abcdef"
)

// State is where a switch is in its life with this controller.
type State string

const (
	Waiting      State = "waiting"      // factory state, nobody has adopted it
	Adopting     State = "adopting"     // key made, switch has not used it yet
	Provisioning State = "provisioning" // on its own key, config not confirmed
	Sending      State = "sending"      // a config is on its way, or about to be
	InSync       State = "in sync"      // reports the config we sent
	Failed       State = "failed"       // did not confirm its config
	OtherKey     State = "other key"    // uses a key we do not have
)

var (
	ErrUnknown   = errors.New("switch not seen")
	ErrModel     = errors.New("model not supported")
	ErrAdopted   = errors.New("already adopted")
	ErrOtherKey  = errors.New("managed by another controller. Factory reset first.")
	ErrNoRecords = errors.New("not adopted here, nothing to forget")
)

// Config is what a Controller needs from outside.
type Config struct {
	Store     store.Store
	Desired   desired.Store
	Snapshots snapshot.Store
	InformURL string // given to switches
	RouterMAC string // on the switches' network; empty if not known
	Log       *slog.Logger
	Now       func() time.Time // for tests; nil means time.Now
	// OnInform, if set, gets every decoded inform, with the keys taken out. It
	// must not call the Controller.
	OnInform func(mac string, payload []byte)

	// The rest is for the web pages, and may be left out.
	VLANs      VLANs // nil means VLANs are not checked
	Names      Names
	Clock      Clock  // nil means the time is right
	RouterName string // shown for the port that leads to it
	RTC        bool   // the router has a clock that runs while it is off
	LogLevel   *slog.LevelVar
	Setup      Setup
	GL         bool // on GL.iNet firmware
	Firmware   *firmware.Library
}

type device struct {
	store.Device
	stored   bool // has a record on disk: adopted, or part-way
	reset    bool // has a record but came back on the default key
	greeted  bool // its first factory check-in is in the log
	otherKey bool
	name     string // empty means the default one

	seen     bool // has checked in since the daemon started
	lastSeen time.Time
	inSync   bool
	sends    int  // times the config was sent without being confirmed
	failed   bool // gave up sending

	want    *desired.Config // the saved config; nil means none yet
	wantErr error           // why the saved config cannot be used

	pending    *pendingChange
	change     Change // of the last apply since the daemon started
	changeNote string
	ledOnly    bool // that change was of the LED alone

	ports      []portReport // as last reported under its own key
	portsStale bool         // they are from before the last config was sent
	locate     locateState
	neighbours []neighbour
	uptime     int // seconds, at uptimeAt; -1 if not known
	uptimeAt   time.Time
	reboot     rebootState
	edits      *stagedEdits
	links      []linkChange
	wipe       wipeState
	wipeNote   string // why the last one failed
	upgrade    *upgradeState

	bench benchState
}

// Controller is safe for concurrent use.
type Controller struct {
	cfg  Config
	host string // host part of InformURL

	routerMAC string
	run       string // different each time

	mu          sync.Mutex
	clockWasSet bool
	queue       *upgradeQueue // nil unless all are being updated
	all         *allState
	devices     map[string]*device
}

// New loads the saved devices.
func New(cfg Config) (*Controller, error) {
	u, err := url.Parse(cfg.InformURL)
	if err != nil || u.Scheme != "http" || u.Hostname() == "" {
		return nil, fmt.Errorf("inform URL %q is not an http URL", cfg.InformURL)
	}
	if cfg.Now == nil {
		cfg.Now = time.Now
	}
	c := &Controller{cfg: cfg, host: u.Hostname(), run: randomHex(4), devices: map[string]*device{}}
	if cfg.RouterMAC != "" {
		if c.routerMAC, err = normMAC(cfg.RouterMAC); err != nil {
			return nil, fmt.Errorf("router MAC: %w", err)
		}
	}
	saved, err := cfg.Store.Load()
	if err != nil {
		return nil, err
	}
	for _, d := range saved {
		c.devices[d.MAC] = &device{Device: d, stored: true, uptime: -1}
		c.loadWanted(c.devices[d.MAC])
		c.resumeUpgrade(c.devices[d.MAC])
	}
	c.clockSet()
	return c, nil
}

func normMAC(s string) (string, error) {
	m, err := net.ParseMAC(s)
	if err != nil {
		return "", err
	}
	if len(m) != 6 {
		return "", fmt.Errorf("%q is not a 6-byte MAC", s)
	}
	return m.String(), nil
}

func randomHex(n int) string {
	b := make([]byte, n)
	rand.Read(b) // never fails: crypto/rand aborts the program instead
	return hex.EncodeToString(b)
}

// save writes every stored device. Call with mu held.
func (c *Controller) save() error {
	var out []store.Device
	for _, mac := range slices.Sorted(maps.Keys(c.devices)) {
		if d := c.devices[mac]; d.stored {
			out = append(out, d.Device)
		}
	}
	return c.cfg.Store.Save(out)
}

// saveChange edits a device's record and saves it, undoing the edit if the save
// fails, so memory never holds a key that is not on disk. Call with mu held.
func (c *Controller) saveChange(d *device, edit func()) error {
	before := *d
	edit()
	if err := c.save(); err != nil {
		*d = before
		return fmt.Errorf("saving devices: %w", err)
	}
	return nil
}

// startAdoption makes and saves a new key. The switch gets it on its next
// check-in. Call with mu held.
func (c *Controller) startAdoption(d *device) error {
	if err := d.supported(); err != nil {
		return err
	}
	if !d.stored {
		// Normally there is none. There can be if the keys were lost.
		c.loadWanted(d)
	}
	err := c.saveChange(d, func() {
		if d.stored && d.Adopted {
			// Kept until the switch uses the new key: whatever sent the
			// default-key inform might not have been the real switch.
			d.PrevKey = d.Key
		}
		d.stored, d.Adopted, d.reset = true, false, false
		d.Key, d.CfgVersion, d.CfgHash = randomHex(16), randomHex(8), ""
		d.inSync, d.failed, d.sends = false, false, 0
		d.bench, d.locate, d.ports = benchState{}, locateState{}, nil
		d.reboot, d.neighbours, d.uptime = rebootState{}, nil, -1
		d.wipe, d.wipeNote, d.upgrade, d.Device.Upgrade = wipeState{}, "", nil, nil
	})
	if err == nil {
		d.edits = nil
		if d.pending != nil {
			c.drop(d, "switch was factory reset")
		}
		c.cfg.Log.Info("adopting", "mac", d.MAC, "model", d.Model)
	}
	return err
}

type informBody struct {
	MAC        string `json:"mac"`
	Model      string `json:"model"`
	Version    string `json:"version"`
	IP         string `json:"ip"`
	CfgVersion string `json:"cfgversion"`
}

// sound is false for texts that no switch sends. They are kept and logged, and
// anyone on the network can send them, so they must not be long.
func (b informBody) sound() bool {
	for _, s := range []string{b.Model, b.Version, b.IP, b.CfgVersion} {
		if len(s) > 64 || strings.ContainsFunc(s, unicode.IsControl) {
			return false
		}
	}
	return true
}

// Inform handles one request. A nil reply means answer 404 with no body.
func (c *Controller) Inform(packet []byte) []byte {
	hw, err := wire.PeekMAC(packet)
	if err != nil {
		c.cfg.Log.Debug("ignored a request", "err", err)
		return nil
	}
	mac := hw.String()

	c.mu.Lock()
	defer c.mu.Unlock()
	d, known := c.devices[mac]
	if !known {
		if !c.makeRoom() {
			c.cfg.Log.Debug("too many unadopted devices, ignored one", "mac", mac)
			return nil
		}
		d = &device{Device: store.Device{MAC: mac}, uptime: -1}
	}

	msg, err := wire.Open(packet, d.Key, d.PrevKey, wire.DefaultKey)
	if errors.Is(err, wire.ErrNoKey) && !d.stored {
		if !known || !d.otherKey {
			c.cfg.Log.Info("switch uses a key we do not have", "mac", mac)
		}
		d.otherKey, d.seen, d.lastSeen = true, true, c.cfg.Now()
		c.devices[mac] = d
		return nil
	}
	if err != nil {
		c.cfg.Log.Debug("could not open an inform", "mac", mac, "err", err)
		return nil
	}
	var b informBody
	if err := json.Unmarshal(msg.Payload, &b); err != nil {
		c.cfg.Log.Debug("could not read an inform", "mac", mac, "err", err)
		return nil
	}
	if m, err := normMAC(b.MAC); err != nil || m != mac {
		c.cfg.Log.Debug("inform names a different MAC", "mac", mac)
		return nil
	}
	if !b.sound() {
		c.cfg.Log.Debug("inform holds texts that no switch sends", "mac", mac)
		return nil
	}

	c.devices[mac] = d
	d.seen, d.lastSeen, d.otherKey = true, c.cfg.Now(), false
	if c.cfg.OnInform != nil {
		c.cfg.OnInform(mac, withoutKeys(d, msg.Payload))
	}
	var reply map[string]any
	if msg.Key == wire.DefaultKey {
		reply = c.onDefaultKey(d, b, c.readExtras(mac, msg.Payload))
	} else {
		reply = c.onOwnKey(d, b, c.readExtras(mac, msg.Payload), msg.Key)
	}
	if reply == nil {
		return nil
	}
	reply["server_time_in_utc"] = strconv.FormatInt(c.cfg.Now().UnixMilli(), 10)
	payload, err := json.Marshal(reply)
	if err != nil {
		c.cfg.Log.Error("building a reply", "err", err)
		return nil
	}
	out, err := wire.Seal(hw, payload, msg.Key, msg.GCM)
	if err != nil {
		c.cfg.Log.Error("building a reply", "err", err)
		return nil
	}
	return out
}

// makeRoom reports whether another unadopted device may be tracked, dropping
// one that has gone quiet if needed. Call with mu held.
func (c *Controller) makeRoom() bool {
	n, oldest := 0, (*device)(nil)
	for _, d := range c.devices {
		if d.stored {
			continue
		}
		n++
		if oldest == nil || d.lastSeen.Before(oldest.lastSeen) {
			oldest = d
		}
	}
	if n < maxStrangers {
		return true
	}
	if c.online(oldest) {
		return false
	}
	delete(c.devices, oldest.MAC)
	return true
}

// onDefaultKey answers a switch in factory state, or anyone who says that they are
// that switch: the key is public. So nothing here may end or change what is under
// way for a switch we have adopted, or what is saved about it.
func (c *Controller) onDefaultKey(d *device, b informBody, x informExtras) map[string]any {
	if !d.stored && !d.greeted {
		d.greeted = true
		c.cfg.Log.Info("factory switch checked in", "mac", d.MAC, "model", b.Model, "firmware", b.Version, "ip", b.IP)
	}
	if d.stored && !d.wipe.sent.IsZero() {
		c.wiped(d)
	}
	if d.stored && d.Adopted && !d.reset {
		c.cfg.Log.Info("adopted switch is back in factory state", "mac", d.MAC)
		d.reset, d.inSync = true, false
	}
	if !d.stored || d.reset {
		if d.Model == "" && !d.stored {
			c.loadWanted(d) // so that the page can say it has saved settings
		}
		if !d.stored {
			d.Model, d.Firmware, d.LastIP = b.Model, b.Version, b.IP
		}
		if len(x.Ports) > 0 {
			d.MgmtPort = c.managementPort(x.Ports, d.MgmtPort)
		}
		return nil
	}
	return map[string]any{
		"_type":      "setparam",
		"cfgversion": adoptingCfgVersion,
		"mgmt_cfg":   d.driver().MgmtConfig(adoptingCfgVersion, c.cfg.InformURL, d.Key, d.current().LED),
	}
}

func (c *Controller) onOwnKey(d *device, b informBody, x informExtras, key string) map[string]any {
	d.reset = false
	c.upgradeReport(d, b.Version, x.Uptime)
	c.readUptime(d, x.Uptime)
	c.readPorts(d, x)
	c.locateReport(d, x.Locating)
	if d.Adopted {
		c.takePending(d)
		if m := c.wipeReply(d); m != nil {
			return m
		}
		c.nextUpgrade()
		if m := c.upgradeReply(d); m != nil {
			return m
		}
	}

	hash, build := "", d.canBuild()
	if build {
		hash = c.configHash(d)
	}
	newConfig := build && hash != d.CfgHash
	if newConfig || !d.Adopted || d.Firmware != b.Version || d.LastIP != b.IP || d.Model != b.Model {
		first := !d.Adopted
		if err := c.saveChange(d, func() {
			// Using the previous key means the re-adoption was a false alarm.
			d.Key, d.PrevKey, d.Adopted = key, "", true
			d.Model, d.Firmware, d.LastIP = b.Model, b.Version, b.IP
			if newConfig {
				d.CfgVersion, d.CfgHash = randomHex(8), hash
				d.inSync, d.failed, d.sends = false, false, 0
				d.bench.renew()
			}
		}); err != nil {
			c.cfg.Log.Error("recording a check-in", "mac", d.MAC, "err", err)
			if first || newConfig || key != d.Key {
				return nil // both keys stay valid, so the next check-in tries again
			}
			d.Model, d.Firmware, d.LastIP = b.Model, b.Version, b.IP // the rest works without a file
		}
		if first {
			c.cfg.Log.Info("switch is using its own key", "mac", d.MAC)
		}
	}

	c.benchUndoIfDue(d)
	want := d.wantVersion()
	if b.CfgVersion == want && build {
		if !d.inSync {
			c.cfg.Log.Info("adopted and in sync", "mac", d.MAC, "cfgversion", want)
		}
		d.inSync, d.sends, d.failed = true, 0, false
		if d.change == ChangeSent || d.change == ChangeFailed {
			d.change, d.changeNote = ChangeApplied, ""
		}
		return c.idleReply(d)
	}
	d.inSync = false
	if !build {
		return c.idleReply(d)
	}
	if d.sends >= maxSends {
		if !d.failed {
			c.cfg.Log.Warn("switch did not confirm its config", "mac", d.MAC, "reported", b.CfgVersion, "want", want)
		}
		d.failed = true
		if d.change == ChangeSent {
			d.change, d.changeNote = ChangeFailed, "switch did not confirm last change. Apply again to retry."
		}
		return c.idleReply(d)
	}
	d.sends++
	d.portsStale = true
	c.cfg.Log.Info("sending config", "mac", d.MAC, "cfgversion", want, "attempt", d.sends)
	c.benchSent(d)
	system, mgmt := d.benchConfigText(c.configText(d, want))
	return map[string]any{
		"_type":      "setparam",
		"cfgversion": want,
		"system_cfg": system,
		"mgmt_cfg":   mgmt,
	}
}

// Adopt adopts a waiting switch on its next check-in. On a failed switch it
// sends the config again.
func (c *Controller) Adopt(mac string) error {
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
	return c.startAdoption(d)
}

// canAdopt returns the switch if it is waiting to be adopted, or nil if there is
// nothing more to do. Call with mu held.
func (c *Controller) canAdopt(mac string) (*device, error) {
	d := c.devices[mac]
	switch {
	case d == nil:
		return nil, ErrUnknown
	case d.otherKey:
		return nil, ErrOtherKey
	case d.failed && !d.reset:
		d.failed, d.sends = false, 0
		return nil, nil
	case d.stored && !d.reset:
		if d.Adopted {
			return nil, ErrAdopted
		}
		return nil, nil // already under way
	}
	if err := d.supported(); err != nil {
		return nil, err
	}
	return d, nil
}

// Forget resets a switch to factory state and drops its key, config and
// snapshots, as UniFi's own Forget does. One that is offline cannot be reset:
// with force, everything is dropped at once all the same, and then it cannot be
// managed again until its button is pressed.
func (c *Controller) Forget(mac string, force bool) error {
	mac, err := normMAC(mac)
	if err != nil {
		return err
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	d := c.devices[mac]
	if d != nil && c.upgrading(d) {
		return ErrUpgrading // it may be offline for that reason
	}
	if d != nil && d.stored && !d.reset && (!force || d.Adopted && c.reachable(d)) {
		if d, err = c.ready(mac); err != nil {
			return err
		}
		if c.upgradingBehind(d) {
			return ErrUpgradeBehind
		}
		c.dropLate(d)
		if d.pending != nil {
			c.drop(d, "switch being forgotten")
		}
		c.startWipe(d, applyWithin, true)
		return nil
	}
	if !slices.ContainsFunc(c.saved(), func(s SavedSwitch) bool { return s.MAC == mac }) {
		return ErrNoRecords
	}
	return c.forgetNow(mac)
}

// forgetNow drops everything about a switch without telling it. Call with mu
// held.
func (c *Controller) forgetNow(mac string) error {
	// The key goes first. A key without settings would have us send the switch a
	// default config when it comes back. Settings without a key are listed as saved,
	// and can be forgotten again.
	if d := c.devices[mac]; d != nil {
		delete(c.devices, mac)
		if err := c.save(); err != nil {
			c.devices[mac] = d
			return fmt.Errorf("saving devices: %w", err)
		}
	}
	if err := c.deleteSaved(mac); err != nil {
		return err
	}
	c.cfg.Log.Info("forgot switch", "mac", mac)
	return nil
}

// deleteSaved deletes the settings and snapshots of a switch.
func (c *Controller) deleteSaved(mac string) error {
	if err := errors.Join(c.cfg.Snapshots.Delete(mac), c.cfg.Desired.Delete(mac)); err != nil {
		return fmt.Errorf("deleting config: %w", err)
	}
	return nil
}

// online must agree with reachable for an adopted switch, or the pages would
// call it online and say in the same breath that it is offline.
func (c *Controller) online(d *device) bool {
	if d.Adopted && !d.reset && d.bench.interval == 0 {
		return c.reachable(d)
	}
	return d.seen && c.cfg.Now().Sub(d.lastSeen) < onlineFor
}

// Knows reports whether a MAC has a record or has checked in, so Path B is
// not tried on it.
func (c *Controller) Knows(mac string) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.devices[mac] != nil
}

// Status is one switch as shown to the user. It never holds a key.
type Status struct {
	MAC      string `json:"mac"`
	Model    string `json:"model"`
	Firmware string `json:"firmware"`
	IP       string `json:"ip"`
	State    State  `json:"state"`
	Online   bool   `json:"online"`
	// SecondsAgo is the time since the last check-in, or -1 if there has
	// been none since the daemon started.
	SecondsAgo int `json:"seconds_ago"`

	Locating bool `json:"locating"`
	// MgmtPort is the port that leads to the router, 0 before adoption.
	MgmtPort int `json:"mgmt_port,omitempty"`
	// Change is how far the last apply got, empty if there has been none
	// since the daemon started.
	Change   Change   `json:"change,omitempty"`
	Warnings []string `json:"warnings,omitempty"`

	Name     string `json:"name"`
	Adopted  bool   `json:"adopted"`             // or on the way to it
	HasSaved bool   `json:"has_saved,omitempty"` // waiting, and would get its old settings back
	LED      bool   `json:"led"`
	// LEDPending is set until the switch has taken a change of its LED.
	LEDPending bool `json:"led_pending,omitempty"`
	Uptime     int  `json:"uptime"` // seconds, or -1
	Rebooting  bool `json:"rebooting,omitempty"`
	// Resetting is set from when a factory reset is asked for until it is back.
	Resetting bool `json:"resetting,omitempty"`
	// Upgrade is the last firmware upgrade since the daemon started.
	Upgrade *Upgrade `json:"upgrade,omitempty"`
	// LocatePending is set until the switch has started or stopped flashing.
	LocatePending bool `json:"locate_pending,omitempty"`
	Staged        int  `json:"staged"` // how many changes are not applied
	Devices       int  `json:"devices"`
	// Lost are switches that Revert may bring back.
	Lost  []Lost       `json:"lost,omitempty"`
	Ports []PortStatus `json:"ports,omitempty"`
}

// Status lists the switches in MAC order. One that is not adopted and has gone
// quiet is left out, as nothing can be done with it here. If it has saved config,
// the Settings page lists that.
func (c *Controller) Status() []Status {
	c.mu.Lock()
	defer c.mu.Unlock()
	out := []Status{}
	for _, mac := range slices.Sorted(maps.Keys(c.devices)) {
		s := c.status(c.devices[mac])
		if !s.Adopted && !s.Online && !s.Resetting {
			continue
		}
		for i := range s.Ports {
			s.Ports[i].Connected.Devices = nil // names are only looked up for a View
		}
		out = append(out, s)
	}
	return out
}

// status describes one switch. Call with mu held.
func (c *Controller) status(d *device) Status {
	c.dropLate(d)
	c.checkWipe(d)
	c.checkUpgrade(d)
	s := Status{MAC: d.MAC, Model: d.Model, Firmware: d.Firmware, IP: d.LastIP, Online: c.online(d), SecondsAgo: -1,
		Locating: d.locate.locating, Change: d.change, Warnings: c.warnings(d),
		Name: d.title(), LED: d.current().LED, Uptime: -1, Rebooting: c.rebooting(d), Resetting: c.wiping(d), LocatePending: c.locatePending(d), Upgrade: d.upgrade.view()}
	if d.seen {
		s.SecondsAgo = int(c.cfg.Now().Sub(d.lastSeen).Seconds())
	}
	if d.uptime >= 0 && s.Online {
		s.Uptime = d.uptime + int(c.cfg.Now().Sub(d.uptimeAt).Seconds())
	}
	if d.ledOnly {
		s.LEDPending = d.change == ChangeWaiting || d.change == ChangeSent
		if p := d.pending; p != nil {
			s.LED = p.config.LED
		}
		s.Change = "" // not one the user has to follow
	}
	if d.stored && !d.reset {
		s.Adopted, s.MgmtPort = true, d.mgmtPort()
		s.Ports, s.Lost = c.portStatus(d, nil), c.lost(d)
		for _, p := range s.Ports {
			if p.Connected.Kind == Devices {
				s.Devices += p.Connected.Count
			}
		}
		if d.edits != nil {
			s.Staged = len(changes(d.current(), d.staged(), vlans.Table{}))
		}
	} else {
		s.HasSaved = d.want != nil
	}
	switch {
	case d.otherKey:
		s.State = OtherKey
	case !d.stored || d.reset:
		s.State = Waiting
	case !d.Adopted:
		s.State = Adopting
	case d.pending != nil:
		s.State = Sending
	case d.failed:
		s.State = Failed
	case d.inSync:
		s.State = InSync
	case d.sends > 0 && c.reachable(d):
		s.State = Sending
	default:
		s.State = Provisioning
	}
	return s
}
