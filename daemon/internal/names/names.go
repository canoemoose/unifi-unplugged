// Package names finds what the devices on the network are called, from what the
// router already knows (spec 6.6). Nothing is sent to anyone.
package names

import (
	"net"
	"os"
	"strings"
	"unicode"
	"unicode/utf8"

	"unifi-unplugged/daemon/internal/uci"
)

// Device is one entry. Either part may be empty. The name comes from the device
// itself, so it can be anything.
type Device struct{ Name, IP string }

// Resolver reads the router's files. It is not safe for concurrent use.
type Resolver struct {
	Leases string // dnsmasq's lease file
	ARP    string // /proc/net/arp
	dhcp   uci.File
}

// New reads static leases from the dhcp settings in configDir.
func New(configDir, leases, arp string) *Resolver {
	return &Resolver{Leases: leases, ARP: arp, dhcp: uci.File{Dir: configDir, Name: "dhcp"}}
}

const maxName = 64

// clean makes a hostname fit to show.
func clean(s string) string {
	if s == "*" || !utf8.ValidString(s) {
		return ""
	}
	s = strings.Map(func(r rune) rune {
		if !unicode.IsPrint(r) {
			return -1
		}
		return r
	}, s)
	if r := []rune(s); len(r) > maxName {
		s = string(r[:maxName])
	}
	return s
}

func lines(path string) [][]string {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	var out [][]string
	for l := range strings.Lines(string(b)) {
		out = append(out, strings.Fields(l))
	}
	return out
}

// Table lists every device by MAC. A file that cannot be read is left out:
// names are only a help.
func (r *Resolver) Table() map[string]Device {
	out := map[string]Device{}
	set := func(mac, name, ip string) {
		hw, err := net.ParseMAC(mac)
		if err != nil || hw.String() == "00:00:00:00:00:00" {
			return
		}
		d := out[hw.String()]
		if name = clean(name); name != "" {
			d.Name = name
		}
		if net.ParseIP(ip) != nil {
			d.IP = ip
		}
		out[hw.String()] = d
	}
	// The best source goes last, except that an address in use beats a planned one.
	for i, f := range lines(r.ARP) {
		// address, type, flags, MAC, mask, device. Flags 0x0 means no answer.
		if i > 0 && len(f) >= 4 && f[2] != "0x0" {
			set(f[3], "", f[0])
		}
	}
	for _, f := range lines(r.Leases) {
		if len(f) >= 4 { // expiry, MAC, address, name, client
			set(f[1], f[3], f[2])
		}
	}
	all, _, _ := r.dhcp.Read()
	for _, s := range all {
		if s.Type != "host" {
			continue
		}
		for _, mac := range s.Words("mac") {
			ip := ""
			if hw, err := net.ParseMAC(mac); err == nil && out[hw.String()].IP == "" {
				ip = s.Get("ip")
			}
			set(mac, s.Get("name"), ip)
		}
	}
	return out
}
