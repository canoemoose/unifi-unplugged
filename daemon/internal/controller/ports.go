package controller

import (
	"cmp"
	"encoding/json"
	"maps"
	"net"
	"slices"
	"strconv"
	"strings"

	"unifi-unplugged/daemon/internal/desired"
	"unifi-unplugged/daemon/internal/names"
)

// maxListed is how many devices are named for each port.
const maxListed = 32

// portReport is what a switch says about one port. The packet size limits how
// much of it there can be.
type portReport struct {
	Idx      int      `json:"port_idx"`
	Enable   *bool    `json:"enable"`
	IsUplink bool     `json:"is_uplink"`
	MACTable macTable `json:"mac_table"`

	Up       bool   `json:"up"`
	Speed    int    `json:"speed"`
	Duplex   bool   `json:"full_duplex"`
	RxBytes  uint64 `json:"rx_bytes"`
	TxBytes  uint64 `json:"tx_bytes"`
	RxErrors uint64 `json:"rx_errors"`
	TxErrors uint64 `json:"tx_errors"`
	RxDrops  uint64 `json:"rx_dropped"`
	TxDrops  uint64 `json:"tx_dropped"`
}

// macTable is the devices seen on a port, 6 bytes each.
type macTable [][6]byte

func (t *macTable) UnmarshalJSON(b []byte) error {
	var list []struct {
		MAC string `json:"mac"`
	}
	if err := json.Unmarshal(b, &list); err != nil {
		return err
	}
	*t = make(macTable, 0, len(list))
	for _, e := range list {
		// A device can be listed once for each VLAN it is in.
		if m, err := net.ParseMAC(e.MAC); err == nil && len(m) == 6 && !slices.Contains(*t, [6]byte(m)) {
			*t = append(*t, [6]byte(m))
		}
	}
	return nil
}

func (p portReport) sees(mac string) bool {
	m, err := net.ParseMAC(mac)
	return err == nil && len(m) == 6 && slices.Contains(p.MACTable, [6]byte(m))
}

// neighbour is one entry of the switch's own idea of what it is plugged into.
type neighbour struct {
	Chassis string `json:"chassis_id"`
	Port    int    `json:"local_port_idx"`
}

// seconds is a number that a real Flex Mini sends as text.
type seconds int

func (s *seconds) UnmarshalJSON(b []byte) error {
	n, err := strconv.Atoi(strings.Trim(string(b), `"`))
	if err != nil {
		n = -1
	}
	*s = seconds(n)
	return nil
}

// Kind is what is plugged into a port.
type Kind string

const (
	Nothing  Kind = "none"
	ToRouter Kind = "router"
	ToSwitch Kind = "switch"
	Devices  Kind = "devices"
	Several  Kind = "count" // a trunk: devices of several networks, only counted
)

// Device is something seen on an access port. The name comes from the network,
// so it can be anything.
type Device struct {
	MAC  string `json:"mac"`
	Name string `json:"name"`
	IP   string `json:"ip"`
}

// Connected is what is on a port, by the rules in spec 6.6.
type Connected struct {
	Kind    Kind     `json:"kind"`
	Name    string   `json:"name,omitempty"`    // of the router or switch
	MAC     string   `json:"mac,omitempty"`     // of the switch
	Count   int      `json:"count"`             // how many devices
	Devices []Device `json:"devices,omitempty"` // no more than maxListed
}

// PortStatus is one port: how it is set and how it is doing.
type PortStatus struct {
	desired.Port
	Up        bool      `json:"up"`
	Speed     int       `json:"speed"` // Mbit/s
	Duplex    bool      `json:"full_duplex"`
	RxBytes   uint64    `json:"rx_bytes"`
	TxBytes   uint64    `json:"tx_bytes"`
	Errors    uint64    `json:"errors"`
	Drops     uint64    `json:"drops"`
	Connected Connected `json:"connected"`
}

// portStatus lists every port. The counters are zero until the switch has
// reported. Call with mu held.
func (c *Controller) portStatus(d *device, known map[string]names.Device) []PortStatus {
	cfg := d.current()
	out := make([]PortStatus, 0, desired.Ports)
	for _, p := range cfg.Ports {
		if p.Port == d.mgmtPort() {
			// Whatever is saved for it is not used.
			p.Mode, p.VLAN, p.Enabled, p.Isolated = desired.Trunk, 0, true, false
		}
		s := PortStatus{Port: p, Connected: Connected{Kind: Nothing}}
		if r := d.report(p.Port); r != nil {
			s.Up, s.Speed, s.Duplex, s.RxBytes, s.TxBytes = r.Up, r.Speed, r.Duplex, r.RxBytes, r.TxBytes
			s.Errors, s.Drops = r.RxErrors+r.TxErrors, r.RxDrops+r.TxDrops
			s.Connected = c.connected(d, p, *r, known)
		}
		out = append(out, s)
	}
	return out
}

func (d *device) report(port int) *portReport {
	for i := range d.ports {
		if d.ports[i].Idx == port {
			return &d.ports[i]
		}
	}
	return nil
}

func (c *Controller) connected(d *device, p desired.Port, r portReport, known map[string]names.Device) Connected {
	if o := c.leadsTo(d, p.Port); o != nil {
		return Connected{Kind: ToSwitch, Name: o.title(), MAC: o.MAC, Count: 1}
	}
	n := len(r.MACTable)
	switch {
	case p.Port == d.mgmtPort():
		return Connected{Kind: ToRouter, Name: cmp.Or(c.cfg.RouterName, "Router"), Count: 1}
	case n == 0:
		return Connected{Kind: Nothing}
	case p.Mode == desired.Trunk:
		return Connected{Kind: Several, Count: n}
	}
	out := Connected{Kind: Devices, Count: n}
	for _, m := range r.MACTable {
		mac := net.HardwareAddr(m[:]).String()
		out.Devices = append(out.Devices, Device{mac, known[mac].Name, known[mac].IP})
	}
	// Ones with a name first, and in an order that does not jump about.
	slices.SortFunc(out.Devices, func(a, b Device) int {
		if (a.Name == "") != (b.Name == "") {
			return strings.Compare(b.Name, a.Name)
		}
		return cmp.Or(strings.Compare(a.Name, b.Name), strings.Compare(a.MAC, b.MAC))
	})
	out.Devices = out.Devices[:min(n, maxListed)]
	return out
}

// leadsTo returns the adopted switch plugged into a port, or nil. With several
// in a row, a port sees all of those further on: the nearest is the one that
// sees the others. Call with mu held.
func (c *Controller) leadsTo(d *device, port int) *device {
	for _, n := range d.neighbours {
		if mac, err := normMAC(n.Chassis); err == nil && n.Port == port {
			if o := c.devices[mac]; o != nil && o != d && o.stored {
				return o
			}
		}
	}
	var found []*device
	if port == d.mgmtPort() {
		// Towards the router: a switch that sees this one further on.
		for _, o := range c.others(d) {
			if o.seesBelow(d.MAC) {
				found = append(found, o)
			}
		}
		// The nearest is the one the others see too.
		return pick(found, func(o, than *device) bool { return than.seesBelow(o.MAC) })
	}
	if r := d.report(port); r != nil {
		for _, o := range c.others(d) {
			if r.sees(o.MAC) {
				found = append(found, o)
			}
		}
	}
	return pick(found, func(o, than *device) bool { return o.seesBelow(than.MAC) })
}

// pick returns the one that is nearer than all others, or just the first.
func pick(all []*device, nearer func(a, than *device) bool) *device {
	for _, a := range all {
		if !slices.ContainsFunc(all, func(b *device) bool { return a != b && !nearer(a, b) }) {
			return a
		}
	}
	if len(all) > 0 {
		return all[0]
	}
	return nil
}

func (c *Controller) others(d *device) []*device {
	var out []*device
	for _, mac := range slices.Sorted(maps.Keys(c.devices)) {
		if o := c.devices[mac]; o != d && o.stored {
			out = append(out, o)
		}
	}
	return out
}

// seesBelow reports whether a MAC is on a port that leads away from the router.
func (d *device) seesBelow(mac string) bool {
	return slices.ContainsFunc(d.ports, func(p portReport) bool { return p.Idx != d.mgmtPort() && p.sees(mac) })
}

// title is the switch's name, or one made from its MAC.
func (d *device) title() string { return cmp.Or(d.name, defaultName(d.MAC)) }

func defaultName(mac string) string {
	s := strings.ToUpper(strings.ReplaceAll(mac, ":", ""))
	return "USW-Flex-Mini " + s[max(0, len(s)-4):]
}
