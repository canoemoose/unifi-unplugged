# M2: first real adoption with our own daemon

## Setup

28 Dec 2026, same bench and versions as `P1-adoption-path.md`. The Flex Mini was factory-reset beforehand and had not been adopted since.

## What was done

- The daemon ran from `/tmp/unplugged` on the Mango 2, listening on `192.168.8.1:8088`, with the port-22 fallback turned off.
- The temporary redirect from P1 (LAN port 8080 to 8088) was put back for the run.
- `cli adopt <mac>` was run once. No port settings were sent.
- The daemon was then stopped and started again.

**Undone afterwards:** daemon stopped, redirect removed, `/tmp/unplugged` deleted. LuCI answers on 8080 again. The `unifi` DNS entry from P1 is still in place.

## What was seen

Times are from the router's clock.

| Time | Event |
|---|---|
| 18:59:41 | `adopt` command; key saved |
| 19:00:04 | The switch checks in on its new key and is sent its config |
| 19:00:06 | It reports the new cfgversion: **adopted and in sync**, first attempt |
| 19:00:27 | Daemon restarted |
| 19:00:31 | The switch checks in and is still in sync |

- The switch accepts uncompressed replies with header version 0, in the same cipher mode as its request.
- It accepts a `system_cfg` with no `switch.port` lines, and kept passing traffic between ports 1 and 5.
- After taking a key or config it checks in again within about 2 seconds, not after a full interval.
- Memory: 6.8 MB resident. The key did not appear in the debug log.

## Outcome

M2 works on real hardware. Spec sections 3, 6.1, 9, 10, 14 and 16 are updated.

**The switch is still adopted by our key**, and nothing is running to manage it. The only copy of that key is `test/captures/raw/bench-switch-devices.json` on Matt's PC (git-ignored). To manage it again, put that file in the daemon's state folder as `devices.json`; otherwise factory-reset the switch.
