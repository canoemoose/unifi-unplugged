# M8: more architectures, OpenWrt 25.12 in a VM, code review

Asked for by Matt on 31 Dec 2026, to be done overnight without check-ins.

## Objective

1. Packages for `arm64` (`aarch64_cortex-a53`) and `x86-64`, beside `mipsel_24kc`.
2. The packages installed and used on real OpenWrt 25.12, in a virtual machine.
3. A review of all the code by a second model (Fable), and its real findings fixed.

## Constraints

- **Nothing on the Mango 2 or the real switch is touched.** The VM has a closed network of its own: no way out, except when a test needs one and says so.
- No push without Matt's say-so. No GitHub Actions while the repo is private.
- An installed size under 10 MB for each architecture (spec 3).
- The package build stays shell, with the OpenWrt SDKs.

## Steps

- [x] 1. `openwrt/build.sh` builds for a list of targets, and `check.sh` checks each.
- [x] 2. OpenWrt 25.12 x86-64 in QEMU: install, pages in LuCI, adoption, port config, firmware, update and removal, with simulated switches.
- [x] 3. Review in five parts: controller; network and files; shell, packages and command line; pages; documents.
- [x] 4. Each finding checked against the code before it is fixed, with a test where one makes sense.
- [x] 5. `docs/development/findings/M8-openwrt-25.12.md`, README and spec.

## Open questions

- A real switch on 25.12, an arm64 router, and a GL firmware upgrade with "keep settings" are still to be tried on hardware.

## Review findings left as they are

- The mockup pictures in `docs/development/mockups/` still show made-up MAC addresses that begin with a real Ubiquiti prefix. The text sources were changed.
- A VLAN whose only router interface is disabled is not listed, though it is still on the wire. Its number can be typed by hand.
- Each upgrade keeps offering its file until the switch checks in again. The review suggested stopping after 10 minutes, but a real switch's loader may still ask for it.
- `Restore`, `Wanted` and `Snapshots` in the controller are only used by tests.
- The bench command that records informs limits their number, not their size.
