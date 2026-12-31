# M5 scope: VLANs from OpenWrt, and the web pages

**Mode: interactive** for step 1 (on the router, with Matt), **autonomous** for steps 2 to 9, then **interactive** for step 10.

**Objective:** everything the command line does today can be done from the router's own web pages, on a laptop or a phone, by someone who has not read the manual. **On GL firmware that means GL's pages; on plain OpenWrt it means LuCI** (Matt, 29 Dec 2026). Nobody on GL should need Advanced Settings. Ports are given VLANs by name, and the names and numbers come from OpenWrt.

**Read first:** spec 5.3 (all of it), 5.4.1, 5.5, 5.8, 6.4.2 and 6.6, `docs/development/mockups/`, and the findings for P2, M3 and M4. Where the mockups and the spec differ, the spec wins.

M5 has two halves. The daemon half (steps 2 to 5) works and is tested without any page, so the end of step 5 is a good place to commit and `/clear`.

## Not in M5

| What | Where it goes |
|---|---|
| Factory reset, Release all switches | M6 |
| Things that need two switches to try: the "new switch is on the wrong VLAN" hint (6.2.2), "Revert that change" (5.3.4) | M6 |
| Firmware page, pinned version, Upgrade. M5 only shows the version | M7 |
| The page on real 25.12 | M8 |
| Creating VLANs | M9 |
| Changing the inform address, port or interface from the page. How to tell an adopted switch is still unknown (spec 16, question 7). M5 only shows them | later |

Buttons for later milestones are left out, not greyed out.

**Cut** (agreed by Matt, 29 Dec 2026):

| Cut | Why |
|---|---|
| Vendor names for unknown devices | The list is about 1 MB, and the daemon package has 0.9 MB left of its 10 MB. Show the MAC address |
| Ignore, on a waiting switch | Nothing is adopted until someone asks, so there is nothing to ignore |
| Setting the clock without asking | The banner is one click |
| Export and import of snapshots | LuCI's backup already holds the settings |
| `audit.log` (5.6) | The system log and the snapshots cover it. It was never built |
| Discovery on UDP 10001 | Switches find the router by name (P1). It was never built |

## What the router showed (29 Dec 2026, read-only checks)

- **GL has a VLAN page of its own, with a layout the spec does not list.** Each network gets its own bridge (`br-lan`, `br-guest`, `br-iot`, `br-vlan20`), with the VLAN number in a `vlan_id` option on the interface. A tagged VLAN is a port `lan.20` in that bridge, and its number is only in the name. Seen in step 1.
- GL also keeps an access mode and a VLAN for each router port, in `/etc/config/eth_ports_config_map`. Saving a GL page left VLANs made in LuCI alone, but **GL's pages do not list them.**
- `guest` (9) and `iot` (10) exist but are disabled, and are not on the LAN port. They must not be offered.
- A `ubus` call to the daemon takes about 0.04 seconds, although each one starts the program afresh. Asking every few seconds is affordable.
- The router's clock is 12 days slow, so the clock banner will be seen in real use.
- The GL theme has CSS variables for background, border, text and the main colours, so the page can follow the theme.
- LuCI adds its own version to the address of page files, not ours. After an upgrade a browser may keep running the old page.

### GL's pages can be added to

- Each of GL's pages is a menu file in `/usr/share/oui/menu.d/`, a script in `/www/views/`, and usually an RPC file in `/usr/lib/oui-httpd/rpc/`. A package can add its own.
- The script is a Vue 2.7 component, and Vue is already loaded. A component can be written in plain JavaScript with no build tools, and can hand its part of the page to our own code.
- GL checks its login before it runs an RPC file, and `root` may call all of them. So our page needs no second login.
- Its themes (default, dark, classic) use CSS variables too, with different names from LuCI's.
- A small test page showed up in the menu and worked (step 1). GL does not document any of this for others, so a GL update could change it.

## Design: VLANs

- **The daemon reads `/etc/config/network` itself,** with `uci`, and ignores changes not yet committed. It looks again whenever the file has changed, checked when a page asks and at each check-in. This needs no trigger, so it works however GL saves its settings. (The spec planned a reload trigger and `ubus`; step 2 corrects it.)
- **Four layouts:** `bridge-vlan`, 802.1q devices (named in a `device` section or just written `br-lan.20`), GL's bridge per VLAN, and swconfig. The result is one table: VLAN number, name, subnet, tagged or not.
- **The port to the switches** is the LAN interface's port. If it has several with different VLANs, `uplink_device` must say which.
- **A VLAN with no OpenWrt interface is still offered,** shown by number only.
- **Names:** GL's `display_name` if there is one, otherwise the interface name.
- **Checks, by the daemon:**

| Found | What happens |
|---|---|
| The untagged network is not VLAN 1, or VLAN 1 is tagged | Says what to fix. Port changes are refused |
| A port is being **changed** to a VLAN the router does not have | Refused |
| A saved port uses a VLAN that has since gone | Flagged. The switch keeps its config, and other ports can still be changed |
| The layout cannot be understood, or mixes two on the port | Says so. Port changes need a confirm |
| The router tags nothing | Note only |

- LED, Locate, names and Reboot are never blocked by a VLAN problem.
- The command line gets the same checks.

## Design: daemon and `rpc`

- **Staged edits live in the daemon's memory,** one set per switch, so a laptop and a phone see the same ones. They go if the daemon restarts, and the page says so. If the saved settings changed since the edit began, Apply is refused with the reason.
- **The daemon works out the change list and the warnings,** in plain words, for the bar and the cards. The page only shows them, so there is one set of rules, tested in Go.
- **Status grows:** switch name, uptime, and for each port its link, speed, counters and connected devices. All from the last inform, RAM only. After a config, the short inform without ports keeps the last known ones.
- **Connected devices** follow the display rules in 6.6. Names come from static leases, then `/tmp/dhcp.leases`, then the address from `/proc/net/arp`. Capped per port, so a big network cannot use up the memory.
- **Clock:** the daemon knows whether the time came from NTP or from a browser this boot. Setting it corrects snapshots taken earlier in the same boot.
- **Snapshots taken by hand** have a name and do not count towards the 10. Otherwise ten small edits would push out "Show day". At most 5 per switch, removable.
- **Reboot** is `{"_type":"reboot","reboot_type":"soft"}`, as UniFi sends it. It works (step 1), and the switch checks in again after about 15 seconds. That is too quick to ever show as offline, so the page watches for the uptime starting again.
- **LED and switch name are immediate** (5.3.2). The LED change leaves staged edits alone. The name is only stored on the router.

| Method | Access |
|---|---|
| `status` (extended), `switch` (one switch with ports, staged edits, warnings), `vlans`, `settings`, `snapshots` | read |
| `stage`, `discard`, `apply` (applies what is staged), `rename`, `led`, `reboot`, `snapshot_save`, `snapshot_delete`, `set_clock`, `set_log_level` | write |
| `adopt` (now with a name and a starting config), `forget`, `locate`, `restore` (now only stages) | write |

The daemon package goes to 0.5.0. `cli config apply` and `cli snapshot restore` keep working as they do.

## Design: the page

**One page, two thin wrappers.** All screens, dialogs, wording and rules are shared. Only the wrappers know which router interface they are in.

| | GL firmware | Plain OpenWrt |
|---|---|---|
| Where | "Switches" in GL's Network menu | Network › Switches in LuCI |
| Login | GL's | LuCI's |
| Calls to the daemon | A small GL RPC file in Lua, which only passes calls to `ubus` | LuCI's `rpc` |
| Colours | GL's theme variables | LuCI's theme variables |
| "Edit VLANs" link, and "what to fix" messages | GL's VLAN page and its wording | LuCI's Network pages and their wording |

- **The shared page does not use LuCI's or GL's widgets,** only plain JavaScript and our own elements and stylesheet, every class with our prefix. It asks its wrapper for five things: call a method, show a sub-page, the link to the VLAN page, the theme colours, and the firmware's wording. No fonts or files from the internet.
- **How VLANs are read depends on how they are set up, not on the firmware,** because someone can use LuCI on a GL router. **A mix of both on one port is reported as a problem,** because GL's tagged ports do not come up alongside `bridge-vlan` (step 1). On GL firmware, VLANs made in LuCI work, with a note that GL's own page does not show them.
- **The GL RPC file only passes on our own methods,** from a fixed list. It holds no logic. This is the one exception to "no Lua", because GL has no other way in.
- **If a GL update breaks the GL page,** the switches keep running, and the LuCI page is still there as a fallback. The GL package installs both.
- **Package `luci-app-unifi-unplugged`,** in `luci/`, with no compiled parts. Built by the same script for both releases, from `openwrt/name`. The script joins the shared files and the wrapper; there is no other build step. The GL files go in the `.ipk` only. The kept copy for offline reinstalls must include this package.
- Pages: Switches, one switch, Snapshots, Settings. The Adopt dialog is on the Switches page.
- **One pure file, `logic.js`,** holds everything that can go wrong without a browser: VLAN colours, text, sizes, ages, the state of the bar. The views draw what it returns.
- **Polling must not disturb an edit.** A refresh never rebuilds a field that has focus, an open menu or an open row. Rows are matched by port number or MAC, not position.
- **Waiting is normal here.** A change takes up to about 10 seconds to go out, so every button shows its in-between state ("Sending...", "Starting...", "Stopping...") straight away.
- **If the daemon does not answer,** the page says so and keeps trying. It never shows old data as current.
- **If the page and daemon versions differ,** it asks for a reload of the page.
- **All text from the network is untrusted.** Device names and hostnames are only ever added as text, never as HTML.
- **Colour is never the only sign.** The VLAN's name and number are always shown.
- Filled buttons get a visible border. Touch targets on a phone are at least 44px.

### Differences from the mockups

- A trunk has no VLAN picker. It says "VLAN 1 untagged, all others tagged".
- No auto-adopt list anywhere, and nothing about pinned firmware.
- "Identify" is called Locate.
- Isolate says "Cannot reach other isolated ports on this switch", which is what P2 measured. The mockup's "Can only reach the uplink" is wrong.
- The phone uses the row layout in 5.3.5, not the stacked cards that are drawn.
- Adopt offers two starting configs: every port a trunk, or a copy of another switch. A switch with saved settings gets those back, and the dialog says so.

## Steps

- [x] 1. **On the router, with Matt.** Make two VLANs in GL's VLAN page and record what it writes. Check that the one LAN port can carry both, tagged. Remove them, do the same in LuCI, then change something unrelated in the GL pages and see whether they survive. Add a one-line test page to GL's menu that shows the daemon's status, then remove it. Try Reboot with the bench command. Save the scrubbed network files as test data, and write `docs/development/findings/M5-vlans-and-page.md`.
- [x] 2. Correct the spec, and the web page rules in `CLAUDE.md`, which only allowed LuCI and no Lua: 5.3, 5.3.1, 5.3.2, 5.4, 5.5.1, 5.6, 5.8, 6.6, 8 and 9, for the above and for the cuts.
- [x] 3. VLAN reader and checks.
- [x] 4. Status, connected devices, clock.
- [x] 5. Staging, change list, warnings, the other new methods, and the access list.
- [x] 6. The `luci/` package: menu, build script, package check, kept copy. Both wrappers, with an empty page that loads in GL and in LuCI.
- [x] 7. Switches page and Adopt dialog.
- [x] 8. Switch page: cards, bar, confirm dialog, device table, mirror. Then the phone layout.
- [x] 9. Snapshots, Settings and the clock banner. Then `README.md`, `docs/quick-start.md` and `CLAUDE.md`.
- [x] 10. On the router, below. Done 30 Dec 2026, but for the one check left open there.

## Tests that must exist

Daemon (`go test ./...`):

- Each of the four layouts, from real files where step 1 gives them, read with the real `uci` of both releases.
- Every row of the checks table, and that a renamed network changes nothing on a switch.
- Disabled networks, and ones not on the LAN port, are never offered.
- Staged edits: kept per switch, untouched by an LED change, refused if the saved settings moved on, gone after a restart. Staging alone sends nothing and writes nothing to flash.
- Nothing is applied to an offline switch, restoring included.
- Connected devices: router, other switch, access port, trunk, and more devices than the cap.
- No key in any reply. Every write method is refused to a read-only login.
- Snapshot times are marked when the clock was not set, and corrected when it is.

Page (`node --test`, one command, written up in `CLAUDE.md`):

- Everything in `logic.js`.
- Every page draws without an error from saved replies: normal, no switches, offline, failed, daemon not answering, five ports with long names.
- A hostname holding HTML comes out as plain text.
- All of these run with both wrappers.
- A refresh during an edit leaves the text and focus alone.
- Go tests check that the saved replies match what the daemon really sends, so the two cannot drift apart.

These cannot judge how it looks. **Matt checks that on the router.**

## On the router (step 10)

Take a LuCI backup first. The bench rules in `CLAUDE.md` apply.

- [x] Install both packages offline. The switch stays managed and no reset is needed.
- [x] Laptop: every page in GL's interface, in its themes, without opening Advanced Settings or logging in twice.
- [x] The same pages in LuCI, light and dark.
- [x] A logged-out browser gets nothing from the GL RPC file.
- [x] Phone, in GL's interface over the Mango 2's Wi-Fi: the row layout, the bar and the touch targets.
- [x] Give port 2 a VLAN by name, apply it, and see a device there get an address in that VLAN.
- [x] Rename a VLAN's network in OpenWrt, then delete it: the page follows without a restart, and the port is flagged.
- [ ] Make the untagged network something other than VLAN 1: Apply is refused, with a message that says what to fix. **This can cut the laptop off from the router,** so have a phone on the Wi-Fi as a second way in, and only do it if Matt is happy to. **Not run on the hardware (30 Dec 2026):** left to the automated tests.
- [x] Edit on the laptop and watch it appear on the phone.
- [x] Unplug the switch and apply: dropped after 30 seconds, nothing saved.
- [x] LED, Locate, Reboot, rename, a named snapshot, a restore.
- [x] Factory reset and adopt from the page, with the settings coming back.
- [x] Clock banner: set it, and earlier snapshot times are corrected.
- [x] Upgrade while a page is open: it asks for a reload.
- [x] Memory after an hour with a page open (limit 15 MB), and installed size of both packages (limit 10 MB).

## As built, for step 10

Steps 3 to 9 were built on 29 Dec 2026 without the router. Only step 10 can show these:

- How any of it looks, in either interface.
- That GL's menu opens the page and its calls come through the Lua file. That file was run in the router's own Lua with a stand-in for `ubus`.
- That the kernel says "synced" when chrony on GL firmware has set the clock.
- That installing both packages reloads GL's web server without dropping the page.
- Setting the clock, and Reboot from the page.

Both packages take 9.5 MB of the 10 MB, so there is about 0.5 MB left for later milestones.

Within GL's interface the browser's Back button leaves our page, because GL's menu owns the address. The links in the page go back instead. In LuCI, Back works.

## Assumptions

- The page tests need Node. Step 6 installed it with Volta and pinned the version in `luci/package.json`. The only package from npm is `jsdom`, a stand-in browser for the tests. Nothing from npm goes on the router.
- 40 ms per call was measured with one switch and today's small status. It is measured again in step 10 with the bigger one.
- The page is only in English, in GL's interface too.
- GL's settings pages for phones (their app) are not covered, only the web pages.
- Links between two switches are tested with fake ones. The confirm dialog is built in M5, but first tried on real switches in M6.
- `uci` drops comments when the daemon saves, as now.
- On GL firmware, the quick-start tells people to make VLANs in GL's own pages (from step 1). LuCI's Interfaces page there opens with a "migration" warning, so we never link to it on GL.

## Decided (Matt, 29 Dec 2026)

- The six cuts above.
- On GL firmware the pages live in GL's own interface; on plain OpenWrt, in LuCI.
- Step 1 may change the Mango 2's network settings and add a test page to GL's menu. Set up an automatic undo on the router first.

## Open questions

- None.
