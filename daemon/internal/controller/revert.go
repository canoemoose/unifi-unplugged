package controller

import (
	"errors"
	"slices"
	"time"

	"unifi-unplugged/daemon/internal/desired"
)

var ErrUnsaved = errors.New("switch has unsaved changes. Apply or discard first.")

// lostWithin is how soon after a change to its link a switch must have gone
// quiet for the change to be blamed (spec 5.3.4).
const lostWithin = time.Minute

// linkChange is a change that was sent to a port with a switch behind it. It is
// only in memory.
type linkChange struct {
	was desired.Port // before the change
	mac string       // the switch behind it
	at  time.Time
}

// Lost is a switch that went quiet after a change to the port it is behind.
type Lost struct {
	Port int    `json:"port"`
	MAC  string `json:"mac"`
	Name string `json:"name"`
}

func (c *Controller) isLost(l linkChange) bool {
	o := c.devices[l.mac]
	return o != nil && o.stored && !c.reachable(o) && o.lastSeen.Before(l.at.Add(lostWithin))
}

// lost lists them. Call with mu held.
func (c *Controller) lost(d *device) []Lost {
	var out []Lost
	for _, l := range d.links {
		if c.isLost(l) {
			out = append(out, Lost{l.was.Port, l.mac, c.devices[l.mac].title()})
		}
	}
	return out
}

// undone is cfg with the link as it was. The port keeps its name.
func (l linkChange) undone(cfg desired.Config) desired.Config {
	cfg = cfg.Clone()
	p, was := &cfg.Ports[l.was.Port-1], l.was
	was.Name = p.Name
	*p = was
	if m := cfg.Mirror; m != nil && m.Dest == was.Port {
		cfg.Mirror = nil
	}
	return cfg
}

// noteLinks remembers which links a change touches, just before it is saved.
// Another try at a link whose switch is still missing does not replace the
// settings that worked. Call with mu held.
func (c *Controller) noteLinks(d *device, next desired.Config) {
	now, mgmt := d.current(), d.mgmtPort()
	for _, was := range now.Ports {
		n := was.Port
		if n == mgmt || slices.Equal(d.linkLines(now, n, mgmt), d.linkLines(next, n, mgmt)) {
			continue
		}
		if i := slices.IndexFunc(d.links, func(l linkChange) bool { return l.was.Port == n }); i >= 0 {
			if l := d.links[i]; c.isLost(l) && !slices.Equal(d.linkLines(l.undone(next), n, mgmt), d.linkLines(next, n, mgmt)) {
				continue
			}
			d.links = slices.Delete(d.links, i, i+1)
		}
		if o := c.leadsTo(d, n); o != nil && c.reachable(o) {
			d.links = append(d.links, linkChange{was, o.MAC, c.cfg.Now()})
		}
	}
}

// Revert puts back the links whose switches went quiet after they were changed.
// Everything else stays as it is.
func (c *Controller) Revert(mac string) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	d, err := c.ready(mac)
	if err != nil {
		return err
	}
	if d.edits != nil {
		return ErrUnsaved
	}
	cfg, found := d.current(), false
	for _, l := range d.links {
		if c.isLost(l) {
			cfg, found = l.undone(cfg), true
		}
	}
	if !found {
		return errors.New("nothing to revert")
	}
	return c.hold(d, pendingChange{config: cfg, confirm: true, reason: "before revert"})
}
