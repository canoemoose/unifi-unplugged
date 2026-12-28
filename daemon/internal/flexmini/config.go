package flexmini

import (
	"fmt"
	"strings"
)

// Model is the model string a Flex Mini reports.
const Model = "USMINI"

// MgmtConfig builds mgmt_cfg. authKey is only given during adoption. Every
// entry must start its own line: the switch ignores authkey= and cfgversion=
// anywhere else (spec section 4).
//
// The entries are those Flex Direct (MIT) sends, from src/policy.mjs.
func MgmtConfig(cfgVersion, informURL, authKey string) string {
	lines := []string{
		"capability=notif,fastapply-bg,notif-assoc-stat",
		"selfrun_guest_mode=pass",
		"cfgversion=" + cfgVersion,
		"led_enabled=true",
		"inform_url=" + informURL,
		"use_aes_gcm=true",
		"report_crash=true",
	}
	if authKey != "" {
		lines = append(lines, "authkey="+authKey)
	}
	return strings.Join(lines, "\n") + "\n"
}

// SystemConfig builds the smallest system_cfg that completes adoption: DHCP
// on the management VLAN a factory switch already uses. It has no switch.port
// lines, so it says nothing about any port. Port config is M3.
//
// ntpServer is the router, not a public pool, because the kit is usually
// offline (spec 5.8). Based on defaultSystemConfig in Flex Direct (MIT).
func SystemConfig(ntpServer string) string {
	return strings.Join([]string{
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
	}, "\n") + "\n"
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
