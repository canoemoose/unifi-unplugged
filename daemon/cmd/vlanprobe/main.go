// Command vlanprobe is a bench tool for the tagged-VLAN tests (docs/development/p2-scope.md).
// It sends a counted burst of test frames out of one network port, listens on
// another, or does both at once, and reports what arrived and with which tag.
// It needs root and changes no settings.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"math/rand/v2"
	"os"
	"os/signal"
	"syscall"
	"time"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := run(ctx, os.Args[1:], os.Stdout); err != nil && !errors.Is(err, flag.ErrHelp) {
		fmt.Fprintln(os.Stderr, "vlanprobe:", err)
		os.Exit(1)
	}
}

func run(ctx context.Context, args []string, out io.Writer) error {
	fs := flag.NewFlagSet("vlanprobe", flag.ContinueOnError)
	sendOn := fs.String("send", "", "send a burst out of this port, e.g. lan")
	listenOn := fs.String("listen", "", "listen on this port, e.g. wan")
	vlan := fs.Int("vlan", 0, "VLAN tag for the burst, 1 to 4094; 0 sends untagged")
	count := fs.Int("count", 1000, "frames in the burst, up to 10000")
	wait := fs.Duration("for", 0, "how long to listen (default 2s after a burst, 30s without one)")
	all := fs.Bool("all", false, "also list other traffic heard, by address and tag")
	if err := fs.Parse(args); err != nil {
		return err
	}
	switch {
	case fs.NArg() > 0:
		return fmt.Errorf("unexpected %q", fs.Arg(0))
	case *sendOn == "" && *listenOn == "":
		return errors.New("give -send, -listen or both (-h lists the flags)")
	case *vlan < 0 || *vlan > 4094:
		return errors.New("-vlan must be 0 to 4094")
	case *count < 1 || *count > 10000:
		return errors.New("-count must be 1 to 10000")
	case *sendOn == *listenOn:
		return errors.New("-send and -listen must be different ports")
	}
	if *wait <= 0 {
		*wait = 30 * time.Second
		if *sendOn != "" {
			*wait = 2 * time.Second
		}
	}
	tag := *vlan
	if tag == 0 {
		tag = untagged
	}

	// Both ports are opened before anything is sent, so nothing is missed.
	var from, to *port
	var err error
	if *listenOn != "" {
		if to, err = openPort(*listenOn, true); err != nil {
			return err
		}
		defer to.close()
		if !to.hasLink() {
			fmt.Fprintf(out, "note: %s has no link (cable out?), so nothing can arrive\n", *listenOn)
		}
	}
	if *sendOn != "" {
		if from, err = openPort(*sendOn, false); err != nil {
			return err
		}
		defer from.close()
		if !from.hasLink() {
			return fmt.Errorf("%s has no link, so nothing would be sent", *sendOn)
		}
	}

	sent := make(chan error, 1)
	burst := func() error {
		run := rand.Uint32()
		for i := range *count {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			if err := from.send(probe{run, uint32(i), uint32(*count), tag}.frame(from.iface.HardwareAddr)); err != nil {
				return fmt.Errorf("sending on %s after %d frames: %w", *sendOn, i, err)
			}
			time.Sleep(time.Millisecond) // gentle: at most 1000 a second
		}
		return nil
	}
	if to == nil {
		if err := burst(); err != nil {
			return err
		}
		fmt.Fprintf(out, "sent %d frames %s on %s\n", *count, tagName(tag), *sendOn)
		return nil
	}

	var end time.Time
	if from == nil {
		end = time.Now().Add(*wait)
		fmt.Fprintf(out, "listening on %s for %s\n", *listenOn, *wait)
	} else {
		go func() { sent <- burst() }()
	}
	t, buf := newTally(*all), make([]byte, 2048)
	for ctx.Err() == nil && (end.IsZero() || time.Now().Before(end)) {
		select {
		case err := <-sent:
			if err != nil {
				return err
			}
			fmt.Fprintf(out, "sent %d frames %s on %s\n", *count, tagName(tag), *sendOn)
			end = time.Now().Add(*wait)
		default:
		}
		r, ok, err := to.receive(buf)
		if err != nil {
			return fmt.Errorf("listening on %s: %w", *listenOn, err)
		}
		if ok {
			t.add(r)
		}
	}
	fmt.Fprintf(out, "heard on %s:\n%s", *listenOn, t)
	if n, err := to.drops(); err != nil {
		fmt.Fprintf(out, "warning: could not check for frames missed by this program: %v\n", err)
	} else if n > 0 {
		fmt.Fprintf(out, "warning: this program missed %d frames, so the counts are too low\n", n)
	}
	return nil
}
