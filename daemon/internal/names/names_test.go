package names

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"unifi-unplugged/daemon/internal/hosttools"
)

func TestTable(t *testing.T) {
	hosttools.UCI(t, hosttools.Releases[0])
	dir := t.TempDir()
	put := func(name, s string) string {
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, []byte(s), 0o600); err != nil {
			t.Fatal(err)
		}
		return p
	}
	put("dhcp", "config host\n\toption name 'desk'\n\tlist mac '00:00:5E:00:53:21'\n\tlist mac '00:00:5e:00:53:22'\n\toption ip '192.0.2.21'\n")
	leases := put("leases", strings.Join([]string{
		"1 00:00:5e:00:53:21 192.0.2.99 other-name *",
		"1 00:00:5e:00:53:23 192.0.2.23 foh-laptop 01:00",
		"1 00:00:5e:00:53:24 192.0.2.24 * *",
		"1 00:00:5e:00:53:26 192.0.2.26 " + strings.Repeat("x", 300) + " *",
		"short line", ""}, "\n"))
	arp := put("arp", `IP address       HW type     Flags       HW address            Mask     Device
192.0.2.25       0x1         0x2         00:00:5e:00:53:25     *        br-lan
192.0.2.40       0x1         0x0         00:00:5e:00:53:40     *        br-lan
192.0.2.41       0x1         0x2         00:00:00:00:00:00     *        br-lan
`)
	got := New(dir, leases, arp).Table()
	for mac, want := range map[string]Device{
		"00:00:5e:00:53:21": {"desk", "192.0.2.99"}, // the static name, the address in use
		"00:00:5e:00:53:22": {"desk", "192.0.2.21"},
		"00:00:5e:00:53:23": {"foh-laptop", "192.0.2.23"},
		"00:00:5e:00:53:24": {"", "192.0.2.24"},
		"00:00:5e:00:53:25": {"", "192.0.2.25"},
		"00:00:5e:00:53:26": {strings.Repeat("x", maxName), "192.0.2.26"},
	} {
		if got[mac] != want {
			t.Errorf("%s is %+v, want %+v", mac, got[mac], want)
		}
	}
	if len(got) != 6 {
		t.Errorf("%d devices: %v", len(got), got)
	}
	if n := New(filepath.Join(dir, "none"), "none", "none").Table(); len(n) != 0 {
		t.Errorf("no files: %v", n)
	}
}
