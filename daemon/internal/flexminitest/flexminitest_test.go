package flexminitest

import (
	"encoding/json"
	"testing"

	"unifi-unplugged/daemon/internal/wire"
)

// nextInform decodes the switch's next inform.
func nextInform(t *testing.T, f *Switch) map[string]any {
	t.Helper()
	m, err := wire.Open(f.Packet(), f.Key())
	if err != nil {
		t.Fatal(err)
	}
	var out map[string]any
	if err := json.Unmarshal(m.Payload, &out); err != nil {
		t.Fatal(err)
	}
	return out
}

func send(t *testing.T, f *Switch, version, system string) {
	t.Helper()
	b, _ := json.Marshal(map[string]string{"_type": "setparam", "cfgversion": version, "system_cfg": system,
		"mgmt_cfg": "cfgversion=" + version + "\nauthkey=00112233445566778899aabbccddeeff\n"})
	p, err := wire.Seal(f.MAC, b, f.Key(), true)
	if err != nil {
		t.Fatal(err)
	}
	f.Receive(p)
}

// The behaviour in docs/development/findings/P2-flex-mini.md that the daemon relies on.
func TestBehavesAsMeasured(t *testing.T) {
	f := New(t, "00:00:5e:00:53:10")
	send(t, f, "v1", "switch.port.2.pvid=1\nswitch.port.3.status=disabled\nswitch.port.4.opmode=mirror\nswitch.port.4.mirror_port=5\n"+
		"switch.port.5.isolation=enabled\nswitch.port.5.name=Stage left\nswitch.vlan.2.port.2.mode=exclude\nnonsense=1\n")
	for n, want := range map[int]Port{1: {}, 2: {PVID: 1}, 3: {Off: true}, 4: {MirrorOf: 5}, 5: {Isolated: true, Name: "Stage left"}} {
		if got := f.Port(n); got != want {
			t.Errorf("port %d is %+v, want %+v", n, got, want)
		}
	}
	m := nextInform(t, f)
	if m["cfgversion"] != "v1" {
		t.Error("a config with unknown lines must still be confirmed")
	}
	if m["port_table"] != nil {
		t.Error("the first inform after a config must have no port_table")
	}
	table := nextInform(t, f)["port_table"].([]any)
	if len(table) != Ports || table[2].(map[string]any)["enable"] != false || table[1].(map[string]any)["enable"] != true {
		t.Errorf("port_table: %v", table)
	}
	send(t, f, "v2", "switch.mtu=9216\n")
	for n := 1; n <= Ports; n++ {
		if f.Port(n) != (Port{}) {
			t.Errorf("port %d did not go back to normal", n)
		}
	}
}

func TestCheckUplink(t *testing.T) {
	for _, l := range []string{"pvid=1", "status=disabled", "isolation=enabled", "opmode=mirror", "mirror_port=2"} {
		if CheckUplink("a=b\nswitch.port.3."+l+"\n", 3) == nil {
			t.Errorf("%s was allowed", l)
		}
		if err := CheckUplink("switch.port.2."+l+"\n", 3); err != nil {
			t.Error(err)
		}
	}
	if err := CheckUplink("switch.port.3.opmode=switch\nswitch.port.3.name=x\nswitch.port.2.mirror_port=3\n", 3); err != nil {
		t.Error(err)
	}
}
