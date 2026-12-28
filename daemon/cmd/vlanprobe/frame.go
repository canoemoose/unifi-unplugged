package main

import (
	"encoding/binary"
	"fmt"
	"net"
	"slices"
	"strings"
)

const (
	// etherType is the IEEE's "local experimental" number, which no real
	// protocol uses.
	etherType = 0x88b5
	tpidVLAN  = 0x8100
	magic     = "VLANPROB"
	untagged  = -1

	payloadLen = 8 + 4 + 4 + 4 + 2 // magic, run, sequence, count, VLAN sent
	minFrame   = 60                // Ethernet's minimum without the checksum
)

var broadcast = net.HardwareAddr{0xff, 0xff, 0xff, 0xff, 0xff, 0xff}

// probe is what one test frame says about itself. It repeats the VLAN it was
// sent on, so a changed or missing tag shows at the far end.
type probe struct {
	Run, Seq, Count uint32
	VLAN            int // untagged or 1 to 4094
}

func (p probe) frame(src net.HardwareAddr) []byte {
	f := slices.Concat(broadcast, src)
	v := uint16(0)
	if p.VLAN != untagged {
		v = uint16(p.VLAN)
		f = binary.BigEndian.AppendUint16(f, tpidVLAN)
		f = binary.BigEndian.AppendUint16(f, v)
	}
	f = binary.BigEndian.AppendUint16(f, etherType)
	f = append(f, magic...)
	f = binary.BigEndian.AppendUint32(f, p.Run)
	f = binary.BigEndian.AppendUint32(f, p.Seq)
	f = binary.BigEndian.AppendUint32(f, p.Count)
	f = binary.BigEndian.AppendUint16(f, v)
	// 4 over the minimum, so it is still long enough if a tag is removed.
	return append(f, make([]byte, minFrame+4-len(f))...)
}

// received is one frame as it was on the wire.
type received struct {
	Src, Dst net.HardwareAddr
	VLAN     int // the outer tag, or untagged. 0 is a real tag with no VLAN in it.
	Type     uint16
	Payload  []byte
}

// parse reads a frame. If the kernel took the tag out, tag holds it.
func parse(b []byte, tag int) (received, bool) {
	if len(b) < 14 {
		return received{}, false
	}
	r := received{Dst: slices.Clone(b[0:6]), Src: slices.Clone(b[6:12]), VLAN: tag, Type: binary.BigEndian.Uint16(b[12:14])}
	b = b[14:]
	if r.Type == tpidVLAN && tag == untagged && len(b) >= 4 {
		r.VLAN, r.Type, b = int(binary.BigEndian.Uint16(b)&0xfff), binary.BigEndian.Uint16(b[2:]), b[4:]
	}
	r.Payload = b
	return r, true
}

func (r received) probe() (probe, bool) {
	b := r.Payload
	if r.Type != etherType || len(b) < payloadLen || string(b[:8]) != magic {
		return probe{}, false
	}
	p := probe{Run: binary.BigEndian.Uint32(b[8:]), Seq: binary.BigEndian.Uint32(b[12:]), Count: binary.BigEndian.Uint32(b[16:]), VLAN: int(binary.BigEndian.Uint16(b[20:]))}
	if p.VLAN == 0 {
		p.VLAN = untagged
	}
	return p, true
}

func tagName(v int) string {
	switch v {
	case untagged:
		return "untagged"
	case 0:
		return "tagged 0 (priority only, no VLAN)"
	}
	return fmt.Sprintf("tagged %d", v)
}

// tally counts what arrived.
type tally struct {
	order  []uint32 // runs in order of arrival
	bursts map[uint32]*burst
	other  map[string]int // all other traffic, only counted if not nil
}

type burst struct {
	sent   probe
	seen   map[uint32]bool
	frames int
	tags   map[int]int
}

// maxOther bounds the list of other traffic.
const maxOther = 100

func newTally(all bool) *tally {
	t := &tally{bursts: map[uint32]*burst{}}
	if all {
		t.other = map[string]int{}
	}
	return t
}

func (t *tally) add(r received) {
	p, ok := r.probe()
	if !ok {
		if t.other != nil {
			k := fmt.Sprintf("%s > %s  type %04x  %s", r.Src, r.Dst, r.Type, tagName(r.VLAN))
			if _, known := t.other[k]; !known && len(t.other) >= maxOther {
				k = "anything else"
			}
			t.other[k]++
		}
		return
	}
	b := t.bursts[p.Run]
	if b == nil {
		b = &burst{sent: p, seen: map[uint32]bool{}, tags: map[int]int{}}
		t.bursts[p.Run] = b
		t.order = append(t.order, p.Run)
	}
	b.frames++
	b.seen[p.Seq] = true
	b.tags[r.VLAN]++
}

func (t *tally) String() string {
	var s strings.Builder
	if len(t.order) == 0 {
		fmt.Fprintln(&s, "no test frames arrived")
	}
	for _, run := range t.order {
		b := t.bursts[run]
		fmt.Fprintf(&s, "burst sent %s: %d of %d test frames arrived", tagName(b.sent.VLAN), len(b.seen), b.sent.Count)
		if extra := b.frames - len(b.seen); extra > 0 {
			fmt.Fprintf(&s, " (and %d duplicates)", extra)
		}
		fmt.Fprintln(&s)
		var tags []int
		for v := range b.tags {
			tags = append(tags, v)
		}
		slices.Sort(tags)
		for _, v := range tags {
			fmt.Fprintf(&s, "  %d arrived %s\n", b.tags[v], tagName(v))
		}
	}
	if t.other != nil {
		var keys []string
		for k := range t.other {
			keys = append(keys, k)
		}
		slices.SortFunc(keys, func(a, b string) int {
			if t.other[a] != t.other[b] {
				return t.other[b] - t.other[a]
			}
			return strings.Compare(a, b)
		})
		fmt.Fprintln(&s, "other traffic:")
		for _, k := range keys {
			fmt.Fprintf(&s, "  %6d  %s\n", t.other[k], k)
		}
	}
	return s.String()
}
