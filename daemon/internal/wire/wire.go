// Package wire is the controller's side of the inform packet format. It is ours
// and not unifi-emu's, which always compresses what it writes and puts no limit
// on what a compressed packet can grow to (spec 6.1).
package wire

import (
	"bytes"
	"compress/zlib"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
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

	// MaxPacket is the largest request accepted, before and after it is
	// decompressed. A real Flex Mini sends 3.5 KB, not compressed.
	MaxPacket = 64 << 10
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
	case len(b) > MaxPacket:
		return nil, fmt.Errorf("packet too large: %d bytes", len(b))
	}

	decodeMu.Lock()
	defer decodeMu.Unlock()
	for _, k := range keys {
		if k == "" {
			continue
		}
		p, err := decode(b, flags, k)
		if err != nil {
			continue
		}
		var obj map[string]json.RawMessage
		if json.Unmarshal(p, &obj) != nil || obj == nil {
			continue
		}
		return &Message{Payload: p, Key: k, GCM: flags&flagGCM != 0}, nil
	}
	return nil, ErrNoKey
}

// decode decrypts and decompresses one packet.
func decode(b []byte, flags uint16, keyHex string) ([]byte, error) {
	n := binary.BigEndian.Uint32(b[36:40])
	if uint64(n) > uint64(len(b)-headerLen) {
		return nil, errors.New("packet is cut short")
	}
	iv, body := b[16:32], b[headerLen:headerLen+int(n)]
	block, err := newCipher(keyHex)
	if err != nil {
		return nil, err
	}
	var plain []byte
	if flags&flagGCM != 0 {
		a, err := cipher.NewGCMWithNonceSize(block, len(iv))
		if err != nil {
			return nil, err
		}
		if plain, err = a.Open(nil, iv, body, b[:headerLen]); err != nil {
			return nil, err
		}
	} else {
		if len(body) == 0 || len(body)%16 != 0 {
			return nil, errors.New("not whole blocks")
		}
		plain = make([]byte, len(body))
		cipher.NewCBCDecrypter(block, iv).CryptBlocks(plain, body)
		pad := int(plain[len(plain)-1])
		if pad < 1 || pad > 16 {
			return nil, errors.New("bad padding")
		}
		plain = plain[:len(plain)-pad]
	}
	if flags&flagZlib == 0 {
		return plain, nil
	}
	z, err := zlib.NewReader(bytes.NewReader(plain))
	if err != nil {
		return nil, err
	}
	defer z.Close()
	if plain, err = io.ReadAll(io.LimitReader(z, MaxPacket+1)); err != nil {
		return nil, err
	}
	if len(plain) > MaxPacket {
		return nil, errors.New("too large when decompressed")
	}
	return plain, nil
}

func newCipher(keyHex string) (cipher.Block, error) {
	key, err := inform.ParseKey(keyHex)
	if err != nil {
		return nil, err
	}
	return aes.NewCipher(key)
}

// Seal builds an uncompressed packet. The header version is 0, which is what
// a real Flex Mini sends (docs/development/findings/P1-adoption-path.md).
func Seal(mac net.HardwareAddr, payload []byte, keyHex string, gcm bool) ([]byte, error) {
	if len(mac) != 6 {
		return nil, fmt.Errorf("bad MAC %q", mac)
	}
	block, err := newCipher(keyHex)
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
