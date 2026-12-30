// Package desired is the config someone wants a switch to have: its checks and
// where it is kept. How it is said to a switch is the driver's job (flexmini).
package desired

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"reflect"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"
)

const (
	// Ports is how many ports a Flex Mini has.
	Ports   = 5
	maxVLAN = 4094
	maxName = 32
)

// Mode is what a port carries (spec 6.7).
type Mode string

const (
	Access Mode = "access" // one VLAN, untagged
	Trunk  Mode = "trunk"  // VLAN 1 untagged, every other VLAN tagged
)

// Config is everything that can be set on one switch.
type Config struct {
	LED    bool    `json:"led"`
	Mirror *Mirror `json:"mirror,omitempty"`
	Ports  []Port  `json:"ports"` // all of them, in order
}

// Port is one port's settings.
type Port struct {
	Port int    `json:"port"` // 1 to Ports
	Name string `json:"name"`
	Mode Mode   `json:"mode"`
	VLAN int    `json:"vlan,omitempty"` // access ports only
	// Manual is a VLAN that was typed in although the router does not have it.
	// Without it, a VLAN the router lacks is one that has gone from there.
	Manual   bool `json:"manual,omitempty"`
	Enabled  bool `json:"enabled"`
	Isolated bool `json:"isolated"`
}

// Mirror copies the traffic of one port to another.
type Mirror struct {
	Source int `json:"source"` // the port being copied
	Dest   int `json:"dest"`   // the port that gets the copy
}

// Default is how a switch behaves with no port config at all.
func Default() Config {
	c := Config{LED: true}
	for n := 1; n <= Ports; n++ {
		c.Ports = append(c.Ports, Port{Port: n, Mode: Trunk, Enabled: true})
	}
	return c
}

// Equal reports whether two configs ask for the same thing.
func (c Config) Equal(o Config) bool { return reflect.DeepEqual(c, o) }

// Parse reads a config written as JSON. Leaving a setting out is an error, not
// "off": a missing "enabled" would otherwise turn the port off.
func Parse(b []byte) (Config, error) {
	var in struct {
		LED    *bool   `json:"led"`
		Mirror *Mirror `json:"mirror"`
		Ports  []struct {
			Port     int    `json:"port"`
			Name     string `json:"name"`
			Mode     Mode   `json:"mode"`
			VLAN     *int   `json:"vlan"`
			Manual   bool   `json:"manual"`
			Enabled  *bool  `json:"enabled"`
			Isolated bool   `json:"isolated"`
		} `json:"ports"`
	}
	d := json.NewDecoder(bytes.NewReader(b))
	d.DisallowUnknownFields() // a misspelt setting must not be dropped quietly
	if err := d.Decode(&in); err != nil {
		return Config{}, fmt.Errorf("cannot read config: %w", err)
	}
	if _, err := d.Token(); !errors.Is(err, io.EOF) {
		return Config{}, errors.New("cannot read config: extra data after end")
	}
	if in.LED == nil {
		return Config{}, errors.New(`"led" is missing`)
	}
	c := Config{LED: *in.LED, Mirror: in.Mirror}
	for _, p := range in.Ports {
		if p.Enabled == nil {
			return Config{}, fmt.Errorf(`port %d: "enabled" is missing`, p.Port)
		}
		out := Port{Port: p.Port, Name: p.Name, Mode: p.Mode, Manual: p.Manual, Enabled: *p.Enabled, Isolated: p.Isolated}
		if p.VLAN != nil {
			if out.VLAN = *p.VLAN; out.VLAN == 0 {
				return Config{}, fmt.Errorf("port %d: VLAN 0 is not between 1 and %d", p.Port, maxVLAN)
			}
		}
		c.Ports = append(c.Ports, out)
	}
	slices.SortStableFunc(c.Ports, func(a, b Port) int { return a.Port - b.Port })
	return c, c.Check()
}

// Check reports the first thing wrong with a config on any switch.
func (c Config) Check() error {
	if len(c.Ports) != Ports {
		return fmt.Errorf("config has %d ports, needs all of 1 to %d", len(c.Ports), Ports)
	}
	for i, p := range c.Ports {
		if p.Port != i+1 {
			return fmt.Errorf("ports 1 to %d must each appear once: found port %d in place of port %d", Ports, p.Port, i+1)
		}
		if err := p.check(); err != nil {
			return fmt.Errorf("port %d: %w", p.Port, err)
		}
	}
	if m := c.Mirror; m != nil {
		switch {
		case m.Source < 1 || m.Source > Ports || m.Dest < 1 || m.Dest > Ports:
			return fmt.Errorf("mirror: source and dest must be ports 1 to %d", Ports)
		case m.Source == m.Dest:
			return errors.New("mirror: source and dest must differ")
		}
	}
	return nil
}

func (p Port) check() error {
	switch p.Mode {
	case Access:
		if p.VLAN < 1 || p.VLAN > maxVLAN {
			return fmt.Errorf("access port needs VLAN from 1 to %d", maxVLAN)
		}
	case Trunk:
		if p.VLAN != 0 || p.Manual {
			return errors.New("trunk takes no VLAN: VLAN 1 untagged, all others tagged")
		}
	default:
		return fmt.Errorf("mode %q is not access or trunk", p.Mode)
	}
	return CheckName(p.Name)
}

// CheckName reports what is wrong with the name of a port or a switch. None at
// all is fine.
func CheckName(name string) error {
	if utf8.RuneCountInString(name) > maxName {
		return fmt.Errorf("name longer than %d characters", maxName)
	}
	// A line break would smuggle in a second setting.
	if !utf8.ValidString(name) || strings.ContainsFunc(name, func(r rune) bool { return !unicode.IsPrint(r) }) {
		return errors.New("name has line break or unprintable character")
	}
	if strings.TrimSpace(name) != name {
		return errors.New("name starts or ends with space")
	}
	return nil
}

// CheckManagement reports a setting that could cut the switch off from the
// router, which it reaches through port mgmt. There is no automatic undo.
func (c Config) CheckManagement(mgmt int) error {
	for _, p := range c.Ports {
		if p.Port != mgmt {
			continue
		}
		var what string
		switch {
		case p.Mode != Trunk:
			what = "must stay trunk"
		case !p.Enabled:
			what = "must stay on"
		case p.Isolated:
			what = "cannot be isolated"
		case c.Mirror != nil && c.Mirror.Dest == mgmt:
			what = "cannot be mirror destination"
		default:
			return nil
		}
		return fmt.Errorf("port %d is uplink to router: %s", mgmt, what)
	}
	return nil
}

// Clone returns a copy that shares nothing with c.
func (c Config) Clone() Config {
	c.Ports = slices.Clone(c.Ports)
	if c.Mirror != nil {
		m := *c.Mirror
		c.Mirror = &m
	}
	return c
}
