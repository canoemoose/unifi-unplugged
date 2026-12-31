# M9: more routers

31 Dec 2026. Virtual machines with simulated switches, and GL.iNet's firmware files read on a PC. **None of this was on a real router.** Packages 0.5.0-56 to 0.5.0-58.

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

## One package for many versions

The program is built by Go and needs nothing from OpenWrt's toolchain, so one SDK for each package format makes all architectures.

| OpenWrt | Architecture | Package | Result |
|---|---|---|---|
| 21.02.7 | `x86_64` | `.ipk` | Works, with the iptables redirect |
| 23.05.6 | `x86_64` | `.ipk` | Works |
| 24.10.8 | `x86_64`, `mips_24kc` | `.ipk` | Works |
| 25.12.7 | `mips_24kc`, `arm_cortex-a7_neon-vfpv4` | `.apk` | Works |

Installed, adopted two simulated switches, changed a port, killed the daemon and restarted the router. On `mips_24kc` and 32-bit ARM also a switch firmware update. For 32-bit ARM the image is `arm_cortex-a15_neon-vfpv4`, so the architecture was added by hand, with an emulated Cortex-A7.

The iptables redirect on 21.02: it survives a firewall reload, is put back within 5 s after all rules are cleared, goes when the daemon freezes, so that LuCI answers, and leaves nothing after a stop or removal.

Peak memory with a firmware upload was 13.9 to 15.0 MB. The highest was `mips_24kc`, which is at the limit of 15 MB (spec 3).

## Not known

- Whether the page draws well in GL's interface on the other routers, and whether VLANs made there are read correctly.
- Anything about the Spitz (X750) beyond its firmware file. It is not one we aim for: the Spitz AX is (Matt).
- The automatic tests cover the nftables redirect only. The iptables one was tried by hand in the VM.
