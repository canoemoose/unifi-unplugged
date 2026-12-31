package controller

import (
	"bytes"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"unifi-unplugged/daemon/internal/desired"
	"unifi-unplugged/daemon/internal/firmware"
	"unifi-unplugged/daemon/internal/flexminitest"
	"unifi-unplugged/daemon/internal/hosttools"
	"unifi-unplugged/daemon/internal/snapshot"
	"unifi-unplugged/daemon/internal/store"
	"unifi-unplugged/daemon/internal/wire"
)

const (
	mac1 = "00:00:5e:00:53:10"
	mac2 = "00:00:5e:00:53:11"

	settingsFile = "unplugged"
)

type memStore struct {
	saved []store.Device
	saves int
	err   error
}

func (m *memStore) Load() ([]store.Device, error) { return m.saved, nil }
func (m *memStore) Save(d []store.Device) error {
	if m.err != nil {
		return m.err
	}
	m.saved, m.saves = d, m.saves+1
	return nil
}

type bench struct {
	*Controller
	t   *testing.T
	st  *memStore
	log *bytes.Buffer
	now time.Time
	dir string
}

func newBench(t *testing.T, st *memStore) *bench {
	t.Helper()
	return newBenchIn(t, st, t.TempDir())
}

// newBenchIn keeps settings and snapshots in dir, so a second bench can be a
// restart of the first.
func newBenchIn(t *testing.T, st *memStore, dir string) *bench {
	t.Helper()
	hosttools.UCI(t, hosttools.Releases[0])
	settings, err := desired.NewUCI(dir, settingsFile)
	if err != nil {
		t.Fatal(err)
	}
	b := &bench{t: t, st: st, dir: dir, log: &bytes.Buffer{}, now: time.Now()}
	c, err := New(Config{Store: st, Desired: settings, Firmware: firmware.New(dir, slog.New(slog.NewTextHandler(b.log, nil))), Snapshots: snapshot.NewFile(dir), RouterMAC: flexminitest.RouterMAC, InformURL: "http://unifi:8080/inform",
		Log: slog.New(slog.NewTextHandler(b.log, &slog.HandlerOptions{Level: slog.LevelDebug})),
		Now: func() time.Time { return b.now }})
	if err != nil {
		t.Fatal(err)
	}
	b.Controller = c
	return b
}

// checkIn does one inform and returns the reply type, "404" if refused.
func (b *bench) checkIn(f *flexminitest.Switch) string {
	r := b.Inform(f.Packet())
	if r == nil {
		return "404"
	}
	return f.Receive(r)
}

func (b *bench) want(mac string, s State) {
	b.t.Helper()
	for _, d := range b.Status() {
		if d.MAC == mac {
			if d.State != s {
				b.t.Fatalf("%s is %q, want %q\n%s", mac, d.State, s, b.log)
			}
			return
		}
	}
	b.t.Fatalf("%s is not listed", mac)
}

func (b *bench) adoptFully(f *flexminitest.Switch) {
	b.t.Helper()
	for range 5 { // key, port report, config, confirmation, and one spare
		b.checkIn(f)
	}
	b.want(f.MAC.String(), InSync)
}

// adopt takes a switch from its first check-in to adopted and in sync.
func (b *bench) adopt(f *flexminitest.Switch) {
	b.t.Helper()
	b.checkIn(f)
	if err := b.Adopt(f.MAC.String()); err != nil {
		b.t.Fatal(err)
	}
	b.adoptFully(f)
}

func TestAdoptOnRequest(t *testing.T) {
	st := &memStore{}
	b, f := newBench(t, st), flexminitest.New(t, mac1)

	if err := b.Adopt(mac1); !errors.Is(err, ErrUnknown) {
		t.Errorf("adopting a switch never seen: %v", err)
	}
	for range 3 {
		if r := b.checkIn(f); r != "404" {
			t.Fatalf("waiting switch got %s", r)
		}
	}
	b.want(mac1, Waiting)
	if st.saves != 0 {
		t.Error("a waiting switch caused a flash write")
	}

	if err := b.Adopt(mac1); err != nil {
		t.Fatal(err)
	}
	b.want(mac1, Adopting)
	if len(st.saved) != 1 || len(st.saved[0].Key) != 32 || st.saved[0].Adopted {
		t.Fatal("the key must be saved before it is sent")
	}
	if r := b.checkIn(f); r != "setparam" || f.Key() != st.saved[0].Key {
		t.Fatalf("reply %s, switch did not take the saved key", r)
	}
	if f.SystemCfg != "" {
		t.Error("the key reply must carry only mgmt_cfg")
	}
	if r := b.checkIn(f); r != "setparam" {
		t.Fatalf("reply %s, want the config", r)
	}
	b.want(mac1, Sending)
	if err := flexminitest.CheckSystemCfg(f.SystemCfg); err != nil {
		t.Error(err)
	}
	if strings.Contains(f.SystemCfg, "switch.port.") {
		t.Error("adoption must not send port config")
	}
	if r := b.checkIn(f); r != "noop" {
		t.Fatalf("reply %s, want noop", r)
	}
	b.want(mac1, InSync)

	saves := st.saves
	for range 5 {
		b.checkIn(f)
	}
	if st.saves != saves {
		t.Error("routine check-ins caused flash writes")
	}
	if err := b.Adopt(mac1); !errors.Is(err, ErrAdopted) {
		t.Errorf("adopting twice: %v", err)
	}
	if strings.Contains(b.log.String(), f.Key()) {
		t.Error("the key reached the log")
	}
}

func TestOthersKeepWaiting(t *testing.T) {
	b := newBench(t, &memStore{})
	chosen, other := flexminitest.New(t, mac1), flexminitest.New(t, mac2)
	b.checkIn(other)
	b.adopt(chosen)
	for range 4 {
		if r := b.checkIn(other); r != "404" {
			t.Fatalf("a switch nobody adopted got %s", r)
		}
	}
	b.want(mac1, InSync)
	b.want(mac2, Waiting)
}

func TestRestartDuringKeyChange(t *testing.T) {
	for _, delivered := range []bool{false, true} {
		t.Run(fmt.Sprintf("delivered=%v", delivered), func(t *testing.T) {
			st := &memStore{}
			b, f := newBench(t, st), flexminitest.New(t, mac1)
			b.checkIn(f)
			if err := b.Adopt(mac1); err != nil {
				t.Fatal(err)
			}
			key := st.saved[0].Key
			if delivered {
				b.checkIn(f) // the switch has the key, the daemon does not know
			}

			b = newBench(t, st)
			for range 3 {
				b.checkIn(f)
			}
			b.want(mac1, InSync)
			if f.Key() != key {
				t.Error("the restart changed the key")
			}
		})
	}
}

func TestFactoryResetSwitch(t *testing.T) {
	b, f := newBench(t, &memStore{}), flexminitest.New(t, mac1)
	b.adopt(f)
	old := f.Key()

	f.Reset()
	for range 5 {
		if r := b.checkIn(f); r != "404" {
			t.Fatalf("reset switch got %s", r)
		}
	}
	b.want(mac1, Waiting)
	b.adopt(f)
	if f.Key() == old {
		t.Error("the old key was used again")
	}
}

// Anyone on the LAN can send a default-key inform with an adopted switch's
// MAC. That must not lock the real switch out.
func TestForgedFactoryInformDoesNoLastingHarm(t *testing.T) {
	b, real := newBench(t, &memStore{}), flexminitest.New(t, mac1)
	b.adopt(real)
	b.checkIn(flexminitest.New(t, mac1))
	b.want(mac1, Waiting)
	if err := b.Adopt(mac1); err != nil { // someone falls for it
		t.Fatal(err)
	}
	b.want(mac1, Adopting)
	b.adoptFully(real)
	if b.st.saved[0].PrevKey != "" || b.st.saved[0].Key != real.Key() {
		t.Error("the real switch's key was not restored")
	}
}

// Nor does a stream of them wear out the flash.
func TestForgedInformsAreNotSaved(t *testing.T) {
	b, real := newBench(t, &memStore{}), flexminitest.New(t, mac1)
	b.adopt(real)
	saves := b.st.saves
	for i := range 5 {
		forged := flexminitest.New(t, mac1)
		forged.Version = fmt.Sprintf("9.9.9.%d", i)
		b.checkIn(forged)
		b.checkIn(real)
	}
	if b.st.saves != saves {
		t.Errorf("%d saves", b.st.saves-saves)
	}
	b.want(mac1, InSync)
}

func TestLongTextsAreRefused(t *testing.T) {
	b, f := newBench(t, &memStore{}), flexminitest.New(t, mac1)
	for _, version := range []string{strings.Repeat("9", 65), "2.1\x1b[2J"} {
		f.Version = version
		b.checkIn(f)
	}
	if n := len(b.Status()); n != 0 {
		t.Errorf("%d switches listed", n)
	}
}

func TestGivesUpOnRejectedConfig(t *testing.T) {
	b, f := newBench(t, &memStore{}), flexminitest.New(t, mac1)
	f.KeepCfg = true
	b.checkIn(f)
	b.Adopt(mac1)
	b.checkIn(f)
	sent := 0
	for range 10 {
		if b.checkIn(f) == "setparam" {
			sent++
		}
	}
	if sent != maxSends {
		t.Errorf("config sent %d times, want %d", sent, maxSends)
	}
	b.want(mac1, Failed)

	f.KeepCfg = false
	if err := b.Adopt(mac1); err != nil { // retry
		t.Fatal(err)
	}
	b.adoptFully(f)
}

func TestSaveFailureSendsNoKey(t *testing.T) {
	st := &memStore{err: errors.New("disk full")}
	b, f := newBench(t, st), flexminitest.New(t, mac1)
	b.checkIn(f)
	if err := b.Adopt(mac1); err == nil {
		t.Error("adopt hid the save failure")
	}
	if r := b.checkIn(f); r != "404" || f.Key() != wire.DefaultKey {
		t.Fatalf("a key that is not saved was sent (%s)", r)
	}
	st.err = nil
	b.adopt(f)
}

func TestForget(t *testing.T) {
	b, f := newBench(t, &memStore{}), flexminitest.New(t, mac1)
	b.checkIn(f)
	if err := b.Forget(mac1, false); !errors.Is(err, ErrNoRecords) {
		t.Errorf("forgetting a waiting switch: %v", err)
	}
	b.Adopt(mac1)
	b.adoptFully(f)
	b.now = b.now.Add(onlineFor)
	if err := b.Forget(mac1, false); !errors.Is(err, ErrOffline) {
		t.Errorf("forgetting an offline switch without force: %v", err)
	}
	if err := b.Forget(mac1, true); err != nil {
		t.Fatal(err)
	}
	if len(b.st.saved) != 0 {
		t.Error("the record is still on disk")
	}
	if r := b.checkIn(f); r != "404" {
		t.Errorf("forgotten switch got %s", r)
	}
	b.want(mac1, OtherKey)
	if err := b.Adopt(mac1); !errors.Is(err, ErrOtherKey) {
		t.Errorf("adopting without its key: %v", err)
	}
}

func TestRefusesOtherModels(t *testing.T) {
	b := newBench(t, &memStore{})
	hw, _ := net.ParseMAC(mac1)
	p, _ := wire.Seal(hw, []byte(`{"mac":"`+mac1+`","model":"US8P60"}`), wire.DefaultKey, true)
	if b.Inform(p) != nil {
		t.Error("an unsupported model got a reply")
	}
	if err := b.Adopt(mac1); !errors.Is(err, ErrModel) {
		t.Errorf("got %v", err)
	}
}

func TestStrangersAreBounded(t *testing.T) {
	b := newBench(t, &memStore{})
	for i := range maxStrangers + 20 {
		b.checkIn(flexminitest.New(t, fmt.Sprintf("00:00:5e:00:54:%02x", i)))
	}
	if n := len(b.Status()); n != maxStrangers {
		t.Errorf("tracking %d, want %d", n, maxStrangers)
	}
	b.now = b.now.Add(onlineFor)
	b.checkIn(flexminitest.New(t, mac1))
	b.want(mac1, Waiting) // a quiet one made way
}

func TestHTTPRefusals(t *testing.T) {
	b := newBench(t, &memStore{})
	hw, _ := net.ParseMAC(mac1)
	liar, _ := wire.Seal(hw, []byte(`{"mac":"`+mac2+`","model":"USMINI"}`), wire.DefaultKey, true)
	for name, r := range map[string]*http.Request{
		"GET":        httptest.NewRequest("GET", "/inform", nil),
		"other path": httptest.NewRequest("POST", "/", bytes.NewReader(flexminitest.New(t, mac1).Packet())),
		"junk":       httptest.NewRequest("POST", "/inform", strings.NewReader("hello")),
		"too big":    httptest.NewRequest("POST", "/inform", bytes.NewReader(make([]byte, wire.MaxPacket+1))),
		"wrong MAC":  httptest.NewRequest("POST", "/inform", bytes.NewReader(liar)),
	} {
		w := httptest.NewRecorder()
		b.ServeHTTP(w, r)
		if w.Code != http.StatusNotFound || w.Body.Len() != 0 {
			t.Errorf("%s: %d with %d bytes", name, w.Code, w.Body.Len())
		}
	}
	if n := len(b.Status()); n != 0 {
		t.Errorf("refused requests left %d devices", n)
	}
}
