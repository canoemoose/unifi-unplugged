package firmware

import (
	"crypto/md5"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

var quiet = slog.New(slog.NewTextHandler(io.Discard, nil))

const model = "USMINI"

func release(version string, b []byte) Release {
	m, s := md5.Sum(b), sha256.Sum256(b)
	return Release{Version: version, Released: "2026-12-01", Size: len(b), MD5: hex.EncodeToString(m[:]), SHA256: hex.EncodeToString(s[:])}
}

// ubiquiti is a stand-in for the real server: a list, and one file.
type ubiquiti struct {
	*httptest.Server
	image  []byte
	list   string
	status int
	asked  []string
}

func newUbiquiti(t *testing.T) (*ubiquiti, *Library) {
	u := &ubiquiti{image: []byte(strings.Repeat("new", 1000)), status: 200}
	u.Server = httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		u.asked = append(u.asked, r.URL.String())
		w.WriteHeader(u.status)
		if r.URL.Path == "/api" {
			io.WriteString(w, u.list)
			return
		}
		w.Write(u.image)
	}))
	t.Cleanup(u.Close)
	l := New(t.TempDir(), quiet)
	l.api, l.hosts, l.client = u.URL+"/api", []string{"127.0.0.1"}, u.Client()
	r := release("", u.image)
	u.list = `{"_embedded":{"firmware":[` + u.entry(r, "v2.2.0+900", u.URL+"/file") + `]}}`
	return u, l
}

func (u *ubiquiti) entry(r Release, version, url string) string {
	return fmt.Sprintf(`{"platform":"USMINI","channel":"release","version":%q,"created":"2026-12-24T10:00:00Z","file_size":%d,"md5":%q,"sha256_checksum":%q,"_links":{"data":{"href":%q}}}`,
		version, r.Size, r.MD5, r.SHA256, url)
}

// wait lets what runs in the background finish, and returns its error.
func wait(t *testing.T, l *Library) string {
	t.Helper()
	for end := time.Now().Add(5 * time.Second); time.Now().Before(end); time.Sleep(time.Millisecond) {
		l.mu.Lock()
		busy, err := l.busy, l.err
		l.mu.Unlock()
		if busy == "" {
			return err
		}
	}
	t.Fatal("still busy")
	return ""
}

func ok(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func TestKnownList(t *testing.T) {
	l := New(t.TempDir(), quiet)
	for model, list := range known {
		for i, r := range list {
			if !r.sound() || !l.allowed(r.URL) || r.Released == "" {
				t.Errorf("%s: %+v", model, r)
			}
			if i > 0 && Compare(list[i-1].Version, r.Version) <= 0 {
				t.Errorf("%s is out of order", r.Version)
			}
		}
	}
}

func TestCheckAndDownload(t *testing.T) {
	u, l := newUbiquiti(t)
	before := len(l.View().Models[0].Releases)
	if len(u.asked) != 0 {
		t.Error("nothing may be asked before someone presses a button")
	}
	ok(t, l.Check())
	if e := wait(t, l); e != "" {
		t.Fatal(e)
	}
	v := l.View()
	if r := v.Models[0].Releases; !v.Checked || len(r) != before+1 || r[0].Version != "2.2.0.900" || r[0].Released != "2026-12-24" || r[0].Kept {
		t.Fatalf("%+v", v)
	}
	ok(t, l.Download(model, "2.2.0.900"))
	if e := wait(t, l); e != "" {
		t.Fatal(e)
	}
	r, b, err := l.Read(model, "2.2.0.900")
	if err != nil || string(b) != string(u.image) || r.Size != len(u.image) || !slices.Equal(l.Kept(model), []string{"2.2.0.900"}) {
		t.Errorf("%+v %v", r, err)
	}
	for _, a := range u.asked { // nothing about the kit goes out
		if a != "/file" && a != "/api?filter=eq~~platform~~USMINI&filter=eq~~channel~~release&limit=50&sort=-created" {
			t.Errorf("asked for %s", a)
		}
	}

	// After a restart with no internet it is still there, though the program
	// does not know that version.
	l = New(filepath.Dir(l.dir), quiet)
	if !slices.Equal(l.Kept(model), []string{"2.2.0.900"}) {
		t.Error("it was lost")
	}
	path := l.path(model, "2.2.0.900")
	ok(t, os.WriteFile(path, []byte(strings.Repeat("bad", 1000)), 0o600))
	if _, _, err := l.Read(model, "2.2.0.900"); !errors.Is(err, ErrDamaged) {
		t.Errorf("a damaged file: %v", err)
	}
	ok(t, l.Delete(model, "2.2.0.900"))
	if left, _ := filepath.Glob(filepath.Join(l.dir, "*")); len(left) != 0 {
		t.Errorf("left behind: %v", left)
	}
	if err := l.Delete(model, "2.2.0.900"); !errors.Is(err, ErrNotKept) {
		t.Error(err)
	}
}

func TestDownloadsThatFail(t *testing.T) {
	u, l := newUbiquiti(t)
	ok(t, l.Check())
	wait(t, l)

	u.image = []byte(strings.Repeat("odd", 1000))
	ok(t, l.Download(model, "2.2.0.900"))
	if e := wait(t, l); !strings.Contains(e, "wrong checksum") {
		t.Errorf("got %q", e)
	}
	u.image = []byte(strings.Repeat("long", 1000))
	ok(t, l.Download(model, "2.2.0.900"))
	if e := wait(t, l); !strings.Contains(e, "too big") {
		t.Errorf("got %q", e)
	}
	u.status = 500
	ok(t, l.Check())
	if e := wait(t, l); !strings.Contains(e, "500") {
		t.Errorf("got %q", e)
	}
	u.status = 200
	good := release("", u.image)
	bad := good
	bad.Size = maxImage + 1
	for name, list := range map[string]string{
		"not JSON": "<html>", "empty": `{}`,
		"odd version":  u.entry(good, "../../etc/passwd", u.URL),
		"another host": u.entry(good, "v2.2.1+901", "https://example.com/file"),
		"plain HTTP":   u.entry(good, "v2.2.1+901", "http://127.0.0.1/file"),
		"too big":      u.entry(bad, "v2.2.1+901", u.URL),
	} {
		if strings.HasPrefix(list, `{"platform`) {
			list = `{"_embedded":{"firmware":[` + list + `]}}`
		}
		u.list = list
		ok(t, l.Check())
		if e := wait(t, l); !strings.Contains(e, "not understood") {
			t.Errorf("%s: got %q", name, e)
		}
	}
	u.Close()
	ok(t, l.Check())
	if e := wait(t, l); e != errNet.Error() {
		t.Errorf("no internet: %q", e)
	}
	if err := l.Download(model, "9.9.9.9"); !errors.Is(err, ErrUnknown) {
		t.Error(err)
	}
	if len(l.Kept(model)) != 0 {
		t.Error("something was kept")
	}
	// The router's clock may be wrong, and then no certificate is valid.
	u, l = newUbiquiti(t)
	l.client.Transport.(*http.Transport).TLSClientConfig.Time = func() time.Time { return time.Unix(-1e6, 0) } // the test certificate begins in 1970
	ok(t, l.Check())
	if e := wait(t, l); e != errClock.Error() {
		t.Errorf("clock: %q", e)
	}
	_ = u
}

func TestUpload(t *testing.T) {
	l := New(t.TempDir(), quiet)
	image := []byte(strings.Repeat("made up", 1000))
	l.add(model, release("2.2.0.900", image))
	send := func(b []byte) (string, error) {
		for at := 0; ; at += 2000 {
			end := min(at+2000, len(b))
			if v, err := l.Upload(model, at, b[at:end], end == len(b)); err != nil || end == len(b) {
				return v, err
			}
		}
	}
	// The image, then one with something behind it.
	for _, b := range [][]byte{image, append(slices.Clone(image), "for another chip"...)} {
		if v, err := send(b); err != nil || v != "2.2.0.900" {
			t.Fatalf("%s %v", v, err)
		}
		if _, got, err := l.Read(model, "2.2.0.900"); err != nil || string(got) != string(image) {
			t.Fatal(err)
		}
		ok(t, l.Delete(model, "2.2.0.900"))
	}
	for name, b := range map[string][]byte{"another file": []byte("holiday.jpg"), "one that is cut short": image[:6999], "empty": nil} {
		if _, err := send(b); !errors.Is(err, ErrNotOurs) {
			t.Errorf("%s: %v", name, err)
		}
	}
	l.Upload(model, 0, image[:2000], false)
	if _, err := l.Upload(model, 4000, image[4000:], true); !errors.Is(err, ErrUpload) {
		t.Errorf("a missing part: %v", err)
	}
	if _, err := l.Upload(model, 0, make([]byte, maxImage), false); err == nil {
		t.Error("too much was accepted")
	}
	if _, err := l.Upload("../x", 0, image, true); err == nil {
		t.Error("an unknown model was accepted")
	}
	if len(l.Kept(model)) != 0 {
		t.Error("something was kept")
	}
}

func TestOneDownloadAtATime(t *testing.T) {
	l := New(t.TempDir(), quiet)
	l.busy = "check"
	if err := l.Download(model, "2.1.6.762"); !errors.Is(err, ErrBusy) {
		t.Error(err)
	}
}

func TestKeepsSomeSpaceFree(t *testing.T) {
	l := New(t.TempDir(), quiet)
	image := []byte(strings.Repeat("made up", 1000))
	l.add(model, release("2.2.0.900", image))
	l.free = func(string) (int64, error) { return spareSpace + 6999, nil }
	if _, err := l.Upload(model, 0, image, true); err == nil || len(l.Kept(model)) != 0 {
		t.Errorf("kept on a full router: %v", err)
	}
	l.free = func(string) (int64, error) { return spareSpace + 7000, nil }
	if _, err := l.Upload(model, 0, image, true); err != nil {
		t.Error(err)
	}
}
