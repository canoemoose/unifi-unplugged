# Command line

The daemon has a command line that does the same jobs as the web interface. Run it on the router, over SSH.

## Commands

| Command | Action |
|---|---|
| `unifi-unplugged cli status` | List switches |
| `unifi-unplugged cli adopt <mac>` | Adopt a waiting switch |
| `unifi-unplugged cli forget <mac>` | Factory reset an online switch, then delete its key, config and snapshots |
| `unifi-unplugged cli forget -force <mac>` | Delete the key, config and snapshots of an offline switch, without resetting it |
| `unifi-unplugged cli config show <mac>` | Print config as JSON |
| `unifi-unplugged cli config apply [-confirm] <mac> <file>` | Apply config from a JSON file |
| `unifi-unplugged cli snapshot list <mac>` | List snapshots |
| `unifi-unplugged cli snapshot restore [-confirm] <mac> <number>` | Restore a snapshot |
| `unifi-unplugged cli locate <mac> on\|off` | Flash the LED for up to 2 minutes |
| `unifi-unplugged cli reload` | Read the config file again after an edit |
| `unifi-unplugged version` | Print the version |

After `forget -force`, the switch keeps its config and its old key. It needs a factory reset by button before it can be adopted again.

## Change config

```sh
unifi-unplugged cli config show <mac> > config.json
vi config.json
unifi-unplugged cli config apply <mac> config.json
```

The file holds the whole config: `led`, five `ports`, and an optional `mirror`, for example `"mirror": {"source": 5, "dest": 3}`. A port looks like this:

```json
{ "port": 2, "name": "FOH", "mode": "access", "vlan": 20, "enabled": true, "isolated": false }
```

| Key | Value |
|---|---|
| `mode` | `trunk` (VLAN 1 untagged, all others tagged) or `access` |
| `vlan` | VLAN of an access port |
| `manual` | `true` for a VLAN that is not on the router |

- `apply` waits until the switch confirms. If the switch does not check in within 30 seconds, the change is dropped and nothing is saved.
- The uplink port must stay an enabled trunk, not isolated and not a mirror destination.
- A change that could cut off another adopted switch needs `-confirm`.
- The previous config is saved as a snapshot. The last 10 are kept for each switch.

## Files

| Path | Contents |
|---|---|
| `/etc/config/unplugged` | Config, in UCI format |
| `/etc/unifi-unplugged/` | Management keys, state and snapshots |

You can edit `/etc/config/unplugged` by hand. Then run `reload_config`, and check `unifi-unplugged cli status` for errors. The daemon sends the change at the next check-in. It ignores a config that is not valid, and removes comments when it next writes the file.

**An edit by hand skips the `-confirm` check and takes no snapshot.** Use `config apply` where you can.

## Log

```sh
logread -e unifi-unplugged
```

The log level is on the Settings page.

## Bench tools

These are for development, and are not in the packages:

| Tool | Action |
|---|---|
| `daemon/cmd/fakeswitch` | Simulates one or more Flex Minis |
| `daemon/cmd/informlog` | Records what a switch sends |
| `daemon/cmd/handoff` | Tells a factory-default Flex Mini its controller's address, over port 22 |
| `daemon/cmd/vlanprobe` | Sends VLAN-tagged test frames, and reports what arrives |

The daemon also has bench commands, which are off unless it is started with `-bench`. See `p2-scope.md`.
