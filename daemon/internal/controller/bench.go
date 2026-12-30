package controller

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"strings"
	"time"
	"unicode"

	"unifi-unplugged/daemon/internal/flexmini"
)

// Everything in this file is for bench tests on a real switch (docs/p2-scope.md).
// The control socket only offers it when the daemon is started with -bench.
//
// None of it is saved. After a restart the daemon no longer recognises the
// config version the switch reports, so it sends the normal config again.

const (
	maxBenchLines    = 100
	maxBenchUndo     = time.Hour
	maxBenchInterval = 60 * time.Second // well inside onlineFor
)

var (
	ErrNotAdopted = errors.New("switch not adopted")
	ErrCmdWaiting = errors.New("another command is still waiting to be sent")
)

// Settings are extra config lines, each key=value. A line replaces the normal
// one with the same key.
type Settings struct {
	System []string `json:"system,omitempty"` // system_cfg
	Mgmt   []string `json:"mgmt,omitempty"`   // mgmt_cfg
}

// BenchChange is one trial config. Its Settings replace those of the trial
// before; none at all means the normal config.
type BenchChange struct {
	Settings
	// UndoSeconds, if not 0, is how long after sending the trial to go back.
	UndoSeconds int `json:"undo_seconds,omitempty"`
	// UndoSystem is sent with the undo, for settings that leaving a line out
	// might not reset.
	UndoSystem []string `json:"undo_system,omitempty"`
}

// benchState is the bench side of one device. The zero value changes nothing.
type benchState struct {
	Settings
	version  string        // config version for Settings; "" means the saved one
	undoTo   *Settings     // set while an undo is due
	undoWait time.Duration // how long after the first send
	undoAt   time.Time     // zero until the first send
	command  map[string]any
	interval time.Duration // 0 means noopInterval
}

var (
	// An allowlist, because most other lines can cut the switch off.
	benchSystemKey = regexp.MustCompile(`^switch\.(port\.[2-5]|vlan)\.[a-z0-9_.]+$`)
	port1Key       = regexp.MustCompile(`\.port\.0*1(\.|$)`)
	vlanIDKey      = regexp.MustCompile(`^switch\.vlan\.[^.]+\.id$`)
	number1        = regexp.MustCompile(`^\s*0*1\s*$`)
)

func splitLine(line string) (key, value string, err error) {
	key, value, ok := strings.Cut(line, "=")
	if !ok || key == "" || len(line) > 200 {
		return "", "", fmt.Errorf("%q is not a key=value line", line)
	}
	for _, r := range line {
		// A line break would smuggle in a second line. Names may have accents, to
		// find out what the switch makes of them.
		if (r < ' ' || r > '~') && !(strings.HasSuffix(key, ".name") && unicode.IsPrint(r)) {
			return "", "", fmt.Errorf("%q has a character that is not allowed", line)
		}
	}
	return key, value, nil
}

func checkSystem(lines []string) error {
	if len(lines) > maxBenchLines {
		return fmt.Errorf("more than %d lines", maxBenchLines)
	}
	for _, l := range lines {
		k, v, err := splitLine(l)
		switch {
		case err != nil:
			return err
		case port1Key.MatchString(k):
			return fmt.Errorf("refused %q: port 1 is the switch's link to the router", l)
		case !benchSystemKey.MatchString(k):
			return fmt.Errorf("refused %q: only switch.port.2 to switch.port.5 and switch.vlan lines are allowed", l)
		case strings.HasSuffix(k, ".mirror_port") && number1.MatchString(v):
			return fmt.Errorf("refused %q: mirroring must not involve port 1", l)
		case vlanIDKey.MatchString(k) && number1.MatchString(v):
			return fmt.Errorf("refused %q: the switch is managed on VLAN 1", l)
		}
	}
	return nil
}

func checkMgmt(lines []string) error {
	for _, l := range lines {
		k, v, err := splitLine(l)
		if err != nil {
			return err
		}
		switch k {
		case "led_enabled":
		case "inform_url":
			if err := checkInformURL(v); err != nil {
				return err
			}
		default:
			return fmt.Errorf("refused %q: only led_enabled and inform_url are allowed in mgmt_cfg", l)
		}
	}
	return nil
}

func checkInformURL(s string) error {
	u, err := url.Parse(s)
	if err != nil || u.Scheme != "http" || u.Hostname() == "" || u.Path != "/inform" {
		return fmt.Errorf("%q is not of the form http://host:port/inform", s)
	}
	return nil
}

// adopted finds an adopted switch. Call with mu held.
func (c *Controller) adopted(mac string) (*device, error) {
	mac, err := normMAC(mac)
	if err != nil {
		return nil, err
	}
	d := c.devices[mac]
	switch {
	case d == nil:
		return nil, ErrUnknown
	case !d.stored || !d.Adopted || d.reset:
		return nil, ErrNotAdopted
	case c.wiping(d):
		return nil, ErrResetting
	}
	return d, nil
}

// stored finds a switch with a record, even if it is not usable just now.
// Call with mu held.
func (c *Controller) stored(mac string) (*device, error) {
	mac, err := normMAC(mac)
	if err != nil {
		return nil, err
	}
	d := c.devices[mac]
	if d == nil || !d.stored {
		return nil, ErrNotAdopted
	}
	return d, nil
}

// BenchConfig sends a trial config at the next check-in. It returns the lines
// that an undo would leave out rather than set to something.
func (c *Controller) BenchConfig(mac string, ch BenchChange) (leftOut []string, err error) {
	for _, err := range []error{checkSystem(ch.System), checkSystem(ch.UndoSystem), checkMgmt(ch.Mgmt)} {
		if err != nil {
			return nil, err
		}
	}
	if ch.UndoSeconds < 0 || ch.UndoSeconds > int(maxBenchUndo.Seconds()) {
		return nil, fmt.Errorf("the undo must be within %s", maxBenchUndo)
	}
	if ch.UndoSeconds == 0 && len(ch.UndoSystem) > 0 {
		return nil, errors.New("undo lines need an undo time")
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	d, err := c.adopted(mac)
	if err != nil {
		return nil, err
	}

	back := d.bench.Settings
	if d.bench.undoTo != nil {
		// The trial being replaced was never meant to stay.
		back = *d.bench.undoTo
	}
	d.bench.undoTo, d.bench.undoWait, d.bench.undoAt = nil, 0, time.Time{}
	if ch.UndoSeconds > 0 {
		back.System = mergeLines(back.System, ch.UndoSystem)
		d.bench.undoTo, d.bench.undoWait = &back, time.Duration(ch.UndoSeconds)*time.Second
		kept := lineKeys(back.System)
		for _, l := range ch.System {
			if k, _, _ := strings.Cut(l, "="); !kept[k] {
				leftOut = append(leftOut, l)
			}
		}
	}
	d.useBench(ch.Settings)
	c.cfg.Log.Info("bench config waiting", "mac", d.MAC, "cfgversion", d.bench.version,
		"system", ch.System, "mgmt", ch.Mgmt, "undo", d.bench.undoWait)
	return leftOut, nil
}

func lineKeys(lines []string) map[string]bool {
	m := map[string]bool{}
	for _, l := range lines {
		k, _, _ := strings.Cut(l, "=")
		m[k] = true
	}
	return m
}

// mergeLines returns base with over's lines added, over winning.
func mergeLines(base, over []string) []string {
	replaced, out := lineKeys(over), []string{}
	for _, l := range base {
		if k, _, _ := strings.Cut(l, "="); !replaced[k] {
			out = append(out, l)
		}
	}
	return append(out, over...)
}

// useBench makes s the wanted config, under a new version.
func (d *device) useBench(s Settings) {
	d.bench.Settings, d.bench.version = s, randomHex(8)
	d.inSync, d.failed, d.sends = false, false, 0
}

// renew gives the trial a new version, as the config beneath it has changed.
func (b *benchState) renew() {
	if len(b.System) == 0 && len(b.Mgmt) == 0 && b.undoTo == nil {
		b.version = "" // no trial: back to the saved version
	} else if b.version != "" {
		b.version = randomHex(8)
	}
}

// wantVersion is the config version the switch should report.
func (d *device) wantVersion() string {
	if d.bench.version != "" {
		return d.bench.version
	}
	return d.CfgVersion
}

// benchUndoIfDue goes back once a trial's time is up. It runs at a check-in,
// so it can be late by one interval. Call with mu held.
func (c *Controller) benchUndoIfDue(d *device) {
	if d.bench.undoTo == nil || d.bench.undoAt.IsZero() || c.cfg.Now().Before(d.bench.undoAt) {
		return
	}
	back := *d.bench.undoTo
	d.bench.undoTo, d.bench.undoWait, d.bench.undoAt = nil, 0, time.Time{}
	d.useBench(back)
	c.cfg.Log.Info("bench undo", "mac", d.MAC, "cfgversion", d.bench.version, "system", back.System, "mgmt", back.Mgmt)
}

// benchSent starts the undo clock. Call with mu held.
func (c *Controller) benchSent(d *device) {
	if d.bench.undoTo != nil && d.bench.undoAt.IsZero() {
		d.bench.undoAt = c.cfg.Now().Add(d.bench.undoWait)
	}
}

// benchConfigText applies the trial lines to the normal config.
func (d *device) benchConfigText(system, mgmt string) (string, string) {
	return flexmini.Override(system, d.bench.System), flexmini.Override(mgmt, d.bench.Mgmt)
}

// BenchCommand sends one raw reply at the first check-in that finds the
// switch in sync (or given up on).
func (c *Controller) BenchCommand(mac string, raw json.RawMessage) error {
	var m map[string]any
	if err := json.Unmarshal(raw, &m); err != nil || m == nil {
		return errors.New("the command is not a JSON object")
	}
	typ, _ := m["_type"].(string)
	cmd, _ := m["cmd"].(string)
	for k, v := range m {
		if strings.Contains(strings.ToLower(k), "key") {
			return fmt.Errorf("refused: %q could change the switch's key", k)
		}
		if s, ok := v.(string); ok && (strings.EqualFold(k, "_type") || strings.EqualFold(k, "cmd")) &&
			strings.Contains(strings.ToLower(s), "upgrade") {
			return errors.New("refused: firmware upgrades are not part of the bench tests")
		}
	}
	switch typ {
	case "cmd":
		if cmd == "" {
			return errors.New(`a "cmd" reply needs a "cmd" field`)
		}
	case "reboot", "setdefault":
	default:
		return fmt.Errorf("refused: _type %q is not cmd, reboot or setdefault (config goes through bench config)", typ)
	}
	if uri, ok := m["uri"]; ok {
		s, _ := uri.(string)
		if err := checkInformURL(s); err != nil {
			return err
		}
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	d, err := c.adopted(mac)
	if err != nil {
		return err
	}
	if d.bench.command != nil {
		return ErrCmdWaiting
	}
	d.bench.command = m
	return nil
}

// BenchInterval sets the check-in interval asked of one switch. 0 goes back
// to the normal one.
func (c *Controller) BenchInterval(mac string, seconds int) error {
	if seconds < 0 || seconds > int(maxBenchInterval.Seconds()) {
		return fmt.Errorf("the interval must be 1 to %d seconds, or 0 for the normal one", int(maxBenchInterval.Seconds()))
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	d, err := c.adopted(mac)
	if err != nil {
		return err
	}
	d.bench.interval = time.Duration(seconds) * time.Second
	c.cfg.Log.Info("bench interval", "mac", d.MAC, "interval", d.bench.interval)
	return nil
}

// idleReply is what a switch gets when there is no config to send.
func (c *Controller) idleReply(d *device) map[string]any {
	if m := d.bench.command; m != nil {
		d.bench.command = nil
		c.cfg.Log.Info("bench command sent", "mac", d.MAC, "command", m)
		return m
	}
	if m := c.rebootReply(d); m != nil {
		return m
	}
	if m := c.locateReply(d); m != nil {
		return m
	}
	every := noopInterval
	if d.bench.interval > 0 {
		every = d.bench.interval
	}
	return map[string]any{"_type": "noop", "interval": int(every.Seconds())}
}

// withoutKeys blanks a device's own keys, in case the switch reports them.
func withoutKeys(d *device, payload []byte) []byte {
	s := string(payload)
	for _, k := range []string{d.Key, d.PrevKey} {
		if k != "" {
			s = strings.NewReplacer(k, "<redacted>", strings.ToUpper(k), "<redacted>").Replace(s)
		}
	}
	return []byte(s)
}
