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
	"strings"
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
	// CfgHash is of the config lines CfgVersion stands for. If the lines we
	// would send no longer match it, the switch needs a new version.
	CfgHash string `json:"cfghash,omitempty"`

	// MgmtPort is the port that led to the router when this was last saved, 0
	// if not known. The live value wins (spec 5.3.4).
	MgmtPort int `json:"mgmt_port,omitempty"`
	// Upgrade is a firmware upgrade that the switch was told to do and has not
	// come back from, so that a restart of the router does not end it.
	Upgrade *Upgrade `json:"upgrade,omitempty"`
}

// Upgrade is what is needed to carry on. There is no time in it, because the
// router's clock may be wrong after a restart.
type Upgrade struct {
	Version string `json:"version"`
	From    string `json:"from"`
	Uptime  int    `json:"uptime"` // of the switch, when it was told
	// GaveUp means it took too long. The file is still offered.
	GaveUp bool `json:"gave_up,omitempty"`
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

// Save replaces the whole file.
func (f *File) Save(d []Device) error { return WriteJSON(f.path, d) }

// WriteJSON writes a new file beside the old one, flushes it, then swaps it
// in, so a power cut leaves either the old content or the new. It creates the
// folder if needed. Only the owner can read the result.
func WriteJSON(path string, v any) error {
	b, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	return WriteFile(path, append(b, '\n'))
}

// WriteFile does the same for anything.
func WriteFile(path string, b []byte) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	t, err := os.CreateTemp(dir, ".new-*") // created 0600
	if err != nil {
		return err
	}
	defer os.Remove(t.Name()) // does nothing once renamed
	_, err = t.Write(b)
	if err == nil {
		err = t.Sync()
	}
	if cerr := t.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return err
	}
	if err := os.Rename(t.Name(), path); err != nil {
		return err
	}
	d, err := os.Open(dir)
	if err != nil {
		return err
	}
	defer d.Close()
	return d.Sync()
}

// FileMAC is a MAC as used in file names: no colons.
func FileMAC(mac string) string { return strings.ReplaceAll(mac, ":", "") }
