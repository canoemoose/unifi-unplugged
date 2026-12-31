# Releases

## Before each release

1. Set the version in `openwrt/name`, and write it up in `CHANGELOG.md`, with "(not released yet)" after the version.
2. Check for a newer Go (`go` line in `daemon/go.mod`), `unifi-emu` and GitHub Actions steps. The release stops if Go or a package has a known security hole.
3. Run all tests: `go test ./...` in `daemon/`, `npm test` in `luci/`.
4. Run `openwrt/build.sh`. It builds and checks every package.
5. Install each package set and go through the list below. A set that was not tried is marked so in the README.

   | Packages | Where |
   |---|---|
   | `.ipk` | Mango 2 with GL.iNet firmware and a real switch. The other GL.iNet routers in the README, if they are at hand |
   | `.ipk` | Virtual machines: 21.02 (it has iptables, not nftables), 23.05 and 24.10 |
   | `.apk` | Virtual machine with 25.12 |
   | Each architecture | Once, in a virtual machine or on a router |

6. Bring the README's compatibility tables up to date.
7. In `CHANGELOG.md`, put the date in place of "not released yet". Commit and push.
8. Tag that commit with `v` and the version, such as `v0.5.0`, and push the tag. GitHub then runs all tests, builds the packages and makes a **draft** release with everything attached (`.github/workflows/release.yml`). It stops if the tag, `openwrt/name` and the changelog do not agree.
9. Install the packages from the draft on the Mango 2, as they are the ones people will get. Then publish the draft on GitHub.

To try the tests and the build on GitHub without a release: **Actions › Release › Run workflow**.

What to go through:

- install over the last release: switches online again, config the same
- adopt a switch, change a port, apply
- open the web pages: Switches, one switch, Settings
- update switch firmware
- restart the router: switches online again
- remove the packages
- on GL.iNet firmware, also on a router where LuCI was never opened: the page works, and LuCI can still be opened afterwards

## When Ubiquiti releases switch firmware

Nothing has to be released here: the version can be downloaded or uploaded straight away, marked "not tested".

1. Upload the file. If it is refused as "not a firmware file for this model", its layout has changed: see `daemon/internal/firmware/image.go`.
2. Install it on a real switch. Check adoption, VLANs on access and trunk ports, port off, isolation, mirroring, locate and LED. Then go back to the version before.
3. Add it to `known` and `tested` in `daemon/internal/firmware/known.go`, and to the README.

## When OpenWrt has a release

- **Same series** (25.12.x): the same packages should do. Try them in a VM.
- **New series:** see if the packages install and work as they are. If not, add its SDK to the list in `openwrt/build.sh`, build, and go through the list above. Look first at what we depend on: the package format, nftables, rpcd and LuCI.

## When GL.iNet has a release

The page uses GL's own menu, login and RPC files, which are not a published interface, so any release can break it. LuCI and the command line do not depend on them.

1. Check which OpenWrt it is based on. If that changed, treat it as a new OpenWrt series.
2. Back up, upgrade the Mango 2 with "keep settings", reinstall from `/etc/unifi-unplugged/pkg/`, and go through the list above.
3. Update the version in the README.
