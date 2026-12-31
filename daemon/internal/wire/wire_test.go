package wire

import (
	"bytes"
	"errors"
	"net"
	"os"
	"strings"
	"testing"

	"oddparts.dev/unifi-emu/inform"
)

const testKey = "00112233445566778899aabbccddeeff"

var testMAC = net.HardwareAddr{0, 0, 0x5e, 0, 0x53, 0x10}

// Replies we write must be readable by unifi-emu, an independent codec.
func TestSealIsReadByUnifiEmu(t *testing.T) {
	for _, gcm := range []bool{false, true} {
		for n := range 40 { // every CBC padding length
			want := []byte(`"` + strings.Repeat("x", n) + `"`)
			b, err := Seal(testMAC, want, testKey, gcm)
			if err != nil {
				t.Fatal(err)
			}
			p, err := inform.Decode(b, testKey)
			if err != nil {
				t.Fatalf("gcm=%v n=%d: %v", gcm, n, err)
			}
			if !bytes.Equal(p.Payload, want) || !bytes.Equal(p.MAC[:], testMAC) {
				t.Fatalf("gcm=%v n=%d: round trip changed the packet", gcm, n)
			}
		}
	}
}

// The payload is a scrubbed capture from a real Flex Mini, repacked the way
// the switch sends it: uncompressed, in both cipher modes.
func TestOpenRealPayload(t *testing.T) {
	want, err := os.ReadFile("../../../test/golden/flexmini-2.1.6.762-factory-inform.json")
	if err != nil {
		t.Fatal(err)
	}
	for _, gcm := range []bool{false, true} {
		b, err := Seal(testMAC, want, DefaultKey, gcm)
		if err != nil {
			t.Fatal(err)
		}
		m, err := Open(b, testKey, "", DefaultKey)
		if err != nil {
			t.Fatal(err)
		}
		if m.Key != DefaultKey || m.GCM != gcm || !bytes.Equal(m.Payload, want) {
			t.Errorf("gcm=%v: key=%s gcm=%v", gcm, m.Key, m.GCM)
		}
	}
}

func TestOpenRejects(t *testing.T) {
	good, _ := Seal(testMAC, []byte(`{"a":1}`), testKey, true)
	change := func(f func(b []byte) []byte) []byte { return f(bytes.Clone(good)) }

	if _, err := Open(good, DefaultKey); !errors.Is(err, ErrNoKey) {
		t.Errorf("wrong key: %v", err)
	}
	notObject, _ := Seal(testMAC, []byte(`[1]`), testKey, false)
	plain := append(change(func(b []byte) []byte { b[15] = 0; b[39] = 7; return b[:40] }), `{"a":1}`...)
	for name, b := range map[string][]byte{
		"not an object": notObject,
		"unencrypted":   plain,
		"snappy":        change(func(b []byte) []byte { b[15] |= 4; return b }),
		"tampered":      change(func(b []byte) []byte { b[45] ^= 1; return b }),
		"truncated":     good[:50],
		"short":         good[:20],
		"empty":         nil,
		"long":          change(func(b []byte) []byte { return append(b, make([]byte, MaxPacket)...) }),
		"bad length":    change(func(b []byte) []byte { b[36] = 0xff; return b }),
	} {
		if _, err := Open(b, testKey); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}

// unifi-emu compresses all it writes, in both cipher modes. A small packet must
// not be able to grow into something that fills the router's memory.
func TestOpenCompressed(t *testing.T) {
	for _, size := range []int{10, 50 << 10, 1 << 20} {
		p := inform.Packet{Payload: []byte(`{"a":"` + strings.Repeat("x", size) + `"}`)}
		copy(p.MAC[:], testMAC)
		cbc, err := p.Encode(testKey)
		if err != nil {
			t.Fatal(err)
		}
		gcm, err := p.EncodeGCM(testKey)
		if err != nil {
			t.Fatal(err)
		}
		for mode, b := range map[string][]byte{"cbc": cbc, "gcm": gcm} {
			m, err := Open(b, testKey)
			if size > MaxPacket {
				if err == nil {
					t.Errorf("%s: %d bytes became %d and were accepted", mode, len(b), len(m.Payload))
				}
			} else if err != nil || !bytes.Equal(m.Payload, p.Payload) {
				t.Errorf("%s, %d bytes: %v", mode, size, err)
			}
		}
	}
}
