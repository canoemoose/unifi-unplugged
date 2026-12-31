// Command fakeswitch acts as one or more Flex Minis for a daemon on the bench,
// for trying a kit of several switches when there is only one. It is not in the
// package.
//
//	fakeswitch -url http://192.168.8.1:8080/inform -n 5
//
// The switches start in factory state and wait to be adopted. Their keys are
// only kept until it stops.
package main

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"strings"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"unifi-unplugged/daemon/internal/flexminitest"
)

// bench stands in for a test: a fake switch reports what is wrong through it.
type bench struct {
	testing.TB
	mac string
}

func (b bench) Error(a ...any)            { log.Print(b.mac, ": ", fmt.Sprint(a...)) }
func (b bench) Errorf(f string, a ...any) { log.Print(b.mac, ": ", fmt.Sprintf(f, a...)) }
func (b bench) Fatal(a ...any)            { log.Fatal(b.mac, ": ", fmt.Sprint(a...)) }

func main() {
	address := flag.String("url", "", "inform URL of the daemon")
	n := flag.Int("n", 1, "how many switches, up to 50")
	group := flag.Int("group", 0, "0 to 255: a number for this set, so that two sets have different MACs")
	devices := flag.Int("devices", 4, "devices on each of ports 2 to 4, up to 200")
	chain := flag.Bool("chain", false, "plug each switch into port 5 of the one before, not all into the router; a wrong setting there cuts off those behind it")
	every := flag.Duration("every", 10*time.Second, "time between check-ins")
	version := flag.String("firmware", "2.1.6.762", "firmware version they start with")
	image := flag.String("image", "", "write a made-up firmware file for a version such as 2.9.2.952 to standard output, and stop")
	flag.Parse()
	if *image != "" {
		if strings.Count(*image, ".") != 3 {
			log.Fatal("a version has four numbers, such as 2.9.2.952")
		}
		os.Stdout.Write(flexminitest.Image(*image))
		return
	}
	if *address == "" || *n < 1 || *n > 50 || *group < 0 || *group > 255 || *devices < 0 || *devices > 200 || *every < time.Second || flag.NArg() > 0 {
		flag.Usage()
		os.Exit(2)
	}
	all := fleet(*n, *group, *devices, *chain)
	for _, f := range all {
		f.Fetch = fetcher(*address)
	}
	away := make([]atomic.Bool, len(all))
	for i, f := range all {
		f.Version = *version
		fmt.Println(f.MAC)
		go func() {
			time.Sleep(*every * time.Duration(i) / time.Duration(*n)) // not all at once
			for start := time.Now(); ; time.Sleep(*every) {
				f.Uptime = int(time.Since(start).Seconds())
				if *chain && !reaches(all[:i], away[:i]) {
					continue
				}
				if _, reply := f.Post(*address); reply == "setdefault" || reply == "upgrade" || reply == "reboot" {
					// It takes this long to start again, and passes nothing on.
					away[i].Store(true)
					if reply == "upgrade" {
						fetchAgain(f)
					}
					time.Sleep(startTime[reply])
					away[i].Store(false)
					start = time.Now()
				}
			}
		}()
	}
	stop := make(chan os.Signal, 1)
	signal.Notify(stop, os.Interrupt, syscall.SIGTERM)
	<-stop
}

// fetcher gets the file of an upgrade from the daemon's address: the name that
// switches are given only works behind the router.
func fetcher(inform string) func(string) ([]byte, error) {
	// A new connection each time: on GL firmware an old one can lead to LuCI, if
	// it was made while the daemon was stopped.
	client := &http.Client{Transport: &http.Transport{DisableKeepAlives: true}}
	return func(address string) ([]byte, error) {
		file, err := url.Parse(address)
		if err != nil {
			return nil, err
		}
		daemon, err := url.Parse(inform)
		if err != nil {
			return nil, err
		}
		file.Host = daemon.Host
		resp, err := client.Get(file.String())
		if err != nil {
			return nil, err
		}
		defer resp.Body.Close()
		b, err := io.ReadAll(resp.Body)
		if err == nil && resp.StatusCode != http.StatusOK {
			err = errors.New(resp.Status)
		}
		log.Printf("fetched %s: %d bytes, %v", file, len(b), err)
		return b, err
	}
}

// fetchAgain is the loader, which gets the file for itself about 7 seconds after
// the running firmware did (seen on 30 Dec 2026). That it keeps trying is a guess.
func fetchAgain(f *flexminitest.Switch) {
	var command struct{ URL string }
	json.Unmarshal([]byte(f.Reply), &command)
	for {
		time.Sleep(7 * time.Second)
		if _, err := f.Fetch(command.URL); err == nil {
			return
		}
	}
}

// reaches reports whether the links through these switches of a chain, the first
// at the router, all work: each must be running, with its port 5 on and passing
// untagged traffic.
func reaches(before []*flexminitest.Switch, away []atomic.Bool) bool {
	for i, f := range before {
		if p := f.Port(5); away[i].Load() || p.Off || p.MirrorOf != 0 || p.PVID > 1 {
			return false
		}
	}
	return true
}

// fleet makes the switches. The MACs are of the kind anyone may use.
func fleet(n, group, devices int, chain bool) []*flexminitest.Switch {
	mac := func(kind, i, j int) string {
		return net.HardwareAddr{2, 0, byte(kind), byte(group), byte(i), byte(j)}.String()
	}
	var all []*flexminitest.Switch
	for i := range n {
		f := flexminitest.New(bench{mac: mac(0, i, 0)}, mac(0, i, 0))
		f.Neighbours = map[int][]string{}
		for port := 2; port <= 4; port++ {
			for j := range devices {
				f.Neighbours[port] = append(f.Neighbours[port], mac(port, i, j))
			}
		}
		if chain {
			// A switch sees everything beyond a port, so all those further on.
			for j := i + 1; j < n; j++ {
				f.Neighbours[5] = append(f.Neighbours[5], mac(0, j, 0))
			}
			for j := range i {
				f.Neighbours[1] = append(f.Neighbours[1], mac(0, j, 0))
			}
		}
		all = append(all, f)
	}
	return all
}

// startTime is how long each command keeps a switch away, about as on a real one.
var startTime = map[string]time.Duration{"reboot": 15 * time.Second, "setdefault": 25 * time.Second, "upgrade": 25 * time.Second}
