package firmware

import (
	"bytes"
	"encoding/binary"
	"hash/crc32"
	"regexp"
)

// An image can be checked without Ubiquiti's list, because it says what it is
// and has a checksum of every part. That shows that it is whole and for this
// model, not who made it. The layout is from the documentation of Flex Direct
// (MIT), and was compared with releases 2.1.3 and 2.1.6. All numbers are big
// endian:
//
//	aa5555aa, version 2, then components until the signature
//	component: 11223344, type, number of segments, 3 words, size of the rest
//	segment:   01020304, CRC-32, size, data
//
// The parts of a component add up to its size, with 8 bytes of ff at the end.
const (
	componentHead = 24
	segmentHead   = 12
	componentTail = 8

	typeLoader    = 0x12
	typeApp       = 0x11
	typeSignature = 0x15

	// maxFlash is the flash of the switch's processor. No image can be bigger.
	maxFlash = 512 << 10
)

// marks are what the firmware of a model has in it: its name, and its version
// as in "US.m487.boot_2.1.6+762.250807.1735".
var marks = map[string]struct{ name, version *regexp.Regexp }{
	"USMINI": {regexp.MustCompile(`USMINI[^0-9A-Za-z]`), regexp.MustCompile(`US\.m487\.[a-z]+_(\d{1,5}\.\d{1,5}\.\d{1,5})\+(\d{1,6})\.\d{6}\.\d{4}`)},
}

// inspect finds the version and the size of the image that b begins with. What
// comes after it is not looked at. ok is false if it is not a whole image for
// the model.
func inspect(model string, b []byte) (version string, size int, ok bool) {
	mark, have := marks[model]
	if !have || !bytes.HasPrefix(b, []byte{0xaa, 0x55, 0x55, 0xaa, 0, 2}) {
		return "", 0, false
	}
	word := func(at int) int { return int(binary.BigEndian.Uint32(b[at:])) }
	var app []byte
	loader := false
	for at := 8; at+componentHead <= len(b) && word(at) == 0x11223344; {
		kind, rest := int(binary.BigEndian.Uint16(b[at+4:])), word(at+20)
		from := at + componentHead
		if rest < componentTail || rest > len(b)-from {
			return "", 0, false
		}
		at = from + rest
		if kind == typeSignature {
			if !loader || app == nil {
				return "", 0, false
			}
			v := mark.version.FindSubmatch(app)
			if v == nil || !mark.name.Match(app) {
				return "", 0, false
			}
			return string(v[1]) + "." + string(v[2]), at, true
		}
		if !segmentsSound(b[from : at-componentTail]) {
			return "", 0, false
		}
		switch kind {
		case typeLoader:
			loader = true
		case typeApp:
			app = b[from:at]
		}
	}
	return "", 0, false
}

func segmentsSound(b []byte) bool {
	if len(b) == 0 {
		return false
	}
	for len(b) > 0 {
		if len(b) < segmentHead || binary.BigEndian.Uint32(b) != 0x01020304 {
			return false
		}
		n := int(binary.BigEndian.Uint32(b[8:]))
		if n < 0 || n > len(b)-segmentHead || crc32.ChecksumIEEE(b[segmentHead:segmentHead+n]) != binary.BigEndian.Uint32(b[4:]) {
			return false
		}
		b = b[segmentHead+n:]
	}
	return true
}
