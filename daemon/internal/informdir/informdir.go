// Package informdir saves decoded informs for bench tests. The folder is
// normally in the router's RAM, so only the newest are kept.
package informdir

import (
	"bytes"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

// Keep is how many informs stay in the folder: about 2 MB at 3.5 KB each.
const Keep = 500

// Only files with these names are ever deleted.
var ours = regexp.MustCompile(`^\d{13}-[0-9a-f]{12}\.json$`)

// Dir writes one file per inform, named by time so that they sort. It is not
// safe for concurrent use; the controller calls it one inform at a time.
type Dir struct {
	path  string
	log   *slog.Logger
	names []string
	last  map[string]time.Time
}

// Open creates the folder if needed.
func Open(path string, log *slog.Logger) (*Dir, error) {
	if err := os.MkdirAll(path, 0o700); err != nil {
		return nil, err
	}
	entries, err := os.ReadDir(path) // sorted by name
	if err != nil {
		return nil, err
	}
	d := &Dir{path: path, log: log, last: map[string]time.Time{}}
	for _, e := range entries {
		if ours.MatchString(e.Name()) {
			d.names = append(d.names, e.Name())
		}
	}
	return d, nil
}

// Save writes one inform and logs the time since that switch's last one,
// which is how the interval it really uses is measured.
func (d *Dir) Save(mac string, payload []byte) {
	now := time.Now()
	gap := "first"
	if t, ok := d.last[mac]; ok {
		gap = now.Sub(t).Round(10 * time.Millisecond).String()
	}
	d.last[mac] = now
	name := fmt.Sprintf("%013d-%s.json", now.UnixMilli(), strings.ReplaceAll(mac, ":", ""))
	d.log.Info("check-in", "mac", mac, "gap", gap, "file", name)

	if err := os.WriteFile(filepath.Join(d.path, name), append(bytes.Clone(payload), '\n'), 0o600); err != nil {
		d.log.Warn("could not save an inform", "err", err)
		return
	}
	if n := len(d.names); n == 0 || d.names[n-1] != name {
		d.names = append(d.names, name)
	}
	for len(d.names) > Keep {
		os.Remove(filepath.Join(d.path, d.names[0]))
		d.names = d.names[1:]
	}
}
