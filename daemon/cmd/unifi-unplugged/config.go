package main

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"net"
	"os"
	"strconv"
	"text/tabwriter"
	"time"

	"unifi-unplugged/daemon/internal/control"
	"unifi-unplugged/daemon/internal/controller"
)

// applyTimeout covers the 30 seconds a change may wait, then three sends.
const applyTimeout = 90 * time.Second

func configCLI(c *control.Client, args []string) error {
	switch cmd, rest := args[0], args[1:]; {
	case cmd == "show" && len(rest) == 1:
		w, err := c.Config(rest[0])
		if err != nil {
			return err
		}
		if !w.Saved {
			// Not on stdout, so the output can go straight into a file.
			fmt.Fprintln(os.Stderr, "nothing has been set on this switch yet: these are the defaults")
		}
		b, err := json.MarshalIndent(w.Config, "", "  ")
		if err != nil {
			return err
		}
		fmt.Println(string(b))
		return nil
	case cmd == "apply":
		confirm, rest, err := confirmFlag("config apply", rest)
		if err != nil {
			return err
		}
		if len(rest) != 2 {
			return usage()
		}
		b, err := os.ReadFile(rest[1])
		if err != nil {
			return err
		}
		if !json.Valid(b) {
			return fmt.Errorf("%s is not valid JSON", rest[1])
		}
		notes, err := c.Apply(rest[0], b, confirm)
		return follow(c, rest[0], notes, err)
	}
	return usage()
}

func snapshotCLI(c *control.Client, args []string) error {
	switch cmd, rest := args[0], args[1:]; {
	case cmd == "list" && len(rest) == 1:
		list, err := c.Snapshots(rest[0])
		if err != nil {
			return err
		}
		w := tabwriter.NewWriter(os.Stdout, 0, 0, 2, ' ', 0)
		fmt.Fprintln(w, "NUMBER\tTAKEN\tROUTER CLOCK (MAY BE WRONG)")
		for _, s := range list {
			if s.Damaged {
				fmt.Fprintf(w, "%d\tdamaged, cannot be restored\t\n", s.Seq)
				continue
			}
			fmt.Fprintf(w, "%d\t%s\t%s\n", s.Seq, s.Reason, s.Time.Format("2 Jan 2006 15:04 UTC"))
		}
		return w.Flush()
	case cmd == "restore":
		confirm, rest, err := confirmFlag("snapshot restore", rest)
		if err != nil {
			return err
		}
		if len(rest) != 2 {
			return usage()
		}
		seq, err := strconv.Atoi(rest[1])
		if err != nil {
			return usage()
		}
		notes, err := c.Restore(rest[0], seq, confirm)
		return follow(c, rest[0], notes, err)
	}
	return usage()
}

func confirmFlag(name string, args []string) (confirm bool, rest []string, err error) {
	fs := flag.NewFlagSet(name, flag.ContinueOnError)
	fs.BoolVar(&confirm, "confirm", false, "go ahead even if it could cut off another switch")
	err = fs.Parse(args)
	return confirm, fs.Args(), err
}

// follow reports how an accepted change ends.
func follow(c *control.Client, mac string, notes []string, err error) error {
	if err != nil {
		return err
	}
	for _, n := range notes {
		fmt.Println("note:", n)
	}
	fmt.Println("waiting for the switch: this can take up to about 20 seconds")
	hw, err := net.ParseMAC(mac)
	if err != nil {
		return err
	}
	for end := time.Now().Add(applyTimeout); time.Now().Before(end); time.Sleep(200 * time.Millisecond) {
		list, err := c.Status()
		if err != nil {
			return err
		}
		for _, s := range list {
			if s.MAC != hw.String() {
				continue
			}
			switch s.Change {
			case controller.ChangeApplied:
				fmt.Println("applied: the switch has confirmed it")
				for _, w := range s.Warnings {
					fmt.Println("warning:", w)
				}
				return nil
			case controller.ChangeFailed, controller.ChangeDropped:
				if len(s.Warnings) > 0 {
					return errors.New(s.Warnings[0])
				}
				return fmt.Errorf("the change %s", s.Change)
			}
		}
	}
	return errors.New("the change was sent, but the switch has not confirmed it yet: see status")
}
