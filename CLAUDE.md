# CLAUDE.md — UniFi Unplugged

## What this is

A cut-down UniFi controller that runs as an OpenWrt package on a small travel router (GL.iNet Mango 2) and adopts, configures and updates USW-Flex-Mini switches in a portable live-events kit, usually with no internet.

"UniFi Unplugged" is the name (Matt, 31 Dec 2026). Repo and packages are `unifi-unplugged` and `luci-app-unifi-unplugged`; the router config file and Go identifiers use `unplugged`. Keep the name in one build variable (spec 9.1).

## Where things are

| Path | What |
|---|---|
| `docs/` | Guides for users: quick start, command line, recovery. |
| `docs/development/README.md` | How the parts fit together, and where to look. |
| `docs/development/releasing.md` | What to do before a release, and when Ubiquiti, OpenWrt or GL.iNet release something. |
| `docs/development/*-scope.md` | One file per task: what was planned and what was done. |
| `docs/development/SPEC.md` | The design. Source of truth for scope and behaviour. |
| `docs/development/mockups/` | Screen images of the planned web pages, plus their source under `source/`. |
| `docs/development/findings/` | What hardware checks actually showed. One file per check. |
| `daemon/` | Go module: the controller and four bench tools. |
| `openwrt/` | The package, its scripts and `build.sh`. `openwrt/name` holds the names and version. |
| `.github/workflows/release.yml` | A version tag runs the tests, builds, and makes a draft release. Steps in `docs/development/releasing.md`. |
| `luci/` | The web pages. `src/` is shared, `wrappers/` holds the part for GL's interface and the part for LuCI, `build.sh` joins them. |
| `docs/development/findings/M8-openwrt-25.12.md` | How OpenWrt 25.12 was tested in a VM. |
| `test/vm/` | `vm.sh` runs OpenWrt in a VM to try a build. `check.sh` is the release check in 13 VMs. |
| `test/golden/` | Scrubbed real packets used as test fixtures. |
| `test/captures/raw/` | Unscrubbed captures. Git-ignored. Never commit. |

## Working with Matt

- Matt is a live-events technician who builds tools, not a professional developer. Explain decisions plainly.
- Two modes. **Autonomous:** work through without check-ins, then give one summary of changes, assumptions and flags. **Interactive:** small steps with feedback. If it's unclear which applies, ask one short question.
- Batch questions. Don't drip-feed them.
- UK English in docs, comments and UI text.
- UI text is for network technicians: usual terms, no articles (a, an, the), no full stop after a single phrase. Say only what the control does not already show. `docs/development/wording-review.md` has the rules and the agreed wording.

## Environment

- The repo lives in WSL (Linux filesystem, not `/mnt/c`). Build and test there.
- One WSL session can run Windows programs (`powershell.exe`, `curl.exe`) when a Windows-side check is needed. A WSL session and a native Windows Claude Code session can't message each other, so don't plan around a second session.
- WSL is behind NAT: it can reach the router over SSH, but a real switch can't reach a server running inside WSL. For hardware tests, copy the binary to the router.
- Line endings are LF everywhere (`.gitattributes` enforces it). Scripts that go on the router must be executable.

## Technical conventions

- **Daemon:** Go, one static binary, `CGO_ENABLED=0`. Cross-compile for the Mango 2 with `GOOS=linux GOARCH=mipsle GOMIPS=softfloat` (confirm the architecture on the device first).
- **Tests:** Go's built-in runner. Run `go test ./...` in `daemon/`. They use the real `uci`, `nft` and OpenWrt shell libraries, which `test/tools/get-tools.sh` fetches once per PC. A missing tool fails the test; it never skips.
- **Page tests:** Node's built-in runner (`node --test`), because it needs nothing installed but `jsdom`, the stand-in browser. Run `npm test` in `luci/` (`npm install` once first). They run the finished files in both wrappers.
- **Saved replies:** the page tests read what the daemon really answers from `luci/test/replies/`. After a meant change to a reply, run `go test ./internal/control -update` in `daemon/`, then both sets of tests.
- **A new RPC method** goes in `control.Methods`, `openwrt/daemon/files/acl.json`, `luci/files/gl-rpc.lua` and, if the page uses it, `luci/wrappers/luci.js`. If it carries a name that people type, also `luci/files/gl-validator.lua`. A Go test compares them.
- **Page text from the network** is only ever added as text. `luci/src/dom.js` has no way to add HTML; keep it so.
- **Web UI:** one shared page in plain JavaScript with two thin wrappers: GL's own interface on GL firmware, LuCI on plain OpenWrt (spec 5.3). No TypeScript, no build tools beyond joining files. No Lua, except two files for GL: the RPC file, which only passes calls on, and its validator, which only lists the calls that may hold any text (Matt, 30 Dec 2026).
- **No Python** anywhere in the build, tests or tooling. Use Go or shell.
- **No Docker requirement.** The OpenWrt SDKs run directly in WSL or in CI.
- **Diagrams** in Mermaid.
- Budgets on the router: daemon under 15 MB RAM, install under 10 MB, no periodic flash writes (spec section 3).
- Must work on GL firmware (opkg, OpenWrt 22.03 or 21.02) and stock OpenWrt 22.03 to 25.12 (opkg, then apk). Don't use anything only one of them has, except in the GL page wrapper. 21.02 has iptables, not nftables.
- GL firmware we aim for: Mango 2, Beryl AX, Flint 2, Spitz AX. Not the Opal: its OpenWrt is 18.06 (Matt, 31 Dec 2026).
- On GL firmware LuCI and `uhttpd` are only set up when someone first opens LuCI, and `rpcd` is off until then. Need neither.

## Things that must not happen

- **No Ubiquiti firmware, logos, icons or product photos** in the repo, releases or packages.
- **No code, tests or fixtures copied from dragoman.** It's GPL-3.0 and this project is MIT. Its protocol document may be used for facts only. The same goes for OpenInform (AGPL-3.0) and unifi-openwrt (GPL-2.0). MIT sources (unifi-emu, Flex Direct, disunified) may be used with their notice added to `THIRD_PARTY_NOTICES.md`.
- **No unscrubbed captures in git.** Before anything goes into `test/golden/`: replace MAC addresses and serials with documentation values, replace IP addresses with ones from 192.0.2.0/24, and remove any key other than the public default key.
- **Never log or print an adopted switch's key.** The default key (`ba86f2bbe107c7c57eb5f2690775c712`) is public and fine to show.
- **Don't push config to a real switch that could cut it off** without Matt's say-so. There is no automatic rollback on this hardware (spec 5.3.4).

## Bench safety

Never connect a test switch to a network that has another UniFi controller: that controller can adopt it after a factory reset. Treat every network except the Mango 2's LAN as one of those.

- The test switch connects only to the Mango 2 and the bench PC, never to any other network. The Mango 2's WAN port stays unplugged during hardware tests unless Matt says otherwise.
- The bench PC reaches the Mango 2 by Ethernet and has its internet over another network. Don't enable bridging or internet sharing between the two.
- Only talk to the Mango 2 and the test switch. No scanning or probing of anything else.
- Record every change made on the Mango 2 in the findings file for that check.
- Physical steps (cabling, reset button) are Matt's. Ask and wait.

## When findings and the spec disagree

The hardware wins. Write what was seen in `docs/development/findings/`, then make a small, dated edit to `docs/development/SPEC.md` so the two agree. If the finding changes scope or needs a design choice, stop and flag it; don't pick a workaround quietly.

## Decided already (don't reopen)

- No loop detection, no spare-router failover, no alerting, no automatic rollback (spec section 2).
- VLANs are defined in OpenWrt only; the plugin reads them. A port may also use a number typed by hand that the router does not have (spec 5.5, Matt, 30 Dec 2026).
- Firmware: always from a copy on the router, and only images that pass the checks in spec 6.4.1. A file must never need the internet, or a new release of ours, to be accepted (Matt, 31 Dec 2026). Versions not tried on a real switch get a caveat, not a block.
- Licence: MIT.
