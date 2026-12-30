# M5 step 10: the web pages on the Mango 2

Started 29 Dec 2026. GL firmware 4.11.2, WAN unplugged, one Flex Mini (firmware 2.1.6.762). The PC reaches the router through the switch's port 5.

## Changes made on the router

- Backup taken first with `sysupgrade -b`, kept outside the repo because it holds the switch keys.
- Both 0.5.0-1 packages installed with one `opkg install`, over 0.4.0-2. The copies in `/tmp` were deleted afterwards.

## Results

| Check | Result |
|---|---|
| Install both offline | Works. The daemon was away for 10 seconds |
| Switch after the upgrade | In sync at its first check-in, same config version, no reset |
| Kept copies | Both packages are in `/etc/unifi-unplugged/pkg/` |
| GL's RPC file, through GL's web server | Answers with the real status |
| The same from the PC with no login, for `status` and `reboot` | "Access denied" for both |
| Memory just after starting | 5.5 MB |
| Clock | Shown as not set, which is right: no internet since the router started |
| The page in GL's interface, seen by Matt | Opens, "generally good" |
| Clock banner | Matt set the clock from it, and the router then had the right time. Correcting an older snapshot's time is not tried yet |

## Found and fixed

- **Every command showed "The switch controller is not answering", although it worked.** A command that works answers with nothing in it. GL's Lua sends that as `[]`, not `{}`, and the page took a list for no answer. The stand-in for GL in the page tests had it the wrong way round, so they passed; it now does what the router does. Fixed in 0.5.0-2, installed the same evening.
- **LuCI showed the same message, for its own reason** (Matt). Its web server leaves an empty reply out altogether (`uhttpd` 23977554, `ubus.c`), and LuCI's `rpc.js` then gives the page the status, 0. The daemon now answers `{"ok": true}` to a command that worked, so there is always something to pass on. In 0.5.0-6.
- **The LED button did not look like an on/off setting** (Matt). It is now a slider. In 0.5.0-6.
- **The box around a port's or switch's name stuck out 9px to the left** of what is under it (Matt). A line under the name instead (0.5.0-3) was too far from the text and did not look editable. It is now text with a pencil beside it, and becomes a field when pressed. In 0.5.0-4.
- **A switch's name jumped in size when pressed** (Matt), as the field was taller, wider and not bold. Port names did not. The field now takes exactly the text's place, measured in Edge. In 0.5.0-5.
- **The "different version" banner works,** but it talked about installing packages when the router had simply been updated (Matt). It now says that only if a freshly opened page still does not match. In 0.5.0-4.

## Tried by Matt in GL's interface with 0.5.0-2, all good

Locate on and off, LED off and on, renaming the switch, naming a port and applying it, taking a named snapshot, and restoring an older one as unsaved changes and discarding them.

## Other interfaces

- LuCI: works (Matt), apart from the message above.
- Phone: "seems sensible" (Matt).

## VLANs, with the router's WAN port as the device on port 2

Matt cabled switch port 2 to the router's WAN port. As in P2, WAN was turned off first (`ifdown wan`), then only its link was turned on, so it never had an address. **To undo: unplug the cable, then `ifup wan`.**

Changes on the router, each with the 5-minute automatic undo running until it was checked: VLANs 20 `show` (10.20.0.1/24) and 30 `lighting` (10.30.0.1/24) made with the functions behind GL's pages, and both put on the LAN port. `show` was later renamed, renamed back, and removed. `/tmp/m5undo/` holds the old settings and the bench tools until the next reboot.

| Check | Result |
|---|---|
| New VLANs, with a page asking | Shown by name, without restarting the daemon |
| Port 2 set to `show` through GL's RPC file | Confirmed after 14 seconds |
| A device there asks for an address | Gets 10.20.0.240, from `show` |
| The page, about port 2 | Shows the device's name, address and MAC |
| Router to port 2, 200 test frames each | VLAN 20: all arrive, untagged. VLAN 30 and untagged: none |
| Port 2 to router, untagged | All arrive in VLAN 20 |
| Port 2 to router, already tagged 30 | All arrive tagged 20, so they stay in `show` and do not reach `lighting` |
| Putting a port on VLAN 40 | Refused: "the router has no VLAN 40 on the port to the switches" |
| `show` renamed in OpenWrt | New name at the next request. Nothing was sent to the switch |
| `show` deleted | Port 2 is flagged, stays on VLAN 20 and in sync. Port 3 could still be changed |

**The PC lost the router for longer than in step 1:** about 25 seconds and then 10 while the two VLANs were made, and three times for about 6 seconds while one was removed. Step 1 saw no gap for adding a VLAN. The cause was not looked into. The switch stayed adopted throughout.

Afterwards the cable was unplugged and WAN turned back on (`ifup wan`). Still in place for later checks: VLAN 30 `lighting` on the router, port 2 on VLAN 20 and port 3 on VLAN 30.

## Checked by Matt on the page

- The warning about port 2's missing VLAN is clear. The text in the closed VLAN menu is cut off, which Matt accepts because the line below it says the same.
- An edit on one screen appears on the other.
- Reboot from the page works.
- An edit applied with the switch's power out is dropped, and the page says so.
- The MAC address wrapped in the connected devices table. In 0.5.0-7 the table has the full width, with mirroring below it, and is titled "Connected devices".
- LuCI's commands no longer show the "not answering" message, and both themes were checked.
- The laptop on port 5 showed only as "1 device". Spec 6.6 gave a trunk a count and no names, and every port starts as a trunk. In 0.5.0-8 a trunk lists its devices like any other port.
- Port mirroring belongs with the ports. In 0.5.0-8 it is one line under the port cards, and the last row on a phone. The explanation that made it wrap is gone (0.5.0-10), and the two ports have a coloured border and label.
- A device took three lines in the table, because GL's styling gives every column the same width. In 0.5.0-9 it takes one.

**A VLAN the router takes no part in,** only between switch ports, was raised by Matt. The page offers only VLANs that are on the router's LAN port. A network there with DHCP off should do the job, but that has not been tried, and the router would still have an address in it.
