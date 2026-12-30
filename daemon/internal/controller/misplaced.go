package controller

import (
	"maps"
	"net"
	"slices"

	"unifi-unplugged/daemon/internal/fallback"
	"unifi-unplugged/daemon/internal/vlans"
)

// Misplaced is what may be a new switch on a VLAN where it cannot be adopted
// (spec 6.2.2). It never checks in: all there is to go by is its DHCP lease.
type Misplaced struct {
	MAC  string `json:"mac"`
	VLAN int    `json:"vlan"`
	// Switch, Name and Port are where it is plugged in: empty if that is not
	// an adopted switch.
	Switch string `json:"switch,omitempty"`
	Name   string `json:"name,omitempty"`
	Port   int    `json:"port,omitempty"`
}

// misplaced looks for them. Call with mu held.
func (c *Controller) misplaced(t vlans.Table) []Misplaced {
	out := []Misplaced{}
	if c.cfg.Names == nil || len(t.Networks) < 2 {
		return out
	}
	known := c.cfg.Names.Table()
	for _, mac := range slices.Sorted(maps.Keys(known)) {
		d := known[mac]
		if d.Name != fallback.Hostname || c.devices[mac] != nil {
			continue
		}
		for _, n := range t.Networks {
			_, subnet, err := net.ParseCIDR(n.Subnet)
			if err != nil || !n.Tagged || !subnet.Contains(net.ParseIP(d.IP)) {
				continue
			}
			m := Misplaced{MAC: mac, VLAN: n.VLAN}
			if o, port := c.pluggedInto(mac); o != nil {
				m.Switch, m.Name, m.Port = o.MAC, o.title(), port
			}
			out = append(out, m)
			break
		}
	}
	return out
}

// pluggedInto finds the port a device is on. Other switches see it too, but on
// a port that leads to another switch or to the router. Call with mu held.
func (c *Controller) pluggedInto(mac string) (*device, int) {
	for _, d := range c.others(nil) {
		if !c.online(d) {
			continue // what it last saw may be out of date
		}
		for _, p := range d.ports {
			if p.Idx != d.mgmtPort() && p.sees(mac) && c.leadsTo(d, p.Idx) == nil {
				return d, p.Idx
			}
		}
	}
	return nil, 0
}
