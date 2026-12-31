package main

import (
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// The repo is public. A MAC address that is not one for documentation or tests may
// be that of someone's real switch, from a capture that was not scrubbed.
func TestNoRealAddresses(t *testing.T) {
	mac := regexp.MustCompile(`(?i)\b[0-9a-f]{2}([:-][0-9a-f]{2}){5}\b`)
	allowed := []string{"00:00:5e:00:53:", "02:", "aa:bb:cc:", "00:00:00:00:00:00", "ff:ff:ff:ff:ff:ff"}
	skip := []string{".git", "node_modules", "dist", "raw", ".claude"}
	files := 0
	err := filepath.WalkDir("../../..", func(path string, e fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if e.IsDir() {
			if slices.Contains(skip, e.Name()) {
				return filepath.SkipDir
			}
			return nil
		}
		if !e.Type().IsRegular() || filepath.Ext(path) == ".png" {
			return nil
		}
		b, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		files++
		for _, m := range mac.FindAllString(string(b), -1) {
			m = strings.ToLower(strings.ReplaceAll(m, "-", ":"))
			if !slices.ContainsFunc(allowed, func(p string) bool { return strings.HasPrefix(m, p) }) {
				t.Errorf("%s: a MAC address that begins with %s", path, m[:8])
			}
		}
		return nil
	})
	if err != nil || files < 100 {
		t.Fatalf("%d files read: %v", files, err)
	}
}
