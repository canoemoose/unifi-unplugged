# Changelog

## 0.5.0 (not released yet)

First public version.

- Adopts and manages USW-Flex-Mini switches from an OpenWrt router, with no internet
- Port config: name, access or trunk, VLAN, enable or disable, isolation, mirroring
- Staged changes, snapshots, and an offer to revert
- Connected devices per port
- Firmware updates from a copy on the router, for one switch or all in turn. New versions work without a new release of this project
- Web interface in GL.iNet's menu and in LuCI, and a command line
- Packages for GL.iNet firmware (OpenWrt 22.03, `mipsel_24kc`) and for OpenWrt 25.12 (`mipsel_24kc`, `aarch64_cortex-a53`, `x86_64`)

What has been tested, and on what, is in the [README](README.md#compatibility).
