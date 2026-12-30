package desired

import (
	"fmt"
	"net"
	"slices"
	"strconv"
	"strings"

	"unifi-unplugged/daemon/internal/uci"
)

// Store keeps the wanted configs, and the few other settings the daemon writes.
type Store interface {
	// Load returns nil if there is none, and an error if it cannot be used.
	Load(mac string) (*Config, error)
	Save(mac string, c Config) error
	// Delete removes a switch's config and name.
	Delete(mac string) error
	// Name returns what a switch is called, or nothing.
	Name(mac string) (string, error)
	SaveName(mac, name string) error
	// Saved returns the name, which may be empty, of every switch that has
	// anything saved, by MAC.
	Saved() (map[string]string, error)
	// SaveMain changes one setting of the daemon itself.
	SaveMain(option, value string) error
	// Changed reports whether someone else has edited the settings since they
	// were first read or this was last asked. Our own saves do not count.
	Changed() (bool, error)
}

// UCI is a Store in an OpenWrt settings file (spec 5.4). It only touches the
// sections of the switch it is asked about, but uci drops any comments.
//
// It is not safe for concurrent use; the controller calls it one at a time.
type UCI struct {
	file uci.File
	seen uci.Sum // the file as last taken in by the controller
}

// NewUCI uses the file called name in dir, normally /etc/config. The file need
// not exist yet.
func NewUCI(dir, name string) (*UCI, error) {
	u := &UCI{file: uci.File{Dir: dir, Name: name}}
	var err error
	u.seen, err = u.file.Sum()
	return u, err
}

func (u *UCI) write(s []uci.Section, before uci.Sum) error {
	if err := u.file.Write(s); err != nil {
		return err
	}
	after, err := u.file.Sum()
	if err != nil {
		return err
	}
	// If there was a hand edit we have not been told about, leave the mark
	// where it is, so that Changed still reports it.
	if before == u.seen {
		u.seen = after
	}
	return nil
}

// Changed is asked when OpenWrt says the settings file has been committed.
func (u *UCI) Changed() (bool, error) {
	now, err := u.file.Sum()
	if err != nil || now == u.seen {
		return false, err
	}
	u.seen = now
	return true, nil
}

// about reports whether a section belongs to a switch. The MAC may have been
// typed in another style.
func about(s uci.Section, mac string) bool {
	key := map[string]string{"switch": "mac", "port": "switch", "mirror": "switch"}[s.Type]
	if key == "" {
		return false
	}
	m, err := net.ParseMAC(strings.TrimSpace(s.Get(key)))
	return err == nil && m.String() == mac
}

func isHead(mac string) func(uci.Section) bool {
	return func(s uci.Section) bool { return s.Type == "switch" && about(s, mac) }
}

// Load reads and checks one config, as it may have been edited by hand.
func (u *UCI) Load(mac string) (*Config, error) {
	all, _, err := u.file.Read()
	if err != nil {
		return nil, err
	}
	c, err := fromSections(all, mac)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", u.file.Path(), err)
	}
	return c, nil
}

// Save replaces one config.
func (u *UCI) Save(mac string, c Config) error {
	if err := c.Check(); err != nil {
		return err
	}
	all, before, err := u.file.Read()
	if err != nil {
		return err
	}
	head := newHead(mac)
	at := slices.IndexFunc(all, isHead(mac))
	rest := slices.DeleteFunc(slices.Clone(all), func(s uci.Section) bool { return about(s, mac) })
	if at < 0 {
		at = len(rest)
	} else {
		head = all[at] // keeps options that are not ours to set
		for _, s := range all[:at] {
			if about(s, mac) {
				at--
			}
		}
	}
	return u.write(slices.Insert(rest, at, toSections(head, mac, c)...), before)
}

// Delete removes everything about one switch, if there is anything.
func (u *UCI) Delete(mac string) error {
	all, before, err := u.file.Read()
	if err != nil {
		return err
	}
	rest := slices.DeleteFunc(slices.Clone(all), func(s uci.Section) bool { return about(s, mac) })
	if len(rest) == len(all) {
		return nil // not worth a flash write
	}
	return u.write(rest, before)
}

// Name returns nothing for a name that has been edited into one we would not
// have saved: it is not worth losing the switch over.
func (u *UCI) Name(mac string) (string, error) {
	all, _, err := u.file.Read()
	if err != nil {
		return "", err
	}
	if i := slices.IndexFunc(all, isHead(mac)); i >= 0 {
		if n := all[i].Get("name"); CheckName(n) == nil {
			return n, nil
		}
	}
	return "", nil
}

// Saved lists the switches in the file, whether or not their settings are
// usable.
func (u *UCI) Saved() (map[string]string, error) {
	all, _, err := u.file.Read()
	if err != nil {
		return nil, err
	}
	out := map[string]string{}
	for _, s := range all {
		m, err := net.ParseMAC(strings.TrimSpace(s.Get("mac")))
		if s.Type != "switch" || err != nil {
			continue
		}
		out[m.String()] = ""
		if n := s.Get("name"); CheckName(n) == nil {
			out[m.String()] = n
		}
	}
	return out, nil
}

// SaveName names a switch, which may have no config yet. An empty name removes
// the one it has.
func (u *UCI) SaveName(mac, name string) error {
	if err := CheckName(name); err != nil {
		return err
	}
	all, before, err := u.file.Read()
	if err != nil {
		return err
	}
	all = slices.Clone(all)
	at := slices.IndexFunc(all, isHead(mac))
	switch {
	case at < 0 && name == "":
		return nil
	case at < 0:
		all = append(all, newHead(mac).With("name", name))
	case name == "":
		all[at] = all[at].Without("name")
	default:
		all[at] = all[at].With("name", name)
	}
	return u.write(all, before)
}

// SaveMain sets one option in the main section.
func (u *UCI) SaveMain(option, value string) error {
	all, before, err := u.file.Read()
	if err != nil {
		return err
	}
	all = slices.Clone(all)
	at := slices.IndexFunc(all, func(s uci.Section) bool { return s.Name == "main" })
	if at < 0 {
		all = slices.Insert(all, 0, uci.Section{Type: "main", Name: "main"})
		at = 0
	}
	if all[at].Get(option) == value {
		return nil
	}
	all[at] = all[at].With(option, value)
	return u.write(all, before)
}

func newHead(mac string) uci.Section {
	return uci.Section{Type: "switch", Options: []uci.Option{{Name: "mac", Value: mac}}}
}

func toSections(head uci.Section, mac string, c Config) []uci.Section {
	out := []uci.Section{head.With("led", flag(c.LED))}
	for _, p := range c.Ports {
		s := uci.Section{Type: "port", Options: []uci.Option{{Name: "switch", Value: mac}, {Name: "idx", Value: strconv.Itoa(p.Port)}}}
		if p.Name != "" {
			s = s.With("name", p.Name)
		}
		s = s.With("mode", string(p.Mode))
		if p.Mode == Access {
			s = s.With("vlan", strconv.Itoa(p.VLAN))
			if p.Manual {
				s = s.With("manual", flag(true))
			}
		}
		out = append(out, s.With("enabled", flag(p.Enabled)).With("isolated", flag(p.Isolated)))
	}
	if m := c.Mirror; m != nil {
		out = append(out, uci.Section{Type: "mirror", Options: []uci.Option{{Name: "switch", Value: mac},
			{Name: "source", Value: strconv.Itoa(m.Source)}, {Name: "dest", Value: strconv.Itoa(m.Dest)}}})
	}
	return out
}

// fromSections is as strict as Parse, for the same reason: a setting that is
// missing or misspelt must not turn into "off".
func fromSections(all []uci.Section, mac string) (*Config, error) {
	var c Config
	mine := slices.DeleteFunc(slices.Clone(all), func(s uci.Section) bool { return !about(s, mac) })
	if len(mine) == 0 || len(mine) == 1 && onlyNamed(mine[0]) {
		return nil, nil
	}
	heads := 0
	for _, s := range mine {
		r := reader{Section: s}
		what := s.Type
		switch s.Type {
		case "switch":
			heads++
			r.allow("mac", "name", "led", "mgmt_port")
			c.LED = r.flag("led", true)
		case "port":
			r.allow("switch", "idx", "name", "mode", "vlan", "manual", "enabled", "isolated")
			p := Port{Port: r.number("idx", true), Name: r.text("name", false), Mode: Mode(r.text("mode", true)),
				VLAN: r.number("vlan", false), Manual: r.flag("manual", false), Enabled: r.flag("enabled", true), Isolated: r.flag("isolated", false)}
			if r.Has("vlan") && p.VLAN == 0 {
				r.fail("VLAN 0 is not between 1 and %d", maxVLAN)
			}
			what = fmt.Sprintf("port %d", p.Port)
			c.Ports = append(c.Ports, p)
		case "mirror":
			if c.Mirror != nil {
				r.fail("there can be only one for each switch")
			}
			r.allow("switch", "source", "dest")
			c.Mirror = &Mirror{Source: r.number("source", true), Dest: r.number("dest", true)}
		}
		if r.err != nil {
			return nil, fmt.Errorf("%s, %s: %w", mac, what, r.err)
		}
	}
	if heads != 1 {
		return nil, fmt.Errorf("%s: there must be one \"config switch\" section for it, not %d", mac, heads)
	}
	slices.SortStableFunc(c.Ports, func(a, b Port) int { return a.Port - b.Port })
	if err := c.Check(); err != nil {
		return nil, fmt.Errorf("%s: %w", mac, err)
	}
	return &c, nil
}

// onlyNamed reports a switch that was given a name before it had any settings.
func onlyNamed(s uci.Section) bool {
	return s.Type == "switch" && !slices.ContainsFunc(s.Options, func(o uci.Option) bool { return o.Name != "mac" && o.Name != "name" })
}

func flag(b bool) string {
	if b {
		return "1"
	}
	return "0"
}

// reader takes options out of a section and keeps the first problem.
type reader struct {
	uci.Section
	err error
}

func (r *reader) fail(format string, a ...any) {
	if r.err == nil {
		r.err = fmt.Errorf(format, a...)
	}
}

func (r *reader) allow(names ...string) {
	for i, o := range r.Options {
		switch {
		case !slices.Contains(names, o.Name):
			r.fail("there is no setting called %q", o.Name)
		case o.List, slices.ContainsFunc(r.Options[:i], func(p uci.Option) bool { return p.Name == o.Name }):
			r.fail("%q has more than one value", o.Name)
		}
	}
}

func (r *reader) text(name string, must bool) string {
	if must && !r.Has(name) {
		r.fail("%q is missing", name)
	}
	return r.Get(name)
}

func (r *reader) number(name string, must bool) int {
	v := r.text(name, must)
	if v == "" && !r.Has(name) {
		return 0
	}
	n, err := strconv.Atoi(v)
	if err != nil {
		r.fail("%q is %q, which is not a number", name, v)
	}
	return n
}

// flag takes the words OpenWrt's own scripts take.
func (r *reader) flag(name string, must bool) bool {
	v := r.text(name, must)
	on, ok := uci.Bool(v)
	if !ok && r.Has(name) {
		r.fail("%q is %q: use 1 or 0", name, v)
	}
	return on
}
