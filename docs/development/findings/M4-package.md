# M4: the package on the router

Done. The plan was step 7 of `docs/development/m4-scope.md`.

## Setup

29 Dec 2026, same bench as `M3-port-config.md`: Mango 2, GL firmware 4.11.2, one adopted Flex Mini. Package 0.4.0-1 for OpenWrt 22.03, then 0.4.0-2. The router's clock was wrong (it said 17 Dec).

## Changes on the Mango 2

- `devices.json`, with the switch's key, copied from the bench folder in RAM to `/etc/unifi-unplugged/`.
- Bench daemon stopped, its `iptables` redirect removed, and the hand-made `address=/unifi/192.168.8.1` removed from `/etc/config/dhcp`.
- Package installed with `opkg install`, offline. **To undo: `opkg remove unifi-unplugged`.**
- Rebooted, which cleared the bench folder `/tmp/unplugged`.
- Package removed and installed again, ending on 0.4.0-2.
- A port forward added and deleted in the GL pages.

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
| Reboot | Everything back by itself. Port 8080 answered from the daemon about 90 seconds after the command |
| Port forward added and deleted in the GL pages | The firewall reloaded, and the redirect stayed. The watchdog has set it only once since the boot. GL did not change `/etc/config/firewall`, so it keeps port forwards somewhere else |
| `config apply`: port 4 named `M4 Café` and off | Confirmed first time. The daemon did not reload for its own save |
| Factory reset | The switch found the router by the name `unifi`, without the port 22 message, and waited. It gave its address as 192.168.1.20 until it was adopted |
| Adopted again | In sync on a new key after about 25 seconds, with port 4 named and off again. The new key is not in the log |
| Memory after an hour | Daemon 10.0 MB, 11.5 MB at its peak. Watchdog 1.1 MB. The router has 52 MB available |
| Installed size | 9.05 MB, plus 3.2 MB for the kept copy |
| Removal | LuCI has 8080 again, `unifi` is no longer answered, the redirect and `rpc` object are gone. Settings and key unchanged |
| Installed again from the kept copy | Works, and the switch is managed again with no reset |
| Upgrade, 0.4.0-1 to 0.4.0-2 | The new version is running, and the kept copy is the new one |

## Found and fixed in 0.4.0-2

- Removal left an empty `/usr/lib/unifi-unplugged` folder.
- `opkg` left its default settings in `/etc/config/unplugged-opkg` at each reinstall or upgrade.

After that, removal left only `/etc/config/unplugged` and `/etc/unifi-unplugged/`, checked on the router. At the end, port 4 was put back to normal from its snapshot.
