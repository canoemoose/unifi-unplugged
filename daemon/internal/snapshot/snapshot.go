// Package snapshot keeps the last few configs each switch had, so one can be
// put back by hand. Nothing is ever restored automatically (spec section 2).
package snapshot

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"unifi-unplugged/daemon/internal/desired"
	"unifi-unplugged/daemon/internal/store"
)

// Keep is how many are kept for each switch.
const Keep = 10

// ErrNone means there is no snapshot with that number.
var ErrNone = errors.New("no such snapshot")

// Snapshot is one saved config. Seq gives the order: the router's clock is
// often wrong, so Time must not be used for that. BootID and Uptime let a
// wrong time be spotted, or corrected later (spec 5.8).
type Snapshot struct {
	Seq    int            `json:"seq"`
	Reason string         `json:"reason"`
	Time   time.Time      `json:"time"`
	BootID string         `json:"boot_id"`
	Uptime float64        `json:"uptime"` // seconds
	Config desired.Config `json:"config"`

	Damaged bool `json:"damaged,omitempty"` // the file could not be read
}

// Store keeps the snapshots.
type Store interface {
	Add(mac, reason string, c desired.Config) error
	List(mac string) ([]Snapshot, error) // oldest first
	Get(mac string, seq int) (Snapshot, error)
	Delete(mac string) error // all of them
}

// File is a Store with one file per snapshot, in snapshots/<mac>.
type File struct {
	dir string
	now func() time.Time
}

// NewFile keeps its files under the state folder.
func NewFile(stateDir string) *File {
	return &File{filepath.Join(stateDir, "snapshots"), time.Now}
}

func (f *File) folder(mac string) string { return filepath.Join(f.dir, store.FileMAC(mac)) }

func (f *File) path(mac string, seq int) string {
	return filepath.Join(f.folder(mac), strconv.Itoa(seq)+".json")
}

// numbers lists the snapshots there are, lowest first.
func (f *File) numbers(mac string) ([]int, error) {
	files, err := os.ReadDir(f.folder(mac))
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, err
	}
	var out []int
	for _, e := range files {
		name, ok := strings.CutSuffix(e.Name(), ".json")
		if n, err := strconv.Atoi(name); ok && err == nil && n > 0 {
			out = append(out, n)
		}
	}
	slices.Sort(out)
	return out, nil
}

// Add saves c under the next number, then drops the oldest if there are too many.
func (f *File) Add(mac, reason string, c desired.Config) error {
	have, err := f.numbers(mac)
	if err != nil {
		return err
	}
	s := Snapshot{Seq: 1, Reason: reason, Time: f.now().UTC().Truncate(time.Second), Config: c}
	if len(have) > 0 {
		s.Seq = have[len(have)-1] + 1
	}
	s.BootID, s.Uptime = boot()
	if err := store.WriteJSON(f.path(mac, s.Seq), s); err != nil {
		return err
	}
	for len(have) >= Keep {
		// One too many does no harm, so this is not worth failing for.
		os.Remove(f.path(mac, have[0]))
		have = have[1:]
	}
	return nil
}

// boot identifies this run of the router and how long it has been up. Both
// are empty where Linux's /proc is missing.
func boot() (id string, uptime float64) {
	if b, err := os.ReadFile("/proc/sys/kernel/random/boot_id"); err == nil {
		id = strings.TrimSpace(string(b))
	}
	if b, err := os.ReadFile("/proc/uptime"); err == nil {
		fmt.Sscan(string(b), &uptime)
	}
	return id, uptime
}

// List returns every snapshot, marking the ones that cannot be read.
func (f *File) List(mac string) ([]Snapshot, error) {
	have, err := f.numbers(mac)
	if err != nil {
		return nil, err
	}
	out := []Snapshot{}
	for _, n := range have {
		s, err := f.Get(mac, n)
		if err != nil {
			s = Snapshot{Seq: n, Damaged: true}
		}
		out = append(out, s)
	}
	return out, nil
}

// Get reads one snapshot.
func (f *File) Get(mac string, seq int) (Snapshot, error) {
	b, err := os.ReadFile(f.path(mac, seq))
	if errors.Is(err, fs.ErrNotExist) {
		return Snapshot{}, fmt.Errorf("%w: %d", ErrNone, seq)
	}
	if err != nil {
		return Snapshot{}, err
	}
	var s Snapshot
	if err := json.Unmarshal(b, &s); err != nil {
		return Snapshot{}, fmt.Errorf("snapshot %d is damaged: %w", seq, err)
	}
	if err := s.Config.Check(); err != nil {
		return Snapshot{}, fmt.Errorf("snapshot %d is damaged: %w", seq, err)
	}
	s.Seq, s.Damaged = seq, false
	return s, nil
}

// Delete removes every snapshot of one switch.
func (f *File) Delete(mac string) error { return os.RemoveAll(f.folder(mac)) }
