// Command handoff tells one factory Flex Mini which inform URL to use, over
// its TLS channel on port 22 (Path B, spec 6.2). It changes the inform URL
// stored on the switch; a factory reset undoes that.
package main

import (
	"context"
	"flag"
	"fmt"
	"log"
	"net"
	"net/url"
	"time"

	"unifi-unplugged/daemon/internal/flexmini"
)

func main() {
	ip := flag.String("ip", "", "the switch's IP address")
	macText := flag.String("mac", "", "the switch's MAC address")
	informURL := flag.String("url", "", "inform URL to give it, e.g. http://192.168.8.1:8080/inform")
	flag.Parse()

	mac, err := net.ParseMAC(*macText)
	if err != nil {
		log.Fatalf("-mac: %v", err)
	}
	if net.ParseIP(*ip) == nil {
		log.Fatalf("-ip: %q is not an IP address", *ip)
	}
	if u, err := url.Parse(*informURL); err != nil || u.Scheme != "http" || u.Host == "" {
		log.Fatalf("-url: %q is not an http URL", *informURL)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	reply, err := flexmini.Handoff(ctx, net.JoinHostPort(*ip, "22"), mac, *informURL)
	if err != nil {
		log.Fatal(err)
	}
	fmt.Printf("sent; reply was %d bytes: %q\n", len(reply), reply)
}
