package controller

import (
	"fmt"
	"slices"

	"unifi-unplugged/daemon/internal/desired"
	"unifi-unplugged/daemon/internal/vlans"
)

// Line is something to show about a port, in plain words. Port is 0 if it is
// about the whole switch.
type Line struct {
	Port int    `json:"port,omitempty"`
	Text string `json:"text"`
}

func label(t vlans.Table, vlan int) string {
	if n := t.Find(vlan); n != nil && n.Name != "" {
		return fmt.Sprintf("%s (VLAN %d)", n.Name, vlan)
	}
	return fmt.Sprintf("VLAN %d", vlan)
}

func carries(t vlans.Table, p desired.Port) string {
	if p.Mode == desired.Trunk {
		return "trunk"
	}
	return "access on " + label(t, p.VLAN)
}

// changes lists what is different between two configs.
func changes(old, now desired.Config, t vlans.Table) []Line {
	out := []Line{}
	add := func(port int, format string, a ...any) {
		text := fmt.Sprintf(format, a...)
		if port > 0 {
			text = fmt.Sprintf("Port %d: %s", port, text)
		}
		out = append(out, Line{port, text})
	}
	if old.LED != now.LED {
		add(0, "LED %s", onOff(now.LED))
	}
	for i := range min(len(old.Ports), len(now.Ports)) {
		a, b, n := old.Ports[i], now.Ports[i], old.Ports[i].Port
		switch {
		case a.Name == b.Name:
		case a.Name == "":
			add(n, "named %q", b.Name)
		case b.Name == "":
			add(n, "name %q removed", a.Name)
		default:
			add(n, "renamed from %q to %q", a.Name, b.Name)
		}
		if a.Mode == desired.Access && b.Mode == desired.Access && a.VLAN != b.VLAN {
			add(n, "from %s to %s", label(t, a.VLAN), label(t, b.VLAN))
		} else if a.Mode != b.Mode {
			add(n, "from %s to %s", carries(t, a), carries(t, b))
		}
		if a.Enabled != b.Enabled {
			add(n, "turned %s", onOff(b.Enabled))
		}
		if a.Isolated != b.Isolated {
			if b.Isolated {
				add(n, "isolated")
			} else {
				add(n, "no longer isolated")
			}
		}
	}
	if !sameMirror(old.Mirror, now.Mirror) {
		if m := old.Mirror; m != nil && (now.Mirror == nil || now.Mirror.Dest != m.Dest) {
			add(m.Dest, "no longer gets a copy of port %d", m.Source)
		}
		if m := now.Mirror; m != nil {
			add(m.Dest, "gets a copy of port %d", m.Source)
		}
	}
	return out
}

func sameMirror(a, b *desired.Mirror) bool {
	return a == b || a != nil && b != nil && *a == *b
}

func mirrorNote(cfg desired.Config, t vlans.Table) string {
	reach := "every VLAN"
	if p := cfg.Ports[cfg.Mirror.Dest-1]; p.Mode == desired.Access {
		reach = label(t, p.VLAN)
	}
	return "still on the network: whatever is plugged in here can reach " + reach
}

// cautions are what to know before applying cfg (spec 5.3.3), and what stays
// true of it afterwards. Call with mu held.
func (c *Controller) cautions(d *device, cfg desired.Config, t vlans.Table) []Line {
	out := []Line{}
	add := func(port int, format string, a ...any) { out = append(out, Line{port, fmt.Sprintf(format, a...)}) }
	now, mgmt := d.current(), d.mgmtPort()
	for _, p := range cfg.Ports {
		if p.Port == mgmt {
			continue
		}
		was, devices := now.Ports[p.Port-1], 0
		if r := d.report(p.Port); r != nil {
			devices = len(r.MACTable)
		}
		other := c.leadsTo(d, p.Port)
		if other != nil && !slices.Equal(linkLines(now, p.Port, mgmt), linkLines(cfg, p.Port, mgmt)) {
			add(p.Port, "Link to %s: changing this may cut it off", other.title())
		}
		moved := was.Mode != p.Mode || was.VLAN != p.VLAN
		switch {
		case was.Enabled && !p.Enabled && devices > 0:
			add(p.Port, "%s will lose connection", plural(devices, "device"))
		case moved && p.Enabled && devices > 0 && other == nil:
			add(p.Port, "%s will drop briefly and get a new address", plural(devices, "device"))
		case moved && p.Enabled:
			add(p.Port, "This port will drop for about 3 seconds")
		}
		if was.Mode != p.Mode && p.Mode == desired.Trunk {
			add(p.Port, "Carries all VLANs tagged")
		}
		if t.Layout != vlans.Unknown && gone(t, p) {
			add(p.Port, "VLAN %d is not on the router", p.VLAN)
		}
	}
	if cfg.Mirror != nil {
		add(cfg.Mirror.Dest, "S%s", mirrorNote(cfg, t)[1:])
	}
	return out
}

func gone(t vlans.Table, p desired.Port) bool {
	return p.Mode == desired.Access && t.Find(p.VLAN) == nil
}

func plural(n int, what string) string {
	if n == 1 {
		return "1 " + what
	}
	return fmt.Sprintf("%d %ss", n, what)
}
