package flexmini

import (
	"fmt"
	"strings"

	"unifi-unplugged/daemon/internal/desired"
)

// Model is the model string a Flex Mini reports.
const Model = "USMINI"

// MgmtConfig builds mgmt_cfg. authKey is only given during adoption. Every
// entry must start its own line: the switch ignores authkey= and cfgversion=
// anywhere else (spec section 4).
//
// The entries are those Flex Direct (MIT) sends, from src/policy.mjs.
func MgmtConfig(cfgVersion, informURL, authKey string, led bool) string {
	lines := []string{
		"capability=notif,fastapply-bg,notif-assoc-stat",
		"selfrun_guest_mode=pass",
		"cfgversion=" + cfgVersion,
		fmt.Sprintf("led_enabled=%t", led),
		"inform_url=" + informURL,
		"use_aes_gcm=true",
		"report_crash=true",
	}
	if authKey != "" {
		lines = append(lines, "authkey="+authKey)
	}
	return strings.Join(lines, "\n") + "\n"
}

// SystemConfig builds system_cfg: DHCP on the management VLAN a factory switch
// already uses, then the ports. With no wanted config it has no switch.port
// lines, so it says nothing about any port, which is enough to adopt.
//
// mgmt is the port that leads to the router (see PortLines). ntpServer is the
// router, not a public pool, because the kit is usually offline (spec 5.8).
// The fixed lines are based on defaultSystemConfig in Flex Direct (MIT).
func SystemConfig(ntpServer string, want *desired.Config, mgmt int) string {
	lines := []string{
		"users.status=disabled",
		"vlan.status=disabled",
		"bridge.status=disabled",
		"netconf.status=enabled",
		"netconf.1.status=enabled",
		"netconf.1.devname=eth0",
		"netconf.1.ip=0.0.0.0",
		"netconf.1.autoip.status=disabled",
		"netconf.1.promisc=enabled",
		"netconf.1.up=enabled",
		"dhcpc.status=enabled",
		"dhcpc.1.status=enabled",
		"dhcpc.1.devname=eth0",
		"route.status=enabled",
		"resolv.status=enabled",
		"resolv.nameserver.1.status=disabled",
		"resolv.nameserver.2.status=disabled",
		"switch.managementvlan=1",
		"switch.jumboframes=disabled",
		"switch.mtu=9216",
		"ntpclient.status=enabled",
		"ntpclient.1.status=enabled",
		fmt.Sprintf("ntpclient.1.server=%s", ntpServer),
	}
	if want != nil {
		for n := 1; n <= desired.Ports; n++ {
			lines = append(lines, PortLines(*want, n, mgmt)...)
		}
	}
	return strings.Join(lines, "\n") + "\n"
}

// PortLines builds the lines for port n, in the forms seen working in P2
// (docs/findings/P2-flex-mini.md). The normal state of a setting is no line.
//
// Port mgmt leads to the router. It only ever gets a name and
// opmode=switch, whatever the config says: even pvid=1 would cut every other
// VLAN off from the router, and nothing could undo it.
func PortLines(c desired.Config, n, mgmt int) []string {
	p := c.Ports[n-1]
	var out []string
	add := func(k string, v any) { out = append(out, fmt.Sprintf("switch.port.%d.%s=%v", n, k, v)) }
	if p.Name != "" {
		add("name", p.Name)
	}
	mirror := c.Mirror != nil && c.Mirror.Dest == n && n != mgmt
	if mirror {
		add("opmode", "mirror")
		add("mirror_port", c.Mirror.Source)
	} else {
		add("opmode", "switch")
	}
	if n == mgmt {
		return out
	}
	// The pvid line is what makes an access port, so VLAN 1 needs it too. P2
	// did not try one on a mirror port, so that stays a trunk.
	if p.Mode == desired.Access && !mirror {
		add("pvid", p.VLAN)
	}
	if p.Isolated {
		add("isolation", "enabled")
	}
	if !p.Enabled {
		add("status", "disabled")
	}
	return out
}

// Override returns cfg with each key=value line put in place of the one that
// has the same key, or added at the end.
func Override(cfg string, lines []string) string {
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
