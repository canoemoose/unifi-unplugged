// Package store keeps the device records that must survive a restart. Losing
// a key means factory-resetting that switch (spec 5.6).
package store

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
)

// Device is one adopted, or part-way adopted, switch. Devices that are only
// waiting are not stored, so strangers on the network cannot cause flash writes.
type Device struct {
	MAC      string `json:"mac"`
	Model    string `json:"model"`
	Firmware string `json:"firmware"`
	LastIP   string `json:"last_ip"`

	Key     string `json:"authkey"`
	PrevKey string `json:"prev_authkey,omitempty"` // only while the key is being changed
	Adopted bool   `json:"adopted"`                // the device has used Key

	CfgVersion string `json:"cfgversion"` // the config the device should report
}

// Store loads and saves the whole set. Save must be atomic.
type Store interface {
	Load() ([]Device, error)
	Save([]Device) error
}

// File is a Store in devices.json.
type File struct{ path string }

// NewFile creates dir if needed.
func NewFile(dir string) (*File, error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	return &File{path: filepath.Join(dir, "devices.json")}, nil
}

// Load returns nothing if the file does not exist. A damaged file is an error,
// never an empty set: carrying on would overwrite the keys.
func (f *File) Load() ([]Device, error) {
	b, err := os.ReadFile(f.path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var d []Device
	if err := json.Unmarshal(b, &d); err != nil {
		return nil, fmt.Errorf("%s is damaged: %w", f.path, err)
	}
	return d, nil
}

// Save writes a new file beside the old one, flushes it, then swaps it in, so
// a power cut leaves either the old set or the new one.
func (f *File) Save(d []Device) error {
	b, err := json.MarshalIndent(d, "", "  ")
	if err != nil {
		return err
	}
	t, err := os.CreateTemp(filepath.Dir(f.path), ".devices-*") // created 0600
	if err != nil {
		return err
	}
	defer os.Remove(t.Name()) // does nothing once renamed
	_, err = t.Write(append(b, '\n'))
	if err == nil {
		err = t.Sync()
	}
	if cerr := t.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return err
	}
	if err := os.Rename(t.Name(), f.path); err != nil {
		return err
	}
	dir, err := os.Open(filepath.Dir(f.path))
	if err != nil {
		return err
	}
	defer dir.Close()
	return dir.Sync()
}
