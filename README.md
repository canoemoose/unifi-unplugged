# UniFi Unplugged

A lightweight controller for UniFi switches that runs on an OpenWrt router, with no internet, cloud account or separate server.

[![Licence: MIT](https://img.shields.io/badge/licence-MIT-blue)](LICENSE)
![Status: early release](https://img.shields.io/badge/status-early%20release-orange)
![OpenWrt 22.03 to 25.12](https://img.shields.io/badge/OpenWrt-22.03%20to%2025.12-00B5E2?logo=openwrt&logoColor=white)
![Go 1.27](https://img.shields.io/badge/Go-1.27-00ADD8?logo=go&logoColor=white)
![Installed size: under 10 MB](https://img.shields.io/badge/installed%20size-%3C%2010%20MB-lightgrey)

![Page for one switch: a card for each port with its name, mode and VLAN, and a table of connected devices](docs/screenshots/switch.png)

<p align="center"><sub>One switch: port config, and what is connected to each port</sub></p>

It is made for portable kits, such as those used at live events: a travel router and a few small switches that need VLANs changed quickly on site.

> UniFi Unplugged is an independent project. It is not affiliated with, endorsed by or supported by Ubiquiti Inc. UniFi is a trademark of Ubiquiti Inc.

## Features

- **Adoption** of factory-default switches, with saved config restored on re-adoption
- **Port config:** name, access or trunk, VLAN, enable or disable, isolation, mirroring
- **VLANs read from the router**, so names and numbers are defined once
- **Staged changes:** edits are reviewed, then applied together, with confirmation from the switch
- **Snapshots** of earlier config, and an offer to revert if a change cuts a switch off
- **Connected devices** per port, with hostname, IP address, traffic and errors
- **Locate, LED, reboot, factory reset and forget**
- **Firmware updates** from a copy on the router, so they work offline: one switch, or all in turn with the furthest from the router first. Older versions can be installed too
- **Web interface** inside the router's own, on desktop and phone, plus a command line over SSH

![Overview of three switches, with each port coloured by VLAN](docs/screenshots/switches.png)

<p align="center"><sub>All switches, with each port in the colour of its VLAN</sub></p>

<p><img src="docs/screenshots/settings.png" alt="Settings: firmware updates for each switch or all of them, and the firmware versions kept on the router" width="77.09%"><img src="docs/screenshots/phone.png" alt="The page for one switch on a phone" width="22.91%"></p>

<p align="center"><sub><b>Left:</b> firmware updates, for one switch or all of them. <b>Right:</b> one switch, on a phone.</sub></p>

The screenshots show example data.

## Compatibility

### Switches

| Model | Status |
|---|---|
| USW-Flex-Mini | Supported. Tested on firmware 2.1.6.762 and 2.1.3.755. Other versions can be installed, and are marked as not tested |
| US-8, US-8-60W | Planned. Larger switches are expected to follow, as they share a config format |
| Other UniFi switches | Listed when they check in, but cannot be adopted |

### Routers

| Your router | Package to download | Tested |
|---|---|---|
| GL.iNet Mango 2 | `mipsel_24kc.ipk` | On the router, with a real switch |
| GL.iNet Beryl AX, Flint 2, Spitz AX | `aarch64_cortex-a53.ipk` | In a virtual machine only |
| Any other with OpenWrt 22.03 to 24.10 | `.ipk` for its architecture | In a virtual machine only |
| Any other with OpenWrt 25.12 | `.apk` for its architecture | In a virtual machine only |

To find the architecture of a router, run `. /etc/openwrt_release; echo $DISTRIB_ARCH`. There are packages for `mipsel_24kc`, `mips_24kc`, `aarch64_cortex-a53`, `arm_cortex-a7_neon-vfpv4` and `x86_64`. Others need [a build of their own](#build-the-packages).

The [test results](docs/development/findings/M9-more-routers.md) list each version and architecture tried. The packages need about 10 MB of flash, so routers with 16 MB or less are out. The daemon uses up to about 15 MB of RAM.

## Limitations

- This is an early release. One real switch has been tested; kits of up to ten switches, and updating several in turn, have been tested with simulated ones.
- If a switch does not come back after a firmware update, see [recovery](docs/recovery.md). Those steps have not been tested yet.
- **A switch can have one controller only.** A switch managed by another UniFi controller must be factory reset before adoption.
- A Flex Mini trunk carries VLAN 1 untagged and all other VLANs tagged. It cannot carry a chosen set.
- Switches are managed on VLAN 1, which must be untagged on the router's LAN port.
- The router must be the DHCP and DNS server for the switches. A new switch finds it by looking up the name `unifi`. UniFi's broadcast and multicast discovery is not used.
- Changes are not rolled back automatically. If a change cuts a switch off from the router, it may need a factory reset by button.
- Routing, Wi-Fi and access points are not managed.

## Installation

**Back up the router first.**

Download the two packages for your OpenWrt version from the [Releases](../../releases) page, or [build them](#build-the-packages):

- `unifi-unplugged`: the controller. Its file name ends in the package architecture of the router
- `luci-app-unifi-unplugged`: the web interface, the same for every architecture

`SHA256SUMS` has their checksums. Copy both to the router and install them together. The router needs no internet connection.

GL.iNet firmware, and OpenWrt 22.03 to 24.10 (`.ipk`). OpenWrt itself is at `192.168.1.1`:

```sh
scp -O *-openwrt-22.03*.ipk root@192.168.8.1:/tmp/
ssh root@192.168.8.1 'opkg install /tmp/*unifi-unplugged-*.ipk'
```

OpenWrt 25.12 (`.apk`):

```sh
scp -O *-openwrt-25.12*.apk root@192.168.1.1:/tmp/
ssh root@192.168.1.1 'apk add --allow-untrusted /tmp/*unifi-unplugged-*.apk'
```

Then log in to the router and open **Network › Switches**. The [quick start](docs/quick-start.md) covers adoption, port config, firmware, troubleshooting, router upgrades and removal. The [command-line reference](docs/command-line.md) covers use over SSH.

## How it works

```mermaid
flowchart LR
    browser[Browser] --> web[Router's web interface]
    web --> daemon[unifi-unplugged daemon]
    openwrt[OpenWrt VLANs and DHCP] --> daemon
    daemon <-->|inform protocol, port 8080| switches[UniFi switches]
```

- Switches check in to the router over HTTP on port 8080, using UniFi's inform protocol. The daemon answers with config and commands.
- The router resolves the name `unifi` to itself, so a factory-default switch finds the controller. A Flex Mini that has an address from the router but does not check in within a minute is told where to go over its port 22.
- If port 8080 is in use, as on GL.iNet firmware, the daemon listens on 8088 and redirects LAN traffic for 8080 to it. A watchdog removes the redirect if the daemon stops.
- The daemon listens on the LAN address only, and changes no saved router config except its own file.
- Switches keep working with their last config when the router is off.

## Security

- Each adopted switch gets its own management key, stored in `/etc/unifi-unplugged/` on the router. Keys are not logged or shown.
- **Router backups contain these keys.** Anyone who has them can control the switches.
- To report a vulnerability, see [SECURITY.md](SECURITY.md).

## Bugs and questions

Open an [issue](../../issues). For a bug, include the version (on the Settings page), the router and its firmware, the switch model, and the log: `logread -e unifi-unplugged`. **Do not include router backups or keys.** Please open an issue before a pull request, so the change can be discussed first.

Changes in each version are in the [changelog](CHANGELOG.md).

## Development

| Path | Contents |
|---|---|
| `daemon/` | Controller and bench tools, in Go |
| `luci/` | Web interface, in plain JavaScript |
| `openwrt/` | Package definitions and build script |
| `test/` | Test fixtures, virtual machines, and a script to fetch test tools |
| `docs/` | User guides |
| `docs/development/` | Design, test results and work notes |

To find your way around the code, start with [how it fits together](docs/development/README.md).

### Set up a PC

You need 64-bit (x86) Debian or Ubuntu. On Windows, use Ubuntu in [WSL 2](https://learn.microsoft.com/windows/wsl/install), with the repo in the Linux file system, not under `/mnt/c`. It is developed and released on Ubuntu 26.04; others have not been tried.

1. Install the tools:

   ```sh
   sudo apt install build-essential cmake curl gawk git libjson-c-dev python3-setuptools rsync unzip zstd
   ```

2. Install [Go](https://go.dev/doc/install). Any version from 1.21 fetches the one that `daemon/go.mod` names.
3. Install [Volta](https://volta.sh), which fetches the Node version that `luci/package.json` names. Node is only for the tests of the web pages.
4. Get the code, and the OpenWrt programs that the tests use. They go into `~/openwrt-sdk/host`, and nothing is installed on the PC:

   ```sh
   git clone https://github.com/canoemoose/unifi-unplugged.git
   cd unifi-unplugged
   test/tools/get-tools.sh
   (cd luci && npm install)
   ```

### Run the tests

They need no router or switch:

```sh
(cd daemon && go test ./...)   # controller
(cd luci && npm test)          # web pages
```

On Ubuntu outside WSL, the controller's tests may fail with "Operation not permitted". They need namespaces, which this allows until the next restart: `sudo sysctl -w kernel.apparmor_restrict_unprivileged_userns=0`.

### Build the packages

After [setting up the PC](#set-up-a-pc), fetch the two OpenWrt SDKs once (400 MB, into `~/openwrt-sdk`), then build:

```sh
openwrt/get-sdks.sh
openwrt/build.sh           # all architectures
openwrt/build.sh x86_64    # only one
```

The packages are written to `dist/`. For another architecture, add a line to the list in `openwrt/build.sh`.

### Try a change

The controller needs OpenWrt. `test/vm/vm.sh` runs it in a virtual machine, with the packages you built:

```sh
sudo apt install qemu-system-x86   # once
openwrt/build.sh x86_64
test/vm/vm.sh start
test/vm/vm.sh install
```

Then add simulated switches. `fakeswitch` acts as one or more Flex Minis, and runs until you press Ctrl+C:

```sh
cd daemon && go run ./cmd/fakeswitch -url http://127.0.0.1:18000/inform -n 4
```

Open <http://127.0.0.1:18100>, log in as `root` with no password, and go to **Network › Switches**. For the command line, use `test/vm/vm.sh ssh`. To end, `test/vm/vm.sh stop`: the next start is from a fresh disk.

The virtual machine cannot reach the internet or a real switch. For those, and for the page in GL.iNet's interface, install the packages on a router. `fakeswitch` works with a router too: give it the router's address and port 8080.

### Check everything

`test/vm/check.sh` installs the packages on 13 combinations of architecture and OpenWrt version, and tests each with simulated switches. It also needs `qemu-system-arm` and `qemu-system-mips`, and packages for all architectures.

## Credits

Knowledge of the protocol comes from published community documentation, open-source projects and traffic observed from the author's own switch. This project contains no Ubiquiti code or firmware, and its authors did not disassemble Ubiquiti firmware. One source, Flex Direct, derived its list of Flex Mini config keys from static analysis of the firmware.

This project uses code from:

- [unifi-emu](https://github.com/oddparts/unifi-emu) by James Braid (MIT): inform packet format, and simulated devices for the tests
- [Flex Direct](https://github.com/0raculo/usw-flex-mini-direct) by 0raculo (MIT): Flex Mini config format, and adoption over port 22, rewritten in Go

Their licences are in [THIRD_PARTY_NOTICES.md](THIRD_PARTY_NOTICES.md).

The design also draws on facts published by these projects. No code was taken from them:

- [dragoman](https://github.com/wmcparla/dragoman) by wmcparla (GPL-3.0): what a UniFi controller sends, and in what order
- [disunified](https://github.com/TechBlueprints/disunified) by TechBlueprints (MIT): what larger UniFi switches send and accept
- [open-unifi](https://github.com/lucavb/open-unifi) by lucavb (MIT): how a controller changes a device's key
- [unifi-openwrt](https://github.com/antoniocosta/unifi-openwrt) by antoniocosta (GPL-2.0): controller commands
- [The unofficial guide to UniFi](https://jrjparks.github.io/unofficial-unifi-guide/) by jrjparks (Apache-2.0): packet layout
- [Exploring the Ubiquiti USW Flex Mini](https://jade.wtf/tech-notes/usw-mini/) on Jade.WTF: hardware, and how the switch looks for a controller
- [usw-flex-mini](https://github.com/finngineering/usw-flex-mini) by finngineering: hardware, and how the switch keeps its config
- [RTLPlayground](https://github.com/andrebrait/RTLPlayground/pull/30), adoption work by andrebrait (MIT): details of the management config

### Similar projects

- [OpenInform](https://github.com/open-inform/openinform) (AGPL-3.0): a self-hosted controller for larger UniFi switches and access points

## Licence

[MIT](LICENSE)
