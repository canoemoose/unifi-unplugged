# M4: the package on the router

In progress. The plan is step 7 of `docs/m4-scope.md`.

## Setup

29 Dec 2026, same bench as `M3-port-config.md`: Mango 2, GL firmware 4.11.2, one adopted Flex Mini. Package 0.4.0-1 for OpenWrt 22.03. The router's clock was wrong (it said 17 Dec).

## Changes on the Mango 2

- `devices.json`, with the switch's key, copied from the bench folder in RAM to `/etc/unifi-unplugged/`.
- Bench daemon stopped, its `iptables` redirect removed, and the hand-made `address=/unifi/192.168.8.1` removed from `/etc/config/dhcp`.
- Package installed with `opkg install`, offline. **To undo: `opkg remove unifi-unplugged`.**
- `/tmp/unplugged` is still there, in RAM.

A backup of the router's settings from before all this is on Matt's PC, not in the repo.

## What was seen

| Check | Result |
|---|---|
| Install | No downloads. It kept its own copy, started by itself, and chose 8088 because LuCI has 8080 |
| The switch | Still managed on its old key, no reset. In sync 7 seconds after the daemon started |
| Name `unifi` | Not answered once the bench entry was gone; answered with 192.168.8.1 after the install |
| GL pages on 80, LuCI on 8080 | Both answer. LuCI's login page has status 403, the same as when asked directly on 8443 |
| Daemon killed | LuCI back on 8080 within about 3 seconds, daemon back after about 8 |
| Daemon frozen | LuCI back on 8080 within about 8 seconds, daemon restarted and back after about 35 |
| Memory | Daemon 8.1 MB, just after a start. Watchdog 1.1 MB |

Whether the switch itself looks up the name again has not been seen separately: it may have remembered the address.

## Still to do

Reboot, a firewall change in the GL pages, factory reset and re-adoption, memory after an hour, removal.
