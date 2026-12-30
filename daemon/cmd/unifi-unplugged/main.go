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
	"unifi-unplugged/daemon/internal/clock"
	"unifi-unplugged/daemon/internal/control"
	"unifi-unplugged/daemon/internal/controller"
	"unifi-unplugged/daemon/internal/desired"
	"unifi-unplugged/daemon/internal/fallback"
	"unifi-unplugged/daemon/internal/flexmini"
	"unifi-unplugged/daemon/internal/informdir"
	"unifi-unplugged/daemon/internal/luciproxy"
	"unifi-unplugged/daemon/internal/names"
	"unifi-unplugged/daemon/internal/snapshot"
	"unifi-unplugged/daemon/internal/store"
	"unifi-unplugged/daemon/internal/vlans"
)

func usage() error {
	return fmt.Errorf(`usage:
  %[1]s daemon [flags]            run the controller (-h lists the flags)
  %[1]s cli status                list switches
  %[1]s cli adopt <mac>           adopt a waiting switch
  %[1]s cli forget [-force] <mac> drop a switch: its key, settings and snapshots
  %[1]s cli config show <mac>     print its settings, to edit and apply
  %[1]s cli config apply [-confirm] <mac> <file.json>
  %[1]s cli snapshot list <mac>   list its earlier settings
  %[1]s cli snapshot restore [-confirm] <mac> <number>
  %[1]s cli locate <mac> on|off   flash its light, for up to 2 minutes
  %[1]s cli reload                read the settings file again after editing it
  %[1]s cli bench ...             bench tests, if the daemon was started with -bench
  %[1]s rpc list|call <method>    for rpcd, which the web pages go through
  %[1]s version`, app.Name)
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
	case "rpc":
		return rpc(args[1:], os.Stdin, os.Stdout)
	case "version":
		fmt.Println(app.Version)
		return nil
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
	configDir := fs.String("config-dir", "/etc/config", "folder of the settings file, "+app.ID)
	iface := fs.String("interface", "lan", "OpenWrt network the switches are on")
	uplink := fs.String("uplink-device", "", "router port the switches are on, if that network has several with different VLANs")
	arp := fs.String("arp", "/proc/net/arp", "neighbour table, for the addresses of devices")
	clockFile := fs.String("clock-file", "/var/run/"+app.Name+".clock", "where to remember that the clock was set; must be in RAM")
	socket := fs.String("socket", app.Socket(), "control socket")
	wait := fs.Duration("wait", 0, "how long to wait for an earlier daemon to finish stopping")
	leases := fs.String("leases", "/tmp/dhcp.leases", "DHCP lease file for the port 22 fallback; empty turns it off")
	luci := fs.String("luci", "", "pass everything except informs on to LuCI here, e.g. http://127.0.0.1:8080; empty turns it off")
	logLevel := fs.String("log-level", "info", "debug, info, warn or error; debug logs ignored requests too")
	syslog := fs.Bool("syslog", false, "log to standard output without times, for procd to pass to syslog")
	bench := fs.Bool("bench", false, "allow the bench commands (raw config and commands): tests only")
	benchDir := fs.String("bench-dir", "/tmp/unplugged/informs", "with -bench, folder for decoded informs; empty turns saving off")
	if err := fs.Parse(args); err != nil {
		return err
	}

	level := &slog.LevelVar{}
	log := newLog(*logLevel, *syslog, level)

	// The socket comes first: it is what stops two daemons sharing one state folder.
	cl, err := control.Listen(*socket)
	for end := time.Now().Add(*wait); errors.Is(err, control.ErrInUse) && time.Now().Before(end) && ctx.Err() == nil; {
		time.Sleep(100 * time.Millisecond)
		cl, err = control.Listen(*socket)
	}
	if err != nil {
		return err
	}
	defer cl.Close()
	st, err := store.NewFile(*stateDir)
	if err != nil {
		return err
	}
	settings, err := desired.NewUCI(*configDir, app.ID)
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
	router := routerMAC(*listen)
	if router == "" {
		log.Warn("the router's MAC is not known, so the switches must say which port leads to it", "listen", *listen)
	}
	host, _ := os.Hostname()
	_, notGL := os.Stat("/etc/glversion")
	c, err := controller.New(controller.Config{
		Store: st, Desired: settings, Snapshots: snapshot.NewFile(*stateDir),
		InformURL: *informURL, RouterMAC: router, Log: log, OnInform: onInform,
		VLANs: vlans.NewReader(*configDir, *iface, *uplink), Names: names.New(*configDir, *leases, *arp),
		Clock: clock.New(*clockFile), RTC: clock.HasRTC(), RouterName: host, LogLevel: level, GL: notGL == nil,
		Setup: controller.Setup{Interface: *iface, Listen: *listen},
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
	handler = withHealth(handler, c)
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
	log.Info("listening", "version", app.Version, "inform", il.Addr().String(), "inform_url", *informURL, "state", *stateDir)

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

// newLog makes the logger. A level that is not known, perhaps a slip in the
// settings file, must not keep the daemon from starting.
func newLog(level string, syslog bool, l *slog.LevelVar) *slog.Logger {
	err := l.UnmarshalText([]byte(level))
	o, out := &slog.HandlerOptions{Level: l}, os.Stderr
	if syslog {
		// procd marks everything on standard error as an error. logd adds the time.
		out = os.Stdout
		o.ReplaceAttr = func(groups []string, a slog.Attr) slog.Attr {
			if a.Key == slog.TimeKey && len(groups) == 0 {
				return slog.Attr{}
			}
			return a
		}
	}
	log := slog.New(slog.NewTextHandler(out, o))
	if err != nil {
		log.Warn("the log level is not debug, info, warn or error: using info", "level", level)
	}
	return log
}

// withHealth answers the watchdog on the port the switches use, so that it
// tests the same path they take. A stuck controller means no answer.
func withHealth(next http.Handler, c *controller.Controller) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != app.HealthPath() {
			next.ServeHTTP(w, r)
			return
		}
		c.Healthy()
		fmt.Fprintln(w, "ok")
	})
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

// routerMAC is the hardware address behind the listening address, which is how
// a switch sees the router. It is empty if there is none, as on loopback.
func routerMAC(listen string) string {
	host, _, err := net.SplitHostPort(listen)
	ip := net.ParseIP(host)
	if err != nil || ip == nil {
		return ""
	}
	list, err := net.Interfaces()
	if err != nil {
		return ""
	}
	for _, i := range list {
		addrs, _ := i.Addrs()
		for _, a := range addrs {
			if n, ok := a.(*net.IPNet); ok && n.IP.Equal(ip) && len(i.HardwareAddr) == 6 {
				return i.HardwareAddr.String()
			}
		}
	}
	return ""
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
		fmt.Fprintln(w, "MAC\tNAME\tMODEL\tFIRMWARE\tIP\tSTATE\tLAST CHECK-IN")
		for _, s := range list {
			ago := "not since start"
			if s.SecondsAgo >= 0 {
				ago = fmt.Sprintf("%ds ago", s.SecondsAgo)
			}
			if !s.Online {
				ago += " (offline)"
			}
			fmt.Fprintf(w, "%s\t%s\t%s\t%s\t%s\t%s\t%s\n", s.MAC, s.Name, s.Model, s.Firmware, s.IP, s.State, ago)
		}
		if err := w.Flush(); err != nil {
			return err
		}
		for _, s := range list {
			if s.Locating {
				fmt.Printf("%s: locating\n", s.MAC)
			}
			for _, m := range s.Warnings {
				fmt.Printf("%s: %s\n", s.MAC, m)
			}
		}
		return nil
	case cmd == "adopt" && len(rest) == 1:
		if err := c.Adopt(rest[0]); err != nil {
			return err
		}
		fmt.Println("adopting: it takes the switch a few check-ins, see status")
		return nil
	case cmd == "config" && len(rest) > 0:
		return configCLI(c, rest)
	case cmd == "snapshot" && len(rest) > 0:
		return snapshotCLI(c, rest)
	case cmd == "locate" && len(rest) == 2 && (rest[1] == "on" || rest[1] == "off"):
		if err := c.Locate(rest[0], rest[1] == "on"); err != nil {
			return err
		}
		fmt.Printf("locate %s: it takes up to about 10 seconds to reach the switch\n", rest[1])
		return nil
	case cmd == "reload" && len(rest) == 0:
		changed, err := c.Reload()
		if err != nil {
			return err
		}
		if changed {
			fmt.Println("the settings were read again: edits go out as switches check in, and status shows any problem")
		} else {
			fmt.Println("the settings have not been edited")
		}
		return nil
	case cmd == "bench":
		return benchCLI(c, rest)
	case cmd == "forget":
		ff := flag.NewFlagSet("forget", flag.ContinueOnError)
		force := ff.Bool("force", false, "forget it even though it is offline, so cannot be reset")
		if err := ff.Parse(rest); err != nil {
			return err
		}
		if ff.NArg() != 1 {
			return usage()
		}
		if err := c.Forget(ff.Arg(0), *force); err != nil {
			return err
		}
		fmt.Println("forgetting: a switch that is online is reset first, see status")
		return nil
	}
	return usage()
}
