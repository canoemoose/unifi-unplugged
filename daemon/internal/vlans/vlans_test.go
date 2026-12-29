package vlans

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"unifi-unplugged/daemon/internal/hosttools"
)

// read runs a settings file through the real uci of both OpenWrt releases.
func read(t *testing.T, text, port string) Table {
	t.Helper()
	var out Table
	for i, release := range hosttools.Releases {
		hosttools.UCI(t, release)
		dir := t.TempDir()
		if err := os.WriteFile(filepath.Join(dir, "network"), []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
		got := NewReader(dir, "lan", port).Table()
		if i > 0 && fmt.Sprint(got) != fmt.Sprint(out) {
			t.Errorf("the releases differ:\n%+v\n%+v", out, got)
		}
		out = got
	}
	return out
}

func golden(t *testing.T, name string) string {
	t.Helper()
	b, err := os.ReadFile("../../../test/golden/network/" + name + ".network")
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// short is a table in a form that is easy to compare.
func short(t Table) string {
	out := []string{t.Port, string(t.Layout)}
	for _, n := range t.Networks {
		tag := "u"
		if n.Tagged {
			tag = "t"
		}
		out = append(out, fmt.Sprintf("%d%s:%s:%s", n.VLAN, tag, n.Name, n.Subnet))
	}
	for _, p := range t.Problems {
		out = append(out, "!"+string(p.Code))
	}
	return strings.Join(out, " ")
}

func want(t *testing.T, got Table, want string) {
	t.Helper()
	if s := short(got); s != want {
		t.Errorf("\n got %s\nwant %s\n%+v", s, want, got.Problems)
	}
}

const (
	swconfig = `
config switch
	option name 'switch0'

config switch_vlan
	option device 'switch0'
	option vlan '1'
	option ports '1 2 3 6t'

config switch_vlan
	option device 'switch0'
	option vlan '2'
	option ports '0 6t'

config switch_vlan
	option device 'switch0'
	option vlan '3'
	option vid '20'
	option ports '1t 2t 3t 6t'

config device
	option name 'br-lan'
	option type 'bridge'
	list ports 'eth0.1'

config interface 'lan'
	option device 'br-lan'
	option ipaddr '192.0.2.1'
	option netmask '255.255.255.240'

config interface 'wan'
	option device 'eth0.2'

config interface 'show'
	option device 'eth0.20'
	list ipaddr '192.0.2.49/28'
`
	lanBridge = `
config device
	option name 'br-lan'
	option type 'bridge'
	list ports 'lan1'

config interface 'lan'
	option device 'br-lan'
	option ipaddr '192.0.2.1'
	option netmask '255.255.255.0'
`
)

func TestLayouts(t *testing.T) {
	const lan = "1u:Main Network:192.0.2.0/28"
	for name, tc := range map[string]struct{ text, port, want string }{
		"no VLANs, as from GL":         {golden(t, "gl-no-vlans"), "", "lan plain " + lan + " !none-tagged"},
		"GL's own pages":               {golden(t, "gl-page-vlans"), "", "lan gl " + lan + " 20t:show:192.0.2.48/28 30t:lighting:192.0.2.64/28"},
		"bridge-vlan":                  {golden(t, "gl-bridge-vlan"), "", "lan bridge-vlan " + lan + " 20t:show:192.0.2.48/28 30t:lighting:192.0.2.64/28"},
		"a mix":                        {golden(t, "gl-mixed"), "", "lan mixed " + lan + " 20t:show:192.0.2.48/28 30t:lighting:192.0.2.64/28 !mixed"},
		"swconfig":                     {swconfig, "", "1, 2, 3 swconfig 1u:lan:192.0.2.0/28 20t:show:192.0.2.48/28"},
		"swconfig, one socket differs": {strings.Replace(swconfig, "'1t 2t 3t 6t'", "'1t 6t'", 1), "", " unknown !unknown"},
		"swconfig, that socket":        {strings.Replace(swconfig, "'1t 2t 3t 6t'", "'1t 6t'", 1), "1", "1 swconfig 1u:lan:192.0.2.0/28 20t:show:192.0.2.48/28"},
		"802.1q by name": {lanBridge + "config interface 'show'\n\toption device 'br-lan.20'\n", "",
			"lan1 8021q 1u:lan:192.0.2.0/24 20t:show:"},
		"802.1q with a device section": {lanBridge + "config device\n\toption type '8021q'\n\toption ifname 'br-lan'\n\toption vid '30'\n\toption name 'desk'\n" +
			"config interface 'show6'\n\toption device 'desk'\n\toption proto 'dhcpv6'\nconfig interface 'show'\n\toption device 'desk'\n\toption ipaddr '10.30.0.1/16'\n", "",
			"lan1 8021q 1u:lan:192.0.2.0/24 30t:show:10.30.0.0/16"},
		"802.1q, no bridge": {"config interface 'lan'\n\toption device 'eth1'\nconfig interface 'show'\n\toption device 'eth1.20'\n", "",
			"eth1 8021q 1u:lan: 20t:show:"},
		"a VLAN with no interface": {strings.Replace(golden(t, "gl-bridge-vlan"), "option device 'br-lan.30'", "option device 'elsewhere'", 1), "",
			"lan bridge-vlan " + lan + " 20t:show:192.0.2.48/28 30t::"},
		"old style bridge": {"config interface 'lan'\n\toption type 'bridge'\n\toption ifname 'eth0 eth1'\n", "", "eth0, eth1 plain 1u:lan: !none-tagged"},
	} {
		t.Run(name, func(t *testing.T) { want(t, read(t, tc.text, tc.port), tc.want) })
	}
}

// guest and iot are in every file from the router, turned off.
func TestDisabledAndOtherPortsAreNotOffered(t *testing.T) {
	for _, f := range []string{"gl-no-vlans", "gl-page-vlans", "gl-bridge-vlan"} {
		for _, n := range read(t, golden(t, f), "").Networks {
			if n.VLAN == 9 || n.VLAN == 10 {
				t.Errorf("%s offers %+v", f, n)
			}
		}
	}
	// On the port, but turned off; then on, but not on the port.
	off := strings.Replace(golden(t, "gl-page-vlans"), "option vlan_id '20'", "option vlan_id '20'\n\toption disabled '1'", 1)
	want(t, read(t, off, ""), "lan gl 1u:Main Network:192.0.2.0/28 30t:lighting:192.0.2.64/28")
	away := strings.Replace(golden(t, "gl-page-vlans"), "\tlist ports 'lan.20'\n", "", 1)
	want(t, read(t, away, ""), "lan gl 1u:Main Network:192.0.2.0/28 30t:lighting:192.0.2.64/28")
}

func TestUntaggedMustBeVLAN1(t *testing.T) {
	gl := golden(t, "gl-page-vlans")
	luci := golden(t, "gl-bridge-vlan")
	for name, tc := range map[string]struct {
		text string
		code Code
		vlan int
	}{
		// What GL's Ethernet Port page does when another VLAN is made the untagged one.
		"GL, 20 untagged":                  {strings.NewReplacer("list ports 'lan'", "list ports 'lan.1'", "list ports 'lan.20'", "list ports 'lan'").Replace(gl), UntaggedOther, 20},
		"GL, port moved away from the LAN": {strings.NewReplacer("\tlist ports 'lan'\n", "", "list ports 'lan.20'", "list ports 'lan'", "\tlist ports 'lan.30'\n", "").Replace(gl), UntaggedOther, 20},
		"GL, nothing untagged":             {strings.Replace(gl, "\tlist ports 'lan'\n", "", 1), NoUntagged, 0},
		"GL, only 1 tagged":                {strings.Replace(gl, "list ports 'lan'", "list ports 'lan.1'", 1), Tagged1, 1},
		"LuCI, 20 untagged":                {strings.NewReplacer("'lan:u*'", "'lan:t'", "option vlan '20'\n\tlist ports 'lan:t'", "option vlan '20'\n\tlist ports 'lan:u*'").Replace(luci), UntaggedOther, 20},
		"LuCI, 1 tagged":                   {strings.Replace(luci, "'lan:u*'", "'lan:t'", 1), Tagged1, 1},
		"LuCI, 1 not there":                {strings.Replace(luci, "'lan:u*'", "'other'", 1), "", 0},
		"plain LAN with a number":          {strings.Replace(gl, "option display_name 'main'", "option display_name 'main'\n\toption vlan_id '5'", 1), UntaggedOther, 5},
	} {
		t.Run(name, func(t *testing.T) {
			got := read(t, tc.text, "")
			if tc.code == "" { // two ports that differ
				if got.Unsure() == nil {
					t.Errorf("got %s", short(got))
				}
				return
			}
			if p := got.Blocked(); p == nil || p.Code != tc.code || p.VLAN != tc.vlan {
				t.Errorf("got %+v in %s, want %s", p, short(got), tc.code)
			}
		})
	}
}

func TestNotUnderstood(t *testing.T) {
	for name, tc := range map[string]struct{ text, port string }{
		"no file content":   {"", ""},
		"no lan":            {"config interface 'wan'\n\toption device 'wan'\n", ""},
		"lan has no device": {"config interface 'lan'\n\toption proto 'static'\n", ""},
		"wrong uplink":      {golden(t, "gl-page-vlans"), "eth9"},
		"damaged":           {"config interface 'lan\n", ""},
		"empty bridge":      {strings.Replace(lanBridge, "\tlist ports 'lan1'\n", "", 1), ""},
	} {
		t.Run(name, func(t *testing.T) {
			got := read(t, tc.text, tc.port)
			if got.Unsure() == nil || got.Layout != Unknown || got.Networks == nil {
				t.Errorf("%+v", got)
			}
		})
	}
}

func TestReadsAgainWhenTheFileChanges(t *testing.T) {
	hosttools.UCI(t, hosttools.Releases[0])
	dir := t.TempDir()
	put := func(s string) { os.WriteFile(filepath.Join(dir, "network"), []byte(s), 0o600) }
	r := NewReader(dir, "lan", "")
	if r.Table().Unsure() == nil {
		t.Error("a missing file")
	}
	put(golden(t, "gl-no-vlans"))
	if r.Table().Find(20) != nil || r.Table().Unsure() != nil {
		t.Error("no VLANs yet")
	}
	put(golden(t, "gl-page-vlans"))
	if n := r.Table().Find(20); n == nil || n.Name != "show" || n.Interface != "vlan20" {
		t.Errorf("not read again: %+v", n)
	}
	// Someone is half way through an edit.
	if err := os.WriteFile(filepath.Join(dir, "network"), []byte("config interface 'lan"), 0o600); err != nil {
		t.Fatal(err)
	}
	if r.Table().Unsure() == nil {
		t.Error("a damaged file gave the old table")
	}
	put(golden(t, "gl-page-vlans"))
	if r.Table().Find(30) == nil {
		t.Error("did not recover")
	}
	if !slices.IsSortedFunc(r.Table().Networks, func(a, b Network) int { return a.VLAN - b.VLAN }) {
		t.Error("not in order")
	}
}
