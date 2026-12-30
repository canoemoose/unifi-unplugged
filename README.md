# UniFi Unplugged

A lightweight controller for UniFi switches that runs on an OpenWrt router, for kits that work with no internet.

**Status:** early development. It can adopt a USW-Flex-Mini and set its ports, VLANs, mirror and LED, from web pages on the router or from the command line, and installs as two OpenWrt packages. It has been tried on a Mango 2 with one switch. The design is in `docs/SPEC.md`. "UniFi Unplugged" is a working title.

UniFi Unplugged is an independent project. It is not affiliated with, endorsed by or supported by Ubiquiti Inc. UniFi is a trademark of Ubiquiti Inc.

## Build and test

You need Go 1.27.4 or later (an older Go 1.21+ downloads it by itself). Once per PC, fetch the OpenWrt programs the tests use (a few MB, into `~/openwrt-sdk/host`, no password):

```
test/tools/get-tools.sh
```

Then, from `daemon/`:

```
go test ./...
```

That one command runs everything, including adoptions of fake switches. No hardware or network is needed. The settings are tested with the real `uci` of both OpenWrt releases, the service script with their real shell libraries, and the watchdog with real `nftables` in a private network. The `vlanprobe` socket test uses virtual cables; it skips itself where Linux user namespaces or the `ip` command are missing.

The web pages have their own tests. They need [Volta](https://volta.sh) (or the Node version in `luci/package.json`), and `npm install` once. From `luci/`:

```
npm test
```

They run the finished pages in a stand-in browser, against answers saved from the real daemon.

Build the packages (the result goes in `dist/`, which git ignores):

```
openwrt/build.sh
```

It needs the OpenWrt SDKs for 22.03.4 and 25.12, `ramips/mt7621`, in `~/openwrt-sdk`. For each release it makes two packages: `unifi-unplugged` (the daemon) and `luci-app-unifi-unplugged` (the web pages). It also checks them: files, modes, dependencies and size.

## Run

`docs/quick-start.md` covers installing it and using the web pages. On GL.iNet firmware they are in GL's own interface, under Network › Switches, and in LuCI as a fallback. On plain OpenWrt they are in LuCI, under Network › Switches.

The command line does the same jobs. On the router:

```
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

Edit `config.json` between the first two. It holds the whole config: `led`, five `ports` and an optional `"mirror": {"source": 5, "dest": 3}`. A port is a `trunk` (VLAN 1 untagged, every other VLAN tagged) or `access` with a `vlan`. Add `"manual": true` for a VLAN the router does not have:

```
{ "port": 2, "name": "FOH", "mode": "access", "vlan": 20, "enabled": true, "isolated": false }
```

- `apply` waits and says whether the switch confirmed it. If the switch does not check in within 30 seconds, the change is dropped and nothing is saved. There is no automatic undo.
- The port that leads to the router must stay a trunk that is on, not isolated and not receiving a mirror. A change that could cut off another adopted switch needs `-confirm`.
- The old config is kept as a snapshot each time, the last 10 per switch.
- `forget` resets the switch to factory state, then deletes its key, config and snapshots. For one that is offline, `forget -force` deletes them without the reset; it then needs its button pressed before it can be adopted again.

### Settings

They are in `/etc/config/unplugged` (spec 5.4). The daemon writes that file, and drops any comments in it. You can also edit it: run `reload_config` afterwards, then `unifi-unplugged cli status` to see any problem. An edit goes to each switch at its next check-in. A mistake leaves that switch as it is. **An edit skips the "needs `-confirm`" check and takes no snapshot,** so prefer `config apply`.

Keys, state and snapshots are in `/etc/unifi-unplugged/`.

### What the service does

- Listens on the LAN address only, found from `option interface`, and restarts if that address changes.
- Makes the router answer the name `unifi`, through a file in RAM.
- Uses port 8080. If LuCI has it, as on GL.iNet firmware, the daemon uses 8088, redirects LAN traffic for 8080 to it and passes LuCI's pages through (spec 6.2.1).
- A watchdog checks the daemon every 5 seconds. If it stops answering, the redirect goes at once, so LuCI is back on 8080, and after 30 seconds the daemon is restarted.

No saved router setting outside its own file is changed.

`ubus call unplugged status` and the other methods are for the web pages.

`cmd/informlog` (logs what a switch sends), `cmd/handoff` (sends the port 22 message) and `cmd/vlanprobe` (sends VLAN-tagged test frames and reports what arrives) are bench tools. The daemon also has bench commands, off unless it is started with `-bench`. `docs/p2-scope.md` shows how to use them.

## Layout

- `daemon/`: the controller, in Go
- `luci/`: the web pages, and their tests
- `openwrt/`: the packages. `openwrt/name` holds the project's names and version
- `test/tools/`: fetches the programs the tests use
- `test/golden/`: scrubbed real packets used by the tests

- `brief.md`: the current task for Claude Code
- `CLAUDE.md`: project conventions
- `docs/SPEC.md`: the design
- `docs/mockups/`: planned screens
- `docs/findings/`: results of hardware checks

## Backups

A backup of the router includes the switches' settings, snapshots and management keys. Keep it somewhere safe: anyone with the keys could control the switches.

## Licence

MIT. See `LICENSE`.
