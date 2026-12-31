package main

import (
	"bufio"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"slices"
	"strconv"
	"strings"
	"text/tabwriter"
	"time"
	"unicode"

	"unifi-unplugged/daemon/internal/app"
	"unifi-unplugged/daemon/internal/control"
	"unifi-unplugged/daemon/internal/controller"
	"unifi-unplugged/daemon/internal/desired"
	"unifi-unplugged/daemon/internal/vlans"
)

const cliHelp = `usage: %[1]s [-y] [command]

  %[1]s [list]                   list switches
  %[1]s adopt <switch> [name] [copy <switch>]
  %[1]s vlans                    list router VLANs
  %[1]s log [-f]                 show log
  %[1]s log level <level>        error, warn, info or debug
  %[1]s all reset | forget | upgrade   every online switch
  %[1]s firmware                 list firmware versions
  %[1]s firmware check           look for new versions (needs internet)
  %[1]s firmware get [version]   download to router (needs internet)
  %[1]s firmware add <file>      take from file
  %[1]s firmware delete <version>

  %[1]s <switch>                 show ports and connected devices
  %[1]s <switch> port <n> <setting>...
      access [vlan] | trunk | name <name> | on | off | isolate on|off
  %[1]s <switch> mirror <from> <to> | mirror off
  %[1]s <switch> import <file>   take config from file (- for stdin)
  %[1]s <switch> restore <n>     take config from snapshot
  %[1]s <switch> changes         show what is not applied yet
  %[1]s <switch> apply | discard

These act at once:
  %[1]s <switch> rename <name>
  %[1]s <switch> led on|off
  %[1]s <switch> locate [off]
  %[1]s <switch> snapshot <name>
  %[1]s <switch> snapshots [delete <n>]
  %[1]s <switch> export
  %[1]s <switch> revert          undo change that cut off another switch
  %[1]s <switch> reboot | reset | forget
  %[1]s <switch> upgrade [version]   install firmware that is on router

<switch> is a name, a MAC address or the end of one (4 digits or more).
-y answers yes to questions, for scripts.

examples:
  %[1]s adopt 5310 FOH
  %[1]s FOH port 2 access 20 name "Lighting desk"
  %[1]s FOH apply`

// applyTimeout covers the 30 seconds a change may wait, then three sends.
const applyTimeout = 90 * time.Second

// stdin is changed by tests.
var stdin io.Reader = os.Stdin

func usage() error { return fmt.Errorf(cliHelp, app.ID) }

// session is one run of the command line.
type session struct {
	*control.Client
	yes bool
	mac string // of the switch it is about
	who string // what to call it
}

func cli(args []string) error { return cliOn(app.Socket(), args) }

func cliOn(socket string, args []string) error {
	c := &session{Client: control.NewClient(socket)}
	if len(args) > 0 && args[0] == "-y" {
		c.yes, args = true, args[1:]
	}
	// At the end too, where it is easier to add to a line from the history.
	if n := len(args); n > 1 && args[n-1] == "-y" {
		c.yes, args = true, args[:n-1]
	}
	if len(args) == 0 {
		return c.list()
	}
	name, rest := args[0], args[1:]
	is := func(words ...string) bool { return slices.Equal(rest, words) }
	switch {
	case name == "help" || name == "-h" || name == "--help":
		fmt.Println(usage())
		return nil
	case name == "list" && is():
		return c.list()
	case name == "adopt" && len(rest) > 0:
		return c.adopt(rest)
	case name == "vlans" && is():
		return c.vlans()
	case name == "log" && (is() || is("-f")):
		return showLog(rest)
	case name == "log" && len(rest) == 2 && rest[0] == "level":
		return c.Call("set_log_level", fields{"level": rest[1]}, nil)
	case name == "firmware":
		return c.firmware(rest)
	case name == "all" && is("upgrade"):
		return c.upgradeAll()
	case name == "all" && (is("reset") || is("forget")):
		return c.all(rest[0])
	case name == "reload" && is(): // for the service script
		return c.reload()
	case name == "bench":
		return benchCLI(c.Client, rest)
	case slices.Contains([]string{"list", "adopt", "vlans", "log", "all", "reload"}, name):
		return usage()
	}
	s, err := c.find(name)
	if err != nil {
		return err
	}
	c.mac, c.who = s.MAC, clean(s.Name)
	return c.about(s, rest)
}

type fields = map[string]any

// about runs a command on one switch.
func (c *session) about(s controller.SavedSwitch, args []string) error {
	if len(args) == 0 {
		return c.show(0)
	}
	what, rest := args[0], args[1:]
	is := func(words ...string) bool { return slices.Equal(rest, words) }
	do := func(method string, more fields, done string) error {
		a := fields{"mac": c.mac}
		for k, v := range more {
			a[k] = v
		}
		if err := c.Call(method, a, nil); err != nil {
			return err
		}
		fmt.Println(done)
		return nil
	}
	switch {
	case what == "port" && len(rest) > 0:
		n, err := strconv.Atoi(rest[0])
		if err != nil {
			return fmt.Errorf("port must be a number, not %q", rest[0])
		}
		if len(rest) == 1 {
			return c.show(n)
		}
		e, err := portEdit(n, rest[1:])
		if err != nil {
			return err
		}
		return c.stage(e)
	case what == "mirror" && is("off"):
		return c.stage(controller.Edit{Mirror: &desired.Mirror{}})
	case what == "mirror" && len(rest) == 2:
		from, err1 := strconv.Atoi(rest[0])
		to, err2 := strconv.Atoi(rest[1])
		if err := errors.Join(err1, err2); err != nil || from == 0 {
			return errors.New("mirror needs two port numbers: from and to")
		}
		return c.stage(controller.Edit{Mirror: &desired.Mirror{Source: from, Dest: to}})
	case what == "import" && len(rest) == 1:
		return c.importFile(rest[0])
	case (what == "restore" || what == "snapshots" && len(rest) == 2 && rest[0] == "delete") && len(rest) > 0:
		n, err := strconv.Atoi(rest[len(rest)-1])
		if err != nil {
			return fmt.Errorf("snapshot must be a number, not %q", rest[len(rest)-1])
		}
		if what == "snapshots" {
			return do("snapshot_delete", fields{"seq": n}, "snapshot deleted")
		}
		if len(rest) != 1 {
			return usage()
		}
		if err := c.Call("restore", fields{"mac": c.mac, "seq": n}, nil); err != nil {
			return err
		}
		return c.changes()
	case what == "changes" && is():
		return c.changes()
	case what == "discard" && is():
		return do("discard", nil, "changes discarded")
	case what == "apply" && is():
		return c.apply()
	case what == "revert" && is():
		if err := c.Call("revert", fields{"mac": c.mac}, nil); err != nil {
			return err
		}
		return c.follow()
	case what == "rename" && len(rest) == 1:
		return do("rename", fields{"name": rest[0]}, "renamed")
	case what == "led" && (is("on") || is("off")):
		return do("led", fields{"on": rest[0] == "on"}, "LED "+rest[0])
	case what == "locate" && (is() || is("on") || is("off")):
		if is("off") {
			return do("locate", fields{"on": false}, "locate off")
		}
		return do("locate", fields{"on": true}, "LED flashes for 2 minutes")
	case what == "snapshot" && len(rest) == 1:
		return do("snapshot_save", fields{"name": rest[0]}, "snapshot taken")
	case what == "snapshots" && is():
		return c.snapshots()
	case what == "export" && is():
		return c.export()
	case what == "reboot" && is():
		if err := c.ask("Reboot switch %s? Drops all ports for about 15 s.", c.who); err != nil {
			return err
		}
		return do("reboot", nil, "restarting")
	case what == "reset" && is():
		if err := c.ask("Factory reset switch %s? Drops all ports for about 30 s. Saved config kept, restored on re-adoption.", c.who); err != nil {
			return err
		}
		return do("factory_reset", nil, "resetting, back in about 30 s")
	case what == "upgrade" && len(rest) < 2:
		return c.upgrade(append(rest, "")[0])
	case what == "forget" && is():
		return c.forget(s, do)
	}
	return usage()
}

func (c *session) forget(s controller.SavedSwitch, do func(string, fields, string) error) error {
	text, done, force := "Factory resets switch, and deletes saved config and snapshots. Drops all ports for about 30 s.", "resetting, then forgotten", false
	switch s.State {
	case "offline":
		text, done, force = "Switch offline: keeps running current config, and needs factory reset by button before re-adoption. Deletes saved config and snapshots.", "forgotten", true
	case "saved":
		text, done = "Deletes saved config and snapshots.", "forgotten"
	}
	if err := c.ask("Forget switch %s? %s Cannot be undone.", c.who, text); err != nil {
		return err
	}
	return do("forget", fields{"force": force}, done)
}

// ask returns an error unless the answer is yes.
func (c *session) ask(format string, a ...any) error {
	if c.yes {
		return nil
	}
	fmt.Fprintf(os.Stderr, format+" [y/N] ", a...)
	line, _ := bufio.NewReader(stdin).ReadString('\n')
	switch strings.ToLower(strings.TrimSpace(line)) {
	case "y", "yes":
		return nil
	}
	return errors.New("cancelled, nothing changed")
}

// clean takes out what could upset a terminal: hostnames come from whatever is
// plugged in.
func clean(s string) string {
	return strings.Map(func(r rune) rune {
		if !unicode.IsPrint(r) {
			return '?'
		}
		return r
	}, s)
}

// find looks a switch up among those that are there and those that are saved.
func (c *session) find(name string) (controller.SavedSwitch, error) {
	none := controller.SavedSwitch{}
	list, err := c.Status()
	if err != nil {
		return none, err
	}
	var set struct{ Saved controller.SavedView }
	if err := c.Call("settings", nil, &set); err != nil {
		return none, err
	}
	// A forgotten switch stays listed under its old name for a while, to say how
	// that went.
	all := slices.DeleteFunc(set.Saved.List, func(s controller.SavedSwitch) bool { return s.State == "none" })
	for _, s := range list {
		if !slices.ContainsFunc(all, func(o controller.SavedSwitch) bool { return o.MAC == s.MAC }) {
			all = append(all, controller.SavedSwitch{MAC: s.MAC, Name: s.Name})
		}
	}
	digits := strings.ToLower(strings.NewReplacer(":", "", "-", "", ".", "").Replace(name))
	_, notHex := hex.DecodeString(digits + strings.Repeat("0", len(digits)%2))
	var found []controller.SavedSwitch
	byMAC := func(s controller.SavedSwitch) bool {
		return len(digits) >= 4 && notHex == nil && strings.HasSuffix(strings.ReplaceAll(s.MAC, ":", ""), digits)
	}
	for _, match := range []func(controller.SavedSwitch) bool{
		func(s controller.SavedSwitch) bool { return len(digits) == 12 && byMAC(s) },
		func(s controller.SavedSwitch) bool { return s.Name == name },
		func(s controller.SavedSwitch) bool { return strings.EqualFold(s.Name, name) },
		byMAC,
	} {
		for _, s := range all {
			if match(s) {
				found = append(found, s)
			}
		}
		if len(found) > 0 {
			break
		}
	}
	// The name of one can be the end of another's MAC.
	for _, s := range all {
		if len(digits) < 12 && byMAC(s) && !slices.ContainsFunc(found, func(o controller.SavedSwitch) bool { return o.MAC == s.MAC }) {
			found = append(found, s)
		}
	}
	switch len(found) {
	case 0:
		return none, fmt.Errorf("no switch %q. For a list: %s. For help: %s help", name, app.ID, app.ID)
	case 1:
		return found[0], nil
	}
	macs := []string{}
	for _, s := range found {
		macs = append(macs, s.MAC)
	}
	return none, fmt.Errorf("%q could be any of these, use MAC: %s", name, strings.Join(macs, ", "))
}

func table() *tabwriter.Writer { return tabwriter.NewWriter(os.Stdout, 0, 0, 2, ' ', 0) }

func stateText(s controller.Status) string {
	switch {
	case s.State == controller.OtherKey:
		return "other controller"
	case s.Resetting:
		return "resetting"
	case s.Upgrade != nil && s.Upgrade.Step != controller.UpgradeDone && s.Upgrade.Step != controller.UpgradeFailed:
		return "upgrading"
	case !s.Online:
		return "offline"
	case s.Rebooting:
		return "restarting"
	case s.State == controller.InSync:
		return "online"
	case s.State == controller.Waiting:
		return "waiting for adoption"
	case s.State == controller.Provisioning:
		return "adopting"
	case s.State == controller.Failed:
		return "not confirmed"
	}
	return string(s.State)
}

func (c *session) list() error {
	var o controller.Overview
	if err := c.Call("status", nil, &o); err != nil {
		return err
	}
	if len(o.Switches) == 0 {
		fmt.Println("no switches")
	} else {
		w := table()
		fmt.Fprintln(w, "NAME\tMAC\tSTATE\tIP\tFIRMWARE\tCHECKED IN")
		for _, s := range o.Switches {
			ago := "-"
			if s.SecondsAgo >= 0 {
				ago = fmt.Sprintf("%d s ago", s.SecondsAgo)
			}
			fmt.Fprintf(w, "%s\t%s\t%s\t%s\t%s\t%s\n", clean(s.Name), s.MAC, stateText(s), clean(s.IP), clean(s.Firmware), ago)
		}
		if err := w.Flush(); err != nil {
			return err
		}
	}
	for _, s := range o.Switches {
		notes(s, clean(s.Name)+": ")
	}
	for _, m := range o.Misplaced {
		fmt.Printf("new switch %s is on VLAN %d. Move it to a trunk port or VLAN 1 to adopt.\n", m.MAC, m.VLAN)
	}
	problems(o.Problems)
	return nil
}

func problems(list []vlans.Problem) {
	for _, p := range list {
		fmt.Println("router:", clean(p.Text))
	}
}

func notes(s controller.Status, start string) {
	if s.Staged > 0 {
		fmt.Printf("%schanges not applied: %d\n", start, s.Staged)
	}
	if s.Locating {
		fmt.Printf("%slocating\n", start)
	}
	for _, w := range s.Warnings {
		fmt.Printf("%s%s\n", start, clean(w))
	}
	for _, l := range s.Lost {
		fmt.Printf("%sswitch %s offline since last change to port %d. To undo: %s %s revert\n", start, clean(l.Name), l.Port, app.ID, quote(s.Name))
	}
}

// quote is for a name in a line that people may copy.
func quote(s string) string {
	if strings.ContainsFunc(s, func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) && r != '-' && r != '_' }) {
		return "'" + strings.ReplaceAll(clean(s), "'", `'\''`) + "'"
	}
	return s
}

func (c *session) view() (v controller.View, err error) {
	return v, c.Call("switch", fields{"mac": c.mac}, &v)
}

// show prints one switch, or one port with everything on it.
func (c *session) show(port int) error {
	v, err := c.view()
	if err != nil {
		return err
	}
	if port != 0 && !slices.ContainsFunc(v.Switch.Ports, func(p controller.PortStatus) bool { return p.Port.Port == port }) {
		return fmt.Errorf("no port %d", port)
	}
	if port == 0 {
		s, led := v.Switch, "off"
		if s.LED {
			led = "on"
		}
		fmt.Printf("%s  %s  %s  %s  firmware %s  LED %s\n", clean(s.Name), s.MAC, stateText(s), clean(s.IP), clean(s.Firmware), led)
	}
	w := table()
	fmt.Fprintln(w, "PORT\tNAME\tMODE\tLINK\tCONNECTED")
	for _, p := range v.Switch.Ports {
		if port != 0 && p.Port.Port != port {
			continue
		}
		on := []string{""}
		switch p.Connected.Kind {
		case controller.ToRouter, controller.ToSwitch:
			on[0] = clean(p.Connected.Name) + " (" + string(p.Connected.Kind) + ")"
		case controller.Devices:
			on = on[:0]
			for _, d := range p.Connected.Devices {
				on = append(on, strings.Join(strings.Fields(clean(d.Name)+" "+clean(d.IP)+" "+d.MAC), "  "))
			}
			if more := p.Connected.Count - len(on); more > 0 {
				on = append(on, fmt.Sprintf("and %d more", more))
			}
		}
		if port == 0 && len(on) > 2 {
			on = append(on[:1], fmt.Sprintf("and %d more", p.Connected.Count-1))
		}
		fmt.Fprintf(w, "%d\t%s\t%s\t%s\t%s\n", p.Port.Port, clean(p.Name), modeText(v, p), linkText(p), first(on))
		for _, d := range on[min(1, len(on)):] {
			fmt.Fprintf(w, "\t\t\t\t%s\n", d)
		}
	}
	if err := w.Flush(); err != nil {
		return err
	}
	notes(v.Switch, "")
	return nil
}

func first(s []string) string {
	if len(s) == 0 {
		return ""
	}
	return s[0]
}

func modeText(v controller.View, p controller.PortStatus) string {
	text := "trunk"
	if p.Mode == desired.Access {
		text = fmt.Sprintf("access %d", p.VLAN)
		if n := v.VLANs.Find(p.VLAN); n != nil && n.Name != "" {
			text += " (" + clean(n.Name) + ")"
		}
	}
	if m := v.Config.Mirror; m != nil && m.Dest == p.Port.Port {
		text += fmt.Sprintf(", mirrors %d", m.Source)
	}
	if p.Isolated {
		text += ", isolated"
	}
	return text
}

func linkText(p controller.PortStatus) string {
	switch {
	case !p.Enabled:
		return "off"
	case !p.Up:
		return "down"
	case p.Speed >= 1000:
		return fmt.Sprintf("%gG", float64(p.Speed)/1000)
	}
	return fmt.Sprintf("%dM", p.Speed)
}

// portEdit reads the settings after "port <n>". There can be several.
func portEdit(n int, words []string) (controller.Edit, error) {
	e := controller.Edit{Port: n}
	next := func() (string, bool) {
		if len(words) == 0 {
			return "", false
		}
		w := words[0]
		words = words[1:]
		return w, true
	}
	for len(words) > 0 {
		switch w, _ := next(); w {
		case "access":
			mode := desired.Access
			e.Mode = &mode
			if len(words) > 0 {
				if vlan, err := strconv.Atoi(words[0]); err == nil {
					words = words[1:]
					// Manual is ignored for a VLAN that the router has.
					e.VLAN, e.Manual = &vlan, true
				}
			}
		case "trunk":
			mode := desired.Trunk
			e.Mode = &mode
		case "on", "off":
			on := w == "on"
			e.Enabled = &on
		case "name":
			name, ok := next()
			if !ok {
				return e, errors.New(`name missing. To remove it: name ""`)
			}
			e.Name = &name
		case "isolate":
			v, _ := next()
			if v != "on" && v != "off" {
				return e, errors.New("isolate needs on or off")
			}
			on := v == "on"
			e.Isolated = &on
		default:
			return e, fmt.Errorf("unknown port setting %q: use access [vlan], trunk, name <name>, on, off, isolate on|off", w)
		}
	}
	return e, nil
}

// stage adds one edit to those that are waiting, which the web page shows too.
func (c *session) stage(e controller.Edit) error {
	if err := c.Call("stage", fields{"mac": c.mac, "edit": e}, nil); err != nil {
		return err
	}
	return c.changes()
}

// changes lists what is waiting to be applied.
func (c *session) changes() error {
	v, err := c.view()
	if err != nil {
		return err
	}
	if v.Staged == nil {
		fmt.Println("no changes")
		return nil
	}
	printChanges(v)
	fmt.Printf("Not applied yet. To send: %s %s apply\n", app.ID, quote(v.Switch.Name))
	return nil
}

func printChanges(v controller.View) {
	for _, l := range v.Staged.Changes {
		fmt.Println(" ", clean(l.Text))
	}
	for _, l := range v.Cautions {
		if l.Port > 0 {
			fmt.Printf("  note, port %d: %s\n", l.Port, clean(l.Text))
		} else {
			fmt.Println("  note:", clean(l.Text))
		}
	}
	for _, p := range v.Staged.Config.Ports {
		if p.Manual {
			fmt.Printf("  note, port %d: VLAN %d is not on router\n", p.Port, p.VLAN)
		}
	}
}

func (c *session) apply() error {
	v, err := c.view()
	if err != nil {
		return err
	}
	if v.Staged != nil {
		printChanges(v)
	}
	err = c.Call("apply", fields{"mac": c.mac}, nil)
	var q *control.ConfirmError
	if errors.As(err, &q) {
		if err := c.ask("%s Apply?", clean(q.Text)); err != nil {
			return err
		}
		err = c.Call("apply", fields{"mac": c.mac, "confirm": true}, nil)
	}
	if err != nil {
		return err
	}
	return c.follow()
}

// follow reports how a change that is on its way ends.
func (c *session) follow() error {
	fmt.Println("sending, up to 20 s")
	for end := time.Now().Add(applyTimeout); time.Now().Before(end); time.Sleep(200 * time.Millisecond) {
		v, err := c.view()
		if err != nil {
			return err
		}
		switch s := v.Switch; s.Change {
		case controller.ChangeApplied:
			fmt.Println("applied, switch confirmed")
			for _, w := range s.Warnings {
				fmt.Println("warning:", clean(w))
			}
			return nil
		case controller.ChangeFailed, controller.ChangeDropped:
			if len(s.Warnings) > 0 {
				return errors.New(clean(s.Warnings[0]))
			}
			return fmt.Errorf("change %s", s.Change)
		}
	}
	return fmt.Errorf("sent, but switch has not confirmed yet. Check: %s %s", app.ID, quote(c.who))
}

func (c *session) importFile(path string) error {
	var b []byte
	var err error
	if path == "-" {
		b, err = io.ReadAll(io.LimitReader(stdin, 64<<10))
	} else {
		b, err = os.ReadFile(path)
	}
	if err != nil {
		return err
	}
	if !json.Valid(b) {
		return fmt.Errorf("%s is not valid JSON", path)
	}
	if err := c.StageConfig(c.mac, b); err != nil {
		return err
	}
	return c.changes()
}

func (c *session) export() error {
	v, err := c.view()
	if err != nil {
		return err
	}
	b, err := json.MarshalIndent(v.Config, "", "  ")
	if err != nil {
		return err
	}
	fmt.Println(string(b))
	return nil
}

func (c *session) snapshots() error {
	var r struct{ Snapshots []controller.SnapshotView }
	if err := c.Call("snapshots", fields{"mac": c.mac}, &r); err != nil {
		return err
	}
	if len(r.Snapshots) == 0 {
		fmt.Println("no snapshots")
		return nil
	}
	w := table()
	fmt.Fprintln(w, "NUMBER\tTAKEN\tNAME OR REASON")
	for _, s := range r.Snapshots {
		when, what := time.Unix(s.Unix, 0).Format("2 Jan 2006 15:04"), s.Name
		if what == "" {
			what = s.Reason
		}
		if s.ClockUnset {
			when += " (clock not set)"
		}
		if s.Damaged {
			when, what = "-", "damaged, cannot be restored"
		}
		fmt.Fprintf(w, "%d\t%s\t%s\n", s.Seq, when, clean(what))
	}
	return w.Flush()
}

func (c *session) adopt(args []string) error {
	s, err := c.find(args[0])
	if err != nil {
		return err
	}
	a, rest := fields{"mac": s.MAC}, args[1:]
	if n := len(rest); n >= 2 && rest[n-2] == "copy" {
		from, err := c.find(rest[n-1])
		if err != nil {
			return err
		}
		a["copy_from"], rest = from.MAC, rest[:n-2]
	}
	if len(rest) > 1 {
		return usage()
	}
	if len(rest) == 1 {
		a["name"] = rest[0]
	}
	if err := c.Call("adopt", a, nil); err != nil {
		return err
	}
	fmt.Println("adopting, takes about 30 s")
	return nil
}

func (c *session) all(what string) error {
	var set struct{ Saved controller.SavedView }
	if err := c.Call("settings", nil, &set); err != nil {
		return err
	}
	online, offline := 0, []string{}
	for _, s := range set.Saved.List {
		switch s.State {
		case "online":
			online++
		case "offline":
			offline = append(offline, clean(s.Name))
		}
	}
	text, method, title := "Saved config kept, restored on re-adoption.", "reset_all", "Factory reset"
	if what == "forget" {
		text, method, title = "Deletes saved config and snapshots. Cannot be undone.", "forget_all", "Forget"
	}
	if len(offline) > 0 {
		text += " Offline, skipped: " + strings.Join(offline, ", ") + "."
	}
	if err := c.ask("%s all switches? Factory resets %d online, dropping all ports for about 30 s. %s", title, online, text); err != nil {
		return err
	}
	if err := c.Call(method, nil, nil); err != nil {
		return err
	}
	fmt.Printf("resetting, takes about 1 min. Check: %s\n", app.ID)
	return nil
}

func (c *session) vlans() error {
	var t vlans.Table
	if err := c.Call("vlans", nil, &t); err != nil {
		return err
	}
	w := table()
	fmt.Fprintln(w, "VLAN\tNAME\tSUBNET\tUPLINK PORT")
	for _, n := range t.Networks {
		tag := "untagged"
		if n.Tagged {
			tag = "tagged"
		}
		fmt.Fprintf(w, "%d\t%s\t%s\t%s\n", n.VLAN, clean(n.Name), n.Subnet, tag)
	}
	if err := w.Flush(); err != nil {
		return err
	}
	problems(t.Problems)
	return nil
}

func (c *session) reload() error {
	changed, err := c.Reload()
	if err == nil && changed {
		fmt.Println("config file read again")
	}
	return err
}

func showLog(more []string) error {
	l := exec.Command("logread", append([]string{"-e", app.Name}, more...)...)
	l.Stdout, l.Stderr = os.Stdout, os.Stderr
	return l.Run()
}
