// Command unifi-unplugged is the controller daemon and its command line. The
// package installs it under a second, shorter name for people to type.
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
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"syscall"
	"time"

	"unifi-unplugged/daemon/internal/app"
	"unifi-unplugged/daemon/internal/clock"
	"unifi-unplugged/daemon/internal/control"
	"unifi-unplugged/daemon/internal/controller"
	"unifi-unplugged/daemon/internal/desired"
	"unifi-unplugged/daemon/internal/fallback"
	"unifi-unplugged/daemon/internal/firmware"
	"unifi-unplugged/daemon/internal/flexmini"
	"unifi-unplugged/daemon/internal/informdir"
	"unifi-unplugged/daemon/internal/luciproxy"
	"unifi-unplugged/daemon/internal/names"
	"unifi-unplugged/daemon/internal/snapshot"
	"unifi-unplugged/daemon/internal/store"
	"unifi-unplugged/daemon/internal/vlans"
)

func main() {
	do := run
	if filepath.Base(os.Args[0]) == app.ID && !slices.Equal(os.Args[1:], []string{"version"}) {
		do = cli // so that a switch can have any name
	}
	if err := do(os.Args[1:]); err != nil && !errors.Is(err, flag.ErrHelp) {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run(args []string) error {
	if len(args) == 0 {
		return cli(nil)
	}
	switch args[0] {
	case "daemon":
		ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
		defer stop()
		return daemon(ctx, args[1:])
	case "rpc":
		return rpc(args[1:], os.Stdin, os.Stdout)
	case "version":
		fmt.Println(app.Version)
		return nil
	}
	return cli(args)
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
	images := firmware.New(*stateDir, log)
	c, err := controller.New(controller.Config{
		Store: st, Desired: settings, Snapshots: snapshot.NewFile(*stateDir),
		InformURL: *informURL, RouterMAC: router, Log: log, OnInform: onInform,
		VLANs: vlans.NewReader(*configDir, *iface, *uplink), Names: names.New(*configDir, *leases, *arp),
		Clock: clock.New(*clockFile), RTC: clock.HasRTC(), RouterName: host, LogLevel: level, GL: notGL == nil,
		Setup:    controller.Setup{Interface: *iface, Listen: *listen},
		Firmware: images,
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
	handler = withFirmware(withHealth(handler, c), c)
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
		return &http.Server{Handler: h, MaxHeaderBytes: 16 << 10, ReadTimeout: 30 * time.Second, WriteTimeout: 30 * time.Second, IdleTimeout: time.Minute}
	}
	inform, ctl := timeouts(handler), timeouts(control.Handler(c, *bench))
	failed := make(chan error, 2)
	go func() { failed <- inform.Serve(limitConns(il, maxConns)) }()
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

// maxConns is far more than a kit of switches and a few browsers on LuCI need.
const maxConns = 100

// limitConns makes further connections wait while there are n, which bounds the
// memory that they can use.
func limitConns(l net.Listener, n int) net.Listener {
	return &limited{l, make(chan struct{}, n)}
}

type limited struct {
	net.Listener
	slots chan struct{}
}

func (l *limited) Accept() (net.Conn, error) {
	c, err := l.Listener.Accept()
	if err != nil {
		return nil, err
	}
	l.slots <- struct{}{}
	return &limitedConn{Conn: c, free: sync.OnceFunc(func() { <-l.slots })}, nil
}

type limitedConn struct {
	net.Conn
	free func()
}

func (c *limitedConn) Close() error {
	defer c.free()
	return c.Conn.Close()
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

// withFirmware gives a switch that is being upgraded its file, on the port that
// it already knows.
func withFirmware(next http.Handler, c *controller.Controller) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !c.ServeFirmware(w, r) {
			next.ServeHTTP(w, r)
		}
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
