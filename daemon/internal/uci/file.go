package uci

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

// Sum is of a file's content.
type Sum = [sha256.Size]byte

// File is one settings file, read with OpenWrt's own uci. It is not safe for
// concurrent use.
type File struct {
	Dir, Name string

	cached Sum // the file that parsed came from
	parsed []Section
}

// Path is where the file is.
func (f *File) Path() string { return filepath.Join(f.Dir, f.Name) }

// Sum is of what is in the file now. A missing file counts as an empty one.
func (f *File) Sum() (Sum, error) {
	b, err := os.ReadFile(f.Path())
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return Sum{}, err
	}
	return sha256.Sum256(b), nil
}

// run calls uci. The -t folder is where uci keeps edits that have not been
// committed. Pointing it nowhere keeps us from reading, or committing, an edit
// someone is still in the middle of.
func (f *File) run(stdin []byte, args ...string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "uci", append([]string{"-c", f.Dir, "-t", "/nonexistent"}, args...)...)
	cmd.Stdin = bytes.NewReader(stdin)
	var out, errOut bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errOut
	if err := cmd.Run(); err != nil {
		return nil, fmt.Errorf("uci %s %s: %w: %s", args[0], f.Name, err, strings.TrimSpace(errOut.String()))
	}
	return out.Bytes(), nil
}

// Read returns every section, running uci only if the file is not the one it
// read last. The caller must not change them.
func (f *File) Read() ([]Section, Sum, error) {
	now, err := f.Sum()
	if err != nil {
		return nil, now, err
	}
	if now == sha256.Sum256(nil) {
		return nil, now, nil
	}
	if f.parsed != nil && now == f.cached {
		return f.parsed, now, nil
	}
	out, err := f.run(nil, "export", f.Name)
	if err != nil {
		return nil, now, err
	}
	s, err := Parse(string(out))
	if err != nil {
		return nil, now, fmt.Errorf("%s: %w", f.Path(), err)
	}
	f.parsed, f.cached = s, now
	return s, now, nil
}

// Write replaces the file. uci writes a new file, flushes it and swaps it in,
// so a power cut leaves either the old one or the new one. Comments are lost.
func (f *File) Write(s []Section) error {
	if _, err := f.run([]byte(Format(s)), "import", f.Name); err != nil {
		return err
	}
	d, err := os.Open(f.Dir)
	if err != nil {
		return err
	}
	defer d.Close()
	return d.Sync()
}
