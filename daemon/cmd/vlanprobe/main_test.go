package main

import (
	"bytes"
	"context"
	"net"
	"os"
	"os/exec"
	"strings"
	"syscall"
	"testing"
)

var testMAC = net.HardwareAddr{0, 0, 0x5e, 0, 0x53, 1}

func TestFrameRoundTrip(t *testing.T) {
	for _, v := range []int{untagged, 1, 30, 4094} {
		p := probe{Run: 7, Seq: 3, Count: 9, VLAN: v}
		f := p.frame(testMAC)
		r, ok := parse(f, untagged)
		got, isProbe := r.probe()
		if !ok || !isProbe || got != p || r.VLAN != v || r.Src.String() != testMAC.String() || len(f) != minFrame+4 {
			t.Errorf("VLAN %d came back as %+v in %+v", v, got, r)
		}
	}
}

func TestParseIgnoresJunk(t *testing.T) {
	for _, b := range [][]byte{nil, make([]byte, 13), make([]byte, 14), {12: 0x88, 13: 0xb5}} {
		if r, ok := parse(b, untagged); ok {
			if _, ok := r.probe(); ok {
				t.Errorf("%x was taken for a test frame", b)
			}
		}
	}
}

func TestTallyReportsChangedTagsAndDuplicates(t *testing.T) {
	c := newTally(false)
	for i, tag := range []int{30, 30, untagged, 20} {
		r, _ := parse(probe{1, uint32(i), 5, untagged}.frame(testMAC), tag)
		p := probe{1, uint32(i), 5, 30}
		full, _ := parse(p.frame(testMAC), untagged)
		full.VLAN = r.VLAN
		c.add(full)
		if i == 0 {
			c.add(full)
		}
	}
	want := "burst sent tagged 30: 4 of 5 test frames arrived (and 1 duplicates)\n  1 arrived untagged\n  1 arrived tagged 20\n  3 arrived tagged 30\n"
	if c.String() != want {
		t.Errorf("got:\n%s", c)
	}
}

func TestBadArguments(t *testing.T) {
	for _, a := range []string{"", "-send lan -listen lan", "-send lan -vlan 4095", "-send lan -count 0", "-send lan extra"} {
		if err := run(context.Background(), strings.Fields(a), &bytes.Buffer{}); err == nil {
			t.Errorf("%q was accepted", a)
		}
	}
}

// TestRealSockets runs the tool over virtual cables in a private network
// namespace, so it needs no root and touches no real port. "plan" is a bridge
// member like the router's own port. The kernel hides tags from
// listeners in ways only a real socket shows.
func TestRealSockets(t *testing.T) {
	if os.Getenv("VLANPROBE_NS") == "" {
		if _, err := exec.LookPath("ip"); err != nil {
			t.Skip("needs the ip command")
		}
		c := exec.Command(os.Args[0], "-test.run=^TestRealSockets$", "-test.v")
		c.Env = append(os.Environ(), "VLANPROBE_NS=1")
		c.SysProcAttr = &syscall.SysProcAttr{
			Cloneflags:  syscall.CLONE_NEWUSER | syscall.CLONE_NEWNET,
			UidMappings: []syscall.SysProcIDMap{{ContainerID: 0, HostID: os.Getuid(), Size: 1}},
			GidMappings: []syscall.SysProcIDMap{{ContainerID: 0, HostID: os.Getgid(), Size: 1}},
		}
		var out bytes.Buffer
		c.Stdout, c.Stderr = &out, &out
		if err := c.Start(); err != nil {
			t.Skipf("this machine does not allow private network namespaces: %v", err)
		}
		if err := c.Wait(); err != nil {
			t.Fatalf("%v\n%s", err, out.String())
		}
		return
	}

	for _, a := range []string{
		"link add name plan type veth peer name far", // plan is the lan port
		"link add name br-plan type bridge",
		"link set dev plan master br-plan",
		"link set dev plan up", "link set dev far up", "link set dev br-plan up",
		"link add name off type dummy",
		"link add name dead type veth peer name dead2", "link set dev dead up",
	} {
		if b, err := exec.Command("ip", strings.Fields(a)...).CombinedOutput(); err != nil {
			t.Fatalf("ip %s: %v %s", a, err, b)
		}
	}
	probe := func(args string) (string, error) {
		var out bytes.Buffer
		err := run(context.Background(), strings.Fields(args), &out)
		return out.String(), err
	}
	for _, c := range []struct{ args, want string }{
		{"-send far -listen plan -vlan 30 -count 200 -for 300ms", "tagged 30: 200 of 200 test frames arrived\n  200 arrived tagged 30\n"},
		{"-send plan -listen far -vlan 30 -count 200 -for 300ms", "tagged 30: 200 of 200 test frames arrived\n  200 arrived tagged 30\n"},
		{"-send far -listen plan -count 200 -for 300ms", "untagged: 200 of 200 test frames arrived\n  200 arrived untagged\n"},
		{"-send far -listen br-plan -vlan 30 -count 50 -for 300ms", "50 arrived tagged 30\n"},
		{"-send far -vlan 30 -count 5", "sent 5 frames tagged 30 on far\n"},
		{"-listen dead -for 200ms", "no link (cable out?), so nothing can arrive"},
		{"-listen dead -for 200ms", "no test frames arrived"},
	} {
		out, err := probe(c.args)
		if err != nil || !strings.Contains(out, c.want) || strings.Contains(out, "warning") {
			t.Errorf("%s: %v\n%s", c.args, err, out)
		}
	}
	for args, want := range map[string]string{
		"-send dead":  "no link",
		"-listen off": "ip link set off up",
		"-send gone":  "gone",
	} {
		if _, err := probe(args); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %v", args, err)
		}
	}
}
