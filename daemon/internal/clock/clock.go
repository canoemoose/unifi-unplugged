// Package clock knows whether the router's time can be trusted. Most
// have no battery-backed clock, so after a start with no internet it is wrong until
// somebody sets it (spec 5.8).
package clock

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"time"
)

// State is where the time came from.
type State string

const (
	Unset   State = "unset"
	NTP     State = "ntp"
	Browser State = "browser" // set by hand, from someone's laptop or phone
)

// ErrNTP and ErrTime are why a time is refused.
var (
	ErrNTP  = errors.New("router clock already synced by NTP")
	ErrTime = errors.New("time out of range")
)

// Clock is the router's clock. It is safe for concurrent use.
type Clock struct {
	file string

	mu     sync.Mutex
	state  State
	synced func() bool
	set    func(time.Time) error
}

// New remembers the state in file, which must be in RAM: it has to outlive the
// daemon, but not the router's run.
func New(file string) *Clock { return With(file, kernelSynced, setKernel) }

// With is New with the kernel's part replaced, for tests.
func With(file string, synced func() bool, set func(time.Time) error) *Clock {
	c := &Clock{file: file, state: Unset, synced: synced, set: set}
	if b, err := os.ReadFile(file); err == nil {
		if s := State(strings.TrimSpace(string(b))); s == NTP || s == Browser {
			c.state = s
		}
	}
	return c
}

func (c *Clock) become(s State) {
	c.state = s
	// Not worth failing for: after a restart the page would ask again.
	os.WriteFile(c.file, []byte(string(s)+"\n"), 0o600)
}

// State looks again until NTP has worked once. After that the clock is good for
// the rest of the run, even with the internet gone.
func (c *Clock) State() State {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.state != NTP && c.synced() {
		c.become(NTP)
	}
	return c.state
}

// Set sets the clock.
func (c *Clock) Set(t time.Time) error {
	if y := t.UTC().Year(); y < 2026 || y > 2037 { // the kernel's limit on 32 bits is in 2038
		return ErrTime
	}
	if c.State() == NTP {
		return ErrNTP
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if err := c.set(t); err != nil {
		return err
	}
	c.become(Browser)
	return nil
}

// kernelSynced asks the kernel, which every time service tells: GL's firmware
// has chrony, OpenWrt has its own.
func kernelSynced() bool {
	const unsynced = 0x40 // STA_UNSYNC
	var t syscall.Timex
	_, err := syscall.Adjtimex(&t)
	return err == nil && t.Status&unsynced == 0
}

func setKernel(t time.Time) error {
	tv := syscall.NsecToTimeval(t.UnixNano())
	return syscall.Settimeofday(&tv)
}

// HasRTC reports whether the router has a clock of its own that runs while it
// is off.
func HasRTC() bool { return hasRTC("/sys/class/rtc") }

func hasRTC(dir string) bool {
	found, _ := filepath.Glob(filepath.Join(dir, "rtc*"))
	return len(found) > 0
}
