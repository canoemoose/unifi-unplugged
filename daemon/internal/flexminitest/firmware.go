package flexminitest

import (
	"bytes"
	"crypto/md5"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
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
