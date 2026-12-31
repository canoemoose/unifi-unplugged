package flexmini

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"unifi-unplugged/daemon/internal/desired"
	"unifi-unplugged/daemon/internal/flexminitest"
)

// Every row of the table in docs/development/m3-scope.md, for port 2, switched on and then
// back to normal.
func TestPortLines(t *testing.T) {
	type edit = func(*desired.Config)
	for name, tc := range map[string]struct {
		edit edit
		want []string // beside opmode=switch
	}{
		"trunk":            {func(*desired.Config) {}, nil},
		"access":           {func(c *desired.Config) { c.Ports[1].Mode, c.Ports[1].VLAN = desired.Access, 20 }, []string{"pvid=20"}},
		"access on VLAN 1": {func(c *desired.Config) { c.Ports[1].Mode, c.Ports[1].VLAN = desired.Access, 1 }, []string{"pvid=1"}},
		"off":              {func(c *desired.Config) { c.Ports[1].Enabled = false }, []string{"status=disabled"}},
		"isolated":         {func(c *desired.Config) { c.Ports[1].Isolated = true }, []string{"isolation=enabled"}},
		"name":             {func(c *desired.Config) { c.Ports[1].Name = "Stage left" }, []string{"name=Stage left"}},
		"mirror source":    {func(c *desired.Config) { c.Mirror = &desired.Mirror{Source: 2, Dest: 3} }, nil},
		"mirror":           {func(c *desired.Config) { c.Mirror = &desired.Mirror{Source: 5, Dest: 2} }, []string{"opmode=mirror", "mirror_port=5"}},
		"mirror and access": {func(c *desired.Config) {
			c.Mirror = &desired.Mirror{Source: 5, Dest: 2}
			c.Ports[1].Mode, c.Ports[1].VLAN = desired.Access, 20
		}, []string{"opmode=mirror", "mirror_port=5", "pvid=20"}},
	} {
		c := desired.Default()
		tc.edit(&c)
		var want []string
		if !slices.Contains(tc.want, "opmode=mirror") {
			want = []string{"switch.port.2.opmode=switch"}
		}
		for _, l := range tc.want {
			want = append(want, "switch.port.2."+l)
		}
		got := flex.PortLines(c, 2, 1)
		slices.Sort(got)
		slices.Sort(want)
		if !slices.Equal(got, want) {
			t.Errorf("%s: got %q, want %q", name, got, want)
		}
	}
	if got := flex.PortLines(desired.Default(), 2, 1); len(got) != 1 || got[0] != "switch.port.2.opmode=switch" {
		t.Errorf("back to normal: %q", got)
	}
}

func TestLED(t *testing.T) {
	for _, on := range []bool{true, false} {
		if cfg := flex.MgmtConfig("v", "http://unifi:8080/inform", "", on); !strings.Contains(cfg, fmt.Sprintf("\nled_enabled=%t\n", on)) {
			t.Errorf("LED %t:\n%s", on, cfg)
		}
	}
}

// Whatever is wanted and wherever the router is, that port stays safe.
func TestManagementPortNeverGetsAForbiddenLine(t *testing.T) {
	for mgmt := 1; mgmt <= desired.Ports; mgmt++ {
		for dest := 0; dest <= desired.Ports; dest++ {
			c := desired.Default()
			for i := range c.Ports {
				c.Ports[i] = desired.Port{Port: i + 1, Name: "x", Mode: desired.Access, VLAN: 1, Isolated: true}
			}
			if dest > 0 {
				c.Mirror = &desired.Mirror{Source: dest%desired.Ports + 1, Dest: dest}
			}
			cfg := flex.SystemConfig("unifi", &c, mgmt)
			if err := flexminitest.CheckUplink(cfg, mgmt); err != nil {
				t.Errorf("mirror to %d: %v", dest, err)
			}
			if err := flexminitest.CheckSystemCfg(cfg); err != nil {
				t.Error(err)
			}
		}
	}
}

func TestNoWantedConfigSaysNothingAboutPorts(t *testing.T) {
	if cfg := flex.SystemConfig("unifi", nil, 1); strings.Contains(cfg, "switch.port.") {
		t.Error(cfg)
	}
}

var flex Driver
