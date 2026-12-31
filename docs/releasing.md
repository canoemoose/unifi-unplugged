# Releases

## Before each release

1. Set the version in `openwrt/name`, and write it up in `CHANGELOG.md`.
2. Run all tests: `go test ./...` in `daemon/`, `npm test` in `luci/`.
3. Run `openwrt/build.sh`. It builds and checks every package.
4. Install each package set and go through the list below. A set that was not tried is marked so in the README.

   | Packages | Where |
   |---|---|
   | 22.03 `mipsel_24kc` | Mango 2 with GL.iNet firmware and a real switch |
   | 25.12 `x86_64`, `mipsel_24kc`, `aarch64_cortex-a53` | Virtual machine with simulated switches, or a real router |

5. Bring the README's compatibility tables up to date.
6. Tag it, and attach all packages, `SHA256SUMS`, `LICENSE` and `THIRD_PARTY_NOTICES.md` to the GitHub release.

What to go through:

- install over the last release: switches online again, config the same
- adopt a switch, change a port, apply
- open the web pages: Switches, one switch, Settings
- update switch firmware
- restart the router: switches online again
- remove the packages

## When Ubiquiti releases switch firmware

Nothing has to be released here: the version can be downloaded or uploaded straight away, marked "not tested".

1. Upload the file. If it is refused as "not a firmware file for this model", its layout has changed: see `daemon/internal/firmware/image.go`.
2. Install it on a real switch. Check adoption, VLANs on access and trunk ports, port off, isolation, mirroring, locate and LED. Then go back to the version before.
3. Add it to `known` and `tested` in `daemon/internal/firmware/known.go`, and to the README.

## When OpenWrt has a release

- **Same series** (25.12.x): the same packages should do. Try them in a VM.
- **New series:** add its SDK to the list in `openwrt/build.sh`, build, and go through the list above. Look first at what we depend on: the package format, nftables, rpcd and LuCI.

## When GL.iNet has a release

The page uses GL's own menu, login and RPC files, which are not a published interface, so any release can break it. LuCI and the command line do not depend on them.

1. Check which OpenWrt it is based on. If that changed, treat it as a new OpenWrt series.
2. Back up, upgrade the Mango 2 with "keep settings", reinstall from `/etc/unifi-unplugged/pkg/`, and go through the list above.
3. Update the version in the README.
