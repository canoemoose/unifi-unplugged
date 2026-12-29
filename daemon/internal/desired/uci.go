package desired

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"
)

// Store keeps the wanted configs.
type Store interface {
	// Load returns nil if there is none, and an error if it cannot be used.
	Load(mac string) (*Config, error)
	Save(mac string, c Config) error
	Delete(mac string) error
	// Changed reports whether someone else has edited the settings since they
	// were first read or this was last asked. Our own saves do not count.
	Changed() (bool, error)
}

// UCI is a Store in an OpenWrt settings file (spec 5.4). It only touches the
// sections of the switch it is asked about, but uci drops any comments.
//
// It is not safe for concurrent use; the controller calls it one at a time.
type UCI struct {
	dir, name string

	seen   sum // the file as last taken in by the controller
	cached sum // the file that sections came from
	parsed []section
}

type sum = [sha256.Size]byte

// NewUCI uses the file called name in dir, normally /etc/config. The file need
// not exist yet.
func NewUCI(dir, name string) (*UCI, error) {
	u := &UCI{dir: dir, name: name}
	var err error
	u.seen, err = u.sum()
	return u, err
}

func (u *UCI) path() string { return filepath.Join(u.dir, u.name) }

// sum is of the file's content. A missing file counts as an empty one.
func (u *UCI) sum() (sum, error) {
	b, err := os.ReadFile(u.path())
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return sum{}, err
	}
	return sha256.Sum256(b), nil
}

// run calls uci. The -t folder is where uci keeps edits that have not been
// committed. Pointing it nowhere keeps us from reading, or committing, an edit
// someone is still in the middle of.
func (u *UCI) run(stdin []byte, args ...string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "uci", append([]string{"-c", u.dir, "-t", "/nonexistent"}, args...)...)
	cmd.Stdin = bytes.NewReader(stdin)
	var out, errOut bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errOut
	if err := cmd.Run(); err != nil {
		return nil, fmt.Errorf("uci %s %s: %w: %s", args[0], u.name, err, strings.TrimSpace(errOut.String()))
	}
	return out.Bytes(), nil
}

// read returns every section, running uci only if the file is not the one it
// read last.
func (u *UCI) read() ([]section, sum, error) {
	now, err := u.sum()
	if err != nil {
		return nil, now, err
	}
	if now == sha256.Sum256(nil) {
		return nil, now, nil
	}
	if u.parsed != nil && now == u.cached {
		return u.parsed, now, nil
	}
	out, err := u.run(nil, "export", u.name)
	if err != nil {
		return nil, now, err
	}
	s, err := parseExport(string(out))
	if err != nil {
		return nil, now, fmt.Errorf("%s: %w", u.path(), err)
	}
	u.parsed, u.cached = s, now
	return s, now, nil
}

// write replaces the file. uci writes a new file, flushes it and swaps it in,
// so a power cut leaves either the old one or the new one.
func (u *UCI) write(s []section, before sum) error {
	if _, err := u.run([]byte(format(s)), "import", u.name); err != nil {
		return err
	}
	after, err := u.sum()
	if err != nil {
		return err
	}
	// If there was a hand edit we have not been told about, leave the mark
	// where it is, so that Changed still reports it.
	if before == u.seen {
		u.seen = after
	}
	d, err := os.Open(u.dir)
	if err != nil {
		return err
	}
	defer d.Close()
	return d.Sync()
}

// Changed is asked when OpenWrt says the settings file has been committed.
func (u *UCI) Changed() (bool, error) {
	now, err := u.sum()
	if err != nil || now == u.seen {
		return false, err
	}
	u.seen = now
	return true, nil
}

// Load reads and checks one config, as it may have been edited by hand.
func (u *UCI) Load(mac string) (*Config, error) {
	all, _, err := u.read()
	if err != nil {
		return nil, err
	}
	c, err := fromSections(all, mac)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", u.path(), err)
	}
	return c, nil
}

// Save replaces one config.
func (u *UCI) Save(mac string, c Config) error {
	if err := c.Check(); err != nil {
		return err
	}
	all, before, err := u.read()
	if err != nil {
		return err
	}
	head := section{typ: "switch", options: []option{{name: "mac", value: mac}}}
	at := slices.IndexFunc(all, func(s section) bool { return s.typ == "switch" && s.about(mac) })
	rest := slices.DeleteFunc(slices.Clone(all), func(s section) bool { return s.about(mac) })
	if at < 0 {
		at = len(rest)
	} else {
		head = all[at] // keeps options that are not ours to set
		for _, s := range all[:at] {
			if s.about(mac) {
				at--
			}
		}
	}
	return u.write(slices.Insert(rest, at, toSections(head, mac, c)...), before)
}

// Delete removes one config, if there is one.
func (u *UCI) Delete(mac string) error {
	all, before, err := u.read()
	if err != nil {
		return err
	}
	rest := slices.DeleteFunc(slices.Clone(all), func(s section) bool { return s.about(mac) })
	if len(rest) == len(all) {
		return nil // not worth a flash write
	}
	return u.write(rest, before)
}

func toSections(head section, mac string, c Config) []section {
	out := []section{head.with("led", flag(c.LED))}
	for _, p := range c.Ports {
		s := section{typ: "port", options: []option{{name: "switch", value: mac}, {name: "idx", value: strconv.Itoa(p.Port)}}}
		if p.Name != "" {
			s = s.with("name", p.Name)
		}
		s = s.with("mode", string(p.Mode))
		if p.Mode == Access {
			s = s.with("vlan", strconv.Itoa(p.VLAN))
		}
		out = append(out, s.with("enabled", flag(p.Enabled)).with("isolated", flag(p.Isolated)))
	}
	if m := c.Mirror; m != nil {
		out = append(out, section{typ: "mirror", options: []option{{name: "switch", value: mac},
			{name: "source", value: strconv.Itoa(m.Source)}, {name: "dest", value: strconv.Itoa(m.Dest)}}})
	}
	return out
}

// fromSections is as strict as Parse, for the same reason: a setting that is
// missing or misspelt must not turn into "off".
func fromSections(all []section, mac string) (*Config, error) {
	var c Config
	var heads, found int
	for _, s := range all {
		if !s.about(mac) {
			continue
		}
		found++
		r := reader{section: s}
		what := s.typ
		switch s.typ {
		case "switch":
			heads++
			r.allow("mac", "name", "led", "mgmt_port")
			c.LED = r.flag("led", true)
		case "port":
			r.allow("switch", "idx", "name", "mode", "vlan", "enabled", "isolated")
			p := Port{Port: r.number("idx", true), Name: r.text("name", false), Mode: Mode(r.text("mode", true)),
				VLAN: r.number("vlan", false), Enabled: r.flag("enabled", true), Isolated: r.flag("isolated", false)}
			if r.has("vlan") && p.VLAN == 0 {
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
	if found == 0 {
		return nil, nil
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

func flag(b bool) string {
	if b {
		return "1"
	}
	return "0"
}

// reader takes options out of a section and keeps the first problem.
type reader struct {
	section
	err error
}

func (r *reader) fail(format string, a ...any) {
	if r.err == nil {
		r.err = fmt.Errorf(format, a...)
	}
}

func (r *reader) allow(names ...string) {
	for i, o := range r.options {
		switch {
		case !slices.Contains(names, o.name):
			r.fail("there is no setting called %q", o.name)
		case o.list, slices.ContainsFunc(r.options[:i], func(p option) bool { return p.name == o.name }):
			r.fail("%q has more than one value", o.name)
		}
	}
}

func (r *reader) text(name string, must bool) string {
	if must && !r.has(name) {
		r.fail("%q is missing", name)
	}
	return r.get(name)
}

func (r *reader) number(name string, must bool) int {
	v := r.text(name, must)
	if v == "" && !r.has(name) {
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
	switch v := r.text(name, must); v {
	case "1", "on", "true", "yes", "enabled":
		return true
	case "0", "off", "false", "no", "disabled":
	default:
		if r.has(name) {
			r.fail("%q is %q: use 1 or 0", name, v)
		}
	}
	return false
}
