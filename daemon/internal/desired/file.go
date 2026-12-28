package desired

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"

	"unifi-unplugged/daemon/internal/store"
)

// Store keeps the wanted configs. M4 replaces the file with UCI.
type Store interface {
	// Load returns nil if there is none, and an error if it cannot be used.
	Load(mac string) (*Config, error)
	Save(mac string, c Config) error
	Delete(mac string) error
}

// File is a Store with one file per switch, in the folder desired.
type File struct{ dir string }

// NewFile keeps its files under the state folder.
func NewFile(stateDir string) *File { return &File{filepath.Join(stateDir, "desired")} }

func (f *File) path(mac string) string {
	return filepath.Join(f.dir, store.FileMAC(mac)+".json")
}

// Load reads and checks one config, as it may have been edited by hand.
func (f *File) Load(mac string) (*Config, error) {
	b, err := os.ReadFile(f.path(mac))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	c, err := Parse(b)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", f.path(mac), err)
	}
	return &c, nil
}

// Save replaces one config.
func (f *File) Save(mac string, c Config) error { return store.WriteJSON(f.path(mac), c) }

// Delete removes one config, if there is one.
func (f *File) Delete(mac string) error {
	if err := os.Remove(f.path(mac)); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	return nil
}
