package flexminitest

import (
	"bytes"
	"crypto/md5"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"hash/crc32"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// PutFirmware makes up a release, so that no test needs a real image: the
// daemon takes it for one that was kept before. With keep false only the facts
// are there, as if it was on Ubiquiti's list. It returns the image. Call it
// before the daemon starts.
func PutFirmware(t testing.TB, stateDir, version string, keep bool) []byte {
	t.Helper()
	image := bytes.Repeat([]byte("made up "+version+"\n"), 2500)
	m, s := md5.Sum(image), sha256.Sum256(image)
	facts, _ := json.Marshal(map[string]any{"version": version, "released": "2026-12-01", "size": len(image), "md5": hex.EncodeToString(m[:]),
		"sha256": hex.EncodeToString(s[:]), "url": "https://fw-download.ubnt.com/none"})
	dir := filepath.Join(stateDir, "firmware", "USMINI")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	files := map[string][]byte{version + ".json": facts}
	if keep {
		files[version+".bin"] = image
	}
	for name, b := range files {
		if err := os.WriteFile(filepath.Join(dir, name), b, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return image
}

// Image makes up a file in the form of a real image, for a version such as
// "2.9.2.952". It holds no code.
func Image(version string) []byte {
	p := strings.Split(version, ".")
	name := "US.m487.boot_" + strings.Join(p[:3], ".") + "+" + p[3] + ".270101.1200"
	word := func(n int) []byte { return binary.BigEndian.AppendUint32(nil, uint32(n)) }
	segment := func(b []byte) []byte {
		return slices.Concat(word(0x01020304), word(int(crc32.ChecksumIEEE(b))), word(len(b)), b)
	}
	component := func(kind, segments int, b []byte) []byte {
		b = append(b, bytes.Repeat([]byte{0xff}, 8)...)
		return slices.Concat(word(0x11223344), word(kind<<16|segments), word(0), word(0), word(len(b)-8), word(len(b)), b)
	}
	return slices.Concat([]byte{0xaa, 0x55, 0x55, 0xaa, 0, 2, 0, 0},
		component(0x12, 0, segment(bytes.Repeat([]byte("loader"), 5000))),
		component(0x11, 2, append(segment([]byte("\x00USMINI\x00"+name+"\x00")), segment(bytes.Repeat([]byte("app"), 5000))...)),
		component(0x15, 0, make([]byte, 256)))
}
