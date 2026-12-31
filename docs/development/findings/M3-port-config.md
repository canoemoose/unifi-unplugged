# M3: port config on the real switch

Done except the one-hour memory reading. The plan is step 9 of `docs/development/m3-scope.md`.

## Setup

28 Dec 2026, same bench as `P2-flex-mini.md`: Mango 2 LAN to Flex Mini port 1, laptop on port 5. The router's clock was wrong (it said 16 Dec).

## Changes on the Mango 2

- The daemon in `/tmp/unplugged` was replaced with the M3 build and restarted with the same options. The P2 build is `unifi-unplugged.p2`, its log `daemon-p2.log`. The oldest build (M2) was deleted.
- WAN turned off with `ifdown wan`, then the port alone turned back on with `ip link set wan up`. **To undo: unplug the WAN cable, then `ifup wan`.**
- All of this goes at a reboot. No saved router settings were changed.

## First start of the M3 build

- It found port 1 as the port to the router.
- It sent the switch one new config version, as expected, and that was confirmed 1.3 seconds later, first attempt.
- Memory: 8.1 MB after half a minute.

## Port name

Sent to port 2 (nothing plugged in) with the bench command, one at a time.

| Name | Result |
|---|---|
| `FOH` | confirmed, first attempt |
| `Stage left` | confirmed, first attempt |
| `Café` | confirmed, first attempt |

**The switch never reports the name back:** it is in neither the short inform nor the full one. So a name can only be known from the router's own copy, and this does not show whether the switch understood it, only that it does no harm.

## A full five-port config

With the WAN cable in port 2 (WAN off, no address, not bridged, checked before and between runs). Sent with `config apply`, confirmed first time: port 1 trunk, port 2 access on VLAN 20, port 3 a copy of port 5, port 4 off, port 5 isolated.

| Sent | Port 2 as access, VLAN 20 | Port 2 as trunk |
|---|---|---|
| Tagged 20, router to port 2 | arrives untagged | arrives tagged 20 |
| Tagged 20, port 2 to router | arrives tagged 20 | arrives tagged 20 |
| Untagged, router to port 2 | nothing | arrives untagged |
| Untagged, port 2 to router | arrives tagged 20 | arrives untagged |
| Tagged 30, either way | nothing | arrives tagged 30 |

Port 4 showed `enable: false`, the others `true`.

## Changing a port's VLAN drops its link for about 3 seconds

The first burst after each of those two configs lost most of its frames (19 and 7 of 300 arrived). The router's log showed why: the link on port 2 went down for 3.1 seconds each time.

- **Only the changed port drops.** The link on port 1 never did, and the laptop on port 5 lost no pings (250 of 250) through the later changes.
- Changing only a name on port 4, or removing the mirror on port 3, disturbed nothing on port 2 (800 of 800 frames each).
- So a device on the port sees its cable go and come back, and should ask for a new address. This supports the warning in spec 5.3.3.
- The switch confirms the config before the link is back.

## Combinations P2 did not try

| Port 2 | Result |
|---|---|
| Access on 20, and off | Link down, `enable: false` |
| Access on 20, and isolated (port 5 isolated too) | VLAN 20 passes both ways to the router, VLAN 30 does not |
| Mirror of port 1 (the port to the router) | Works: both directions of the laptop's and the switch's own traffic were heard. Without the mirror, nothing was. The switch stayed in sync |
| Mirror of port 1, with `pvid=20` as well | Works: still gets the whole copy, and what is sent **into** the port now only reaches VLAN 20. Frames tagged 30 sent into it were dropped |

The mirror port was port 2, not port 3 as planned, to avoid moving the cable.

**So a mirror port can be an access port.** That does not take a monitoring device off the network, but it does keep it on one VLAN.

## Restoring the first snapshot

All five ports went back to the defaults, with no mirror, confirmed first time. The key was in neither the log, the saved informs, the config nor the snapshots.

Memory: 10.3 MB after about 10 minutes.

## After the check: mirror ports keep their VLAN, and names may have accents

Both decided by Matt on 28 Dec 2026, built, and tried on the switch with `config apply`: port 2 as an access port on VLAN 20 named `Café`, receiving a copy of port 1.

- It heard the whole copy, which was VLAN 1 traffic.
- Frames sent into it reached VLAN 20 only (200 of 200). Frames tagged 30 were dropped.
- The name came back unchanged from `config show`, which is the router's own copy.

The first snapshot was then restored, so the switch is on its defaults.

On the router, the daemon was replaced once more. The first M3 log is `daemon-m3-first.log`. That build used 10.1 MB before it was stopped.

## Bench put back

WAN cable removed at both ends, then `ifup wan`: autostart is on and there is no link, as before. The daemon is still running from RAM. The one-hour memory reading is still to do.
