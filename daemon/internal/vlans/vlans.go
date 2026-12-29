// Package vlans reads which VLANs the router has on the port that leads to the
// switches. OpenWrt's network settings are the only list there is (spec 5.5).
package vlans

import (
	"cmp"
	"fmt"
	"net/netip"
	"slices"
	"strconv"
	"strings"

	"unifi-unplugged/daemon/internal/uci"
)

// Network is one VLAN on the port to the switches.
type Network struct {
	VLAN      int    `json:"vlan"`
	Name      string `json:"name"`      // as people know it; empty if OpenWrt has no interface for it
	Interface string `json:"interface"` // OpenWrt's own name for it
	Subnet    string `json:"subnet"`    // such as 10.20.0.0/24, empty if not fixed
	Tagged    bool   `json:"tagged"`
}

// Layout is how the VLANs are set up.
type Layout string

const (
	Plain      Layout = "plain"       // no VLANs
	GL         Layout = "gl"          // GL's pages: a bridge for each VLAN
	BridgeVLAN Layout = "bridge-vlan" // LuCI's: one bridge that filters
	Tagged     Layout = "8021q"       // tagged devices with an interface on top
	Swconfig   Layout = "swconfig"
	Mixed      Layout = "mixed"
	Unknown    Layout = "unknown"
)

// Code says what is wrong, for a page that has better words for it than Text.
type Code string

const (
	UntaggedOther Code = "untagged-other" // the untagged network is not VLAN 1
	NoUntagged    Code = "no-untagged"
	Tagged1       Code = "tagged-1"
	MixedLayouts  Code = "mixed"
	NotUnderstood Code = "unknown"
	NoneTagged    Code = "none-tagged" // only worth a note
)

// Problem is something the user should know or fix.
type Problem struct {
	Code Code   `json:"code"`
	VLAN int    `json:"vlan,omitempty"`
	Text string `json:"text"`
	// Blocks is set when port changes are refused until it is put right.
	Blocks bool `json:"blocks,omitempty"`
}

// Table is what was found.
type Table struct {
	Port     string    `json:"port"` // the router's port, empty if not known
	Layout   Layout    `json:"layout"`
	Networks []Network `json:"networks"` // the untagged one first, then by number
	Problems []Problem `json:"problems"`
}

// blocking are the problems that make any port change unsafe.
var blocking = []Code{UntaggedOther, NoUntagged, Tagged1}

// Blocked returns the problem that makes any port change unsafe, or nil.
func (t Table) Blocked() *Problem { return t.first(blocking...) }

// Unsure returns the problem that means the table may be wrong, or nil.
func (t Table) Unsure() *Problem { return t.first(MixedLayouts, NotUnderstood) }

func (t Table) first(codes ...Code) *Problem {
	for i := range t.Problems {
		if slices.Contains(codes, t.Problems[i].Code) {
			return &t.Problems[i]
		}
	}
	return nil
}

// Find returns the network with a VLAN number, or nil.
func (t Table) Find(vlan int) *Network {
	for i := range t.Networks {
		if t.Networks[i].VLAN == vlan {
			return &t.Networks[i]
		}
	}
	return nil
}

// Reader reads /etc/config/network. It is not safe for concurrent use.
type Reader struct {
	file        uci.File
	iface, port string

	sum   uci.Sum
	have  bool
	table Table
}

// NewReader looks at the interface the switches are on. port is only needed if
// that has several ports with different VLANs.
func NewReader(configDir, iface, port string) *Reader {
	return &Reader{file: uci.File{Dir: configDir, Name: "network"}, iface: iface, port: port}
}

// Table reads the settings again if the file has changed, however it was saved.
// Changes that are not committed yet do not count.
func (r *Reader) Table() Table {
	sum, err := r.file.Sum()
	if err == nil && r.have && sum == r.sum {
		return r.table
	}
	var all []uci.Section
	if err == nil {
		all, sum, err = r.file.Read()
	}
	if err != nil {
		r.have = false
		return unknown("the router's network settings could not be read: " + err.Error())
	}
	r.table, r.sum, r.have = Read(all, r.iface, r.port), sum, true
	return r.table
}

func unknown(why string) Table {
	return Table{Layout: Unknown, Networks: []Network{}, Problems: []Problem{{Code: NotUnderstood,
		Text: "the router's VLANs could not be worked out: " + why}}}
}

type iface struct {
	uci.Section
	device   string
	disabled bool
}

type config struct {
	ifaces  []iface
	devices map[string]uci.Section
	bridges map[string][]string // its ports
	filters []uci.Section       // bridge-vlan
	jacks   []uci.Section       // switch_vlan
}

func load(all []uci.Section) config {
	c := config{devices: map[string]uci.Section{}, bridges: map[string][]string{}}
	for _, s := range all {
		off, _ := uci.Bool(s.Get("disabled"))
		switch s.Type {
		case "device":
			c.devices[s.Get("name")] = s
			if s.Get("type") == "bridge" {
				c.bridges[s.Get("name")] = append(s.Words("ports"), s.Words("ifname")...)
			}
		case "bridge-vlan":
			if !off {
				c.filters = append(c.filters, s)
			}
		case "switch_vlan":
			if !off {
				c.jacks = append(c.jacks, s)
			}
		case "interface":
			i := iface{Section: s, device: s.Get("device"), disabled: off}
			if s.Get("type") == "bridge" { // how OpenWrt wrote it before 21.02
				i.device = "br-" + s.Name
				c.bridges[i.device] = s.Words("ifname")
			} else if i.device == "" {
				i.device = s.Get("ifname")
			}
			c.ifaces = append(c.ifaces, i)
		}
	}
	return c
}

func vlanNumber(s string) int {
	if n, err := strconv.Atoi(s); err == nil && n >= 1 && n <= 4094 {
		return n
	}
	return 0
}

// split takes a tagged device apart. The number is 0 if it is not one. GL's
// lan.20 has no type and no number of its own, so the name has to do.
func (c config) split(dev string) (base string, vlan int) {
	d := c.devices[dev]
	switch d.Get("type") {
	case "8021q":
		return d.Get("ifname"), vlanNumber(d.Get("vid"))
	case "":
	default:
		return dev, 0
	}
	if i := strings.LastIndexByte(dev, '.'); i > 0 {
		if n := vlanNumber(dev[i+1:]); n != 0 {
			return dev[:i], n
		}
	}
	return dev, 0
}

// entry is one VLAN on a port, as the settings have it.
type entry struct {
	vlan   int // 0 if the settings give no number
	tagged bool
	layout Layout
	ifaces []iface // on top of it, the disabled ones too
}

// on lists the interfaces that sit on a device, directly or through a bridge.
func (c config) on(match func(dev string) bool) []iface {
	var out []iface
	for _, i := range c.ifaces {
		if match(i.device) || slices.ContainsFunc(c.bridges[i.device], match) {
			out = append(out, i)
		}
	}
	return out
}

func (c config) onVLAN(base string, vlan int) []iface {
	return c.on(func(dev string) bool { b, n := c.split(dev); return b == base && n == vlan })
}

func (c config) filtered(bridge string) bool {
	return slices.ContainsFunc(c.filters, func(s uci.Section) bool { return s.Get("device") == bridge })
}

func (c config) direct(dev string) []iface {
	var out []iface
	for _, i := range c.ifaces {
		if i.device == dev {
			out = append(out, i)
		}
	}
	return out
}

// entries lists the VLANs of one router port.
func (c config) entries(port string) []entry {
	var out []entry
	add := func(vlan int, tagged bool, l Layout, on []iface) { out = append(out, entry{vlan, tagged, l, on}) }
	names := []string{}
	for b := range c.bridges {
		names = append(names, b)
	}
	slices.Sort(names)
	for _, b := range names {
		filtered := c.filtered(b)
		for _, m := range c.bridges[b] {
			if base, n := c.split(m); base == port && n != 0 {
				add(n, true, GL, c.direct(b))
			}
			if m != port || filtered {
				continue
			}
			add(0, false, Plain, c.direct(b))
			seen := map[int]bool{} // tags pass through the bridge
			for _, i := range c.ifaces {
				if base, n := c.split(i.device); base == b && n != 0 && !seen[n] {
					seen[n] = true
					add(n, true, Tagged, c.onVLAN(b, n))
				}
			}
		}
	}
	for _, f := range c.filters {
		for _, p := range f.Words("ports") {
			name, flags, _ := strings.Cut(p, ":")
			if n := vlanNumber(f.Get("vlan")); name == port && n != 0 {
				add(n, strings.Contains(flags, "t"), BridgeVLAN, c.onVLAN(f.Get("device"), n))
			}
		}
	}
	seen := map[int]bool{}
	for _, i := range c.ifaces {
		if i.device == port {
			if !seen[0] {
				add(0, false, Plain, c.direct(port))
			}
			seen[0] = true
		} else if base, n := c.split(i.device); base == port && n != 0 && !seen[n] {
			seen[n] = true
			add(n, true, Tagged, c.direct(i.device))
		}
	}
	return out
}

// jackEntries is the same for one socket of an old-style switch chip, where cpu
// is the network device behind it.
func (c config) jackEntries(jack, cpu string) []entry {
	var out []entry
	for _, s := range c.jacks {
		for _, p := range s.Words("ports") {
			if strings.TrimRight(p, "tu*") == jack {
				n := jackVLAN(s)
				out = append(out, entry{n, strings.Contains(p, "t"), Swconfig, c.onVLAN(cpu, n)})
			}
		}
	}
	return out
}

func jackVLAN(s uci.Section) int { return vlanNumber(cmp.Or(s.Get("vid"), s.Get("vlan"))) }

// cpuJack is the chip's own link to the router: the one tagged in every VLAN.
func (c config) cpuJack() string {
	count := map[string]int{}
	for _, s := range c.jacks {
		for _, p := range s.Words("ports") {
			if strings.HasSuffix(p, "t") {
				count[strings.TrimSuffix(p, "t")]++
			}
		}
	}
	found := ""
	for p, n := range count {
		if n == len(c.jacks) {
			if found != "" {
				return ""
			}
			found = p
		}
	}
	return found
}

// Read works out the table from the sections of the network settings.
func Read(all []uci.Section, name, port string) Table {
	c := load(all)
	at := slices.IndexFunc(c.ifaces, func(i iface) bool { return i.Name == name && !i.disabled })
	if at < 0 || c.ifaces[at].device == "" {
		return unknown(fmt.Sprintf("there is no network called %q", name))
	}
	lan := c.ifaces[at]

	var ports []string
	addPort := func(p string) {
		if p != "" && !slices.Contains(ports, p) {
			ports = append(ports, p)
		}
	}
	entries := c.entries
	base, n := c.split(lan.device)
	device := lan.device
	for _, m := range c.bridges[lan.device] {
		if b, v := c.split(m); v != 0 && base == lan.device {
			base, n, device = b, v, m
		}
	}
	if len(c.jacks) > 0 && n != 0 && c.bridges[base] == nil && device != "" {
		cpu := c.cpuJack()
		if cpu == "" {
			return unknown("the switch chip has a layout that is not known")
		}
		entries = func(p string) []entry { return c.jackEntries(p, base) }
		for _, s := range c.jacks {
			for _, p := range s.Words("ports") {
				if p = strings.TrimRight(p, "tu*"); jackVLAN(s) == n && p != cpu {
					addPort(p)
				}
			}
		}
	} else {
		bridge := lan.device
		if b, _ := c.split(bridge); c.bridges[bridge] == nil {
			bridge = b
		}
		if members, ok := c.bridges[bridge]; ok {
			for _, m := range members {
				b, _ := c.split(m)
				addPort(b)
			}
			for _, f := range c.filters {
				for _, p := range f.Words("ports") {
					if p, _, _ = strings.Cut(p, ":"); f.Get("device") == bridge {
						addPort(p)
					}
				}
			}
		} else {
			addPort(bridge)
		}
		if len(ports) == 0 {
			// GL's pages can move the port to another network altogether.
			for _, members := range c.bridges {
				for _, m := range members {
					b, _ := c.split(m)
					addPort(b)
				}
			}
			if len(ports) > 1 {
				ports = nil
			}
		}
	}
	if port != "" {
		if len(entries(port)) == 0 {
			return unknown(fmt.Sprintf("uplink_device is %q, which no network uses", port))
		}
		ports = []string{port}
	}
	if len(ports) == 0 {
		return unknown(fmt.Sprintf("the network %q has no port", name))
	}
	t := table(entries(ports[0]))
	for _, p := range ports[1:] {
		if !slices.EqualFunc(t.Networks, table(entries(p)).Networks, func(a, b Network) bool { return a.VLAN == b.VLAN && a.Tagged == b.Tagged }) {
			return unknown(fmt.Sprintf("the ports %s have different VLANs, so uplink_device must say which one leads to the switches", strings.Join(ports, ", ")))
		}
	}
	t.Port = strings.Join(ports, ", ")
	return t
}

func table(all []entry) Table {
	t := Table{Layout: Plain, Networks: []Network{}, Problems: []Problem{}}
	problem := func(c Code, vlan int, format string, a ...any) {
		t.Problems = append(t.Problems, Problem{c, vlan, fmt.Sprintf(format, a...), slices.Contains(blocking, c)})
	}
	// Disabled networks are not there at all.
	all = slices.DeleteFunc(slices.Clone(all), func(e entry) bool {
		return len(e.ifaces) > 0 && !slices.ContainsFunc(e.ifaces, func(i iface) bool { return !i.disabled })
	})

	// With bridge-vlan in place nothing else on the port comes up, as seen on
	// the router (docs/findings/M5-vlans-and-page.md).
	var layouts []Layout
	for _, e := range all {
		if e.layout != Plain && !slices.Contains(layouts, e.layout) {
			layouts = append(layouts, e.layout)
		}
	}
	var dead []string
	if filtering := slices.Contains(layouts, BridgeVLAN); filtering && len(layouts) > 1 {
		all = slices.DeleteFunc(all, func(e entry) bool {
			if e.layout == BridgeVLAN {
				return false
			}
			dead = append(dead, strconv.Itoa(e.vlan))
			return true
		})
	}
	switch len(layouts) {
	case 0:
	case 1:
		t.Layout = layouts[0]
	default:
		t.Layout = Mixed
		text := "the router's VLANs are set up in two different ways on the same port, which may not work"
		if len(dead) > 0 {
			text = "the router's VLANs are set up in two different ways on the same port, so VLAN " + strings.Join(dead, ", ") + " will not work"
		}
		problem(MixedLayouts, 0, "%s: use only one of them", text)
	}

	untagged, tagged1 := 0, false
	for _, e := range all {
		n := Network{VLAN: e.vlan, Tagged: e.tagged}
		if i := best(e.ifaces); i != nil {
			n.Interface, n.Name, n.Subnet = i.Name, title(i.Section), subnet(i.Section)
			if n.VLAN == 0 {
				n.VLAN = vlanNumber(i.Get("vlan_id"))
			}
		}
		if n.VLAN == 0 {
			n.VLAN = 1 // a plain LAN
		}
		if !n.Tagged {
			if untagged != 0 && untagged != n.VLAN {
				return unknown("two networks are untagged on the same port")
			}
			untagged = n.VLAN
		}
		tagged1 = tagged1 || n.Tagged && n.VLAN == 1
		if old := t.Find(n.VLAN); old == nil {
			t.Networks = append(t.Networks, n)
		} else if old.Interface == "" {
			*old = n
		}
	}
	slices.SortStableFunc(t.Networks, func(a, b Network) int {
		if a.Tagged != b.Tagged {
			if b.Tagged {
				return -1
			}
			return 1
		}
		return a.VLAN - b.VLAN
	})
	switch {
	case untagged > 1:
		problem(UntaggedOther, untagged, "the router sends VLAN %d untagged to the switches, but they are managed on VLAN 1: make VLAN 1 the untagged one on that port", untagged)
	case tagged1:
		problem(Tagged1, 1, "the router sends VLAN 1 tagged to the switches, but they are managed on VLAN 1 untagged: make VLAN 1 the untagged one on that port")
	case untagged == 0:
		problem(NoUntagged, 0, "the router sends nothing untagged to the switches, but they are managed on VLAN 1 untagged: make VLAN 1 the untagged one on that port")
	}
	if !slices.ContainsFunc(t.Networks, func(n Network) bool { return n.Tagged }) {
		problem(NoneTagged, 0, "the router has no other VLANs on this port, so every port is on the same network")
	}
	return t
}

// best picks the interface to name a network after: an IPv6 one often sits on
// the same device.
func best(all []iface) *iface {
	var out *iface
	for i := range all {
		if !all[i].disabled && (out == nil || !out.Has("ipaddr") && all[i].Has("ipaddr")) {
			out = &all[i]
		}
	}
	return out
}

// title is the name people see. GL keeps short names for its own three networks
// and shows longer ones.
func title(s uci.Section) string {
	n := s.Get("display_name")
	if long := map[string]string{"main": "Main Network", "guest": "Guest Network", "iot": "IoT Network"}[n]; long != "" {
		return long
	}
	return cmp.Or(n, s.Name)
}

func subnet(s uci.Section) string {
	addrs := s.Words("ipaddr")
	if len(addrs) == 0 {
		return ""
	}
	if p, err := netip.ParsePrefix(addrs[0]); err == nil {
		return p.Masked().String()
	}
	a, err := netip.ParseAddr(addrs[0])
	mask, err2 := netip.ParseAddr(s.Get("netmask"))
	if err != nil || err2 != nil || !a.Is4() || !mask.Is4() {
		return ""
	}
	bits, m := 0, mask.As4()
	for _, b := range m {
		for ; b&0x80 != 0; b <<= 1 {
			bits++
		}
	}
	p, err := a.Prefix(bits)
	if err != nil {
		return ""
	}
	return p.String()
}
