// Package firmware keeps Ubiquiti's firmware images on the router, so that a
// switch can be upgraded with no internet (spec 6.4.1). An image is only kept
// if it has a checksum that Ubiquiti published, or if all its own checksums are
// right and it says that it is for the model.
package firmware

import (
	"bytes"
	"context"
	"crypto/md5"
	"crypto/sha256"
	"crypto/x509"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"maps"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"unifi-unplugged/daemon/internal/store"
)

const (
	// API is Ubiquiti's public list of releases.
	API = "https://fw-update.ui.com/api/firmware"
	// maxImage is twice the size of a Flex Mini's. An image is held in memory
	// while it is checked.
	maxImage = 1 << 20
	maxList  = 1 << 20
)

var (
	ErrUnknown = errors.New("no such firmware version")
	ErrNotKept = errors.New("firmware not on router. Download or upload it first.")
	ErrDamaged = errors.New("firmware file damaged. Delete it and download again.")
	ErrBusy    = errors.New("another firmware download in progress")
	ErrNotOurs = errors.New("not a firmware file for this model, or damaged")
	ErrUpload  = errors.New("upload interrupted, start again")
	errClock   = errors.New("secure connection refused: router clock is wrong")
	errNet     = errors.New("no answer from Ubiquiti server. Check router internet connection.")
)

// Release is one version for one model.
type Release struct {
	Version  string `json:"version"`  // as the switch reports it
	Released string `json:"released"` // the day. Empty if only a file was seen
	Size     int    `json:"size"`
	MD5      string `json:"md5"`
	SHA256   string `json:"sha256"`
	URL      string `json:"url"`
}

// Library is the images on the router, and what is known of others. It is safe
// for concurrent use.
type Library struct {
	dir, api string
	hosts    []string // that images may come from, with the domains under them
	client   *http.Client
	log      *slog.Logger

	mu       sync.Mutex
	releases map[string][]Release
	checked  bool
	busy     string // "check", or model/version being downloaded
	err      string
	upload   []byte
	dropAt   *time.Timer // for an upload that is never finished
	free     func(dir string) (int64, error)
}

// New keeps its files in the firmware folder under stateDir.
func New(stateDir string, log *slog.Logger) *Library {
	l := &Library{dir: filepath.Join(stateDir, "firmware"), api: API, hosts: []string{"ui.com", "ubnt.com"}, log: log, free: freeSpace, releases: map[string][]Release{},
		client: &http.Client{Timeout: 2 * time.Minute, CheckRedirect: func(r *http.Request, via []*http.Request) error {
			if r.URL.Scheme != "https" || len(via) > 5 {
				return errors.New("redirect refused")
			}
			return nil
		}}}
	for model, list := range known {
		l.releases[model] = slices.Clone(list)
	}
	// Those kept may be newer than the program.
	files, _ := filepath.Glob(filepath.Join(l.dir, "*", "*.json"))
	for _, f := range files {
		var r Release
		b, err := os.ReadFile(f)
		if err == nil {
			err = json.Unmarshal(b, &r)
		}
		if err == nil && (!r.sound() || filepath.Base(f) != r.Version+".json") {
			err = errors.New("not a release")
		}
		if err != nil {
			log.Warn("a firmware file cannot be used", "file", f, "err", err)
			continue
		}
		l.add(filepath.Base(filepath.Dir(f)), r)
	}
	return l
}

var (
	versionForm = regexp.MustCompile(`^\d{1,5}\.\d{1,5}\.\d{1,5}\.\d{1,6}$`)
	md5Form     = regexp.MustCompile(`^[0-9a-f]{32}$`)
	shaForm     = regexp.MustCompile(`^[0-9a-f]{64}$`)
)

// sound guards against a list that is not what we expect. The version is used
// in a file name.
func (r Release) sound() bool {
	return versionForm.MatchString(r.Version) && md5Form.MatchString(r.MD5) && shaForm.MatchString(r.SHA256) && r.Size > 0 && r.Size <= maxImage
}

// add takes in a release of a model that we know. Call with mu held.
func (l *Library) add(model string, r Release) {
	if known[model] == nil {
		return
	}
	if i := slices.IndexFunc(l.releases[model], func(o Release) bool { return o.Version == r.Version }); i >= 0 {
		// An uploaded file that turns out to be on Ubiquiti's list: now there
		// is a date, and a place to get it again.
		if o := l.releases[model][i]; o.URL == "" && o.SHA256 == r.SHA256 {
			l.releases[model][i] = r
		}
		return
	}
	list := append(l.releases[model], r)
	slices.SortFunc(list, func(a, b Release) int { return Compare(b.Version, a.Version) })
	l.releases[model] = list
}

// Compare orders versions by their numbers.
func Compare(a, b string) int {
	number := func(s string) (out []int) {
		for _, p := range strings.Split(s, ".") {
			n, _ := strconv.Atoi(p)
			out = append(out, n)
		}
		return out
	}
	return slices.Compare(number(a), number(b))
}

func (l *Library) path(model, version string) string {
	return filepath.Join(l.dir, model, version+".bin")
}

func (l *Library) find(model, version string) (Release, error) {
	for _, r := range l.releases[model] {
		if r.Version == version {
			return r, nil
		}
	}
	return Release{}, ErrUnknown
}

func (l *Library) kept(model string, r Release) bool {
	i, err := os.Stat(l.path(model, r.Version))
	return err == nil && i.Size() == int64(r.Size)
}

// Newest is the newest version on the router and the newest that is known. Either
// may be empty.
func (l *Library) Newest(model string) (kept, known string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	for i, r := range l.releases[model] { // newest first
		if i == 0 {
			known = r.Version
		}
		if l.kept(model, r) {
			return r.Version, known
		}
	}
	return "", known
}

// ReleaseView is a release as the page shows it.
type ReleaseView struct {
	Version     string `json:"version"`
	Released    string `json:"released"`
	Size        int    `json:"size"`
	Kept        bool   `json:"kept"`
	Untested    bool   `json:"untested,omitempty"` // not tried by this project
	Downloading bool   `json:"downloading,omitempty"`
}

// ModelView is what there is for one model, newest first.
type ModelView struct {
	Model    string        `json:"model"`
	Releases []ReleaseView `json:"releases"`
	// UploadSize is how much of a file is worth sending. An image is never bigger.
	UploadSize int `json:"upload_size"`
}

// View is everything there is.
type View struct {
	Models   []ModelView `json:"models"`
	Checked  bool        `json:"checked"` // the list was fetched since the daemon started
	Checking bool        `json:"checking"`
	// Failed is why the last check or download failed. Not "error": that is for
	// a call that failed itself.
	Failed string `json:"failed,omitempty"`
}

// View lists the versions of every model.
func (l *Library) View() View {
	l.mu.Lock()
	defer l.mu.Unlock()
	v := View{Checked: l.checked, Checking: l.busy == "check", Failed: l.err}
	for _, model := range slices.Sorted(maps.Keys(l.releases)) {
		m := ModelView{Model: model, UploadSize: maxFlash}
		for _, r := range l.releases[model] {
			m.Releases = append(m.Releases, ReleaseView{r.Version, r.Released, r.Size, l.kept(model, r), Untested(model, r.Version), l.busy == model+"/"+r.Version})
		}
		v.Models = append(v.Models, m)
	}
	return v
}

// spareSpace is left on the router's flash for its settings.
const spareSpace = 1 << 20

func freeSpace(dir string) (int64, error) {
	var s syscall.Statfs_t
	err := syscall.Statfs(dir, &s)
	return int64(s.Bavail) * int64(s.Bsize), err
}

// Kept lists the versions on the router for a model, newest first.
func (l *Library) Kept(model string) []string {
	l.mu.Lock()
	defer l.mu.Unlock()
	out := []string{}
	for _, r := range l.releases[model] {
		if l.kept(model, r) {
			out = append(out, r.Version)
		}
	}
	return out
}

// Read returns an image that is on the router, after checking it.
func (l *Library) Read(model, version string) (Release, []byte, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	r, err := l.find(model, version)
	if err != nil {
		return r, nil, err
	}
	b, err := os.ReadFile(l.path(model, version))
	if errors.Is(err, fs.ErrNotExist) {
		return r, nil, ErrNotKept
	}
	if err != nil {
		return r, nil, err
	}
	if !r.is(b) {
		return r, nil, ErrDamaged
	}
	return r, b, nil
}

func (r Release) is(b []byte) bool {
	sum := sha256.Sum256(b)
	return len(b) == r.Size && hex.EncodeToString(sum[:]) == r.SHA256
}

// keep saves an image that has been checked. The facts go first: a file with
// none would never be found. Call with mu held.
func (l *Library) keep(model string, r Release, b []byte) error {
	if n, err := l.free(filepath.Dir(l.dir)); err == nil && n < int64(len(b))+spareSpace {
		return errors.New("not enough free space on router")
	}
	path := l.path(model, r.Version)
	if err := store.WriteJSON(strings.TrimSuffix(path, ".bin")+".json", r); err != nil {
		return fmt.Errorf("saving firmware: %w", err)
	}
	if err := store.WriteFile(path, b); err != nil {
		return fmt.Errorf("saving firmware: %w", err)
	}
	l.log.Info("firmware kept on the router", "model", model, "version", r.Version)
	return nil
}

// Delete takes an image off the router.
func (l *Library) Delete(model, version string) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	r, err := l.find(model, version)
	if err != nil {
		return err
	}
	path := l.path(model, version)
	if err := os.Remove(path); errors.Is(err, fs.ErrNotExist) {
		return ErrNotKept
	} else if err != nil {
		return err
	}
	os.Remove(strings.TrimSuffix(path, ".bin") + ".json")
	os.Remove(filepath.Dir(path)) // only works if it is empty
	if r.URL == "" {              // only the file was known: there is nowhere to get it again
		l.releases[model] = slices.DeleteFunc(l.releases[model], func(o Release) bool { return o.Version == version })
	}
	l.err = ""
	return nil
}

// start begins something that needs the internet, one at a time. How it ends is
// in the View.
func (l *Library) start(what string, do func(context.Context) error) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.busy != "" {
		return ErrBusy
	}
	l.busy, l.err = what, ""
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
		defer cancel()
		err := do(ctx)
		l.mu.Lock()
		defer l.mu.Unlock()
		l.busy = ""
		if err != nil {
			l.log.Warn("firmware", "what", what, "err", err)
			l.err = plain(err).Error()
		}
	}()
	return nil
}

// plain puts what can go wrong with a connection in a few words. The log has
// the rest.
func plain(err error) error {
	var cert x509.CertificateInvalidError
	var u *url.Error
	switch {
	case errors.As(err, &cert) && cert.Reason == x509.Expired:
		return errClock
	case errors.As(err, &u):
		return errNet
	}
	return err
}

// Check asks Ubiquiti for releases newer than those we know.
func (l *Library) Check() error {
	return l.start("check", func(ctx context.Context) error {
		for model := range known {
			list, err := l.fetchList(ctx, model)
			if err != nil {
				return err
			}
			l.mu.Lock()
			for _, r := range list {
				l.add(model, r)
			}
			l.checked = true
			l.mu.Unlock()
		}
		return nil
	})
}

func (l *Library) get(ctx context.Context, address string, limit int64) ([]byte, error) {
	r, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
	if err != nil {
		return nil, err
	}
	resp, err := l.client.Do(r)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("Ubiquiti server answered %s", resp.Status)
	}
	b, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if err != nil {
		return nil, &url.Error{Op: "Get", URL: address, Err: err}
	}
	if int64(len(b)) > limit {
		return nil, errors.New("reply from Ubiquiti server too big")
	}
	return b, nil
}

var listed = regexp.MustCompile(`^v?(\d+\.\d+\.\d+)\+(\d+)$`)

func (l *Library) fetchList(ctx context.Context, model string) ([]Release, error) {
	q := url.Values{"filter": {"eq~~platform~~" + model, "eq~~channel~~release"}, "sort": {"-created"}, "limit": {"50"}}
	b, err := l.get(ctx, l.api+"?"+q.Encode(), maxList)
	if err != nil {
		return nil, err
	}
	var reply struct {
		Embedded struct {
			Firmware []struct {
				Platform, Channel, Version, Created, MD5 string
				Size                                     int                                  `json:"file_size"`
				SHA256                                   string                               `json:"sha256_checksum"`
				Links                                    struct{ Data struct{ Href string } } `json:"_links"`
			}
		} `json:"_embedded"`
	}
	if err := json.Unmarshal(b, &reply); err != nil {
		return nil, fmt.Errorf("list from Ubiquiti server not understood: %w", err)
	}
	var out []Release
	for _, f := range reply.Embedded.Firmware {
		v := listed.FindStringSubmatch(f.Version)
		if v == nil || f.Platform != model || f.Channel != "release" || len(f.Created) < 10 {
			continue
		}
		r := Release{Version: v[1] + "." + v[2], Released: f.Created[:10], Size: f.Size, MD5: f.MD5, SHA256: f.SHA256, URL: f.Links.Data.Href}
		if r.sound() && l.allowed(r.URL) {
			out = append(out, r)
		}
	}
	if len(out) == 0 {
		return nil, errors.New("list from Ubiquiti server not understood")
	}
	return out, nil
}

func (l *Library) allowed(address string) bool {
	u, err := url.Parse(address)
	return err == nil && u.Scheme == "https" && slices.ContainsFunc(l.hosts, func(h string) bool {
		return u.Hostname() == h || strings.HasSuffix(u.Hostname(), "."+h)
	})
}

// Download fetches an image and keeps it.
func (l *Library) Download(model, version string) error {
	l.mu.Lock()
	r, err := l.find(model, version)
	l.mu.Unlock()
	if err != nil {
		return err
	}
	return l.start(model+"/"+version, func(ctx context.Context) error {
		b, err := l.get(ctx, r.URL, int64(r.Size))
		if err != nil {
			return err
		}
		if !r.is(b) {
			return errors.New("downloaded file has wrong checksum, not kept")
		}
		l.mu.Lock()
		defer l.mu.Unlock()
		return l.keep(model, r, b)
	})
}

// uploadFor is how long to wait for the next part.
const uploadFor = 2 * time.Minute

// Upload takes a file in parts, in order. With the last one it is kept if it is,
// or begins with, an image for the model, and its version is returned. The file
// on Ubiquiti's download page is the image with something for another chip
// behind it.
func (l *Library) Upload(model string, offset int, part []byte, last bool) (string, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.releases[model] == nil {
		return "", ErrUnknown
	}
	if l.dropAt != nil {
		l.dropAt.Stop()
	}
	if offset == 0 {
		l.upload = nil
	}
	if offset != len(l.upload) {
		return "", ErrUpload
	}
	if len(l.upload)+len(part) > maxFlash {
		l.upload = nil
		return "", errors.New("upload too big")
	}
	l.upload = append(l.upload, part...)
	if !last {
		l.dropAt = time.AfterFunc(uploadFor, func() {
			l.mu.Lock()
			defer l.mu.Unlock()
			l.upload = nil
		})
		return "", nil
	}
	b := l.upload
	l.upload = nil
	for _, r := range l.releases[model] {
		if len(b) >= r.Size && r.is(b[:r.Size]) {
			l.err = ""
			return r.Version, l.keep(model, r, bytes.Clone(b[:r.Size]))
		}
	}
	// Not one that we know of. It can be newer than the program.
	version, size, ok := inspect(model, b)
	if !ok {
		return "", ErrNotOurs
	}
	if _, err := l.find(model, version); err == nil {
		// The version is known, and this is not it: the checksum differs.
		return "", ErrNotOurs
	}
	image := bytes.Clone(b[:size])
	m, s := md5.Sum(image), sha256.Sum256(image)
	r := Release{Version: version, Size: size, MD5: hex.EncodeToString(m[:]), SHA256: hex.EncodeToString(s[:])}
	if !r.sound() {
		return "", ErrNotOurs
	}
	if err := l.keep(model, r, image); err != nil {
		return "", err
	}
	l.add(model, r)
	l.err = ""
	return version, nil
}
