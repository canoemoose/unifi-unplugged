package main

import (
	"encoding/json"
	"fmt"
	"io"

	"unifi-unplugged/daemon/internal/app"
	"unifi-unplugged/daemon/internal/control"
)

// rpcArgs are the arguments of every method. rpcd adds some of its own, such as
// the session, so unknown ones are ignored; a config is still read strictly.
type rpcArgs struct {
	MAC     string          `json:"mac"`
	Config  json.RawMessage `json:"config"`
	Seq     int             `json:"seq"`
	Confirm bool            `json:"confirm"`
	Force   bool            `json:"force"`
	On      bool            `json:"on"`
}

type rpcMethod struct {
	// args gives rpcd each argument's type, by example.
	args map[string]any
	call func(c *control.Client, a rpcArgs) (map[string]any, error)
}

// rpcMethods is what LuCI can do: the same as the command line, less the bench
// tests. The access list in openwrt/ says which ones only read.
var rpcMethods = map[string]rpcMethod{
	"status": {nil, func(c *control.Client, _ rpcArgs) (map[string]any, error) {
		s, err := c.Status()
		return map[string]any{"version": app.Version, "switches": s}, err
	}},
	"config": {map[string]any{"mac": ""}, func(c *control.Client, a rpcArgs) (map[string]any, error) {
		w, err := c.Config(a.MAC)
		return map[string]any{"config": w.Config, "saved": w.Saved}, err
	}},
	"snapshots": {map[string]any{"mac": ""}, func(c *control.Client, a rpcArgs) (map[string]any, error) {
		s, err := c.Snapshots(a.MAC)
		return map[string]any{"snapshots": s}, err
	}},
	"apply": {map[string]any{"mac": "", "config": map[string]any{}, "confirm": false}, func(c *control.Client, a rpcArgs) (map[string]any, error) {
		return notes(c.Apply(a.MAC, a.Config, a.Confirm))
	}},
	"restore": {map[string]any{"mac": "", "seq": 0, "confirm": false}, func(c *control.Client, a rpcArgs) (map[string]any, error) {
		return notes(c.Restore(a.MAC, a.Seq, a.Confirm))
	}},
	"adopt": {map[string]any{"mac": ""}, func(c *control.Client, a rpcArgs) (map[string]any, error) {
		return map[string]any{}, c.Adopt(a.MAC)
	}},
	"forget": {map[string]any{"mac": "", "force": false}, func(c *control.Client, a rpcArgs) (map[string]any, error) {
		return map[string]any{}, c.Forget(a.MAC, a.Force)
	}},
	"locate": {map[string]any{"mac": "", "on": false}, func(c *control.Client, a rpcArgs) (map[string]any, error) {
		return map[string]any{}, c.Locate(a.MAC, a.On)
	}},
}

func notes(n []string, err error) (map[string]any, error) {
	if n == nil {
		n = []string{}
	}
	return map[string]any{"notes": n}, err
}

// rpc speaks rpcd's exec plugin protocol: "list" describes the methods, "call"
// takes the arguments as JSON on standard input. An error is an ordinary reply
// with "error" in it, because rpcd would drop the text of a failed command.
func rpc(args []string, in io.Reader, out io.Writer) error {
	reply := func(v any) error {
		b, err := json.Marshal(v)
		if err != nil {
			return err
		}
		_, err = out.Write(b)
		return err
	}
	switch {
	case len(args) == 1 && args[0] == "list":
		list := map[string]any{}
		for name, m := range rpcMethods {
			if list[name] = m.args; m.args == nil {
				list[name] = struct{}{}
			}
		}
		return reply(list)
	case len(args) == 2 && args[0] == "call":
		m, ok := rpcMethods[args[1]]
		if !ok {
			return fmt.Errorf("no method %q", args[1])
		}
		b, err := io.ReadAll(io.LimitReader(in, 64<<10))
		if err != nil {
			return err
		}
		var a rpcArgs
		var result map[string]any
		if len(b) > 0 {
			err = json.Unmarshal(b, &a)
		}
		if err == nil {
			result, err = m.call(control.NewClient(rpcSocket), a)
		}
		if err != nil {
			return reply(map[string]string{"error": err.Error()})
		}
		return reply(result)
	}
	return usage()
}

// rpcSocket is changed by tests.
var rpcSocket = app.Socket()
