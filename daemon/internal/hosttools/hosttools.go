// Package hosttools gives tests the real OpenWrt programs, built for this PC by
// test/tools/get-tools.sh, so that they are not tested against an imitation.
package hosttools

import (
	"os"
	"path/filepath"
	"testing"
)

// Releases are the OpenWrt versions whose uci is tried: GL firmware's, and the
// current one.
var Releases = []string{"22.03", "25.12"}

func dir() string {
	if d := os.Getenv("UNPLUGGED_TOOLS"); d != "" {
		return d
	}
	home, _ := os.UserHomeDir()
	return filepath.Join(home, "openwrt-sdk", "host")
}

// UCI puts the uci of one release first in PATH for the rest of the test.
func UCI(t testing.TB, release string) {
	t.Helper()
	use(t, filepath.Join(dir(), "uci-"+release, "bin"), "uci")
}

// Root is a folder tree with one release's own shell libraries. It must be
// copied, not changed.
func Root(t testing.TB, release string) string {
	t.Helper()
	d := filepath.Join(dir(), "root-"+release)
	if _, err := os.Stat(d); err != nil {
		t.Fatalf("run test/tools/get-tools.sh once (%v)", err)
	}
	return d
}

// Busybox is a busybox that needs no other file.
func Busybox() string { return filepath.Join(dir(), "deb", "usr", "bin", "busybox") }

// Bin puts nft, busybox and uclient-fetch in PATH for the rest of the test.
func Bin(t testing.TB) {
	t.Helper()
	use(t, filepath.Join(dir(), "bin"), "nft")
}

// use fails rather than skips: a skipped test looks like a passed one.
func use(t testing.TB, bin, program string) {
	t.Helper()
	if _, err := os.Stat(filepath.Join(bin, program)); err != nil {
		t.Fatalf("%s is needed for this test: run test/tools/get-tools.sh once (%v)", program, err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
}
