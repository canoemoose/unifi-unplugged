package controller

import (
	"reflect"
	"testing"
	"time"

	"unifi-unplugged/daemon/internal/fallback"
	"unifi-unplugged/daemon/internal/flexminitest"
)

func TestMisplaced(t *testing.T) {
	const fresh, phone = "00:00:5e:00:53:31", "00:00:5e:00:53:32"
	v := routerHas(20, 30)
	for i := range v.t.Networks {
		v.t.Networks[i].Subnet = []string{"192.0.2.0/28", "192.0.2.16/28", "192.0.2.32/28"}[i]
	}
	b, a := pagesBench(t, v)
	z := flexminitest.New(t, mac2)
	b.adopt(z)
	a.Neighbours = map[int][]string{5: {mac2, fresh}, 2: {phone}}
	z.Neighbours = map[int][]string{1: {mac1, phone}, 3: {fresh}}
	b.checkIn(a)
	b.checkIn(z)

	see := func(what, name, ip string, want ...Misplaced) {
		t.Helper()
		b.cfg.Names = fakeNames{fresh: {Name: name, IP: ip}, phone: {Name: "phone", IP: "192.0.2.21"}}
		if got := b.Overview().Misplaced; len(got) != len(want) || len(want) > 0 && !reflect.DeepEqual(got, want) {
			t.Errorf("%s: %+v, want %+v", what, got, want)
		}
	}
	z2 := b.devices[mac2].title()
	see("on VLAN 20", fallback.Hostname, "192.0.2.20", Misplaced{fresh, 20, mac2, z2, 3})
	see("on the untagged network", fallback.Hostname, "192.0.2.5")
	see("not a switch", "laptop", "192.0.2.20")
	see("no address", fallback.Hostname, "")
	see("somewhere else", fallback.Hostname, "198.51.100.7")

	a.Neighbours, z.Neighbours = map[int][]string{5: {mac2}}, nil
	b.checkIn(a)
	b.checkIn(z)
	see("plugged into the router", fallback.Hostname, "192.0.2.20", Misplaced{MAC: fresh, VLAN: 20})

	b.checkIn(flexminitest.New(t, fresh))
	b.tick(time.Second)
	see("once it has checked in", fallback.Hostname, "192.0.2.20")
}
