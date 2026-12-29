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

const (
	// Keep is how many of the automatic ones are kept for each switch.
	Keep = 10
	// KeepNamed is how many can be taken by hand. They stay until removed.
	KeepNamed = 5
)

var (
	ErrNone    = errors.New("no such snapshot")
	ErrTooMany = fmt.Errorf("there are already %d snapshots with a name: remove one first", KeepNamed)
)

// Snapshot is one saved config. Seq gives the order: the router's clock is
// often wrong, so Time must not be used for that. BootID and Uptime let a
// wrong time be spotted, or corrected later (spec 5.8).
type Snapshot struct {
	Seq    int       `json:"seq"`
	Reason string    `json:"reason"`
	Name   string    `json:"name,omitempty"` // given by hand; empty for the automatic ones
	Time   time.Time `json:"time"`
	BootID string    `json:"boot_id"`
	Uptime float64   `json:"uptime"` // seconds
	// ClockUnset means Time was a guess, because nothing had set the clock.
	ClockUnset bool           `json:"clock_unsynced,omitempty"`
	Config     desired.Config `json:"config"`

	Damaged bool `json:"damaged,omitempty"` // the file could not be read
}

// Store keeps the snapshots.
type Store interface {
	Add(mac string, n Note, c desired.Config) error
	List(mac string) ([]Snapshot, error) // oldest first
	Get(mac string, seq int) (Snapshot, error)
	Remove(mac string, seq int) error
	Delete(mac string) error // all of them
	// FixTimes corrects the guessed times from this run of the router, once the
	// clock has been set.
	FixTimes() error
}

// Note is what is kept beside the config.
type Note struct {
	Reason     string
	Name       string
	ClockUnset bool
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

// Add saves c under the next number, then drops the oldest automatic one if
// there are too many.
func (f *File) Add(mac string, n Note, c desired.Config) error {
	have, err := f.List(mac)
	if err != nil {
		return err
	}
	s := Snapshot{Seq: 1, Reason: n.Reason, Name: n.Name, Time: f.now().UTC().Truncate(time.Second), ClockUnset: n.ClockUnset, Config: c}
	if len(have) > 0 {
		s.Seq = have[len(have)-1].Seq + 1
	}
	named := slices.DeleteFunc(slices.Clone(have), func(s Snapshot) bool { return s.Name == "" })
	auto := slices.DeleteFunc(have, func(s Snapshot) bool { return s.Name != "" })
	if n.Name != "" && len(named) >= KeepNamed {
		return ErrTooMany
	}
	s.BootID, s.Uptime = boot()
	if err := store.WriteJSON(f.path(mac, s.Seq), s); err != nil {
		return err
	}
	for n.Name == "" && len(auto) >= Keep {
		// One too many does no harm, so this is not worth failing for.
		os.Remove(f.path(mac, auto[0].Seq))
		auto = auto[1:]
	}
	return nil
}

// Remove deletes one snapshot.
func (f *File) Remove(mac string, seq int) error {
	err := os.Remove(f.path(mac, seq))
	if errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("%w: %d", ErrNone, seq)
	}
	return err
}

// FixTimes works the real time out from how long the router had been up. It
// does nothing the second time, so it writes to flash once at most.
func (f *File) FixTimes() error {
	folders, err := os.ReadDir(f.dir)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	id, uptime := boot()
	for _, d := range folders {
		mac := d.Name()
		list, lerr := f.List(mac)
		err = errors.Join(err, lerr)
		for _, s := range list {
			if s.Damaged || !s.ClockUnset || s.BootID == "" || s.BootID != id {
				continue
			}
			ago := time.Duration((uptime - s.Uptime) * float64(time.Second))
			s.Time, s.ClockUnset = f.now().Add(-ago).UTC().Truncate(time.Second), false
			err = errors.Join(err, store.WriteJSON(f.path(mac, s.Seq), s))
		}
	}
	return err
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
