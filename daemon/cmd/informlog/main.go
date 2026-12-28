// Command informlog is a bench tool. It listens for UniFi informs, records
// every request and answers 404, which is what a real controller sends to a
// device it has not adopted. It never changes anything on the device.
package main

import (
	"encoding/binary"
	"encoding/hex"
	"errors"
	"flag"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"regexp"
	"sync"
	"syscall"
	"time"

	"oddparts.dev/unifi-emu/inform"
)

const (
	headerLen = 40
	maxBody   = 1 << 20 // a Flex Mini inform is a few KB; the router's /tmp is RAM
)

// secretField matches key-like JSON fields so an adopted switch's key can
// never reach the log. The public default key is put back by redact.
var secretField = regexp.MustCompile(`("[^"]*(?:authkey|password|passwd|secret)[^"]*"\s*:\s*")([^"]*)(")`)

func redact(b []byte) []byte {
	return secretField.ReplaceAllFunc(b, func(m []byte) []byte {
		p := secretField.FindSubmatch(m)
		if string(p[2]) == inform.DefaultKey {
			return m
		}
		return []byte(string(p[1]) + "<redacted>" + string(p[3]))
	})
}

// header is the part of a TNBU packet that is readable without a key (spec 6.1).
type header struct {
	Version, PayloadVersion, PayloadLen uint32
	MAC                                 net.HardwareAddr
	Flags                               uint16
}

func parseHeader(b []byte) (header, bool) {
	if len(b) < headerLen || string(b[:4]) != "TNBU" {
		return header{}, false
	}
	return header{
		Version:        binary.BigEndian.Uint32(b[4:8]),
		MAC:            net.HardwareAddr(b[8:14]),
		Flags:          binary.BigEndian.Uint16(b[14:16]),
		PayloadVersion: binary.BigEndian.Uint32(b[32:36]),
		PayloadLen:     binary.BigEndian.Uint32(b[36:40]),
	}, true
}

func flagNames(f uint16) string {
	s := ""
	for _, n := range []struct {
		bit  uint16
		name string
	}{{1, "encrypted"}, {2, "zlib"}, {4, "snappy"}, {8, "gcm"}} {
		if f&n.bit != 0 {
			if s != "" {
				s += "+"
			}
			s += n.name
		}
	}
	if s == "" {
		return "none"
	}
	return s
}

type recorder struct {
	dir      string
	maxFiles int
	log      *log.Logger

	mu sync.Mutex
	n  int
}

func (r *recorder) ServeHTTP(w http.ResponseWriter, req *http.Request) {
	body, err := io.ReadAll(http.MaxBytesReader(w, req.Body, maxBody))

	r.mu.Lock()
	r.n++
	n := r.n
	r.mu.Unlock()

	r.log.Printf("#%d from=%s %s %q host=%q body=%d bytes", n, req.RemoteAddr, req.Method, req.URL.String(), req.Host, len(body))
	r.log.Printf("#%d headers=%q", n, req.Header)
	if err != nil {
		r.log.Printf("#%d body read error: %v", n, err)
	}
	if len(body) > 0 {
		r.record(n, body)
	}
	w.WriteHeader(http.StatusNotFound)
}

func (r *recorder) record(n int, body []byte) {
	base := filepath.Join(r.dir, fmt.Sprintf("%d-%d", time.Now().Unix(), n))
	save := n <= r.maxFiles
	if save {
		r.save(n, base+".bin", body)
	} else {
		r.log.Printf("#%d not saved: file limit %d reached", n, r.maxFiles)
	}

	h, ok := parseHeader(body)
	if !ok {
		r.log.Printf("#%d not a TNBU packet, starts with %s", n, hex.EncodeToString(body[:min(len(body), 16)]))
		return
	}
	r.log.Printf("#%d TNBU version=%d mac=%s flags=0x%02x (%s) payload_version=%d payload_len=%d", n, h.Version, h.MAC, h.Flags, flagNames(h.Flags), h.PayloadVersion, h.PayloadLen)

	p, err := inform.Decode(body, inform.DefaultKey)
	if err != nil {
		r.log.Printf("#%d default key did not decode it: %v", n, err)
		return
	}
	r.log.Printf("#%d decoded with the default key: %s", n, redact(p.Payload))
	if save {
		r.save(n, base+".json", p.Payload)
	}
}

func (r *recorder) save(n int, path string, b []byte) {
	if err := os.WriteFile(path, b, 0o600); err != nil {
		r.log.Printf("#%d save failed: %v", n, err)
	}
}

func main() {
	addr := flag.String("listen", ":8080", "address to listen on")
	dir := flag.String("dir", "/tmp/informlog", "folder for the log and request bodies")
	maxFiles := flag.Int("max-files", 500, "stop saving bodies after this many requests")
	flag.Parse()

	// The SSH session that starts this drops when the switch resets.
	signal.Ignore(syscall.SIGHUP)

	if err := os.MkdirAll(*dir, 0o700); err != nil {
		log.Fatal(err)
	}
	f, err := os.OpenFile(filepath.Join(*dir, "informlog.log"), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		log.Fatal(err)
	}
	// File first: if stdout has gone away the log file still gets every line.
	l := log.New(io.MultiWriter(f, os.Stdout), "", log.LstdFlags|log.Lmicroseconds)

	srv := &http.Server{
		Addr:         *addr,
		Handler:      &recorder{dir: *dir, maxFiles: *maxFiles, log: l},
		ReadTimeout:  30 * time.Second,
		WriteTimeout: 30 * time.Second,
	}
	l.Printf("informlog listening on %s, saving to %s", *addr, *dir)
	if err := srv.ListenAndServe(); !errors.Is(err, http.ErrServerClosed) {
		l.Fatal(err)
	}
}
