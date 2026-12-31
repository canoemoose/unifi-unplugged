package main

import (
	"cmp"
	"encoding/base64"
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"
	"time"

	"unifi-unplugged/daemon/internal/app"
	"unifi-unplugged/daemon/internal/controller"
	"unifi-unplugged/daemon/internal/firmware"
)

const (
	// uploadPart is a multiple of 3, so that every part but the last is whole
	// base64, and small enough for one call.
	uploadPart = 24 << 10
	// upgradeTimeout is a little longer than the daemon waits.
	upgradeTimeout = 11 * time.Minute
)

func (c *session) firmwareView() (v firmware.View, err error) {
	return v, c.Call("firmware", nil, &v)
}

// firmware runs the commands about the images on the router.
func (c *session) firmware(args []string) error {
	what, rest := "", args
	if len(args) > 0 {
		what, rest = args[0], args[1:]
	}
	switch {
	case what == "" || what == "check" && len(rest) == 0:
		if what == "check" {
			if err := c.Call("firmware_check", nil, nil); err != nil {
				return err
			}
			if err := c.firmwareDone(); err != nil {
				return err
			}
		}
		return c.listFirmware()
	case what == "get" && len(rest) < 2, what == "delete" && len(rest) == 1:
		v, err := c.firmwareView()
		if err != nil {
			return err
		}
		model, version, err := findVersion(v, append(rest, "")[0])
		if err != nil {
			return err
		}
		if err := c.Call("firmware_"+what, fields{"model": model, "version": version}, nil); err != nil {
			return err
		}
		if what == "delete" {
			fmt.Println("firmware " + version + " deleted")
			return nil
		}
		if err := c.firmwareDone(); err != nil {
			return err
		}
		fmt.Println("firmware " + version + " on router")
		return nil
	case what == "add" && len(rest) == 1:
		return c.addFirmware(rest[0])
	}
	return usage()
}

// firmwareDone waits for a check or download to end.
func (c *session) firmwareDone() error {
	for end := time.Now().Add(150 * time.Second); time.Now().Before(end); time.Sleep(200 * time.Millisecond) {
		v, err := c.firmwareView()
		if err != nil {
			return err
		}
		busy := v.Checking
		for _, m := range v.Models {
			for _, r := range m.Releases {
				busy = busy || r.Downloading
			}
		}
		if !busy {
			if v.Failed != "" {
				return errors.New(v.Failed)
			}
			return nil
		}
	}
	return errors.New("no end to the download")
}

func (c *session) listFirmware() error {
	v, err := c.firmwareView()
	if err != nil {
		return err
	}
	w := table()
	fmt.Fprintln(w, "MODEL\tVERSION\tRELEASED\tON ROUTER\tTESTED")
	for _, m := range v.Models {
		for _, r := range m.Releases {
			kept := "-"
			if r.Kept {
				kept = "yes"
			}
			tested := "yes"
			if r.Untested {
				tested = "no"
			}
			fmt.Fprintf(w, "%s\t%s\t%s\t%s\t%s\n", m.Model, r.Version, cmp.Or(clean(r.Released), "-"), kept, tested)
		}
	}
	return w.Flush()
}

// findVersion takes a version with or without its last number. None means the
// newest.
func findVersion(v firmware.View, version string) (model, full string, err error) {
	for _, m := range v.Models {
		for _, r := range m.Releases {
			if sameVersion(r.Version, version) {
				return m.Model, r.Version, nil
			}
		}
	}
	return "", "", fmt.Errorf("no firmware version %q. For a list: %s firmware", version, app.ID)
}

func sameVersion(full, asked string) bool {
	return asked == "" || full == asked || strings.HasPrefix(full, asked+".") && strings.Count(asked, ".") == 2
}

func (c *session) addFirmware(path string) error {
	b, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	v, err := c.firmwareView()
	if err != nil {
		return err
	}
	err = firmware.ErrNotOurs
	for _, m := range v.Models {
		b := b[:min(len(b), m.UploadSize)]
		var reply struct{ Version string }
		for at, last := 0, false; !last; at += uploadPart {
			end := min(at+uploadPart, len(b))
			last = end == len(b)
			if err = c.Call("firmware_upload", fields{"model": m.Model, "offset": at, "data": base64.RawURLEncoding.EncodeToString(b[at:end]), "last": last}, &reply); err != nil {
				break
			}
		}
		if err == nil {
			fmt.Println("firmware " + reply.Version + " on router")
			return nil
		}
	}
	return err
}

// upgrade installs a version that is on the router, and waits for the end.
func (c *session) upgrade(version string) error {
	v, err := c.view()
	if err != nil {
		return err
	}
	full := ""
	for _, k := range v.Firmware { // newest first
		if full == "" && sameVersion(k, version) {
			full = k
		}
	}
	if full == "" {
		return fmt.Errorf("firmware %s not on router. For a list: %s firmware", version, app.ID)
	}
	now := "now on " + clean(v.Switch.Firmware)
	if full == v.Switch.Firmware {
		now = "already on it"
	}
	if slices.Contains(v.Untested, full) {
		fmt.Println("note: firmware " + full + " not tested with " + app.Name)
	}
	if err := c.ask("Install firmware %s on switch %s (%s)? Restarts switch: all ports drop. Do not power off meanwhile.", full, c.who, now); err != nil {
		return err
	}
	if err := c.Call("upgrade", fields{"mac": c.mac, "version": full}, nil); err != nil {
		return err
	}
	said := controller.Step("")
	for end := time.Now().Add(upgradeTimeout); time.Now().Before(end); time.Sleep(200 * time.Millisecond) {
		s, err := c.Status()
		if err != nil {
			return err
		}
		for _, s := range s {
			u := s.Upgrade
			if s.MAC != c.mac || u == nil || u.Step == said {
				continue
			}
			said = u.Step
			switch said {
			case controller.UpgradeWaiting:
				fmt.Println("sending, up to 20 s")
			case controller.UpgradeSent:
				fmt.Println("sent, waiting for switch to fetch file")
			case controller.UpgradeFetched:
				fmt.Println("file fetched, waiting for switch to restart")
			case controller.UpgradeFailed:
				return fmt.Errorf("firmware %s not installed: %s", u.Version, clean(u.Error))
			case controller.UpgradeDone:
				fmt.Println("done, switch on " + u.Version)
				return nil
			}
		}
	}
	return errors.New("no news from switch")
}

// upgradeAll updates every online switch that has an update on the router, and
// follows it to the end.
func (c *session) upgradeAll() error {
	list := func() ([]controller.SavedSwitch, error) {
		var set struct{ Saved controller.SavedView }
		err := c.Call("settings", nil, &set)
		return set.Saved.List, err
	}
	all, err := list()
	if err != nil {
		return err
	}
	todo, untested := map[string]bool{}, []string{}
	for _, s := range all {
		if s.State == "online" && s.UpdateReady {
			todo[s.MAC] = true
			if s.UpdateUntested && !slices.Contains(untested, s.Update) {
				untested = append(untested, s.Update)
				fmt.Println("note: firmware " + s.Update + " not tested with " + app.Name)
			}
		} else if s.Update != "" {
			why := "not on router"
			if s.State != "online" {
				why = "switch offline"
			}
			fmt.Printf("skipping %s: firmware %s, %s\n", clean(s.Name), s.Update, why)
		}
	}
	if len(todo) == 0 {
		return controller.ErrNoUpdates
	}
	if err := c.ask("Update firmware on %d online, one at a time, furthest from router first? Each restart drops all ports of that switch. Do not power off meanwhile.", len(todo)); err != nil {
		return err
	}
	if err := c.Call("upgrade_all", nil, nil); err != nil {
		return err
	}
	said, quiet := map[string]string{}, time.Now()
	for time.Since(quiet) < upgradeTimeout {
		all, err := list()
		if err != nil {
			return err
		}
		busy, failed := false, ""
		for _, s := range all {
			if !todo[s.MAC] {
				continue
			}
			now := s.Updating
			busy = busy || now == "queued" || now == "updating"
			switch {
			case now == "" && !s.UpdateReady:
				now = "done, on " + clean(s.Firmware)
			case now == "":
				now = "not updated"
			case now == "failed":
				now = "failed: " + clean(s.UpdateError)
			}
			if s.Updating == "failed" || now == "not updated" {
				failed = "not all switches updated"
			}
			if now != said[s.MAC] {
				said[s.MAC], quiet = now, time.Now()
				fmt.Printf("%s: %s\n", clean(s.Name), now)
			}
		}
		if !busy {
			if failed != "" {
				return errors.New(failed)
			}
			return nil
		}
		time.Sleep(200 * time.Millisecond)
	}
	return errors.New("no news from switches")
}
