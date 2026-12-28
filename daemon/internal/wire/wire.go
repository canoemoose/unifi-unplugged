// Package wire is the controller's side of the inform packet format. Reading
// is unifi-emu's codec behind checks a controller needs; writing is ours,
// because unifi-emu always compresses and the Flex Mini's own packets are
// uncompressed (spec 6.1).
package wire

import (
	"bytes"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"sync"

	"oddparts.dev/unifi-emu/inform"
)

// DefaultKey is the public key every factory device uses.
const DefaultKey = inform.DefaultKey

const (
	headerLen = 40

	flagEncrypted = 0x01
	flagZlib      = 0x02
	flagSnappy    = 0x04
	flagGCM       = 0x08

	// MaxPacket is the largest request accepted. A real Flex Mini sends 3.5 KB.
	MaxPacket = 64 << 10
	// maxCompressed is lower because zlib can expand about 1000 times and
	// the decoder has no limit of its own: 16 KB can become at most 16 MB.
	maxCompressed = 16 << 10
)

// ErrNoKey means none of the offered keys opens the packet.
var ErrNoKey = errors.New("no known key opens this packet")

// Message is one decoded request.
type Message struct {
	Payload []byte // a JSON object
	Key     string // which of the offered keys opened it
	GCM     bool
}

// PeekMAC reads the sender's MAC from the unencrypted header. It is only a
// claim until Open succeeds.
func PeekMAC(b []byte) (net.HardwareAddr, error) {
	if len(b) < headerLen || string(b[:4]) != "TNBU" {
		return nil, errors.New("not an inform packet")
	}
	return net.HardwareAddr(bytes.Clone(b[8:14])), nil
}

// One decode at a time bounds the memory a burst of requests can use.
var decodeMu sync.Mutex

// Open tries keys in order and returns the first that yields a JSON object.
// CBC carries no integrity check, so valid JSON is what proves the key.
func Open(b []byte, keys ...string) (*Message, error) {
	if _, err := PeekMAC(b); err != nil {
		return nil, err
	}
	flags := binary.BigEndian.Uint16(b[14:16])
	switch {
	case flags&flagEncrypted == 0:
		// The decoder would accept this under any key at all.
		return nil, errors.New("packet is not encrypted")
	case flags&flagSnappy != 0:
		return nil, errors.New("snappy compression is not supported")
	case len(b) > MaxPacket, flags&flagZlib != 0 && len(b) > maxCompressed:
		return nil, fmt.Errorf("packet too large: %d bytes", len(b))
	}

	decodeMu.Lock()
	defer decodeMu.Unlock()
	for _, k := range keys {
		if k == "" {
			continue
		}
		p, err := inform.Decode(b, k)
		if err != nil {
			continue
		}
		var obj map[string]json.RawMessage
		if json.Unmarshal(p.Payload, &obj) != nil || obj == nil {
			continue
		}
		return &Message{Payload: p.Payload, Key: k, GCM: flags&flagGCM != 0}, nil
	}
	return nil, ErrNoKey
}

// Seal builds an uncompressed packet. The header version is 0, which is what
// a real Flex Mini sends (docs/findings/P1-adoption-path.md).
func Seal(mac net.HardwareAddr, payload []byte, keyHex string, gcm bool) ([]byte, error) {
	if len(mac) != 6 {
		return nil, fmt.Errorf("bad MAC %q", mac)
	}
	key, err := inform.ParseKey(keyHex)
	if err != nil {
		return nil, err
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	iv := make([]byte, 16)
	rand.Read(iv) // never fails: crypto/rand aborts the program instead

	flags, bodyLen := uint16(flagEncrypted), len(payload)+16
	if gcm {
		flags |= flagGCM
	} else {
		bodyLen -= len(payload) % 16
	}
	h := make([]byte, 0, headerLen+bodyLen)
	h = append(h, "TNBU"...)
	h = binary.BigEndian.AppendUint32(h, 0)
	h = append(h, mac...)
	h = binary.BigEndian.AppendUint16(h, flags)
	h = append(h, iv...)
	h = binary.BigEndian.AppendUint32(h, 1)
	h = binary.BigEndian.AppendUint32(h, uint32(bodyLen))

	if gcm {
		a, err := cipher.NewGCMWithNonceSize(block, len(iv))
		if err != nil {
			return nil, err
		}
		return a.Seal(h, iv, payload, h[:headerLen]), nil
	}
	pad := 16 - len(payload)%16
	body := append(bytes.Clone(payload), bytes.Repeat([]byte{byte(pad)}, pad)...)
	cipher.NewCBCEncrypter(block, iv).CryptBlocks(body, body)
	return append(h, body...), nil
}
