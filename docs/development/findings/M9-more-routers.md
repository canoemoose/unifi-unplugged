# M9: more routers

31 Dec 2026. Virtual machines with simulated switches, and GL.iNet's firmware files read on a PC. Only the last section was on a real router. Packages 0.5.0-56 to 0.5.0-59.

## GL.iNet firmware

The current files from GL's download server, checksums verified, unpacked and read.

| Router | GL version | OpenWrt | Architecture | Firewall |
|---|---|---|---|---|
| Mango 2 (MG1300) | 4.11.2 | 22.03.4 | `mipsel_24kc` | nftables |
| Spitz (X750) | 4.3.31 | 22.03.4 | `mips_24kc` | nftables |
| Beryl AX (MT3000) | 4.11.5 | 21.02 | `aarch64_cortex-a53` | iptables |
| Flint 2 (MT6000) | 4.11.5 | 21.02 | `aarch64_cortex-a53` | iptables |
| Spitz AX (X3000) | 4.11.0 snapshot | 21.02 | `aarch64_cortex-a53` | iptables |
| Opal (SFT1200) | 4.8.5 | 18.06, kernel 4.14 | `mips_siflower` | iptables |

- All have the folders that our page needs: views, menu, RPC and validator.
- **LuCI is not installed** in any of them. `/usr/bin/init_luci.sh` does it when someone first opens it, from files on the router or, on the X750, from the internet.
- **`rpcd` is turned off** until then (`/etc/uci-defaults/gl-luci`).
- The Opal is dropped (Matt): its base is too old, and OpenWrt 25.12 has no build for its chip.

## Three faults on a GL router where LuCI was never opened

Matt's Mango 2 had LuCI from the start, so none of these showed.

| Fault | Now (0.5.0-57) |
|---|---|
| The page package needed `luci-base`, so installing without internet failed. Shown with opkg and the Mango 2's factory package list | The `.ipk` does not name it |
| `rpcd` was off, so the page would get no answers | Turned on and started at install |
| Port 8080 was free, so the daemon took it, and LuCI could not start later | On GL firmware the daemon always leaves 8080 to LuCI, and uses 8088 with the redirect |

Tried on OpenWrt 23.05 with `rpcd` off, LuCI's web server stopped and GL's folder made: the calls work, and LuCI starts on 8080 afterwards.

0.5.0-57 and -58 told GL firmware by the folder `/usr/lib/oui-httpd`. The `.ipk` puts a file there on every router, so plain OpenWrt got 8088 and the redirect too: switches worked, but LuCI was looked for where it is not. Since 0.5.0-59 it is `/etc/glversion`, which all the GL images above have.

## One package for many versions

The program is built by Go and needs nothing from OpenWrt's toolchain, so one SDK for each package format makes all architectures.

All with 0.5.0-59, and again with 0.5.0-60 (the same, built with Go 1.27.5), from a fresh disk each:

| OpenWrt | `.ipk` | `.apk` |
|---|---|---|
| 21.02.7 | `aarch64_cortex-a53`, made to look like a fresh GL router | |
| 22.03.4 | `aarch64_cortex-a53`, `x86_64` | |
| 23.05.6 | `x86_64` | |
| 24.10.8 | `x86_64`, `mipsel_24kc`, `mips_24kc`, `arm_cortex-a7_neon-vfpv4` | |
| 25.12.7 | | all five |

Each one: install without internet, adopt two simulated switches, turn a port off, upload firmware and update a switch, kill the daemon, restart the router, remove the packages. All worked, with no errors in the log. After the daemon was killed, both switches were online again in 4 to 9 s.

OpenWrt's images are for `arm_cortex-a15_neon-vfpv4` (32-bit ARM) and `aarch64_generic` (64-bit, 25.12), so there our architecture was added by hand, and the emulated processor was a Cortex-A7 and a Cortex-A53.

The iptables redirect on 21.02: it survives a firewall reload, is put back within 5 s after all rules are cleared, goes when the daemon freezes, so that LuCI answers, and leaves nothing after a stop or removal (0.5.0-58, `x86_64`).

Peak memory with a firmware upload and update: 13240 to 15488 kB. The limit is 15 MB, or 15360 kB (spec 3): one of the 13 runs, `mipsel_24kc` on 24.10, went 128 kB over it.

## Not known

- Whether the page draws well in GL's interface on the other routers, and whether VLANs made there are read correctly.
- Anything about the Spitz (X750) beyond its firmware file. It is not one we aim for: the Spitz AX is (Matt).
- The automatic tests cover the nftables redirect only. The iptables one was tried by hand in the VM.

## On the Mango 2

0.5.0-59 was installed on 31 Dec 2026 over 0.5.0-55, after a backup. The daemon was stopped for 10 s, and the real switch was in sync 4 s after it started. The switch's exported config and the router's settings were the same before and after. The redirect to 8088 is in place, and LuCI and GL's pages answer. Nothing else on the router was changed.

0.5.0-60, the packages that GitHub built for the 0.5.0 release, was installed on 31 Dec 2026 over 0.5.0-59, after a backup.
