package controller

import (
	"fmt"
	"strings"

	"unifi-unplugged/daemon/internal/desired"
	"unifi-unplugged/daemon/internal/flexmini"
)

// driver is what differs from one kind of switch to another: how its config is
// written. mgmt is the port that leads to the router.
type driver interface {
	// SystemConfig builds the whole system_cfg. want may be nil, for a switch
	// that nobody has set anything on.
	SystemConfig(ntpServer string, want *desired.Config, mgmt int) string
	// MgmtConfig builds mgmt_cfg. authKey is only given during adoption.
	MgmtConfig(cfgVersion, informURL, authKey string, led bool) string
	// PortLines are the lines of system_cfg about one port.
	PortLines(c desired.Config, port, mgmt int) []string
}

// drivers are the switches that can be adopted, by the model they report.
var drivers = map[string]driver{
	flexmini.Model: flexmini.Driver{},
}

// supported reports why a switch cannot be adopted, if it cannot.
func (d *device) supported() error {
	if drivers[d.Model] == nil {
		return fmt.Errorf("%w: %q", ErrModel, d.Model)
	}
	return nil
}

// driver is only for a switch that is adopted, or being adopted. One that
// reports a model we do not know after that is still written to as a Flex Mini.
func (d *device) driver() driver {
	if v := drivers[d.Model]; v != nil {
		return v
	}
	return flexmini.Driver{}
}

// override returns cfg with each key=value line put in place of the one that
// has the same key, or added at the end.
func override(cfg string, lines []string) string {
	out := strings.Split(strings.TrimSuffix(cfg, "\n"), "\n")
next:
	for _, l := range lines {
		k, _, _ := strings.Cut(l, "=")
		for i := range out {
			if strings.HasPrefix(out[i], k+"=") {
				out[i] = l
				continue next
			}
		}
		out = append(out, l)
	}
	return strings.Join(out, "\n") + "\n"
}
