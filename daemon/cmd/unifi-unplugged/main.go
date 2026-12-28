// Command unifi-unplugged is the controller daemon and its command line.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"text/tabwriter"
	"time"

	"unifi-unplugged/daemon/internal/app"
	"unifi-unplugged/daemon/internal/control"
	"unifi-unplugged/daemon/internal/controller"
	"unifi-unplugged/daemon/internal/fallback"
	"unifi-unplugged/daemon/internal/flexmini"
	"unifi-unplugged/daemon/internal/informdir"
	"unifi-unplugged/daemon/internal/luciproxy"
	"unifi-unplugged/daemon/internal/store"
)

func usage() error {
	return fmt.Errorf(`usage:
  %[1]s daemon [flags]            run the controller (-h lists the flags)
  %[1]s cli status                list switches
  %[1]s cli adopt <mac>           adopt a waiting switch
  %[1]s cli forget [-force] <mac> drop a switch and its key
  %[1]s cli bench ...             bench tests, if the daemon was started with -bench`, app.Name)
}

func main() {
	if err := run(os.Args[1:]); err != nil && !errors.Is(err, flag.ErrHelp) {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run(args []string) error {
	if len(args) == 0 {
		return usage()
	}
	switch args[0] {
	case "daemon":
		ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
		defer stop()
		return daemon(ctx, args[1:])
	case "cli":
		return cli(args[1:])
	}
	return usage()
}

func daemon(ctx context.Context, args []string) error {
	fs := flag.NewFlagSet("daemon", flag.ContinueOnError)
	// The default is this machine only: listening on every address would
	// include WAN (spec section 7).
	listen := fs.String("listen", "127.0.0.1:8080", "address for informs; use the router's LAN address")
	informURL := fs.String("inform-url", "http://unifi:8080/inform", "inform URL given to switches")
	stateDir := fs.String("state-dir", app.StateDir(), "folder for keys and state")
	socket := fs.String("socket", app.Socket(), "control socket")
	leases := fs.String("leases", "/tmp/dhcp.leases", "DHCP lease file for the port 22 fallback; empty turns it off")
	luci := fs.String("luci", "", "pass everything except informs on to LuCI here, e.g. http://127.0.0.1:8080; empty turns it off")
	debug := fs.Bool("debug", false, "log ignored requests too")
	bench := fs.Bool("bench", false, "allow the bench commands (raw config and commands): tests only")
	benchDir := fs.String("bench-dir", "/tmp/unplugged/informs", "with -bench, folder for decoded informs; empty turns saving off")
	if err := fs.Parse(args); err != nil {
		return err
	}

	level := slog.LevelInfo
	if *debug {
		level = slog.LevelDebug
	}
	log := slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: level}))

	// The socket comes first: it is what stops two daemons sharing one state folder.
	cl, err := control.Listen(*socket)
	if err != nil {
		return err
	}
	defer cl.Close()
	st, err := store.NewFile(*stateDir)
	if err != nil {
		return err
	}
	var onInform func(string, []byte)
	if *bench && *benchDir != "" {
		d, err := informdir.Open(*benchDir, log)
		if err != nil {
			return err
		}
		onInform = d.Save
	}
	c, err := controller.New(controller.Config{
		Store: st, InformURL: *informURL, Log: log, OnInform: onInform,
	})
	if err != nil {
		return err
	}
	var handler http.Handler = c
	if *luci != "" {
		if strings.TrimSuffix(strings.TrimPrefix(*luci, "http://"), "/") == *listen {
			return fmt.Errorf("-luci and -listen are both %s: requests would go round in circles", *listen)
		}
		if handler, err = luciproxy.Handler(c, *luci, log); err != nil {
			return err
		}
	}
	il, err := net.Listen("tcp", *listen)
	if err != nil {
		return err
	}

	if *leases != "" {
		w := &fallback.Watcher{LeaseFile: *leases, Knows: c.Knows, Log: log,
			Send: func(ctx context.Context, ip, mac string) error {
				hw, err := net.ParseMAC(mac)
				if err != nil {
					return err
				}
				ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
				defer cancel()
				_, err = flexmini.Handoff(ctx, net.JoinHostPort(ip, "22"), hw, *informURL)
				return err
			}}
		go w.Run(ctx)
	}

	timeouts := func(h http.Handler) *http.Server {
		return &http.Server{Handler: h, ReadTimeout: 30 * time.Second, WriteTimeout: 30 * time.Second, IdleTimeout: time.Minute}
	}
	inform, ctl := timeouts(handler), timeouts(control.Handler(c, *bench))
	failed := make(chan error, 2)
	go func() { failed <- inform.Serve(il) }()
	go func() { failed <- ctl.Serve(cl) }()
	log.Info("listening", "inform", il.Addr().String(), "inform_url", *informURL, "state", *stateDir)

	if *bench {
		log.Warn("bench commands are on: for tests only", "informs", *benchDir)
	}

	select {
	case err = <-failed:
	case <-ctx.Done():
		log.Info("stopping")
	}
	return errors.Join(err, shutdown(inform), shutdown(ctl))
}

// shutdown lets requests finish, then closes what is left. A connection that was
// opened but never used counts as busy for 5 seconds, so running out of time is
// normal and not a failure.
func shutdown(s *http.Server) error {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	err := s.Shutdown(ctx)
	if errors.Is(err, context.DeadlineExceeded) {
		return s.Close()
	}
	return err
}
func cli(args []string) error {
	fs := flag.NewFlagSet("cli", flag.ContinueOnError)
	socket := fs.String("socket", app.Socket(), "control socket")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() == 0 {
		return usage()
	}
	c, cmd, rest := control.NewClient(*socket), fs.Arg(0), fs.Args()[1:]
	switch {
	case cmd == "status" && len(rest) == 0:
		list, err := c.Status()
		if err != nil {
			return err
		}
		w := tabwriter.NewWriter(os.Stdout, 0, 0, 2, ' ', 0)
		fmt.Fprintln(w, "MAC\tMODEL\tFIRMWARE\tIP\tSTATE\tLAST CHECK-IN")
		for _, s := range list {
			ago := "not since start"
			if s.SecondsAgo >= 0 {
				ago = fmt.Sprintf("%ds ago", s.SecondsAgo)
			}
			if !s.Online {
				ago += " (offline)"
			}
			fmt.Fprintf(w, "%s\t%s\t%s\t%s\t%s\t%s\n", s.MAC, s.Model, s.Firmware, s.IP, s.State, ago)
		}
		return w.Flush()
	case cmd == "adopt" && len(rest) == 1:
		if err := c.Adopt(rest[0]); err != nil {
			return err
		}
		fmt.Println("adopting: it takes the switch a few check-ins, see status")
		return nil
	case cmd == "bench":
		return benchCLI(c, rest)
	case cmd == "forget":
		ff := flag.NewFlagSet("forget", flag.ContinueOnError)
		force := ff.Bool("force", false, "forget it even though it is online")
		if err := ff.Parse(rest); err != nil {
			return err
		}
		if ff.NArg() != 1 {
			return usage()
		}
		if err := c.Forget(ff.Arg(0), *force); err != nil {
			return err
		}
		fmt.Println("forgotten: factory-reset the switch before adopting it again")
		return nil
	}
	return usage()
}
