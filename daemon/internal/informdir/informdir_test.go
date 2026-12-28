package informdir

import (
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"testing"
)

func TestKeepsOnlyTheNewestAndLeavesOtherFiles(t *testing.T) {
	dir := t.TempDir()
	write := func(name string) {
		if err := os.WriteFile(filepath.Join(dir, name), []byte("old"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write("0000000000000-notes.json") // sorts first, but is not ours
	for i := range Keep {
		write(fmt.Sprintf("%013d-00005e005310.json", i))
	}
	d, err := Open(dir, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		t.Fatal(err)
	}
	d.Save("00:00:5e:00:53:10", []byte(`{"a":1}`))
	names, _ := filepath.Glob(filepath.Join(dir, "*"))
	if len(names) != Keep+1 {
		t.Errorf("%d files, want %d and the other one", len(names), Keep)
	}
	if _, err := os.Stat(filepath.Join(dir, "0000000000000-00005e005310.json")); err == nil {
		t.Error("the oldest was kept")
	}
	if b, err := os.ReadFile(names[len(names)-1]); err != nil || string(b) != "{\"a\":1}\n" {
		t.Errorf("newest: %q %v", b, err)
	}
}
