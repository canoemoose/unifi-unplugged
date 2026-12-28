package store

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func TestFile(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "state")
	f, err := NewFile(dir)
	if err != nil {
		t.Fatal(err)
	}
	if d, err := f.Load(); err != nil || len(d) != 0 {
		t.Fatalf("first load = %v, %v", d, err)
	}
	want := []Device{{MAC: "00:00:5e:00:53:10", Key: "k", PrevKey: "p", Adopted: true, CfgVersion: "c"}}
	for range 2 { // the second save replaces an existing file
		if err := f.Save(want); err != nil {
			t.Fatal(err)
		}
	}
	if got, err := f.Load(); err != nil || !reflect.DeepEqual(got, want) {
		t.Errorf("load = %v, %v", got, err)
	}
	files, _ := os.ReadDir(dir)
	if len(files) != 1 {
		t.Errorf("%d files left in the state folder, want 1", len(files))
	}
	if i, _ := os.Stat(filepath.Join(dir, "devices.json")); i.Mode().Perm() != 0o600 {
		t.Errorf("mode = %v, want 0600", i.Mode().Perm())
	}

	os.WriteFile(filepath.Join(dir, "devices.json"), []byte("[{"), 0o600)
	if _, err := f.Load(); err == nil {
		t.Error("a damaged file must be an error")
	}
}
