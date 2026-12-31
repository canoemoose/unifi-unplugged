# Command line

Run `unplugged` on the router, over SSH. It shares its state with the web interface: changes made in one show in the other.

`<switch>` is a name, a MAC address, or the end of one (4 digits or more). Put a name with spaces in quotes.

## Show

| Command | Shows |
|---|---|
| `unplugged` or `unplugged list` | Switches |
| `unplugged <switch>` | Ports and connected devices |
| `unplugged <switch> port 2` | One port, with every device on it |
| `unplugged vlans` | VLANs on the router |
| `unplugged log [-f]` | Log, or follow it |
| `unplugged log level <level>` | (Sets how much is logged: `error`, `warn`, `info` or `debug`) |
| `unplugged firmware` | Firmware versions, and which are on the router |
| `unplugged help` | All commands |

## Change config

These wait until you apply them. Put several port settings on one line if you like.

```
unplugged FOH port 2 access 20 name "Lighting desk"
unplugged FOH port 4 off
unplugged FOH changes
unplugged FOH apply
```

| Command | Change |
|---|---|
| `port <n> access [vlan]` | Access port |
| `port <n> trunk` | Trunk: VLAN 1 untagged, all others tagged |
| `port <n> name <name>` | Port name. `""` removes it |
| `port <n> on` \| `off` | Enable or disable |
| `port <n> isolate on` \| `off` | Port isolation |
| `mirror <from> <to>` \| `mirror off` | Port mirroring |
| `restore <n>` | Config from a snapshot |
| `import <file>` | Config from a file made by `export`, or `-` for standard input |
| `changes` | List what is waiting |
| `apply` \| `discard` | Send it, or drop it |

- `apply` waits for the switch to confirm. If the switch does not check in within 30 seconds, nothing is changed.
- Each `apply` takes a snapshot of the previous config.
- Changes that are waiting are lost if the controller restarts.

## Act at once

| Command | Action |
|---|---|
| `unplugged adopt <switch> [name] [copy <switch>]` | Adopt, with config copied from another switch if given |
| `rename <name>` | Rename |
| `led on` \| `off` | LED |
| `locate [off]` | Flash LED for 2 minutes |
| `snapshot <name>` | Take a snapshot |
| `snapshots` | List snapshots. `snapshots delete <n>` deletes one taken by hand |
| `export` | Print saved config as JSON |
| `revert` | Undo a change that cut off another switch |
| `reboot` | Restart |
| `reset` | Factory reset. Saved config is kept, and restored on re-adoption |
| `forget` | Factory reset, and delete all saved config |
| `upgrade [version]` | Install firmware that is on the router, by default the newest there. Can also go back to an older version |
| `unplugged all upgrade` | Install the newest firmware on the router on every online switch that has an older one. One at a time, the furthest from the router first. Stops if one fails |
| `unplugged all reset` \| `forget` | Factory reset or forget every online switch |

`reboot`, `reset`, `forget` and `upgrade` ask first, and so does `apply` if it could cut off another switch. For scripts, `-y` at the start or end answers yes. Without it, a script that gives no answer changes nothing. A command that fails exits with status 1.

## Firmware on the router

| Command | Action |
|---|---|
| `unplugged firmware check` | Look for new versions (needs internet) |
| `unplugged firmware get [version]` | Download a version, by default the newest (needs internet) |
| `unplugged firmware add <file>` | Take a version from a file, downloaded from [ui.com](https://www.ui.com/download/software/usw-flex-mini) |
| `unplugged firmware delete <version>` | Delete |

A file is accepted if it is whole and for this switch model. No internet needed, also for versions newer than this software. If a switch does not come back after an upgrade, see [recovery.md](recovery.md).

## Examples

**Adopt a switch**, using the last 4 digits of its MAC address:

```
$ unplugged list
NAME                MAC                STATE                 IP             FIRMWARE   CHECKED IN
USW-Flex-Mini 5310  00:00:5e:00:53:10  waiting for adoption  192.168.8.140  2.1.6.762  4 s ago

$ unplugged adopt 5310 FOH
adopting, takes about 30 s
```

**Set up ports**, check, then send:

```
unplugged FOH port 2 access 20 name "Lighting desk"
unplugged FOH port 3 access 30 name "Sound desk"
unplugged FOH port 4 on access 10 name "Show control"
unplugged FOH port 5 trunk name "To stage left"
unplugged FOH changes
unplugged FOH apply
```

**Find what is on a port:**

```
$ unplugged FOH port 4
PORT  NAME          MODE                 LINK  CONNECTED
4     Show control  access 10 (Control)  1G    show-laptop  10.10.0.21  00:00:5e:00:53:33
                                               show-backup  10.10.0.22  00:00:5e:00:53:34
```

**Capture traffic** of the lighting desk, with a laptop in port 4 for now, then stop:

```
unplugged FOH mirror 2 4
unplugged FOH apply
unplugged FOH mirror off
unplugged FOH apply
```

**Go back to an earlier config:**

```
unplugged FOH snapshots
unplugged FOH restore 12
unplugged FOH apply
```

**Copy config to another switch**, when adopting it or later:

```
unplugged adopt 5311 "Stage left" copy FOH
```

```
unplugged FOH export > /tmp/foh.json
unplugged "Stage left" import /tmp/foh.json
unplugged "Stage left" apply
```

**Replace a dead switch:** save its config, forget it, and give the config to the new one:

```
unplugged FOH export > /tmp/foh.json
unplugged FOH forget
unplugged adopt 5312 FOH
unplugged FOH import /tmp/foh.json
unplugged FOH apply
```

**Go back to older firmware**, with no internet at the time:

```
unplugged firmware add /tmp/USMINI.multi_2.1.3.bin
unplugged FOH upgrade 2.1.3
```

**Run from your own computer**, with no questions asked:

```
ssh root@192.168.8.1 unplugged -y FOH reboot
```

## Files

| Path | Contents |
|---|---|
| `/etc/config/unplugged` | Config, in UCI format |
| `/etc/unifi-unplugged/` | Management keys, state, snapshots and firmware |

After editing `/etc/config/unplugged` by hand, run `reload_config`, then check `unplugged` for errors. **An edit by hand goes out without a check for switches it could cut off, and without a snapshot.**

## Bench tools

These are for development, and are not in the packages:

| Tool | Action |
|---|---|
| `daemon/cmd/fakeswitch` | Simulates one or more Flex Minis |
| `daemon/cmd/informlog` | Records what a switch sends |
| `daemon/cmd/handoff` | Tells a factory-default Flex Mini its controller's address, over port 22 |
| `daemon/cmd/vlanprobe` | Sends VLAN-tagged test frames, and reports what arrives |

The daemon also has bench commands (`unifi-unplugged bench`), which are off unless it is started with `-bench`. See `p2-scope.md`; the `cli` and `-socket` in its examples are no longer there.
