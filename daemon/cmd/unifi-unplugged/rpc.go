package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"

	"unifi-unplugged/daemon/internal/app"
	"unifi-unplugged/daemon/internal/control"
)

// rpc speaks rpcd's exec plugin protocol: "list" describes the methods, "call"
// takes the arguments as JSON on standard input. The daemon does the work.
func rpc(args []string, in io.Reader, out io.Writer) error {
	switch {
	case len(args) == 1 && args[0] == "list":
		list := map[string]any{}
		for name, m := range control.Methods {
			if list[name] = m.Args; m.Args == nil {
				list[name] = struct{}{}
			}
		}
		b, err := json.Marshal(list)
		if err != nil {
			return err
		}
		_, err = out.Write(b)
		return err
	case len(args) == 2 && args[0] == "call":
		if _, ok := control.Methods[args[1]]; !ok {
			return fmt.Errorf("no method %q", args[1])
		}
		b, err := io.ReadAll(io.LimitReader(in, 64<<10))
		if err != nil {
			return err
		}
		_, err = out.Write(control.NewClient(rpcSocket).RPC(args[1], b))
		return err
	}
	return errors.New("usage: rpc list | rpc call <method>")
}

// rpcSocket is changed by tests.
var rpcSocket = app.Socket()
