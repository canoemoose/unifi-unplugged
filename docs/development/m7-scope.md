# M7 scope: firmware upgrades

**Mode: autonomous** (Matt, 30 Dec 2026).

**Objective:** install a chosen firmware version on an adopted Flex Mini, with no internet at that moment, and say truthfully whether it worked.

## Constraints

- **Simulated switches only.** Nothing is sent to the real Flex Mini without Matt's go-ahead: it is the only one.
- No Ubiquiti firmware in the repo, the packages or the tests. Checksums and version numbers are facts and may be in the code.
- Flash is only written when someone asks for a download, upload or delete.
- Daemon under 15 MB of RAM, install under 10 MB.
- Nothing contacts the internet unless someone presses a button.

## Design

- **One source: a copy on the router.** Handing the switch Ubiquiti's own link (spec 6.4.1, source 1) is not built.
- **Every image is checked** against a published SHA-256 before it is kept, and again before it is sent. The ten releases known on 30 Dec 2026 are listed in the program, so an upload can be checked with no internet. "Check for new versions" adds later ones. Anything else is refused.
- **Upload takes either of Ubiquiti's files:** the 500 kB one, or the 2.7 MB one from the download page, which begins with the same image. Only the image is kept.
- The switch gets `{"_type":"upgrade","version","md5sum","url"}` once, with a URL on the inform port. The file is only served while an upgrade is under way.
- **Success** means that the switch reports the new version. If it already had that version, it must also have restarted.
- **Failure** is one of: no check-in within 30 s, file not fetched within 3 min, restarted on the old version, or not done within 10 min.
- One switch at a time. A snapshot first. Config locked meanwhile.

## Files

`daemon/internal/firmware/` (list, download, upload, files), `daemon/internal/controller/upgrade.go` (what is sent and what counts as done), `control/rpc.go`, `cli.go`, `luci/src/firmware.js`, `docs/recovery.md`.

## Steps

- [x] 1. Daemon: images, then upgrades, with tests.
- [x] 2. Command line and page.
- [x] 3. Packages, documentation, spec.
- [x] 4. On the Mango with simulated switches and real images. Done 30 Dec 2026, in 0.5.0-40: `docs/development/findings/M7-firmware.md`.
- [x] 5. **With Matt:** the real Flex Mini. The version it has, then 2.1.3 and back: all worked, 30 Dec 2026.

## Not known until step 5

1. Does the Flex Mini accept `upgrade` from this controller?
2. Does it download over plain HTTP, and by the name `unifi`?
3. How long are the ports down?
4. Does it keep its key and config?
