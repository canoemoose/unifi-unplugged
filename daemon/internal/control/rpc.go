package control

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"time"

	"unifi-unplugged/daemon/internal/app"
	"unifi-unplugged/daemon/internal/controller"
	"unifi-unplugged/daemon/internal/firmware"
)

// Method is one thing the web pages can ask for, through rpcd.
type Method struct {
	// Args gives rpcd each argument's type, by example.
	Args map[string]any
	// Writes means it changes something. The access list in openwrt/ must agree.
	Writes bool
	call   func(c *controller.Controller, a rpcArgs) (any, error)
}

// rpcArgs are the arguments of every method. rpcd adds some of its own, such as
// the session, so unknown ones are ignored; an edit is still read strictly.
type rpcArgs struct {
	MAC      string          `json:"mac"`
	Name     string          `json:"name"`
	CopyFrom string          `json:"copy_from"`
	Edit     json.RawMessage `json:"edit"`
	Seq      int             `json:"seq"`
	Confirm  bool            `json:"confirm"`
	Force    bool            `json:"force"`
	On       bool            `json:"on"`
	Time     int64           `json:"time"`
	Level    string          `json:"level"`
	Model    string          `json:"model"`
	Version  string          `json:"version"`
	Offset   int             `json:"offset"`
	Data     string          `json:"data"`
	Last     bool            `json:"last"`
}

// done answers a command that worked. It must not be empty: GL's Lua turns an
// empty reply into a list, and LuCI's web server leaves it out.
type done struct {
	OK bool `json:"ok"`
}

func act(do func(c *controller.Controller, a rpcArgs) error) func(*controller.Controller, rpcArgs) (any, error) {
	return func(c *controller.Controller, a rpcArgs) (any, error) { return done{true}, do(c, a) }
}

// Methods is everything the pages can do. Bench tests are not among them.
var Methods = map[string]Method{
	"status": {call: func(c *controller.Controller, _ rpcArgs) (any, error) {
		return struct {
			Version string `json:"version"`
			controller.Overview
		}{app.Version, c.Overview()}, nil
	}},
	"switch": {Args: map[string]any{"mac": ""}, call: func(c *controller.Controller, a rpcArgs) (any, error) {
		v, err := c.View(a.MAC)
		return struct {
			Version string `json:"version"`
			controller.View
		}{app.Version, v}, err
	}},
	"vlans": {call: func(c *controller.Controller, _ rpcArgs) (any, error) { return c.VLANs(), nil }},
	"settings": {call: func(c *controller.Controller, _ rpcArgs) (any, error) {
		return struct {
			Version string `json:"version"`
			controller.SettingsView
		}{app.Version, c.Settings()}, nil
	}},
	"snapshots": {Args: map[string]any{"mac": ""}, call: func(c *controller.Controller, a rpcArgs) (any, error) {
		s, err := c.SnapshotViews(a.MAC)
		return map[string]any{"snapshots": s}, err
	}},
	"firmware": {call: func(c *controller.Controller, _ rpcArgs) (any, error) {
		v, err := c.FirmwareView()
		return struct {
			Version string `json:"version"`
			firmware.View
		}{app.Version, v}, err
	}},

	"stage": {Args: map[string]any{"mac": "", "edit": map[string]any{}}, Writes: true, call: act(func(c *controller.Controller, a rpcArgs) error {
		var e controller.Edit
		d := json.NewDecoder(bytes.NewReader(a.Edit))
		d.DisallowUnknownFields() // a misspelt setting must not be dropped quietly
		if err := d.Decode(&e); err != nil {
			return fmt.Errorf("cannot read the edit: %w", err)
		}
		return c.Stage(a.MAC, e)
	})},
	"discard": {Args: map[string]any{"mac": ""}, Writes: true, call: act(func(c *controller.Controller, a rpcArgs) error { return c.Discard(a.MAC) })},
	"apply": {Args: map[string]any{"mac": "", "confirm": false}, Writes: true, call: act(func(c *controller.Controller, a rpcArgs) error {
		return c.ApplyStaged(a.MAC, a.Confirm)
	})},
	"revert": {Args: map[string]any{"mac": ""}, Writes: true, call: act(func(c *controller.Controller, a rpcArgs) error { return c.Revert(a.MAC) })},
	"restore": {Args: map[string]any{"mac": "", "seq": 0}, Writes: true, call: act(func(c *controller.Controller, a rpcArgs) error {
		return c.StageSnapshot(a.MAC, a.Seq)
	})},
	"adopt": {Args: map[string]any{"mac": "", "name": "", "copy_from": ""}, Writes: true, call: act(func(c *controller.Controller, a rpcArgs) error {
		return c.AdoptAs(a.MAC, a.Name, a.CopyFrom)
	})},
	"forget": {Args: map[string]any{"mac": "", "force": false}, Writes: true, call: act(func(c *controller.Controller, a rpcArgs) error {
		return c.Forget(a.MAC, a.Force)
	})},
	"rename":          {Args: map[string]any{"mac": "", "name": ""}, Writes: true, call: act(func(c *controller.Controller, a rpcArgs) error { return c.Rename(a.MAC, a.Name) })},
	"led":             {Args: map[string]any{"mac": "", "on": false}, Writes: true, call: act(func(c *controller.Controller, a rpcArgs) error { return c.SetLED(a.MAC, a.On) })},
	"locate":          {Args: map[string]any{"mac": "", "on": false}, Writes: true, call: act(func(c *controller.Controller, a rpcArgs) error { return c.Locate(a.MAC, a.On) })},
	"reboot":          {Args: map[string]any{"mac": ""}, Writes: true, call: act(func(c *controller.Controller, a rpcArgs) error { return c.Reboot(a.MAC) })},
	"factory_reset":   {Args: map[string]any{"mac": ""}, Writes: true, call: act(func(c *controller.Controller, a rpcArgs) error { return c.FactoryReset(a.MAC) })},
	"reset_all":       {Writes: true, call: act(func(c *controller.Controller, _ rpcArgs) error { return c.ResetAll(false) })},
	"forget_all":      {Writes: true, call: act(func(c *controller.Controller, _ rpcArgs) error { return c.ResetAll(true) })},
	"snapshot_save":   {Args: map[string]any{"mac": "", "name": ""}, Writes: true, call: act(func(c *controller.Controller, a rpcArgs) error { return c.SaveSnapshot(a.MAC, a.Name) })},
	"snapshot_delete": {Args: map[string]any{"mac": "", "seq": 0}, Writes: true, call: act(func(c *controller.Controller, a rpcArgs) error { return c.RemoveSnapshot(a.MAC, a.Seq) })},
	"upgrade":         {Args: map[string]any{"mac": "", "version": ""}, Writes: true, call: act(func(c *controller.Controller, a rpcArgs) error { return c.Upgrade(a.MAC, a.Version) })},
	"upgrade_all":     {Writes: true, call: act(func(c *controller.Controller, _ rpcArgs) error { return c.UpgradeAll() })},
	"firmware_check":  {Writes: true, call: act(func(c *controller.Controller, _ rpcArgs) error { return c.CheckFirmware() })},
	"firmware_get":    {Args: map[string]any{"model": "", "version": ""}, Writes: true, call: act(func(c *controller.Controller, a rpcArgs) error { return c.GetFirmware(a.Model, a.Version) })},
	"firmware_delete": {Args: map[string]any{"model": "", "version": ""}, Writes: true, call: act(func(c *controller.Controller, a rpcArgs) error { return c.DeleteFirmware(a.Model, a.Version) })},
	// The file comes in parts, as base64 in the form for URLs, with no padding:
	// that has no sign that GL's web server refuses.
	"firmware_upload": {Args: map[string]any{"model": "", "offset": 0, "data": "", "last": false}, Writes: true, call: func(c *controller.Controller, a rpcArgs) (any, error) {
		b, err := base64.RawURLEncoding.DecodeString(a.Data)
		if err != nil {
			return nil, errors.New("cannot read the upload")
		}
		v, err := c.UploadFirmware(a.Model, a.Offset, b, a.Last)
		return struct {
			done
			Version string `json:"version,omitempty"`
		}{done{true}, v}, err
	}},
	// Seconds, not milliseconds: GL's Lua cannot pass on a bigger number.
	"set_clock":     {Args: map[string]any{"time": 0}, Writes: true, call: act(func(c *controller.Controller, a rpcArgs) error { return c.SetClock(time.Unix(a.Time, 0)) })},
	"set_log_level": {Args: map[string]any{"level": ""}, Writes: true, call: act(func(c *controller.Controller, a rpcArgs) error { return c.SetLogLevel(a.Level) })},
}

// problem is the reply when something is wrong. It is an ordinary reply,
// because rpcd drops the output of a command that failed.
type problem struct {
	Error string `json:"error"`
	// Confirm means that asking again with confirm set will do it.
	Confirm bool `json:"confirm,omitempty"`
	// Down means the daemon did not answer.
	Down bool `json:"down,omitempty"`
}

const maxRPC = 64 << 10

func serveRPC(c *controller.Controller) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		m, ok := Methods[r.PathValue("method")]
		if !ok {
			http.NotFound(w, r)
			return
		}
		var a rpcArgs
		var out any
		b, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxRPC))
		if err == nil && len(b) > 0 {
			err = json.Unmarshal(b, &a)
		}
		if err == nil {
			out, err = m.call(c, a)
		}
		if err != nil {
			out = problem{Error: err.Error(), Confirm: errors.Is(err, controller.ErrConfirm)}
		}
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(out)
	}
}

// RPC passes one call on, as JSON both ways. The reply is always JSON, whatever
// happens.
func (c *Client) RPC(method string, args []byte) []byte {
	resp, err := c.http.Post("http://daemon/rpc/"+method, "application/json", bytes.NewReader(args))
	if err == nil {
		defer resp.Body.Close()
		var b []byte
		if b, err = io.ReadAll(resp.Body); err == nil && resp.StatusCode == http.StatusOK {
			return b
		}
		if err == nil {
			err = fmt.Errorf("the daemon does not know %q: %s", method, resp.Status)
		}
	}
	b, _ := json.Marshal(problem{Error: "controller not responding", Down: true})
	return b
}
