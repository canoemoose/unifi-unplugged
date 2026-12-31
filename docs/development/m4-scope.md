# M4 scope: OpenWrt package

**Mode: autonomous** for steps 1 to 6, then **interactive** for the router (step 7), with Matt..

**Objective:** install one package on the Mango 2 and the daemon starts at boot, keeps its settings, and leaves LuCI and the GL pages working. No web page yet. The same source also builds a package for stock OpenWrt 25.12.

**Read first:** spec 5.1, 5.2, 5.4, 5.6, 6.2.1, 7, 8 and 9, `docs/development/findings/P0-mango2.md` and `docs/development/findings/M3-port-config.md`.

## Not in M4

| What | Where it goes |
|---|---|
| `luci-app-unifi-unplugged`, staged edits, reading VLANs from OpenWrt | M5 |
| Factory reset, Release all switches | M6 |
| Firmware | M7 |
| Installing on real 25.12 hardware | M8 |
| Public release | after M8 |

## What the router showed (28 Dec 2026, GL 4.11.2)

- It has `procd`, `rpcd`, `uci` and `opkg`. The firewall is `fw4`, not `fw3` as the spec said (corrected).
- 67 MB of flash and about 32 MB of memory are free. The daemon is 8.9 MB on disk and used 8 to 10 MB of memory.
- dnsmasq reads extra files from `/tmp/dnsmasq.d`, which is RAM.
- LuCI holds 8080 and 8443 on all addresses.
- Left from the bench: a hand-made `unifi` entry in `/etc/config/dhcp`, and a redirect and daemon in RAM.

## Design

- **Settings move to `/etc/config/unplugged`** behind the existing `desired.Store` interface, read and written with the `uci` command. Keys, state and snapshots stay in `/etc/unifi-unplugged/`.
- **Only the daemon writes that file.** After a hand edit, `reload_config` makes it read the file again. It ignores its own commits by comparing a hash. A bad edit leaves that switch as it is, with a warning, as now.
- **A hand edit is not applied to an offline switch as something new.** It counts as re-sending saved config when the switch returns, as decided for M3.
- **procd service:** starts at boot, restarts if it crashes, logs to syslog, and finds the LAN address and device from `config main` (`interface`), not from fixed names. It never listens on WAN. If the LAN address changes, it restarts.
- **DNS:** the service writes `unifi` to `/tmp/hosts/` at start and removes it at stop, so no saved DNS setting is touched. (Changed 29 Dec 2026 from `/tmp/dnsmasq.d/`, which 25.12 no longer reads.)
- **Port 8080:** if something else holds it, as LuCI does on GL, the daemon uses its own port, with a LAN-only redirect and the LuCI pass-through (spec 6.2.1). If 8080 is free, it listens there with no redirect.
- **The redirect only exists while the daemon answers.** It goes at stop and after a crash. A small watchdog asks the daemon for its status, and if it hangs, removes the redirect and restarts it. Otherwise a frozen daemon would take LuCI on 8080 with it.
- **The redirect must survive a firewall reload,** including one made by the GL pages. It is an nftables table of its own, which OpenWrt's firewall does not touch, and the watchdog puts it back if it goes (spec 6.2.1). It is tried on the router in step 7.
- **rpcd plugin:** `unifi-unplugged rpc list|call`, offering what the command line does now, with read and write access split. LuCI uses it in M5.
- **Upgrades:** the settings and state folder are on the sysupgrade keep list, and the package keeps a copy of itself in `/etc/unifi-unplugged/pkg/`.
- **One name variable** feeds the package, folders, socket and config file.

## Steps

- [x] 1. UCI store, with tests against the real `uci` format. Drop the JSON store.
- [x] 2. Reload, own-commit check, log level and syslog.
- [x] 3. Service script, DNS file, redirect and watchdog.
- [x] 4. `rpc` command and access list.
- [x] 5. Package Makefile and a build script for both SDKs (22.03.4 `.ipk`, 25.12 `.apk`). Same daemon binary in both.
- [x] 6. README and quick-start notes.
- [x] 7. On the router, below.

## Tests that must exist

- Every setting survives a round trip through UCI, including names with quotes, accents and spaces.
- A key never reaches `/etc/config/unplugged`, syslog or an `rpc` reply.
- The daemon's own commit does not make it reload; a hand edit does.
- No flash writes from routine check-ins.
- Scripts pass `sh -n`, and the package holds the expected files, modes and dependencies and no firmware.

## On the router (step 7)

Saved settings change for the first time, so **a backup comes first** (LuCI, System, Backup), and Matt says when.

Order that keeps the switch's key, with the files left on the bench in `/tmp/unplugged`. **Do not reboot before the key is copied: that folder is RAM.**

1. Backup in LuCI.
2. Copy `devices.json` out of `/tmp/unplugged/state/` to `/etc/unifi-unplugged/` (folder mode 700, file mode 600). Check it is there.
3. Stop the bench daemon, remove its redirect and the hand-made `unifi` entry in `/etc/config/dhcp`.
4. `opkg install` the package.

- [x] Remove the bench daemon, redirect and hand-made DNS entry. Keep the switch's key: it moves to `/etc/unifi-unplugged/`.
- [x] Install the package. The switch is still managed, with no reset.
- [x] Reboot: the daemon starts by itself, and LuCI on 8080 and the GL pages work.
- [x] Kill it, then freeze it: LuCI on 8080 comes back both times.
- [x] Change a firewall setting in the GL pages: is the redirect still there? (Spec 16.)
- [x] Factory-reset the switch and adopt it, with the settings coming back.
- [x] Remove the package: nothing is left but keys and settings.
- [x] Memory after an hour, and installed size.

## Assumptions

- The two OpenWrt SDKs (22.03.4 and 25.12.7, `ramips/mt7621`) are in `~/openwrt-sdk` in WSL, outside the repo, checked against OpenWrt's published checksums but not unpacked. `get.sh` there fetches them again. `zstd` is installed.
- No settings are carried over from the M3 JSON files. Only the bench switch has any, and it is on its defaults.
- The 25.12 package is built and inspected, but not run until M8.

## Decided (Matt, 28 Dec 2026)

- A port stores its VLAN number, not the OpenWrt network name. The page can still show the name.
- A GitHub repo is fine, but no automatic builds yet. The build script on this PC makes the packages.

## Open questions

- None.
