# M8: OpenWrt 25.12 in a virtual machine, and more architectures

## Setup

31 Dec 2026. OpenWrt 25.12.7 `x86/64` (the official image, checksum verified) in QEMU 10.2.1 with software emulation, 2 CPUs and 256 MB RAM. The VM had a closed network: reachable from the PC, no way out. Packages 0.5.0-52 to 0.5.0-54, built with the 25.12.7 SDK. The switches were simulated (`fakeswitch`, three in a chain). No real switch, and nothing was changed on the Mango 2; two firmware images were read from it for the test.

## What was done and seen

| Test | Result |
|---|---|
| `apk add` with no internet | Works. The image already has every package it needs. apk prints warnings about its lists, which can be ignored (`--no-network` avoids them) |
| Discovery, adoption, a chain of three | Works |
| VLANs from a `bridge-vlan` setup | Read correctly, tagged and untagged |
| Port config, apply, snapshot, rename, export | Works |
| Daemon killed | Back in about 5 s |
| Daemon frozen | Restarted by the watchdog after 34 s |
| Router reboot | Service, redirect and all switches back by themselves |
| LuCI set to port 8080 too | Daemon moves to 8088 with the redirect, as on GL firmware. LuCI itself only gets the port after a restart of the router, because the daemon still had it at the time |
| Page in LuCI, seen in Edge | Works: overview, one switch, Settings, desktop and phone width, dark theme |
| Calls without a login | Refused |
| Firmware from a file, upgrade and update all | Works. A file that is cut short is refused |
| Factory reset | Sent to the switch, and reported as in progress |
| Package upgrade, 0.5.0-53 to -54 | Daemon restarted, everything kept |
| Router firmware upgrade, twice in a row, keeping settings | See below |
| Removal | Only settings, keys, snapshots and firmware images stay |
| Hostile requests: 40 small packets that decompress to 15 MB, 150 connections with endless headers | Same process, peak 16 MB |

Memory: 9.7 MB with three switches, 15.3 MB after two firmware uploads and upgrades. That is a 64-bit system, which needs more than the Mango 2.

## A second router upgrade lost the keys

`sysupgrade` keeps what the files in `/lib/upgrade/keep.d/` list. Ours belongs to the package, and an upgrade removes the package. So the first upgrade kept `/etc/unifi-unplugged/`, and a second one, without a reinstall in between, deleted it with every switch key (seen with 0.5.0-52).

The list now names itself. With 0.5.0-53, two upgrades in a row kept the keys, names, snapshots and both package files. Reinstalling them from `/etc/unifi-unplugged/pkg/` took 2 s, and the switches were online again with no reset.

## Other architectures

- `aarch64_cortex-a53` and `x86_64` packages are built and checked like the others: 8.2 MB and 8.9 MB installed.
- Both were then tried in virtual machines with OpenWrt 25.12.7, and so was `mipsel_24kc` (31 Dec 2026, packages 0.5.0-55 and -56): install without internet, adoption of two simulated switches in a chain, port changes, firmware from a file and an upgrade with it, a killed daemon, a package upgrade, a router restart and removal. All worked. Peak memory 9.2 to 9.7 MB in normal use, and 14.2 MB with a firmware upload and upgrade.
- The `mipsel_24kc` VM is OpenWrt's `malta/le` with an emulated MIPS 24Kc, so the architecture is the real one. For arm64, OpenWrt's `armsr/armv8` image was used with an emulated Cortex-A53. That image is `aarch64_generic`, so `aarch64_cortex-a53` had to be added to `/etc/apk/arch` by hand.
- LuCI was not opened in a browser on these two. The page is the same file as on x86-64.
- OpenWrt has several arm64 package architectures, and apk only installs the matching one. Another one needs its SDK and a line in `openwrt/build.sh`.

## Outcome

OpenWrt 25.12 works, in a VM with simulated switches. Not known:

- a real switch on a 25.12 router;
- any real arm64 or `mipsel_24kc` router on 25.12;
- a GL firmware upgrade with "keep settings". The same list is used, but GL's own upgrade page was not tried.

## What is in a switch firmware file

31 Dec 2026, on a PC, with the 10 releases on Ubiquiti's public list. The layout is described by Flex Direct: components, segments with a CRC-32 each, and a signature at the end.

- Releases 2.0.9, 2.1.0, 2.1.3 and 2.1.6: every CRC is right, the version inside is the one on the list, and the size of the image is exact.
- One changed bit at about 1000 places in 2.1.3 and 2.1.6, outside the signature: found every time.
- Releases 2.0.0 and older have another layout, and are only recognised by checksum.
- Whether the switch checks the signature is not known.
