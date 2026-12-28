# UniFi Unplugged

A lightweight controller for UniFi switches that runs on an OpenWrt router, for kits that work with no internet.

**Status:** early development. The daemon can adopt a USW-Flex-Mini and set its ports, mirror and LED from the command line (milestones M1 to M3, with M3 not yet checked on a real switch). There is no web page or package yet. The design is in `docs/SPEC.md`. "UniFi Unplugged" is a working title.

UniFi Unplugged is an independent project. It is not affiliated with, endorsed by or supported by Ubiquiti Inc. UniFi is a trademark of Ubiquiti Inc.

## Build and test

You need Go 1.27.4 or later (an older Go 1.21+ downloads it by itself). From `daemon/`:

```
go test ./...
```

That one command runs everything, including adoptions of fake switches. No hardware or network is needed. The `vlanprobe` socket test uses virtual cables; it skips itself where Linux user namespaces or the `ip` command are missing.

Build for the Mango 2 (the result goes in `daemon/bin/`, which git ignores):

```
CGO_ENABLED=0 GOOS=linux GOARCH=mipsle GOMIPS=softfloat go build -trimpath -ldflags="-s -w" -o bin/unifi-unplugged-mipsle ./cmd/unifi-unplugged
```

## Run

```
unifi-unplugged daemon -listen 192.168.8.1:8080
unifi-unplugged cli status
unifi-unplugged cli adopt <mac>
unifi-unplugged cli forget <mac>
```

Then, for an adopted switch that is online:

```
unifi-unplugged cli config show <mac> > config.json
unifi-unplugged cli config apply <mac> config.json
unifi-unplugged cli snapshot list <mac>
unifi-unplugged cli snapshot restore <mac> <number>
unifi-unplugged cli locate <mac> on
```

Edit `config.json` between the first two. It holds the whole config: `led`, five `ports` and an optional `"mirror": {"source": 5, "dest": 3}`. A port is a `trunk` (VLAN 1 untagged, every other VLAN tagged) or `access` with a `vlan`:

```
{ "port": 2, "name": "FOH", "mode": "access", "vlan": 20, "enabled": true, "isolated": false }
```

- `apply` waits and says whether the switch confirmed it. If the switch does not check in within 30 seconds, the change is dropped and nothing is saved. There is no automatic undo.
- The port that leads to the router must stay a trunk that is on, not isolated and not receiving a mirror. A change that could cut off another adopted switch needs `-confirm`.
- The old config is kept as a snapshot each time, the last 10 per switch.
- `forget` deletes the key, config and snapshots.

The router must answer the name `unifi` with its own address. On GL.iNet firmware LuCI already uses port 8080, so listen on another port, redirect LAN traffic for 8080 to it, and add `-luci http://127.0.0.1:8080` so LuCI still works (spec 6.2.1). `daemon -h` lists the other settings.

`cmd/informlog` (logs what a switch sends), `cmd/handoff` (sends the port 22 message) and `cmd/vlanprobe` (sends VLAN-tagged test frames and reports what arrives) are bench tools. The daemon also has bench commands, off unless it is started with `-bench`. `docs/p2-scope.md` shows how to use them.

## Layout

- `daemon/`: the controller, in Go
- `test/golden/`: scrubbed real packets used by the tests

- `brief.md`: the current task for Claude Code
- `CLAUDE.md`: project conventions
- `docs/SPEC.md`: the design
- `docs/mockups/`: planned screens
- `docs/findings/`: results of hardware checks

## Licence

MIT. See `LICENSE`.
