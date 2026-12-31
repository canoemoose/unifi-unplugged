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

| Router | Firmware | Status |
|---|---|---|
| GL.iNet Mango 2 (GL-MG1300) | GL.iNet 4.11 (OpenWrt 22.03) | **Tested** on the router, with a real switch |
| Beryl AX (GL-MT3000), Flint 2 (GL-MT6000), Spitz AX (GL-X3000) | GL.iNet 4.11 (OpenWrt 21.02) | Not yet tested on these routers. Their package is tested on OpenWrt 21.02 in a VM |
| Any with an architecture below | OpenWrt 22.03 to 25.12 | See below |

Where the packages for each architecture have been tested:

| Architecture | For example | `.ipk`: GL.iNet, OpenWrt 22.03 to 24.10 | `.apk`: OpenWrt 25.12 |
|---|---|---|---|
| `mipsel_24kc` | MediaTek MT7621, MT7628 | **Router**: Mango 2 | VM |
| `aarch64_cortex-a53` | MediaTek Filogic (MT7981, MT7986) | VM: 21.02, 22.03 | VM |
| `mips_24kc` | Qualcomm Atheros AR and QCA9500 series | VM: 24.10 | VM |
| `arm_cortex-a7_neon-vfpv4` | Qualcomm IPQ40xx | VM: 24.10 | VM |
| `x86_64` | PCs and virtual machines | VM: 22.03, 23.05, 24.10 | VM |

**Router** is a real router with a real switch. **VM** is a virtual machine with simulated switches: install, adoption, a port change, a switch firmware update, a restart and removal.

To see the architecture of a router: `. /etc/openwrt_release; echo $DISTRIB_ARCH`. Others need [a build of their own](#build-the-packages).

The packages need about 10 MB of flash, so routers with 16 MB or less are out. The daemon uses up to about 15 MB of RAM.

## Limitations

- This is an early release. One real switch has been tested; kits of up to ten switches, and updating several in turn, have been tested with simulated ones.
- If a switch does not come back after a firmware update, see [recovery](docs/recovery.md). Those steps have not been tested yet.
- **A switch can have one controller only.** A switch managed by another UniFi controller must be factory reset before adoption.
- A Flex Mini trunk carries VLAN 1 untagged and all other VLANs tagged. It cannot carry a chosen set.
- Switches are managed on VLAN 1, which must be untagged on the router's LAN port.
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
| `test/` | Test fixtures, and a script to fetch test tools |
| `docs/SPEC.md` | Design |
| `docs/findings/` | Results of hardware tests |

### Run the tests

Tests run on Debian or Ubuntu and need no hardware. Fetch the OpenWrt tools they use once (into `~/openwrt-sdk/host`):

```sh
test/tools/get-tools.sh
```

Controller, with Go 1.27.4 or later:

```sh
cd daemon && go test ./...
```

Web interface, with the Node version in `luci/package.json` ([Volta](https://volta.sh) selects it):

```sh
cd luci && npm install && npm test
```

### Simulate switches

`fakeswitch` acts as one or more Flex Minis, so you can try the controller without real ones:

```sh
cd daemon && go run ./cmd/fakeswitch -url http://192.168.8.1:8080/inform -n 4
```

### Build the packages

Put two OpenWrt SDK archives for `ramips/mt7621` in `~/openwrt-sdk`: 22.03.4 and 25.12. They make the packages for every architecture. Then run:

```sh
openwrt/build.sh           # all architectures
openwrt/build.sh x86_64    # only one
```

The packages are written to `dist/`. For another architecture, add a line to the list in `openwrt/build.sh`.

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
