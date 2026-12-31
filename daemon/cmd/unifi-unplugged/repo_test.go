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

// Links between the documents, and paths of documents named in text or code.
func TestDocumentLinks(t *testing.T) {
	const top = "../../.."
	link := regexp.MustCompile(`(?:\]\(|src=")([^)"#\s]+)`)
	named := regexp.MustCompile(`(?:^|[\s\x60(])(docs/[A-Za-z0-9_./-]*[A-Za-z0-9_/])`)
	elsewhere := []string{ // documents in other projects
		"docs/protocol.md", "docs/internals.md", "docs/PROTOCOL.md", "docs/firmware-feasibility.md", "docs/wire-shapes.md",
	}
	links := 0
	err := filepath.WalkDir(top, func(path string, e fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if e.IsDir() && slices.Contains([]string{".git", "node_modules", "dist", ".claude", "raw"}, e.Name()) {
			return filepath.SkipDir
		}
		ext := filepath.Ext(path)
		if !e.Type().IsRegular() || ext != ".md" && ext != ".go" {
			return nil
		}
		b, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		exists := func(p string) {
			links++
			if _, err := os.Stat(p); err != nil {
				t.Errorf("%s names %s, which is not there", path, p)
			}
		}
		for _, m := range named.FindAllStringSubmatch(string(b), -1) {
			if !slices.Contains(elsewhere, m[1]) {
				exists(filepath.Join(top, m[1]))
			}
		}
		if ext == ".md" {
			for _, m := range link.FindAllStringSubmatch(string(b), -1) {
				// Those two pages are on GitHub, not in the repo.
				if !strings.Contains(m[1], ":") && !strings.HasSuffix(m[1], "/releases") && !strings.HasSuffix(m[1], "/issues") {
					exists(filepath.Join(filepath.Dir(path), m[1]))
				}
			}
		}
		return nil
	})
	if err != nil || links < 50 {
		t.Fatalf("%d links: %v", links, err)
	}
}
