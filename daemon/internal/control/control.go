// Package control is how the CLI talks to the running daemon: JSON over HTTP
// on a unix socket that only root can open.
package control

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"strings"
	"time"

	"unifi-unplugged/daemon/internal/controller"
	"unifi-unplugged/daemon/internal/desired"
)

type request struct {
	MAC     string          `json:"mac"`
	Command json.RawMessage `json:"command,omitempty"`
	Seconds int             `json:"seconds,omitempty"`
}

type stageRequest struct {
	MAC    string          `json:"mac"`
	Config json.RawMessage `json:"config"`
}

type benchRequest struct {
	MAC    string                 `json:"mac"`
	Change controller.BenchChange `json:"change"`
}

// Handler serves the control methods. The bench ones are only there if bench
// is set.
func Handler(c *controller.Controller, bench bool) http.Handler {
	m := http.NewServeMux()
	answer := func(w http.ResponseWriter, v any, err error) {
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(v)
	}
	m.HandleFunc("GET /status", func(w http.ResponseWriter, _ *http.Request) { answer(w, c.Status(), nil) })
	// Taking a whole config is only for the command line.
	m.HandleFunc("POST /config/stage", func(w http.ResponseWriter, r *http.Request) {
		var q stageRequest
		err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10)).Decode(&q)
		var cfg desired.Config
		if err == nil {
			cfg, err = desired.Parse(q.Config)
		}
		if err == nil {
			err = c.StageConfig(q.MAC, cfg)
		}
		answer(w, nil, err)
	})
	action := func(do func(request) error) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			var q request
			err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&q)
			if err == nil {
				err = do(q)
			}
			if err != nil {
				http.Error(w, err.Error(), http.StatusBadRequest)
			}
		}
	}
	m.HandleFunc("POST /reload", func(w http.ResponseWriter, _ *http.Request) {
		changed, err := c.Reload()
		answer(w, changed, err)
	})
	m.HandleFunc("POST /rpc/{method}", serveRPC(c))
	if bench {
		m.HandleFunc("POST /bench/config", func(w http.ResponseWriter, r *http.Request) {
			var q benchRequest
			err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10)).Decode(&q)
			var leftOut []string
			if err == nil {
				leftOut, err = c.BenchConfig(q.MAC, q.Change)
			}
			answer(w, leftOut, err)
		})
		m.HandleFunc("POST /bench/cmd", action(func(q request) error { return c.BenchCommand(q.MAC, q.Command) }))
		m.HandleFunc("POST /bench/interval", action(func(q request) error { return c.BenchInterval(q.MAC, q.Seconds) }))
	}
	return m
}

// ErrInUse means another daemon has the socket.
var ErrInUse = errors.New("another daemon is already using it")

// Listen opens the socket, replacing one left behind by a crash but not one a
// running daemon still answers.
func Listen(path string) (net.Listener, error) {
	if c, err := net.DialTimeout("unix", path, time.Second); err == nil {
		c.Close()
		return nil, fmt.Errorf("%s: %w", path, ErrInUse)
	}
	if i, err := os.Lstat(path); err == nil {
		if i.Mode()&os.ModeSocket == 0 {
			return nil, fmt.Errorf("%s exists and is not a socket", path)
		}
		if err := os.Remove(path); err != nil {
			return nil, err
		}
	}
	l, err := net.Listen("unix", path)
	if err != nil {
		return nil, err
	}
	if err := os.Chmod(path, 0o600); err != nil {
		l.Close()
		return nil, err
	}
	return l, nil
}

// Client calls a running daemon.
type Client struct{ http http.Client }

// NewClient returns a client for the socket at path.
func NewClient(path string) *Client {
	return &Client{http.Client{Timeout: 10 * time.Second, Transport: &http.Transport{
		DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			return new(net.Dialer).DialContext(ctx, "unix", path)
		},
	}}}
}

func (c *Client) do(method, path string, in, out any) error {
	var body io.Reader
	if in != nil {
		b, err := json.Marshal(in)
		if err != nil {
			return err
		}
		body = bytes.NewReader(b)
	}
	r, err := http.NewRequest(method, "http://daemon"+path, body)
	if err != nil {
		return err
	}
	resp, err := c.http.Do(r)
	if err != nil {
		return fmt.Errorf("controller not responding: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusNotFound && strings.HasPrefix(path, "/bench/") {
		return errors.New("bench commands need the daemon to be started with -bench")
	}
	if resp.StatusCode != http.StatusOK {
		b, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		return errors.New(strings.TrimSpace(string(b)))
	}
	if out == nil {
		return nil
	}
	return json.NewDecoder(resp.Body).Decode(out)
}

// Status lists the known switches.
func (c *Client) Status() (s []controller.Status, err error) {
	return s, c.do(http.MethodGet, "/status", nil, &s)
}

// ConfirmError is a question: asking again with confirm set will do it.
type ConfirmError struct{ Text string }

func (e *ConfirmError) Error() string { return e.Text }

// Call runs one of Methods, as the pages do. out may be nil.
func (c *Client) Call(method string, args map[string]any, out any) error {
	in, err := json.Marshal(args)
	if err != nil {
		return err
	}
	b := c.RPC(method, in)
	var p problem
	if err := json.Unmarshal(b, &p); err != nil {
		return err
	}
	switch {
	case p.Confirm:
		return &ConfirmError{p.Error}
	case p.Error != "":
		return errors.New(p.Error)
	case out == nil:
		return nil
	}
	return json.Unmarshal(b, out)
}

// Adopt adopts a waiting switch.
func (c *Client) Adopt(mac string) error {
	return c.Call("adopt", map[string]any{"mac": mac}, nil)
}

// StageConfig puts a whole config, as JSON, where edits wait to be applied.
func (c *Client) StageConfig(mac string, config []byte) error {
	return c.do(http.MethodPost, "/config/stage", stageRequest{mac, config}, nil)
}

// Reload makes the daemon read the settings file again if it was edited.
func (c *Client) Reload() (changed bool, err error) {
	err = c.do(http.MethodPost, "/reload", nil, &changed)
	return changed, err
}

// BenchConfig sends a trial config. It returns the lines an undo leaves out.
func (c *Client) BenchConfig(mac string, ch controller.BenchChange) (leftOut []string, err error) {
	err = c.do(http.MethodPost, "/bench/config", benchRequest{mac, ch}, &leftOut)
	return leftOut, err
}

// BenchCommand sends one raw reply.
func (c *Client) BenchCommand(mac string, command json.RawMessage) error {
	return c.do(http.MethodPost, "/bench/cmd", request{MAC: mac, Command: command}, nil)
}

// BenchInterval sets the check-in interval.
func (c *Client) BenchInterval(mac string, seconds int) error {
	return c.do(http.MethodPost, "/bench/interval", request{MAC: mac, Seconds: seconds}, nil)
}
