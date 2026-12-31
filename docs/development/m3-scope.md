# M3 scope: port config

**Mode: autonomous** for steps 1 to 8, then **interactive** for the bench check (step 9), with Matt.

**Objective:** the daemon holds a wanted config for each switch, sends it, and knows whether the switch took it. Covers VLANs, port names, port on/off, isolation, mirroring, the LED and Locate, with snapshots. Driven from the command line for now.

**Read first:** spec 5.3.2 to 5.3.4, 5.4, 5.6, 5.7, 6.3 and 6.7, and `docs/development/findings/P2-flex-mini.md`.

## Not in M3

| What | Where it goes |
|---|---|
| UCI, procd, rpcd, packages | M4 |
| Reboot (not yet tried on the switch) | M5 |
| Reading VLANs from OpenWrt, web pages, staged edits, full status and counters | M5 |
| Factory reset from the page, several switches at once | M6 |
| Firmware | M7 |

## What P2 proved, and what M3 sends

Only settings seen working on the real switch go out, plus the port name, which step 9 checks first.

| Wanted | Lines for port N |
|---|---|
| Trunk | no `pvid` line |
| Access | `pvid=<VLAN>`, always, **including `pvid=1`** |
| Port off | `status=disabled`; no line when on |
| Isolated | `isolation=enabled`; no line when not |
| Mirror port | `opmode=mirror` and `mirror_port=<port being copied>`; every other port gets `opmode=switch` |
| Name | `name=<text>` |
| LED | `led_enabled=true` or `false`, in `mgmt_cfg` |

## Rules

- **The management port never gets a `pvid`, `status`, `isolation` or `opmode=mirror` line.** `pvid=1` there would cut every other VLAN off from the router. It may be the port being copied.
- **VLAN numbers are the same in OpenWrt and on the switch** (Matt, 28 Dec 2026). Nothing is translated. A Flex Mini trunk is always untagged on VLAN 1, so the network the router sends untagged must be VLAN 1 in OpenWrt too. A plain LAN with no VLAN number counts as VLAN 1. M5 checks this when it reads the router: if another number is untagged, or VLAN 1 is tagged, it says what to fix and refuses to apply.
- **"In sync" means received, not understood:** the switch accepts lines it ignores. So the daemon checks values before sending, and compares each port's `enable` with what was asked.
- **The first check-in after a config has no `port_table`.** Keep the last known ports; never read it as "no ports".
- **Check-ins are about 10 seconds apart** and cannot be made faster.
- **Never apply anything to an offline switch** (Matt, 28 Dec 2026). No setting is queued for later, including the LED, Locate and restoring a snapshot. For this, offline means no check-in for 30 seconds, not the 90 that `status` uses. A change must not land by itself when a switch comes back.
- No automatic rollback (spec section 2). The bench undo stays a bench tool.
- Never log a key. No flash writes except when something is applied or adopted.

## Design

- **Wanted config per switch:** LED, up to one mirror, and for each of 5 ports: name, mode (access or trunk), VLAN, on/off, isolated. A new switch has none, and stays on today's adoption config until the first apply.
- **Stored behind an interface**, as a file in the state folder for now. M4 swaps in UCI.
- **Knowing when to re-send:** `devices.json` records a hash of the lines that the current `cfgversion` stands for. If the lines the daemon would build no longer match, it makes a new version and sends them. This covers a power cut between two saves, a hand edit, and a daemon update that builds config differently.
- **Apply takes the whole wanted config,** checks it and holds it in memory. At the next check-in the daemon saves a snapshot of the old config, saves the new one and sends it, in that order. If there is no check-in within 30 seconds, the change is dropped, nothing is saved, and the user is told. Staging belongs with the web page (M5).
- **After a factory reset** the switch waits, like a new one, until someone adopts it. It is never re-adopted by itself. Once adopted, its saved config goes out.
- **The auto-adopt list goes:** the `-auto-adopt` option, its code and its tests. Tests that use it as a shortcut adopt by command instead. Nothing is adopted until someone asks for it.
- **Forgetting a switch** deletes its key, wanted config and snapshots. If it is adopted again later, it starts with no settings.
- **Management port,** in order: the port whose MAC table holds the router's LAN MAC, then `is_uplink`, then the port recorded earlier, then port 1.
- **A port leading to another adopted switch** (its MAC is in that port's table) needs a confirm flag to change mode, VLAN or on/off.
- **Snapshots:** the last 10 per switch, numbered, never ordered by time. Each stores the clock time, boot ID and uptime, so M5 can mark doubtful times. Restoring one is an ordinary apply.

### Checks before anything is sent

- VLAN 1 to 4094, for access ports only. A trunk with a VLAN is refused, not ignored.
- Ports 1 to 5. One mirror at most; its two ports differ; the receiving port is not the management port.
- Names: no line breaks or control characters, and a length limit. Accents are allowed (decided 28 Dec 2026).

### Commands

```
cli config show <mac>
cli config apply [-confirm] <mac> <file.json>
cli snapshot list <mac>
cli snapshot restore [-confirm] <mac> <number>
cli locate <mac> on|off
```

Locate stops by itself after 2 minutes, by the monotonic clock. If the switch goes offline while locating, the stop is sent when it returns: that only ends something already started.

`status` also shows "sending" and "failed", and warns when a port is not on or off as asked.

## Files

| Path | Change |
|---|---|
| `daemon/internal/flexmini/` | Builds the lines above from a wanted config |
| `daemon/internal/desired/` (new) | The wanted config, its checks and its file |
| `daemon/internal/snapshot/` (new) | Snapshots |
| `daemon/internal/controller/` | Apply, the hash check, management port, reading ports from informs |
| `daemon/internal/control/`, `daemon/cmd/unifi-unplugged/` | The commands |
| `daemon/internal/flexminitest/` | A fake that behaves as measured in P2 |
| `docs/development/SPEC.md` | Step 1 |

## Steps

- [x] 1. **Tidy the spec** where it still disagrees with P2: trunks with a chosen native VLAN (5.4, 5.5.2), the untagged network having to be VLAN 1 (5.5), "only if testing shows" (section 2), 1-second informs (section 11), the auto-adopt list and automatic re-adoption after a reset (sections 1, 2, 5.3.1, 5.4, 6.2, 6.4, 7, 9, 11 and M6 in 14), and the answered questions in section 16.
- [x] 2. **Make the fake switch honest first:** access/trunk by whether `pvid` is present, port on/off in `enable`, a short inform after each config, unknown lines accepted and ignored. It fails the test if the management port gets a forbidden line.
- [x] 3. Remove the auto-adopt list.
- [x] 4. Wanted config, checks and file.
- [x] 5. The builder, tested line by line against the P2 table.
- [x] 6. Apply, re-send, management port and confirm flag in the controller.
- [x] 7. Snapshots, Locate and the commands.
- [x] 8. End-to-end tests, router build, size and memory against the budget, README. (Memory was only measured on the PC, 12.9 MB with three fake switches against 10.8 MB for the M2 build. Measure it on the router in step 9.)
- [ ] 9. Bench check, below.

## Tests that must exist

- Every P2 table row, both on and back to normal.
- An access port on VLAN 1 sends `pvid=1`; a trunk sends no line.
- No accepted config can put a forbidden line on the management port, wherever that port is.
- Applying, restoring, LED and Locate are all refused for an offline switch.
- A switch that goes quiet straight after an apply does not get the change when it returns, and the old config is still the saved one.
- A restart between saving the config and sending it still ends in sync.
- Locate stops by itself after 2 minutes.
- A factory-reset switch waits to be adopted, then gets its saved config back.
- A switch that was forgotten, reset and adopted again gets no old settings, and none of its files are left.
- A switch that never confirms shows as failed, and applying again retries.
- Routine check-ins cause no flash writes, and no key reaches the log or a snapshot.

## Bench check (step 9)

Results: `docs/development/findings/M3-port-config.md`.

Same bench as P2, with the WAN cable rules in `docs/development/p2-scope.md`. No factory reset needed.

Copy the new build over and start it as in `docs/development/p2-scope.md`. It sends the switch one new config version at its first check-in, because the old `devices.json` has no hash. That is expected, and changes no settings.

- [x] **Port name,** first alone, then with spaces and an accented letter. Only the config version can confirm it: the P2 informs were not checked for a name field. At the time `config apply` only took plain ASCII, so send the accented one with `cli bench config <mac> "switch.port.2.name=Café"`. The mirror port with a `pvid` line needs `bench config` too.
- [x] A full five-port config in one go, then `vlanprobe` on one access port and one trunk.
- [x] Combinations P2 did not try: access and off, access and isolated, and **a mirror port that also has a `pvid` line**.
- [x] Copying the management port (port 1) to port 3. (Done to port 2.)
- [x] Restore the first snapshot.
- [ ] Memory after an hour (limit 15 MB), and that `status` finds port 1 as the port to the router.

## Assumptions

- Re-sending config that was already applied is not "applying": a switch that missed a re-send gets its saved config when it returns, and one that was factory-reset gets it once someone adopts it.
- A mirror port gets the `pvid` line of its own settings, like any other port (decided 28 Dec 2026, after step 9 showed it works). It is still on the network, so the page must say so.
- The wanted config file is JSON because the web page will send JSON. Nobody is expected to write it by hand for long.
- The bench commands stay, applied on top of the wanted config.

### Made while building (28 Dec 2026)

- **A switch must report its ports once, under its own key, before a saved config is sent or a new one accepted.** After a reset it may be cabled another way round, and the daemon must know which port to protect. This costs one extra check-in (about 10 seconds) after adopting.
- If the router cable moves to a port whose saved settings would cut the switch off, those settings are left out while it is there, and `status` says so.
- Making a port that leads to another switch the mirror port needs `-confirm` too, because what that does to a link is not tested.
- Port names are at most 32 characters. A config that leaves out `led` or `enabled` is refused, not read as off.
- Every port except the mirror port gets `opmode=switch` once a config has been applied, as UniFi sends it.
- A saved config that cannot be read (a bad hand edit) leaves that switch as it is, with a warning. It does not stop the daemon.
- The first snapshot of a switch that never had a config holds the defaults.
- Applying the config that is already saved takes no snapshot, so retries do not use them up.
- A switch found flashing for no known reason (the daemon restarted) is stopped after 2 minutes.

## Decided (Matt, 28 Dec 2026)

- Locate is in M3. Reboot waits.
- Nothing is ever applied to an offline switch.
- One set of VLAN numbers, shared by OpenWrt and the switches. No translation.
- There is no auto-adopt list. Nothing is adopted until someone asks for it.
- A factory-reset switch is not re-adopted by itself. If it is adopted while its settings are still saved, they apply. Forgetting a switch removes them.

## Open questions

- None.
