# P2: what the real Flex Mini does with settings

In progress. The plan is `docs/development/p2-scope.md`.

## Setup

28 Dec 2026, same bench and versions as `M2-real-adoption.md`: Mango 2 LAN to Flex Mini port 1, laptop on port 5, WAN unplugged. The switch was adopted and in sync, on the normal config (no `switch.port` lines, so every port as the factory left it).

## Changes on the Mango 2

- The daemon in `/tmp/unplugged` was replaced with the build that has the bench commands, and restarted with `-bench`. The old one is `unifi-unplugged.old`, its log `daemon-before-bench.log`.
- `vlanprobe` was added to `/tmp/unplugged`.
- WAN turned off with `ifdown wan`, which also switched the port off, then the port alone turned back on with `ip link set wan up`. IPv6 was already disabled on it. **To undo: unplug the WAN cable, then `ifup wan`.**
- All of this goes at a reboot. No saved router settings were changed.

## 1a. Do tagged frames get from port 1 to port 5?

**Yes, all of them.** `vlanprobe -send lan` sent 1,000 broadcast frames into port 1 each time. The figures are the change in the switch's own counters.

| Burst | Port 1 `rx_broadcast` | Port 5 `tx_broadcast` |
|---|---|---|
| None (about 20 s of quiet) | 0 | 0 |
| 1,000 tagged VLAN 30 | +1,000 | +1,000 |
| 1,000 untagged | +1,000 | +1,000 |

No drops or errors on port 1. The switch stayed in sync.

This does not show whether the frames were still tagged when they left port 5, or that the router really put the tag on the wire. Tests 1b and 1c check both.

## 1b. Before the cable

- Port 2 was sent `switch.port.2.pvid=20`. The switch confirmed the new cfgversion in about 1.4 seconds, on the first attempt. That it took effect is not shown yet.
- Control with the WAN cable out: 1,000 frames tagged VLAN 30 sent on `lan`, none heard on `wan`. So the router does not pass them across by itself.

## 1b and 1c. With the WAN cable in port 2

Port 1 was on the normal config throughout (no `pvid` line). WAN was checked before, during and after: off, no address, not in the bridge.

**Port 2 on PVID 20:**

| Sent | Router to port 2 (`lan` > `wan`) | Port 2 to router (`wan` > `lan`) |
|---|---|---|
| Tagged 20 | all arrive, **untagged** | all arrive, tagged 20 |
| Untagged | none | all arrive, **tagged 20** |
| Tagged 30 | none | none |
| Tagged 40 | none | none |

**Port 2 with its `pvid` line left out (so VLAN 1):**

| Sent | Router to port 2 | Port 2 to router |
|---|---|---|
| Tagged 30 | all arrive, still tagged 30 | all arrive, still tagged 30 |
| Untagged | all arrive, untagged | all arrive, untagged |

Bursts were 1,000 or 300 frames, and each one arrived complete or not at all.

- Giving VLAN 30 to another port (port 3, empty) did not make it pass port 2.
- With port 2 on PVID 20, port 5 (VLAN 1) still sent out all the VLAN 20, 30 and 40 frames, by its `tx_broadcast` counter.
- **Leaving the `pvid` line out resets the port to VLAN 1** (part of 2a).

### Outcome so far

**Corrected below: it is the `pvid` line, not the VLAN, that decides.** **The port's VLAN decides whether it is a trunk.** A port on VLAN 1 carries every VLAN, tagged. A port on any other VLAN carries only that one, untagged to the device. This happens with `pvid` alone.

It matches none of the three rows in spec 6.7. Not tested: whether a port can be native on another VLAN and still carry tagged ones, whether one on VLAN 1 can be stopped from carrying them (1d), and whether the other ports behave the same.

## 1d. Does an `exclude` line stop VLAN 30 on port 2?

**Not in this form.** Port 2 had no `pvid` line and the switch was sent, with a 60-second undo:

```
switch.vlan.2.id=30
switch.vlan.2.mode=tagged
switch.vlan.2.status=enabled
switch.vlan.2.port.2.mode=exclude
```

It confirmed the config on the first attempt, but VLAN 30, VLAN 40 and untagged frames all still passed both ways, 300 of 300 each. So these four lines did nothing. **A confirmed cfgversion does not mean every line was understood**, so M3 must only send settings known to work.

**This was not a complete full-firmware config:** it had no VLAN 1 entry and no `pvid` line for the port. So it does not show that the Flex Mini cannot read the `switch.vlan` format.

The timed undo went out 62.8 seconds after the config and was confirmed 1.4 seconds later. Port 2 was then back on VLAN 20 and dropping VLAN 30.

### Outcome of test 1

**Corrected below.** A port on VLAN 1 carries every VLAN, and no setting found so far stops that. A port on any other VLAN carries only its own. The port design in spec 6.7 needs Matt's decision.

## Correction: a port can be on VLAN 1 without carrying the others

Matt did not expect this to be impossible, and it is not. Everything above that says "a port on VLAN 1 carries every VLAN" is only true when the port has **no `pvid` line**. The 1a to 1d tests never sent `pvid=1` explicitly.

| Port 2 lines sent | Untagged | Tagged 30 |
|---|---|---|
| None | passes | passes, still tagged |
| `opmode=switch` only | not tested | passes, still tagged |
| `pvid=1` | passes | **dropped both ways** (seen twice, once with `opmode=switch` too) |
| `pvid=20` | goes in and out as VLAN 20 | dropped both ways |

**So the presence of the `pvid` line decides it, not its value:**

- **Trunk:** no `pvid` line. VLAN 1 untagged, every other VLAN tagged.
- **Access:** `pvid=N`, including `pvid=1`. VLAN N untagged, other tags dropped.

M3 must therefore leave the line out for a trunk and always send it for an access port. Flex Direct omits it when the VLAN is 1, which makes every such port a trunk. The next section answers whether other trunk types exist.

## What Ubiquiti's own controller sends to a Flex Mini

28 Dec 2026. UniFi Network 10.6.111 was run in WSL in a private network with no way out, and adopted a fake Flex Mini that sent our scrubbed golden inform (same firmware and capability fields as the real switch). One setting was changed at a time through its API and the config it sent was compared. The controller, its database and the captures were deleted afterwards. Only the setting lines below were kept.

| Setting in the controller | Line sent |
|---|---|
| Trunk, VLAN 1 untagged (the default) | no `pvid` line |
| Access, VLAN 1 | `switch.port.2.pvid=1` |
| Access, VLAN 20 | `switch.port.2.pvid=20` |
| Trunk with VLAN 20 untagged | **refused:** `VlanManagementOptionsUnsupportedByDevice` |
| Trunk with VLAN 30 left out | **refused:** the same |
| Port off | `switch.port.2.status=disabled` |
| Isolation | `switch.port.2.isolation=enabled` |
| Port 3 mirrors port 5 | `switch.port.3.opmode=mirror`, `switch.port.3.mirror_port=5` |
| Name | `switch.port.2.name=Stage left` (sent for every port) |
| LED off | `led_enabled=false` in `mgmt_cfg` |
| Locate | `{"_type":"cmd","cmd":"set-locate"}`, then `unset-locate` |
| Restart | `{"_type":"reboot","reboot_type":"soft"}` |

- **No `switch.vlan` lines are sent, even with VLANs 20, 30 and 40 defined.** The controller treats those trunk types as unsupported on this model, so test 1d needs no repeat.
- `mirror_port` is the port being copied; the port with `opmode=mirror` receives the copy.
- The fixed lines we took from Flex Direct match the controller's, including `jumboframes=disabled` with `mtu=9216`. Extra lines it sends that we do not: `switch.routing_enabled=false`, `switch.power_source.status=disabled`, `switch.wevent.*`, site and user details, and more NTP servers. It sends no `inform_url` in `mgmt_cfg`.
- Limits: a fake switch, one controller version, and settings made by API, not in the web page.

## Tried on the real switch

| Lines | Result |
|---|---|
| `switch.port.2.status=disabled` | **Works.** The link dropped and the inform showed `enable: false`. Leaving the line out turned the port back on. |
| `switch.port.2.isolation=enabled` | Accepted. With only port 2 isolated, it still reached the router and port 5, so the effect is **not shown yet**. It probably needs two isolated ports. |

**The first inform after a config change is short (657 bytes) and has no `port_table`.** The full one follows about 10 seconds later. Status code must not read that as "no ports".

## 2e and 3a. LED and Locate on the real switch

Matt watched the light. It is blue throughout, because the switch is adopted.

| Sent | Light | Inform |
|---|---|---|
| `led_enabled=false` in `mgmt_cfg` | off | config confirmed |
| `led_enabled=true` | on | config confirmed |
| `set-locate` | flashing | `locating: true` |
| `unset-locate` | stops flashing, back to the LED setting | `locating: false` |

Both work.

**Locate also works with the LED set to off:** it flashed, then went dark again when stopped. So the daemon does not need to change the LED setting around Locate.

## 2d. Mirroring on the real switch

**Works,** with the lines UniFi sends: `switch.port.3.opmode=mirror`, `switch.port.3.mirror_port=5`. The WAN cable was moved to port 3 to listen. The laptop on port 5 pinged the router throughout, and lost none of 95 pings.

| Mirror | Heard on port 3 in 8 seconds |
|---|---|
| Off | nothing |
| On | 8 pings from the laptop, 8 replies to it, and one ARP each way |
| Off again (lines left out) | nothing |

- It copies both directions, and tagged frames keep their tag (200 of 200 on VLAN 30).
- **The mirror port still accepts traffic coming in.** 200 of 200 frames sent into port 3 reached the router. So a device plugged into it for monitoring is still on the network, and its own traffic gets through.

## 2c. Isolation on the real switch

**Works between isolated ports.** Ports 3 (WAN) and 5 (laptop) were given `isolation=enabled`, with a 60-second undo.

| Path | Normal | Both isolated |
|---|---|---|
| Port 3 to port 5 | 700 of 700 | **0 of 700** |
| Port 5 to port 3 | 300 of 300 | **0 of 300** |
| Port 3 to router (port 1) | 700 of 700 | 700 of 700 |
| Router to port 3 | 50 of 50 | 50 of 50 |
| Port 5 to router | works | 300 of 300; no pings lost |

- **An isolated port is only cut off from other isolated ports.** With port 2 isolated on its own (above), it still reached port 5. The page should say so.
- Test frames were broadcasts, all on VLAN 1. Isolation between two Flex Minis was not tested, and is not expected: each switch only knows its own ports.
- Leaving the lines out turned isolation off again.

## 3b. Check-in interval

**The switch ignores the `interval` in a `noop` reply.** Asked for 5, 2 and 1 seconds, it kept checking in every 10.2 seconds each time. Not tested: whether a longer interval is honoured, or what sets the 10 seconds.

It does check in about 1.3 seconds after taking a config, but not after a command such as `set-locate`.

So a change, or Locate, takes up to about 10 seconds to reach the switch, and page data can be that old.

## Bench put back

WAN cable removed at both ends, then `ifup wan`: autostart is on again and there is no link, as before. The switch is on its normal config. The bench daemon is still running from RAM, using 10 MB after about 1 hour 45 minutes.
