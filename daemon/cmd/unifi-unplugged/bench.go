package main

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"strconv"
	"strings"
	"time"

	"unifi-unplugged/daemon/internal/app"
	"unifi-unplugged/daemon/internal/control"
	"unifi-unplugged/daemon/internal/controller"
)

func benchUsage() error {
	return fmt.Errorf(`usage:
  %[1]s cli bench config [flags] <mac> [key=value ...]
      send these system_cfg lines with the normal config, in place of any sent
      before; no lines means the normal config
        -undo 60s                      go back this long after sending
        -undo-line key=value           also send this line when going back (repeatable)
        -mgmt led_enabled=false        change a mgmt_cfg line (repeatable)
  %[1]s cli bench cmd <mac> set-locate       send one command
  %[1]s cli bench cmd <mac> '{"_type":...}'  the same, as raw JSON
  %[1]s cli bench interval <mac> <seconds>   check-in interval; 0 is the normal one`, app.Name)
}

// lineList is a flag that can be given more than once.
type lineList []string

func (l *lineList) String() string     { return strings.Join(*l, " ") }
func (l *lineList) Set(s string) error { *l = append(*l, s); return nil }

func benchCLI(c *control.Client, args []string) error {
	if len(args) == 0 {
		return benchUsage()
	}
	const next = "it goes out when the switch next checks in; the daemon's log shows it"
	switch cmd, rest := args[0], args[1:]; cmd {
	case "config":
		var ch controller.BenchChange
		fs := flag.NewFlagSet("bench config", flag.ContinueOnError)
		undo := fs.Duration("undo", 0, "go back this long after sending")
		fs.Var((*lineList)(&ch.UndoSystem), "undo-line", "line to send when going back (repeatable)")
		fs.Var((*lineList)(&ch.Mgmt), "mgmt", "mgmt_cfg line (repeatable)")
		if err := fs.Parse(rest); err != nil {
			return err
		}
		if fs.NArg() == 0 {
			return benchUsage()
		}
		if *undo != 0 && *undo < time.Second {
			return errors.New("-undo must be at least 1s")
		}
		ch.System, ch.UndoSeconds = fs.Args()[1:], int(undo.Seconds())
		leftOut, err := c.BenchConfig(fs.Arg(0), ch)
		if err != nil {
			return err
		}
		fmt.Println("config accepted:", next)
		for _, l := range leftOut {
			fmt.Printf("careful: the undo only leaves out %q, which may not reset it; -undo-line sets it to something\n", l)
		}
		return nil
	case "cmd":
		if len(rest) != 2 {
			return benchUsage()
		}
		raw, err := benchCommand(rest[1])
		if err != nil {
			return err
		}
		if err := c.BenchCommand(rest[0], raw); err != nil {
			return err
		}
		fmt.Println("command accepted:", next)
		return nil
	case "interval":
		if len(rest) != 2 {
			return benchUsage()
		}
		n, err := strconv.Atoi(rest[1])
		if err != nil {
			return benchUsage()
		}
		if err := c.BenchInterval(rest[0], n); err != nil {
			return err
		}
		fmt.Println("interval accepted:", next)
		return nil
	}
	return benchUsage()
}

// benchCommand turns a command name into the reply that carries it.
func benchCommand(s string) (json.RawMessage, error) {
	if strings.HasPrefix(strings.TrimSpace(s), "{") {
		if !json.Valid([]byte(s)) {
			return nil, errors.New("that is not valid JSON")
		}
		return json.RawMessage(s), nil
	}
	m := map[string]string{"_type": "cmd", "cmd": s}
	if s == "reboot" {
		m = map[string]string{"_type": "reboot", "reboot_type": "soft"} // spec 6.4
	}
	return json.Marshal(m)
}
