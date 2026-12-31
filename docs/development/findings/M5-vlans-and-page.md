# M5: VLANs on the router, and a page in GL's interface

Step 1 is done. The plan is step 1 of `docs/development/m5-scope.md`.

## Setup

29 Dec 2026, same bench as `M4-package.md`: Mango 2, GL firmware 4.11.2, package 0.4.0-2, one adopted Flex Mini in sync. A backup of the router's settings from before this is on Matt's PC, not in the repo.

## Changes on the Mango 2

All undone. At the end every settings file was compared with the copy from before, and all matched.

- A test page in GL's menu (three files), since deleted.
- VLANs 20 and 30, made first with the functions behind GL's pages, then as LuCI writes them. The lease time went from 12h to 11h and back.
- The daemon ran with `-bench` for the reboot test, then the original start script was put back.
- Each network change had a script on the router that restores the old settings after 5 minutes unless cancelled. It was used for real once, at the end, and worked.

## A page in GL's interface

| Check | Result |
|---|---|
| GL's web server runs our RPC file, and it reaches the daemon | Yes |
| The same call from the PC, with no login | "Access denied" |
| The page script is served | Yes. It is readable without a login, like GL's own, so it must hold nothing private |
| The page shows in the menu | Yes, seen by Matt under Network |

### How the test page was built

This worked as it stands. The three files, with `NAME` the same in all of them:

- `/usr/share/oui/menu.d/NAME.json`: `{ "index": 18, "view": "NAME", "title": "Switches", "level": 2, "parent": "network", "parent_icon": "network", "parent_index": 48, "show_mode": [ "router" ] }`
- `/www/views/gl-sdk4-ui-NAME.common.js.gz`: must be gzipped, as nginx only serves the ready-made `.gz`. GL's page fetches it afresh each time and runs `eval` on it, so the file is one expression whose value is a Vue component. `render(h)` returned an empty `div`, and `mounted()` drew plain DOM into `this.$el`. `beforeDestroy()` must stop any timers.
- `/usr/lib/oui-httpd/rpc/NAME`: Lua that returns a table of functions, for example `status = function(params) return ubus.call("unplugged", "status", {}) end`, with `local ubus = require "oui.ubus"`. nginx keeps it loaded, so a changed file probably needs an nginx reload (not tried).

The page calls it with `window.$request('call', ['sid', 'NAME', 'status', {}])`, which returns a promise. The word `sid` is sent as it is; GL's code fills in the real session.

To try a call on the router without logging in, as GL's own scripts do: `curl -H 'glinet: 1' http://127.0.0.1/rpc -d '{"jsonrpc":"2.0","id":1,"method":"call","params":["","NAME","status"]}'`. That header only works from the router itself (checked from the PC: refused).

## How GL sets up VLANs

- **A VLAN** made in GL's page is an interface `vlan20` on a bridge of its own, `br-vlan20`, with `display_name` and `vlan_id` options. It never uses `bridge-vlan`. Numbers can be 9 to 4000.
- **A LAN port** is either access or, in the page's words, "Multiple VLANs", with one untagged VLAN and a list of tagged ones. For tagged VLAN 20, the port `lan.20` is added to `br-vlan20`, while `lan` stays in the bridge of its untagged VLAN. This is on the Ethernet Port page.
- The same choice is kept in `/etc/config/eth_ports_config_map` (`vlan_mode`, `pvid`, `tagged_vlans`).
- The untagged VLAN of the port can be changed, or be none at all. Both would break the rule that it must be VLAN 1, so the checks must cover them.
- GL turns the port off and on for about a second when its VLANs change, so everything behind the switch drops briefly.

The first four points were read from GL's code. The first two and the last were then seen on the router:

- Adding the two VLANs did not drop the LAN connection. Setting the port did: the link was down for 4 seconds, and the PC could not reach the router for about 8.
- The switch stayed in sync, and the port 8080 redirect was still there.
- **The `lan.20` device has only `name` and `ifname`:** no `type` and no `vid`. So the VLAN number has to be read from the name.
- Each VLAN also gets its own firewall zone, with DHCP and DNS allowed and the router's own pages blocked.
- `guest` and `iot` stay in the file with `disabled '1'`, a `vlan_id`, and a bridge with no ports.
- GL replies with an empty list when it has worked.

The files are in `test/golden/network/`, scrubbed: `gl-no-vlans`, `gl-page-vlans`.

Removing both with GL's functions left no trace in `/etc/config/network`.

## VLANs made the LuCI way

Written with `uci`, as LuCI does for this router: three `bridge-vlan` sections on `br-lan` (1 untagged, 20 and 30 tagged), the LAN interface moved to `br-lan.1`, and interfaces on `br-lan.20` and `br-lan.30`.

- **It works on GL firmware.** The PC lost the router for about 5 seconds.
- The daemon stayed connected to the switch, and the watchdog moved the port 8080 redirect to `br-lan.1` by itself.
- **GL's pages leave it alone.** Saving the main network changed nothing in the network file. Saving the LAN port only added GL's own parts.
- **But GL's pages do not list those VLANs.** Someone looking there would think there are none.
- **The two layouts do not mix.** With `bridge-vlan` in place, GL was told to put VLAN 10 on the port too. It reported success, but `lan.10` never came up. So a mix must be reported, not trusted.

**So on GL firmware, VLANs belong in GL's pages.** The daemon still reads the other layout.

### LuCI's Interfaces page is blocked on GL firmware

Seen by Matt: Network › Interfaces opens with "Network ifname configuration migration" and only a Continue button.

- It is a general LuCI message, not one about GL or VLANs. LuCI shows it when any interface still uses the old `ifname` option.
- Here that is two disabled interfaces for USB modems, `modem_1_1_s1_6` and `modem_2_1_s1_6`, which GL's firmware sets up. They were there before any of these tests.
- Continue would rename that option on those two and restart the network. It would not touch GL's `lan.20` devices. **Not pressed,** so whether GL's modem code copes, or puts the old option back, is not known.
- The LuCI layout above was written with `uci`, not through this page.

## Reboot command

`{"_type":"reboot","reboot_type":"soft"}` works.

| Moment | Seconds after the command went out |
|---|---|
| Link to the router down | about 2 |
| Link back | about 8 |
| Next check-in | about 15 |

- The switch kept its settings and key, and was in sync at its first check-in.
- **It is back before the 30 seconds that count as offline,** so "offline" cannot show a reboot. The page must look for the uptime going back to a small number.

## Not tested

- A device getting an address on VLAN 20 through the switch. It is in step 10 of the scope.
- Clicking Apply in GL's own pages. The functions they call were used instead, and Matt saw the results in the pages.
- Wi-Fi while the LuCI layout was in place.

## Read later the same day, nothing changed

Looked up while the pages were built:

- GL firmware 4.11.2 sets its clock with **chrony** (`rtcsync`), not OpenWrt's ntpd, so ntpd's hotplug events never come. The daemon asks the kernel instead. Not yet seen working.
- GL's web server loads an RPC file once per worker and keeps it, so a new version needs an nginx reload. The package does that.
- `window.$request` drops the answer of a call when another page is opened, and then its promise never ends. `isCancel: false` turns that off.
- GL's VLAN page is `#/vlan`, called "LAN" in the menu. The port page is `#/ethernet-port`.
- Our RPC file ran in the router's own Lua, piped in over SSH with a stand-in for `ubus`.
