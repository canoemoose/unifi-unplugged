# UniFi Unplugged — Spec

A cut-down UniFi controller that runs as an OpenWrt package and manages USW-Flex-Mini switches with no UniFi Network Application, no ui.com account and no internet.

Status: built up to M7 (section 14), and kept up to date with dated notes since. Written on 28 Dec 2026 after reading the source of Flex Direct, dragoman and unifi-emu. The name is settled (9.1).

## 0. What the design rests on

Most of the protocol is now described the same way by several independent projects. One part isn't, and that part is checked first.

| Claim | Sources that agree | Standing |
|---|---|---|
| Packet format, flags, AES-CBC/GCM, zlib | unifi-emu, dragoman, open-unifi, jrjparks guide, Flex Direct | Settled |
| A factory device informs with the default key; the controller answers with `setparam` whose `mgmt_cfg` carries `authkey=`; then `system_cfg`; applied when the device reports the cfgversion ("adoption over inform") | unifi-emu, dragoman (observed on Network 10.6 and 11.2), open-unifi, Flex Direct's code | Settled for UniFi devices in general |
| Commands: `set-locate`/`unset-locate`, `upgrade` (version, md5sum, url), `reboot`, `setdefault` | unifi-emu, dragoman, unifi-openwrt | Settled in general. Locate works on the Flex Mini (P2, 28 Dec 2026); `reboot` (29 Dec 2026) and `upgrade` (30 Dec 2026) too |
| Informs carry per-port `mac_table` and an `lldp_table` | unifi-emu, dragoman | Settled, the Flex Mini included (P1, 28 Dec 2026) |
| Full-firmware VLAN model: `switch.vlan.N.*` with per-port `untagged`/`tagged`/`exclude` | dragoman (observed), unifi-emu | Settled; used by the v2 driver |
| Flex Mini hardware: Nuvoton MCU, RTL8367RB, no SSH; config survives power cycles with no controller | jade.wtf, finngineering, Flex Direct | Settled |
| Flex Mini config keys: `switch.port.N.{name,opmode,pvid,mirror_port,isolation,status,…}`, `switch.managementvlan`; no tagged-membership key | Flex Direct (static analysis of 2.1.6), jade.wtf (capture from 1.x) for a subset | Two sources, consistent |
| Flex Mini firmware image: ~512KB recognised by the switch inside a 2.7MB download | Flex Direct's analysis, one forum report | Two sources, consistent |
| **A factory Flex Mini must be told its inform URL over a TLS JSON channel on TCP port 22** | **Flex Direct only.** jade.wtf saw a TLS listener on 22 but not its purpose. No other project mentions it. | **Settled by P1 (28 Dec 2026):** the channel is real and works, but it isn't needed |
| A factory Flex Mini informs to `http://unifi:8080/inform` by itself | Follows from the documented default URL and from adoption over inform; jade.wtf's log shows the switch attempting HTTP requests. Seen on real hardware in P1. | **Settled by P1 (28 Dec 2026):** it does |
| What a Flex Mini does with tagged frames on a port (pass or drop) | Seen on real hardware in P2, and UniFi Network 10.6.111 sends the same lines | **Settled by P2 (28 Dec 2026):** passed on a port with no `pvid` line, dropped on a port with one (6.7) |

**The odd one out is the port-22 handoff.** Every other source describes adoption as something that happens entirely over inform. Flex Direct is alone in needing a separate channel first, and it's a four-commit project nobody else has confirmed. It isn't implausible: bigger switches are told their inform URL over SSH, the Flex Mini has no SSH, and the port-22 message has the same fields as the SSH command. But the design shouldn't depend on it until it's been seen working.

So the adoption design is now two paths, with the better-supported one first (6.2), and the first hardware test (P1 in section 13) settles which of them work. It needs no software from this project and no Flex Direct: just a DNS answer for `unifi` and something logging HTTP POSTs.

---

## 1. Goal

A portable network kit has a GL.iNet Mango 2 as router and one or more USW-Flex-Mini switches. The router should adopt and configure the switches itself. Then:

- the kit is self-contained, with no laptop, home network or cloud;
- config lives on the router as UCI, so it is version-controllable and can be backed up;
- a factory-reset Flex Mini gets its saved config back once someone adopts it again. Nothing is adopted until someone asks for it (decided 28 Dec 2026).

## 2. Scope

### In scope (v1)
- Adoption of factory-default Flex Mini switches (firmware 2.1.6.x).
- Multiple switches per router.
- Per-port config:
  - Access (one untagged VLAN) or Trunk (VLAN 1 untagged, every other VLAN tagged). No other type exists on the Flex Mini (6.7, P2, 28 Dec 2026);
  - port name;
  - enabled/disabled and port isolation (both seen working in P2). Both live behind a "⋯" menu on each port card.
- One port-mirroring session per switch.
- Switch LED on/off.
- Live status: link up/down, speed, per-port counters, switch uptime, firmware version, last inform.
- Connected devices per port, named from the router's DHCP leases (section 6.6; only if the Flex Mini reports its MAC table).
- Snapshot/restore of switch config, plus remote factory reset; the saved config goes back out once the switch is adopted again.
- Web pages in the router's own interface: GL's on GL firmware, LuCI on plain OpenWrt (5.3, decided 29 Dec 2026).
- Packages for GL.iNet firmware 4.x (`.ipk`) **and** stock OpenWrt 22.03 to 24.10 (the same `.ipk`) and 25.12+ (`.apk`). GL firmware: Mango 2, Beryl AX, Flint 2 and Spitz AX, not the Opal (Matt, 31 Dec 2026; `docs/development/findings/M9-more-routers.md`).
- **VLANs defined once, in OpenWrt.** The plugin reads the router's VLAN networks rather than keeping its own list (section 5.5).
- **Switch firmware upgrades** from a copy kept on the router (section 6.4.1).

### Later (v1.x)
- "Add VLAN" helper that creates the router side (VLAN device, interface, DHCP, firewall zone) through UCI (section 5.5.3).
- Discovery on UDP 10001 (section 6.2), if a need for it shows up.

### v2: other small UniFi switches
More likely than adding APs. The candidates are the Flex, Ultra and Lite lines and the older Switch 8 / Switch 8 60W (US-8, US-8-60W). These run Ubiquiti's full switch firmware (Linux-based), not the Flex Mini's embedded one, so they need a second device driver (section 5.7). v1 must keep the device layer pluggable so that driver can be added without UI or config changes.

The port cards suit five ports. More will need a denser view, such as a table with one row per port, or a drawn front panel to pick a port from (Matt, 29 Dec 2026). Any drawing must be our own.

### Out of scope (v1)
- Restricted trunks (a chosen subset of tagged VLANs). Not supported by Flex Mini firmware. See the optional experiment X1.
- STP. The Flex Mini forwards only, so topology must be a strict tree.
- APs. Not ruled out, but not planned (openUF / unifi-openwrt show the AP side is feasible if ever wanted).
- Other switch models in v1 (see v2 above).
- Writing router-side VLAN config in v1. The plugin reads it (5.5). Creating it is the v1.x helper.

### Not doing (decided)
These were raised and judged no worse than the plain unmanaged switches the kit uses today:
- **Loop detection.** No STP on the Flex Mini; with 5-port switches a double link is unlikely. Topology stays a strict tree by convention.
- **Spare-router failover.** Covered as far as needed by LuCI's normal System › Backup, which includes `/etc/unifi-unplugged/` and `/etc/config/unplugged` (keys and config). The test plan checks a restore onto a second Mango 2 once; nothing more is built for it.
- **Alerting/notifications** beyond the web pages.
- **Automatic rollback of switch config.** Not possible: the switch starts every exchange, so a switch that's been cut off can't be sent its old config. Risky edits are locked or confirmed instead (5.3).

## 3. Target platforms

| Target | OpenWrt base | Package format | Arch | Notes |
|---|---|---|---|---|
| GL.iNet Mango 2 (GL-MG1300), stock GL firmware 4.10.x (bench unit: 4.11.2, P0, 28 Dec 2026) | 22.03.4 | `.ipk` (opkg) | `mipsel_24kc` (MT7621A) | Primary target. LuCI reachable via GL admin → System → Advanced Settings. fw4/nftables (seen 28 Dec 2026; `iptables` commands also work). |
| Stock OpenWrt 25.12+ | 25.12 | `.apk` | `mipsel_24kc` initially, any later | Mango 2 not yet supported upstream (unmerged PR), so test on another MT7621 device or in a VM. fw4/nftables. |

Resource budget on the Mango 2 (128MB RAM, 128MB NAND):
- daemon RSS < 15MB (29 Dec 2026, M4 with one switch, after an hour: 10.0MB, peak 11.5MB);
- installed size < 10MB (29 Dec 2026, M4 package: 9.05MB uncompressed, so there is about 0.9MB left; the kept copy of the package is another 3.2MB);
- flash writes only on config/state change (no periodic writes).

## 4. Prior art and reuse

| Source | Licence | Use |
|---|---|---|
| **unifi-emu** — github.com/oddparts/unifi-emu (Go module `oddparts.dev/unifi-emu`) | MIT | **Main dependency and test rig.** Fake UniFi devices that speak real inform and are adopted by a real controller. Use: its `inform` package for packet encoding and crypto; its fake devices as the test fleet (section 10); its model catalogue (`catalog/`, includes `USMINI` at 2.1.6.762) for per-model port layouts and capability bits; its `docs/PROTOCOL.md` (wire-level spec, about 87KB) as the protocol reference. Actively maintained, versioned, with stated compatibility promises. It's written for the device end, so the controller-side logic is still ours. Says nothing about the Flex Mini's port-22 channel. |
| **dragoman** — github.com/wmcparla/dragoman | **GPL-3.0** | Makes non-UniFi switches appear as UniFi switches to a real controller. Use its `docs/protocol.md` **for facts only**: what Network 10.6/11.2 actually sends (adoption over SSH vs over inform, VLAN lines, commands, MAC table and LLDP fields). **Don't copy code or tests** into this MIT project. Its simulated switch is a second test device for the v2 driver. |
| **Flex Direct** — github.com/0raculo/usw-flex-mini-direct | MIT | The only Flex Mini-specific controller. Source read 28 Dec 2026. Use: the port-22 adoption message (`src/controller-channel.mjs`), `mgmt_cfg`/`system_cfg` builders (`src/policy.mjs`), and the firmware key list and image layout in `docs/firmware-feasibility.md`. Node.js, no deps; four commits, all within one hour on 20 Oct 2026; no stars, forks or issues. **Single source for the port-22 handoff** (section 0). Port logic to Go; don't run it in production. |
| **disunified** — github.com/TechBlueprints/disunified | MIT | Read 28 Dec 2026. A Go bridge that presents non-UniFi devices (Arista, SONiC, Proxmox, PDUs, UPSes) to a real controller; built on unifi-emu. The device end again, so not a controller, and it has nothing on the Flex Mini. Useful for the v2 driver: `internal/unificfg/parse.go` parses the full-firmware `system_cfg` a controller sends, so it's the grammar our builder must produce, and can serve as a **test oracle** (build a config, parse it with their parser, compare). It's in an `internal/` package, so it can't be imported; copy it into `test/` with its MIT notice. Also `docs/wire-shapes.md` (what a real switch's inform values look like) and reply captures from Network 10.6 and 11.0. Its own prior-art survey found only device-side projects, no lightweight controller. |
| open-unifi — github.com/lucavb/open-unifi | MIT | An earlier Go controller attempt for APs. Reference for controller-side key rotation; its codec is superseded by unifi-emu's. |
| unifi-openwrt — github.com/antoniocosta/unifi-openwrt `docs/internals.md` | GPL-2.0 | Device-side notes; agrees with the above on commands. Facts only. |
| jade.wtf/tech-notes/usw-mini | — | Flex Mini teardown: Nuvoton Cortex-M, Mbed OS, RTL8367RB; a `system_cfg` from firmware 1.x; TLS listener on port 22; serial console commands (locate, LED). |
| finngineering/usw-flex-mini | — | Flex Mini hardware notes. Confirms the config persists across power cycles even with management traffic physically cut. |
| Unofficial UniFi guide — jrjparks.github.io/unofficial-unifi-guide | Apache-2.0 | Older packet-layout notes; superseded by unifi-emu's spec. |
| andrebrait/RTLPlayground PR #30 | MIT | Gotcha: `authkey=` and `cfgversion=` must start a line of `mgmt_cfg`. |
| OpenInform — github.com/open-inform/openinform | AGPL-3.0 | C#/.NET controller. Read-only reference. |

Keep licence notices for any ported or linked code in `THIRD_PARTY_NOTICES.md`. unifi-emu's dependencies (it uses a snappy library) come along with it; list them too.

## 5. Architecture

```
 Browser ──> LuCI ──ubus──> rpcd ──exec──> unifi-unplugged rpc <cmd>
 Browser ──> GL's interface ──RPC file (Lua)──ubus──> rpcd, as above
                                                                   │ unix socket
                                                                   v
 Flex Mini(s) ──inform HTTP :8080──────────────────────────> unifi-unplugged daemon
 Flex Mini(s) <──TLS :22 handoff (Path B fallback only)──────        │
                                                                   │
                                                                    v
                                          /etc/config/unplugged   (desired config, UCI)
                                          /etc/unifi-unplugged/         (keys, state, snapshots)
```

### 5.1 Daemon (`unifi-unplugged`)
- Go, single static binary: `CGO_ENABLED=0 GOOS=linux GOARCH=mipsle GOMIPS=softfloat`. No libc dependency, so the same binary runs on 22.03 and 25.12.
- Build with a pinned upstream Go toolchain in CI, not the OpenWrt feed's Go, so both SDKs ship an identical binary.
- Depends on `oddparts.dev/unifi-emu` (pinned version) for its key handling, model features and simulated devices. The daemon reads and writes packets with its own code (31 Dec 2026), because unifi-emu puts no limit on what a compressed packet can grow to.
- Run under procd (`/etc/init.d/unifi-unplugged`) with respawn, and reload on UCI change via `procd_add_reload_trigger "unplugged"`, on a change of `uhttpd`'s settings, and when the LAN interface changes.
- Subcommands:
  - `unifi-unplugged daemon` — the service;
  - `unifi-unplugged rpc list|call` — the rpcd exec plugin, talks to the daemon over `/var/run/unifi-unplugged.sock`;
  - `unplugged …`, a second name for the same program: the command line, with everything the pages can do. Edits are staged and applied as on the page; what cannot be undone asks y/N (Matt, 30 Dec 2026). See `docs/command-line.md`.
- Logging: to syslog (`logread -e unifi-unplugged`), levels configurable in UCI.

### 5.2 rpcd plugin
- `/usr/libexec/rpcd/unplugged` is a wrapper for `unifi-unplugged rpc`. rpcd names the object after the file, so it is `unplugged` (9.1). A failure is an ordinary reply with an `error` text in it, because rpcd drops the output of a failed command. The exec-plugin interface exists on both 22.03 and 25.12. **Don't** use ucode rpcd plugins (risk on 22.03).
- ACL: `/usr/share/rpcd/acl.d/unifi-unplugged.json`, in the daemon's package beside the methods it lists (29 Dec 2026). Read: `status`, `switch`, `vlans`, `settings`, `snapshots`, `firmware`. Write: `stage`, `discard`, `apply` (what is staged), `revert`, `restore` (only stages), `adopt`, `forget`, `rename`, `led`, `locate`, `reboot`, `factory_reset`, `reset_all`, `forget_all`, `snapshot_save`, `snapshot_delete`, `set_clock`, `set_log_level`, `upgrade`, `upgrade_all`, `firmware_check`, `firmware_get`, `firmware_delete`, `firmware_upload`. A reply can also have `confirm` (ask the person, then send it again with `confirm`) or `down` (the daemon is not answering). As built in M5, 29 Dec 2026.

### 5.3 Web pages (`luci-app-unifi-unplugged`)

**One page, two thin wrappers** (decided 29 Dec 2026). On GL firmware the pages are in GL's own Network menu, behind GL's login, so nobody needs Advanced Settings. On plain OpenWrt they are in LuCI under Network › Switches. Screens, wording and rules are shared. A wrapper only knows its menu, its login, how to reach the daemon, its theme's colours, and where that firmware sets up VLANs.
- **GL wrapper:** a menu file in `/usr/share/oui/menu.d/`, a Vue component in plain JavaScript in `/www/views/`, and a Lua RPC file in `/usr/lib/oui-httpd/rpc/` that passes a fixed list of our methods to `ubus` and does nothing else. Tried on the Mango 2 (M5 step 1, 29 Dec 2026). GL does not promise to keep this working, so the LuCI wrapper is installed there too, as a fallback. A second small Lua file, in `/usr/share/gl-validator.d/`, lists the calls that may hold any text: GL's web server refuses names with an apostrophe or an accent otherwise (30 Dec 2026).
- The page script can be read without logging in, like GL's own, so it holds nothing private.
- **LuCI wrapper:** client-side JS views (`/www/luci-static/resources/view/unifi-unplugged/*.js`, with the version in the file name so that a browser cannot keep an old one) and menu JSON (`/usr/share/luci/menu.d/`). **No** Lua/CBI on this side.
- Plain JavaScript, with no build tools beyond joining the shared files to a wrapper. The shared page uses neither LuCI's nor GL's widgets, only **custom DOM with the package's own stylesheet**.
- The stylesheet uses the theme variables of whichever interface it is in. Check it in GL's themes, and in LuCI's bootstrap light and dark themes on both 22.03 and 25.12.
- The UI mockup design canvas is the **layout and behaviour** reference, not a pixel spec: fonts and exact colours follow the theme.
- **VLAN colours** are assigned deterministically from the VLAN ID out of a fixed palette of 8 (the uplink's native VLAN is always grey), so a VLAN has the same colour on every page and every router. Colour is never the only cue: the name and ID are always shown.

#### 5.3.1 Pages
1. **Switches**: a card per switch with a mini front panel coloured by VLAN, status, firmware, device count and check-in age; a name you can edit in place; **Locate**; Open; Forget (offline only). A "Waiting for adoption" panel lists factory switches with Adopt.
2. **Switch detail**:
   - The switch name is the page heading, click-to-edit.
   - **Locate**, LED and Snapshots in the header, and a "⋯" with Reboot, Firmware, Factory reset and Forget (Matt, 30 Dec 2026).
   - A front-panel row of port cards, each editable in place: name as click-to-edit text, Access/Trunk toggle styled as a chip, VLAN dropdown on its own line (access ports only: a trunk has nothing to choose, 6.7), and a "⋯" menu holding only what the model supports (5.7): port enabled, isolate.
   - "Connected devices": a full-width table of what is on each port, with its counters (6.6).
   - Mirroring is one line under the port cards, and each port in it is labelled ("Copied to port 4", "Copy of port 2").
3. **Firmware** (built 30 Dec 2026, in Settings): the "Cached firmware" card has the versions on the router and the newest one, with Download, Upload and Delete. The "Switches" card has Update for each online switch with a newer version, and Update all. "Firmware..." in the menu of a switch can also install an older one. An upgrade shows states, not a percentage.
4. **Snapshots**: per switch, ordered by sequence; reason (before apply / before reset / before upgrade / manual, with a name); time with a "clock not set" marker where relevant. Those taken by hand do not count towards the 10 (5.6). **Restore loads the snapshot as staged changes** on the switch page, to be applied from the usual bar.
5. **Settings**: router clock status and "Set from this device" (5.8); log level; backup note; the inform address (6.2.1), port and interface, shown but not editable until it is known how to tell an adopted switch (section 16, question 7); the saved switches, with Forget for each, Reset all and Forget all (M6). **Cut down on 30 Dec 2026 (Matt):** three cards, for the router's VLANs, its clock, and the controller (inform URL, listening address, log level with a link to the log, version), and since M6 and M7 the switches and the cached firmware. The backup note is in the README instead. Having no other VLANs is not a banner any more: the Ports card says it, with a link to add some.
6. **Adopt dialog** (from the Switches page): name (defaults to model plus the last 4 of the MAC); starting config (every port a trunk, as from the factory / copy from another switch). A switch with saved settings gets those back, and the dialog says so.

There's no separate Networks page: VLANs come from OpenWrt (5.5).

#### 5.3.2 What's staged and what's immediate
| Action | Behaviour |
|---|---|
| Port name, mode, VLAN, enabled, isolate; mirroring | **Staged.** Applied together from the unsaved-changes bar. |
| Switch name | **Immediate**, on Enter/blur, with a brief "✓ Saved" (Esc cancels). Stored on the router only (UCI); never pushed to the switch, so it can't affect its config. |
| LED on/off | **Immediate.** One setting, harmless. It takes no snapshot (29 Dec 2026). |
| Locate | **Immediate**, temporary, never stored (6.4.2). |
| Reboot (back in about 15 seconds, so shown by the uptime starting again, not by going offline (M5 step 1, 29 Dec 2026)), Factory reset, Forget, Upgrade, Reset all, Forget all | **Immediate, after a confirm dialog.** |

#### 5.3.3 Apply flow
No separate review screen. This bar belongs to the package and is separate from LuCI's own "Unsaved Changes" indicator, which it never uses (5.4.1).
1. Any staged edit outlines the card in amber and shows a bar: "N unsaved changes ▾ · Discard · Apply".
2. The ▾ expands an in-place list of the changes in plain words.
3. Apply holds the change in memory and sends it at the switch's next check-in, up to about 10 seconds later. If there is none within 30 seconds the change is dropped, nothing is saved, and the UI says so. **Nothing is ever applied to an offline switch,** LED, Locate and restoring included (decided 28 Dec 2026). The bar turns blue ("Sending… waiting for the switch to confirm"), then green on cfgversion confirmation, or red with Retry after 3 check-ins.
4. A snapshot is saved before every apply.

Warnings appear on a card at the moment of the edit:
- "N devices will drop briefly and get a new address" (VLAN change on a port with devices);
- "N devices will lose connection" (disabling a port with devices);
- "Carries all VLANs tagged" (new trunk);
- "Link to Flex-B: changing this may cut it off" (see below).
- "Still on the network: whatever is plugged in here can reach VLAN 20" (or "every VLAN"), on the port that receives a mirror. The Flex Mini does not make it listen-only, which people expect (M3 bench check, 28 Dec 2026). The VLAN limits what the device can reach, not what it hears;
- "This port will drop for about 3 seconds" (a change of mode or VLAN; only that port drops);

#### 5.3.4 Edits that can cut a switch off
There is **no automatic rollback** (see "Not doing"). Instead:
- **The management port is locked.** That's the port the switch reaches the router through, detected live from where the router's MAC appears in the switch's MAC table (falling back to the port recorded at adoption, then port 1). Its mode, VLAN, enabled and isolate controls are disabled, with the note "mode and VLAN follow the router's LAN port". It can't be a mirror destination.
- **A port that leads to another adopted switch** can be edited, but changing its mode, VLAN or enabled state opens a confirm dialog: "This could cut off Flex-B. There's no automatic undo. If Flex-B drops offline, change this back and apply. If it still doesn't return, factory-reset Flex-B and adopt it again; its saved settings go back out."
- If a switch goes offline within 60s of an apply that touched a link towards it, the UI says so and offers "Revert" on the upstream switch. As built (30 Dec 2026): it shows after three missed check-ins (30s), on the Switches page and the upstream switch's page. It puts back only that port's mode, VLAN and on/off state, and ends a mirror that was sent to it. Unsaved changes must be applied or discarded first. It is only in memory, so a restart of the daemon loses the offer; the snapshot taken before the change is still there.

#### 5.3.5 Phone layout
Below ~640px wide the switch page uses a different layout, not the desktop one squeezed:
- ports become a list of compact rows (VLAN colour stripe, number, name, a one-line "ACCESS · show · VLAN 20" summary, a one-line connected summary such as "foh-laptop +2 more", link light and speed);
- tapping a row expands it in place, one at a time, showing name, Access/Trunk toggle, VLAN, enabled/isolate, warnings, and that port's connected devices and counters;
- **there's no counters table on phones.** Connected devices and counters live in each port's expanded row;
- mirroring collapses to one row, after the ports, that opens its own small form;
- switch actions are Locate, LED and a "⋯" holding Snapshots, Reboot, Factory reset and Forget;
- the unsaved-changes bar sticks to the bottom of the screen;
- all touch targets are at least 44px.

### 5.4 Config (UCI) — `/etc/config/unplugged`
Desired state. The daemon reconciles switches to it.

As built in M4 (29 Dec 2026), the file holds `enabled`, `interface`, `inform_host`, `inform_port` and `log_level`, and the `switch` (`mac`, `led`), `port` and `mirror` sections. M5 added `uplink_device` and the switch's `name`. The other options below come with the milestone that uses them. `mgmt_port` stays in `devices.json` (5.6), so moving a cable never rewrites the settings. A switch's settings must be complete: a missing or misspelt option is an error for that switch, never "off".

```
config main 'main'
	option enabled '1'
	option inform_host 'unifi'       # a name the router's dnsmasq answers (6.2.1); an IP only if P2 shows names don't work
	option inform_port '8080'
	option interface 'lan'
	option uplink_device ''          # empty = device of 'interface'
	option log_level 'info'

config switch
	option mac 'aa:bb:cc:dd:ee:01'
	option name 'Flex-A'
	option led '1'

config port
	option switch 'aa:bb:cc:dd:ee:01'
	option idx '1'
	option name 'Uplink Mango'
	option mode 'trunk'              # access | trunk; a trunk has no 'vlan', it is always VLAN 1 (6.7)
	option enabled '1'

config port
	option switch 'aa:bb:cc:dd:ee:01'
	option idx '2'
	option name 'FOH'
	option mode 'access'
	option vlan '20'                 # access ports only: the VLAN number (5.5)
	# option manual '1'              # the VLAN was typed in and is not on the router (5.5)
	option enabled '1'
	option isolated '0'

config mirror
	option switch 'aa:bb:cc:dd:ee:01'
	option source '2'
	option dest '4'
```

Ports store the **VLAN number**, not the OpenWrt interface name (decided 28 Dec 2026), so renaming a network changes nothing. The UI looks up the name to show it. If a VLAN no longer exists in OpenWrt, the affected ports are flagged in the UI and the switch keeps its last applied config until fixed.

Checked by the daemon and shown in the UI:
- a port being changed to a VLAN that does not exist in OpenWrt (5.5). A saved port whose VLAN has since gone is only flagged;
- the mirror destination isn't the management port;
- the management port's mode, VLAN, enabled and isolate can't differ from what the uplink needs (5.3.4);
- a change to a port leading to another adopted switch needs the confirm flag.

#### 5.4.1 Who writes the config
- **Only the daemon writes `/etc/config/unplugged`**, through its RPC methods (`stage`, `apply`, `rename`, `adopt`…). The pages never write this file themselves, so LuCI's own "Unsaved Changes" count is never involved.
- Staged edits live in the daemon's memory per switch (lost on daemon restart, which is fine). Apply validates; at the switch's next check-in the daemon snapshots the old config, commits the new one to UCI, then sends it (5.3.3).
- The daemon's reload trigger ignores commits it made itself (compare a hash of the file after its own commit), so it doesn't reload in a loop. A hand edit over SSH followed by `reload_config` is picked up and reconciled. It takes no snapshot and skips the confirm check in 5.3.4, as nobody is there to ask. uci drops comments whenever the file is written.

### 5.5 VLANs: one source of truth
OpenWrt's network config is the single source of truth for VLANs. The plugin never keeps its own VLAN ID list.

**A port may also use a VLAN the router does not have** (30 Dec 2026), for traffic only between switch ports or switches. It is typed in with "Other..." and saved with `option manual '1'`, so it can be told from a VLAN that was deleted from the router: the typed one is marked "not on router" in plain text, and the deleted one gets a warning. Choosing a VLAN from the list clears the mark. Without it, Apply refuses a VLAN the router lacks.

**VLAN numbers are the same in OpenWrt and on the switch; nothing is translated** (decided 28 Dec 2026). A Flex Mini trunk is always untagged on VLAN 1, so the network the router sends untagged on `uplink_device` must be VLAN 1 in OpenWrt too. A plain LAN with no VLAN number counts as VLAN 1. If another number is untagged there, or VLAN 1 is tagged, the plugin says what to fix and refuses to apply (built in M5).

#### 5.5.1 Reading
The daemon reads `/etc/config/network` itself, with `uci` and without uncommitted changes, and reads it again whenever the file has changed, checked at each check-in and when a page asks. That works however the settings were saved, so no reload trigger and no `ubus` are needed (29 Dec 2026). It builds a table `{interface, name, vid, tagged/untagged on the uplink port, subnet}` for the router port facing the switches (`uplink_device` in `config main`, default: the LAN port). Disabled interfaces, and ones not on that port, are left out. The layouts:
- **GL's bridge per VLAN:** made by GL's own pages. Interface `vlan20` with `display_name` and `vlan_id`, on a bridge `br-vlan20` that contains the port `lan.20`. The `lan.20` device has no `type` or `vid`, so the number comes from its name (M5 step 1, 29 Dec 2026);
- **DSA, bridge VLAN filtering:** `config bridge-vlan` (`vlan`, `list ports 'lan:t'` / `'lan:u*'`) plus the interface using `br-lan.<vid>`;
- **DSA/plain, 802.1q devices:** `config device` with type `8021q`, `ifname`, `vid`, or only a name such as `br-lan.20`, and the interface on top;
- **swconfig:** `config switch_vlan` (`vid`, `ports` with `t` suffix), in case GL firmware uses it on MT7621.

**Two layouts on one port do not work together:** with `bridge-vlan` in place, GL's `lan.10` never came up although GL reported success (M5 step 1, 29 Dec 2026). A mix is reported as a problem.

**On GL firmware VLANs belong in GL's pages.** GL leaves a `bridge-vlan` layout alone but does not list it, and LuCI's Interfaces page there opens with an unrelated migration message. The page links to GL's VLAN page on GL, and to LuCI's Network pages elsewhere. Details: `docs/development/findings/M5-vlans-and-page.md`.

#### 5.5.2 What the plugin derives
- The port pickers in the UI list OpenWrt interfaces that carry a VLAN on the uplink device, shown as "show (VLAN 20, 10.20.0.0/24)".
- The **uplink trunk** has no VLAN to choose: it is untagged on VLAN 1, which must be the router's untagged network (above).
- **Downstream trunks** (switch to switch) are the same: VLAN 1 untagged, every other VLAN tagged. There is no override (P2, 28 Dec 2026).
- **Consistency checks**, shown as warnings:
  - the router's untagged network isn't VLAN 1, or VLAN 1 is tagged (this one blocks Apply);
  - a port uses a VLAN that isn't on the uplink;
  - the router has VLANs on the uplink that no switch port uses (info only);
  - the router port isn't tagging anything, so a trunk is pointless.
- The Flex Mini's config carries no VLAN list (6.7), so nothing needs syncing to the switch when a VLAN is added in OpenWrt; only ports need assigning. For full-firmware switches (v2) the config does list every VLAN, so the daemon rebuilds and re-applies each switch's config whenever OpenWrt's VLANs change.

#### 5.5.3 v1.x — "Add VLAN" helper
A LuCI form taking name, VID, subnet, DHCP on/off and firewall zone (new isolated zone, or existing). It writes through UCI in one transaction:
- the VLAN on the uplink (DSA `bridge-vlan` entry, or an 802.1q device, whichever style 5.5.1 detected);
- the interface with static IP;
- the DHCP pool;
- the firewall zone and forwarding to `wan`.

Then `network reload`. Guards:
- preview of the exact UCI diff before commit;
- refuse if the detected style is ambiguous;
- refuse VIDs already in use;
- never touch the management VLAN;
- on GL firmware, send people to GL's own VLAN page instead of writing GL's layout ourselves. It does this job already (M5 step 1, 29 Dec 2026).

Editing or deleting existing networks stays in LuCI's own Network pages.

### 5.6 Runtime state — `/etc/unifi-unplugged/`
- `devices.json`: per MAC, the authkey (current + previous for the rotation window), cfgversion, a hash of the config lines that cfgversion stands for, model, firmware, last IP, management port, adopted flag. Mode `0600`. If the lines the daemon would build no longer match the hash, it makes a new cfgversion and sends them.
- `snapshots/<mac>/<seq>.json` (the MAC without colons): keep the last 10, plus up to 5 taken by hand. A snapshot is a copy of that switch's desired config plus the clock time, boot ID and uptime. Forgetting a switch deletes its key, config and snapshots.
- `pkg/`: a copy of both installed package files (3.3 MB), for reinstalling offline after a GL firmware upgrade (section 8).
- No `audit.log` (dropped 29 Dec 2026): the system log and the snapshots cover it.
- Add `/etc/unifi-unplugged/` and `/etc/config/unplugged` to sysupgrade keep (`/lib/upgrade/keep.d/unifi-unplugged`) so keys survive firmware upgrades. The list also names itself, or a second upgrade without a reinstall in between loses the keys (seen on 31 Dec 2026, `docs/development/findings/M8-openwrt-25.12.md`). Without the keys, every switch needs a factory reset.
- Live state (link, counters, last inform) is RAM only.
- A LuCI backup therefore contains the switch keys. Treat backup files as secrets.

### 5.7 Device drivers (pluggable models)
The daemon talks to switches through a small driver interface, chosen by the model string reported in discovery/inform:

```
type Driver interface {
    Adopt(dev, informURL) error            // any extra step before inform adoption: Flex Mini port-22 handoff, full firmware SSH set-adopt; none if the device informs by itself
    BuildConfig(desired) (mgmtCfg, systemCfg string, err error)
    ParseStatus(informJSON) (Status, error)  // ports, counters, MAC table, LLDP
    Capabilities() Caps
}
type Caps struct {
    Ports int; PoEPorts []int
    TrunkMode string   // "all-only" (Flex Mini) | "selectable" (full firmware)
    Isolation, PortDisable, Mirror, STP, Locate, PoECycle bool
}
```

- **v1 ships one driver:** `flexmini` (USW-Flex-Mini, embedded firmware 2.1.x).
- **v2 driver:** `usw` (full switch firmware), covering the Flex, Ultra, Lite 8 PoE and US-8/US-8-60W:
  - adoption over inform, as for every model (6.2). Where the switch isn't already informing to the router, tell it the URL over SSH: `/usr/bin/syswrapper.sh set-adopt <inform-url> <authkey>` with the factory `ubnt`/`ubnt` login, which is what the official controller does. Models with no SSH rely on DNS `unifi`;
  - VLANs: `switch.vlan.N.id`, `.mode`, `.status` per VLAN, with `switch.vlan.N.port.P.mode` = `untagged` / `tagged` / `exclude` per port, and `switch.port.P.pvid`. "Allow All" is the default `tagged`; "Block All" is `exclude` (dragoman's observations of Network 10.6);
  - so trunks can carry a chosen set of VLANs, and the Flex Mini's all-or-nothing limit doesn't apply;
  - per-model port layouts and capability bits come from unifi-emu's catalogue;
  - PoE models get per-port PoE on/off and a **PoE power-cycle** button, which is handy for rebooting a stuck camera or AP from the desk.
- **The UI is driven by `Caps`.** Port count, the trunk VLAN picker (all vs. selectable), PoE controls and the "⋯" menu items appear only where the model supports them. The config schema gains optional per-port keys (`tagged` list, `poe`) that the Flex Mini driver rejects with a clear message.
- **Testing:** develop against unifi-emu's fake switches and dragoman's simulated switch first; then one real full-firmware switch (a Lite 8 PoE or a second-hand US-8-60W is cheapest) before calling v2 done.
- **Possible v3:** a faithful `usw` driver could also manage any switch that runs dragoman's agent (OpenWrt, MikroTik, Cisco and others). Not planned; noted because it would come almost free.

### 5.8 Time without internet
The kit often runs with no internet, and as far as is known the Mango 2 has no battery-backed clock. After a cold boot OpenWrt sets the clock to the newest file time in `/etc` (sysfixtime), so it's plausible but wrong until NTP syncs, which may be never.

- **Nothing time-critical depends on wall-clock time.** Check-in age, "last seen", the apply timeout, and Locate auto-stop all use the monotonic clock / uptime.
- **The daemon tracks whether the clock is trustworthy:** synced from the internet, or set from a browser this boot. It asks the kernel, not the time program, because GL firmware runs chrony where OpenWrt runs ntpd (29 Dec 2026).
- **Browser time:** when a LuCI page from this package opens and the router's clock is unsynced and differs from the browser's by more than 2 minutes, the UI shows a one-line banner, "Router clock isn't set (shows 14 Dec 09:12). Set it from this device?", with a button. The daemon sets the clock itself.
- **Timestamps made while unsynced** (snapshots) are stored with a `clock_unsynced: true` flag plus boot ID and uptime, and shown in the UI as "≈ 14 Dec 09:12 (clock not set)". If the clock is set later in the same boot, the daemon corrects them using uptime.
- **Snapshots are ordered by a sequence number,** never by timestamp.
- **The switches get time from the router** (`server_time_in_utc` in `setparam`), so they inherit the same caveat. Nothing on them depends on it.
- **Optional, out of scope:** a USB GPS dongle with `gpsd` + chrony as a time source for kits that care.

## 6. Protocol

### 6.1 Inform codec
Use unifi-emu's `inform` package (`packet.go`, `crypto.go`) rather than writing or porting one:
- `TNBU` header (40 bytes, big-endian);
- flags: `0x01` encrypted, `0x02` zlib, `0x04` snappy, `0x08` AES-GCM;
- AES-128-CBC and AES-128-GCM (the 40-byte header is the AAD, the last 16 bytes the tag);
- default key `ba86f2bbe107c7c57eb5f2690775c712` (MD5 of `ubnt`).

The package is written for a device, which encodes requests and decodes replies. A controller does the reverse with the same packet format. Confirm in M1 that its exported functions cover both directions; if not, add a thin wrapper here and offer it upstream. Flex Direct sends replies uncompressed with GCM and refuses snappy; do the same for the Flex Mini driver.

**Seen on 28 Dec 2026 (P0/P1):** `Decode` reads real Flex Mini informs, so no wrapper is needed for requests. The switch sends header version 0, no compression, and either GCM or CBC: a factory switch that keeps getting 404 alternates the two, so accept both. unifi-emu's encoders always use zlib, so `internal/wire` has a small encoder for uncompressed replies, which the real switch accepts. Whether it accepts zlib is untested. `internal/wire` also refuses unencrypted packets, which `Decode` would accept under any key.

Add golden-file tests from real Flex Mini packets once P2 has captured some.

### 6.2 Adoption
Adoption itself always happens over inform. That part is common to every UniFi device and well supported (section 0):

1. A factory device informs to its URL about every 30 seconds (P1) using the default key. Until someone adopts it, the daemon answers HTTP 404 with no body, as the official controller does, and lists it as waiting, for as long as it keeps checking in (30 Dec 2026).
2. On Adopt, the daemon answers the next default-key inform with `setparam` containing only `mgmt_cfg`, encrypted with the default key. `mgmt_cfg` is newline-separated `key=value` text carrying `authkey=<32 hex>` (16 random bytes), `cfgversion=`, `use_aes_gcm=true`, `led_enabled=` and the inform URL. `authkey=` and `cfgversion=` must start a line.
3. The next inform arrives under the new key. The daemon answers with `setparam` carrying `system_cfg` (and `mgmt_cfg`) and a new cfgversion.
4. When the device reports that cfgversion, it's adopted and in sync.
5. Persist the new key **before** sending it (crash safety). Accept both the default key and the new key until the device has used the new one.

The only open question is **how a factory Flex Mini comes to inform to this router in the first place.** Two ways, tried in this order:

**Path A: it finds the router by itself (preferred).** A factory switch looks for `http://unifi:8080/inform`. The router answers the DNS name `unifi` with its own address (6.2.1) and listens on 8080. Nothing is sent to the switch first. This is ordinary adoption over inform, which three independent projects document and dragoman has observed against current controllers, but it has **not been shown end to end on a Flex Mini**. It requires the inform port to be 8080.

**Path B: tell it over the port-22 channel (fallback, and for a non-default port).** Per Flex Direct only (section 0). Open TLS to TCP 22 on the factory switch (self-signed certificate, so no verification), send one JSON object and close:

```
{"type":"adopt","mac":"<mac>","device_type":"usw","ip":"<switch ip>","port":22,
 "username":"ubnt","password":"ubnt","url":"<inform url>",
 "authkey":"ba86f2bbe107c7c57eb5f2690775c712","key":null}
```

The switch then informs to that URL with the default key and adoption continues from step 1. To use Path B the daemon must find the switch's IP: UDP :10001 discovery, a DHCP lease lookup by MAC in `/tmp/dhcp.leases`, or manual entry.

**Decision (P1, 28 Dec 2026): Path A works on firmware 2.1.6.762, so it's the default, with Path B as the automatic fallback.** Path B was also seen working, with another port. See `docs/development/findings/P1-adoption-path.md`.

**Discovery on UDP 10001 is not used (31 Dec 2026).** New UniFi devices are said to announce themselves by broadcast and by multicast to 233.89.188.1, and Ubiquiti's controller listens for that. Here the name `unifi` does the job, and Path B finds a Flex Mini in the DHCP leases. Discovery would help only where something else is the DHCP or DNS server, or perhaps to list a switch that belongs to a controller at a fixed address. Not checked: whether a Flex Mini sends these announcements. Check that on a real switch before building it.

**Decision rule used for P1 (section 13):**
- Path A works: ship Path A as the default and Path B as an automatic fallback (if a factory Flex Mini has a DHCP lease but hasn't informed within 60s, try the handoff).
- Only Path B works: ship Path B; the DNS name is still used as the inform host (6.2.1).
- Neither works: stop. The remaining route is capturing a real controller adopting the switch, port 22 included.

#### 6.2.1 Inform address
- The switch stores the inform URL it's given. If that URL holds the router's IP and the LAN address later changes, or a spare router comes up on a different address, every switch is orphaned.
- So the default URL uses a **hostname the router's own dnsmasq answers**: `http://unifi:<port>/inform`, added as a dnsmasq host record pointing at the router's address on the switch-facing interface. The switch gets the router as its DNS server by DHCP.
- The name is plain `unifi` on purpose. It's the name factory switches already look for, so one record serves both this and Path A adoption (6.2). And it keeps the project's own name out of anything stored on a switch, so the project could be renamed without touching adopted switches.
- **P1 (28 Dec 2026): it resolves names,** looking up plain `unifi` before check-ins, both in factory state and while adopted by its previous controller. The original check, for the record: check the switch resolves names when informing (its factory default `http://unifi:8080/inform` suggests it does). If it doesn't, fall back to the IP and warn in Settings whenever the LAN address differs from the one the switches hold.
- **Changing the port or name later:** the daemon first sends the new URL to every online switch, waits for each to check in on the new URL, then switches over. How the URL is sent to an adopted Flex Mini is to be confirmed in P2: Flex Direct puts `inform_url=` in `mgmt_cfg`; the general protocol also has a `set-adopt` command with a `uri` field. It listens on both old and new ports for 10 minutes. Switches that were offline need re-adopting, and the UI says which.
- **Port:** Path A adoption only works on 8080, the port factory switches look for, so 8080 is the default and P0 checks it's free on the LAN side. If it isn't, another port can be used, but then every new switch needs the Path B handoff. **P0 (28 Dec 2026): it isn't free on GL firmware 4.11.2.** LuCI's `uhttpd` holds 8080 on all addresses. **Decision (28 Dec 2026):** on GL firmware a LAN-only firewall redirect sends 8080 to the daemon's own port. The daemon answers `/inform` and passes everything else through to LuCI at `127.0.0.1:8080` (`daemon -luci`), so GL's Advanced Settings button, which opens `http://<router>:8080/cgi-bin/luci/`, still works. GL's and LuCI's own settings aren't touched. The redirect must exist only while the daemon runs (M4), with automatic restart and a health check, because a frozen daemon would take LuCI on 8080 with it. **As built (29 Dec 2026):** a watchdog script asks the daemon for `/unifi-unplugged/health` every 5 seconds and owns the redirect. The redirect is a small nftables table of its own (`ip unplugged`), limited to the LAN device and the router's own LAN address. A firewall reload or restart only replaces OpenWrt's `inet fw4` table, so it leaves this one alone; if something clears every table, the watchdog puts it back within 5 seconds. Rejected: a redirect in `/etc/config/firewall` (a saved setting that would outlive a crash), and one handed to the firewall through procd (removing it needs a whole firewall reload, and a frozen daemon would keep it). Rejected: sending browsers to port 80 (LuCI's login page loads there, but its pages then fail with "No related RPC reply", because GL's web server has no `/ubus/`) or to 8443 (expired self-signed certificate). See `docs/development/findings/P0-mango2.md`.

#### 6.2.2 Which VLAN adoption happens on
- A factory switch has no VLAN config, so it sits untagged in whatever VLAN the port it's plugged into gives it, and takes a DHCP lease there.
- **v1 rule: adoption only happens on the switch-facing interface's native VLAN** (normally `lan`). The daemon listens there only.
- A factory switch plugged into an access port on another VLAN is **not** adopted. If the router sees its DHCP lease on another VLAN (Ubiquiti MAC prefix, factory hostname), the Switches page shows: "A new switch is on VLAN 40 (Flex-A port 4). Move it to a lan or trunk port to adopt it." As built (30 Dec 2026): it goes by the hostname `USW-Flex-Mini` in the DHCP leases, with an address in a tagged VLAN's subnet, and says "possible" because nothing else identifies it. It names the port only if an adopted switch sees the MAC. No DHCP from the router on that VLAN means no hint, and an unplugged switch is listed until its lease ends.
- Once adopted, a switch's management stays on the native VLAN (`switch.managementvlan`); v1 doesn't move it.

### 6.3 Provisioning
- Build `mgmt_cfg` and `system_cfg` from UCI. For the Flex Mini, the keys (from Flex Direct's builders and its list of keys found in firmware 2.1.6):
  - `switch.port.N.name`, `switch.port.N.opmode` (`switch` or `mirror`), `switch.port.N.mirror_port`, `switch.port.N.pvid` (left out for a trunk, always sent for an access port, see 6.7);
  - `switch.port.N.isolation`, `switch.port.N.status` (port on/off): `isolation=enabled`, `status=disabled`, and no line for the normal state. Seen from UniFi Network 10.6.111 on 28 Dec 2026; `status` also works on the real switch;
  - also present, unused in v1: `autoneg`, `speed`, `duplex`, `flowctrl`, `stormctrl.{bcast,mcast,ucast}`, `egress_rate_limit_kbps`;
  - `switch.managementvlan`, `switch.jumboframes`, `switch.mtu`;
  - a fixed preamble of network, DHCP client and NTP lines, as in Flex Direct's `defaultSystemConfig`. Set the NTP server lines to the router rather than Ubiquiti's pool (5.8).
- `mgmt_cfg`: `capability=…`, `cfgversion=`, `led_enabled=`, `use_aes_gcm=true`, the inform URL, and `authkey=` only during adoption.
- New `cfgversion` per change (random 16 hex chars).
- A change counts as **applied** only when the switch reports that cfgversion in an inform. Otherwise it stays **pending**, and after 3 informs it's **failed** with an alert in the UI.
- Changes are listed in the unsaved-changes bar before apply (5.3.3). There's no rollback (5.3.4).
- **Reconcile, don't restore.** The router's UCI is the desired state. Whenever a switch checks in with a cfgversion that isn't the one last applied (a missed send, or a re-adoption after a reset), the daemon simply sends the saved config again. A factory-reset switch waits until someone adopts it (28 Dec 2026).

### 6.4 Other commands
- `noop`: `{"_type":"noop","interval":10,"server_time_in_utc":"<ms>"}`. Interval 10s. **P2 (28 Dec 2026): the Flex Mini ignores shorter ones,** so it always checks in about every 10 seconds, plus once about 1.3 seconds after taking a config.
- `setdefault`: factory reset. Snapshot, send `setdefault`, then the switch comes back as a factory device and waits. Once someone adopts it, its saved config goes out (6.2, 6.3). No separate restore step. As built (30 Dec 2026): it is sent up to 3 times while the switch still uses its own key, and never later than 2 minutes after the first. Once the switch is back on the default key, its key is dropped and only its settings stay. A switch waits for those behind it to be told first. The real Flex Mini obeyed it at the first attempt and was waiting for adoption 20 seconds later.
- `reboot`: `{"_type":"reboot","reboot_type":"soft"}`. Works on the Flex Mini: the link drops for about 6 seconds and it checks in again after about 15 (M5 step 1, 29 Dec 2026).
- `upgrade`: see 6.4.1.
- locate: see 6.4.2.

#### 6.4.1 Firmware upgrades
Rewritten on 30 Dec 2026 to match what was built (M7). Tested on the real Flex Mini from 2.1.6.762 to 2.1.3.755 and back, one run each way, 42 to 78 s. See `docs/development/findings/M7-firmware.md`.

The switch updates itself: the controller sends `{"_type":"upgrade","version":…,"md5sum":…,"url":…}` once, and the switch downloads, flashes and restarts on its own. The Flex Mini accepts that form over plain HTTP, and fetches the file twice, 5 to 8 seconds apart (30 Dec 2026).

**The file always comes from a copy on the router** (Matt, 30 Dec 2026). It is kept in `/etc/unifi-unplugged/firmware/<model>/<version>.bin` with its facts in a `.json` beside it, and served on the inform port at `/fw/<model>/<version>.bin` only while an upgrade that uses it is under way. Handing the switch Ubiquiti's own link was planned as the default when online, and is not built: the copy works with and without internet.

- A copy gets there by download (someone presses a button, and the router needs internet) or by upload from a browser or the command line.
- **An upload is checked by what is in the file** (Matt, 31 Dec 2026), so a new version needs no internet and no new release of this project. A file is accepted if its SHA-256 is one that Ubiquiti published, or if it has the form of an image for the model, every part matches its own CRC-32, and its version is inside. That shows it is whole and for this model, not who made it; only someone logged in to the router can upload. A file that claims a known version but has another checksum is refused. The layout is from Flex Direct's documentation. It fits releases 2.0.9 to 2.1.6; the older ones have another layout, and are known by checksum.
- **Downloads** must match the SHA-256 on Ubiquiti's list. The releases known when a version of this project was made are in the program; "Check for new versions" adds later ones.
- **Versions not tried on a real switch** are marked "not tested", in the list and before installing. They are not blocked, and Update all includes them (Matt, 31 Dec 2026). The versions tried are in `daemon/internal/firmware/known.go`.
- The file on Ubiquiti's download page is about 2.7 MB and begins with the Flex Mini's own image of about 500 kB. An upload of either works, and only the image is kept.
- **The project never ships Ubiquiti firmware.** Images only go from Ubiquiti's servers to the user's own router and switch.
- Nothing contacts Ubiquiti unless someone presses a button. The request holds only the model.

Rules:
- one switch at a time. "Update all" (30 Dec 2026) takes them in turn, the furthest from the router first, so that none is cut off while it fetches its file. It waits for each to confirm its config, and stops at the first failure. The queue is not saved: after a restart of the router only the one under way carries on;
- the switch must be online, in sync, and up for over 60 s;
- a snapshot first, if there is saved config;
- its config is locked meanwhile, and nothing else is sent to it;
- older versions can be installed, and so can the current one again;
- the file is offered until the switch checks in again, even after 10 minutes or a restart of the router: the unfinished upgrade is recorded in `devices.json` before the command goes out. A Flex Mini fetches the file twice, and the second time it is probably its loader asking;
- success only when the switch reports the new version, and for the same version also a restart;
- failure when it does not check in within 30 s, does not fetch the file within 3 min, restarts on the old version, or is not done within 10 min. If it comes back on the new version later, that counts as success. `docs/recovery.md` has the next steps.

**Pinning** (`firmware_pin`, flagging switches on another version) is not built.

#### 6.4.2 Locate
Flashes the switch's LED so it can be found in a rack or under a desk, like UniFi's Locate.
- The command is a `cmd` reply: `{"_type":"cmd","cmd":"set-locate"}` and `unset-locate` (Network 10.6 names; older builds used `locate`/`unlocate`). The device then reports `locating: true` or `false` in its informs, which the UI reflects. unifi-emu and dragoman agree on this. The Flex Mini honours both (P2, 28 Dec 2026).
- **UI:** a Locate button on each switch card and on the detail page. While active it shows "Locating… Stop" with a pulsing dot.
- The daemon stops it automatically after 2 minutes. If the switch is offline by then, the stop is sent when it returns.
- It doesn't change config or cfgversion, and isn't part of staged changes.
- Disabled for offline switches.
- Start and Stop each take up to about 10 seconds to reach a Flex Mini, because it ignores a shorter inform interval (P2, 28 Dec 2026). The button should show "Starting…" and "Stopping…" until `locating` changes. Locate also works with the LED turned off.

### 6.5 Status parsing
From the inform JSON payload: identity (`mac`, `serial`, `model`, `version`), `port_table` (link, speed, duplex, rx/tx bytes, packets and errors), uptime, `locating`, the applied `cfgversion`, and where present `mac_table` per port and `lldp_table`. Field names are in unifi-emu's protocol spec. Save a real Flex Mini inform in P2 and check which of these it sends.

### 6.6 Connected devices per port (conditional on P2)
Full-firmware switches report a `mac_table` per port and an `lldp_table`. **Only if** P2 shows the Flex Mini does too. Without that the router can't tell which port a device is on, and the feature is dropped. **P1 (28 Dec 2026): it reports both, even in factory state,** so the feature stays.

- **Source:** the switch's per-port MAC table (and LLDP neighbours, if reported).
- **Resolving names**, all local on the router:
  1. static DHCP leases in UCI (`config host` names);
  2. `/tmp/dhcp.leases`;
  3. the neighbour table (`ip neigh`) for the IP;
  4. otherwise the MAC address. No vendor names: the list would be about 1MB and does not fit the size budget (29 Dec 2026).
- **Display rules per port:**
  - **access port:** list devices as "hostname · IP". Show the first, then "+N more"; the full list on hover/tap.
  - **trunk to the router** (the uplink to the Mango 2): show only "Mango2 · ROUTER", never the devices behind it.
  - **trunk to another adopted switch:** show only that switch's name with a SWITCH tag, linking to its page. Never the devices behind it.
  - **trunk to anything else:** the same as an access port (29 Dec 2026). It was only a count, but every port starts as a trunk, so a laptop on a new switch had no name.
- How a port is recognised as leading to the router or a switch: the router's own LAN MAC, or an adopted switch's MAC, in that port's MAC table; or `lldp_table` (an entry whose chassis ID is a known device's MAC). The old teardown's boot log shows the Flex Mini firmware logging an LLDP neighbour, so the data probably exists; whether it's in the inform is for P2.
- The same detection gives the **management port** (5.3.4).
- Refreshed with each inform; RAM only, never written to flash.

### 6.7 Port model on the Flex Mini
What's known:
- The firmware's port keys include `pvid` but **no tagged-membership key** (Flex Direct's list from 2.1.6; jade.wtf's capture from 1.x shows the same shape, with the uplink configured like any other port).
- The full-firmware VLAN lines (`switch.vlan.N.port.P.mode=exclude` and friends, 5.7) are a different config family. Nothing suggests the Flex Mini's firmware reads them.
- In the official controller, people do run "Allow All" trunks through Flex Minis.

So the expected model is: **every port passes all tagged VLANs, and `pvid` only chooses the untagged one.** There's then no difference between an access port and a trunk, and nothing to configure but one VLAN per port.

| Test result (P2) | Design |
|---|---|
| Tagged frames pass on every port (expected) | **Each port has just a VLAN.** No Access/Trunk toggle. The UI says plainly that every port also carries tagged VLANs, so VLANs separate devices but **aren't a security boundary** against a device that tags its own traffic. Port isolation is the only real restriction. |
| Tagged frames are dropped on every port | Trunks to other switches don't work on a Flex Mini. The uplink and downstream ports are then limited to the one untagged VLAN each; say so, and drop multi-VLAN daisy-chaining. |
| Sending the full-firmware `exclude` line changes the behaviour | The firmware does honour per-port membership. Keep the Access/Trunk toggle as drawn in the mockups. |

Tests, with the switch adopted (by Flex Direct or the early daemon):
1. Port 2 on PVID 20, port 1 on PVID 1. Send frames tagged VLAN 30 into port 2; see whether they leave port 1 still tagged.
2. Add `switch.vlan.*` lines with `exclude` for VLAN 30 on port 2, re-apply, repeat.

**Decided (Matt, 28 Dec 2026): keep the Access/Trunk choice, with these two types only.**

| Type | Lines sent | What the port carries |
|---|---|---|
| **Access** | `switch.port.N.pvid=<VLAN>`, always, including `pvid=1` | That VLAN untagged. Other tags are dropped both ways. |
| **Trunk** | no `pvid` line | VLAN 1 untagged and every other VLAN tagged. Nothing to choose. |

The router's port must stay a trunk, so it never gets a `pvid` line. P2 test 1 showed this on the real switch, and UniFi Network 10.6.111 sends the same lines. It refuses a trunk with another untagged VLAN or with a VLAN left out on this model, so those are not offered here either. None of the three rows above was right. See `docs/development/findings/P2-flex-mini.md`.

The mockups already show an Access/Trunk toggle, so it stays. Their choice of native VLAN on a trunk goes, because it is always VLAN 1. Their auto-adopt list goes too (28 Dec 2026).

## 7. Networking and security
- Bind the inform listener and TLS client to the configured switch-facing interface only (6.2.2). Never listen on WAN.
- The factory switch accepts the public `ubnt`/`ubnt` credentials, so anything on that VLAN could adopt a factory switch first. That's inherent to the hardware.
- The default OpenWrt `lan` zone input is ACCEPT, so no firewall rule should be needed. If one is, add it via **UCI firewall** only (works on fw3 and fw4), never raw iptables/nft. The one exception is the port 8080 redirect, which must come and go with the daemon (6.2.1, 29 Dec 2026). Both target platforms use nftables.
- Inform is plain HTTP by design (payload encrypted per device). The pages are protected by GL's login on GL firmware, and by LuCI's login and the rpcd ACL in LuCI. A call to GL's RPC address without a login is refused (M5 step 1, 29 Dec 2026). The daemon has no separate web UI.
- Never log keys. Redact `authkey` in debug output.

## 8. GL.iNet compatibility layer
Keep all GL-specific behaviour in one module (`internal/platform/gl.go`) selected at runtime by detecting GL firmware (e.g. presence of `/etc/glversion` or `gl-sdk4-*` packages; confirm in P0). Items:
- **dnsmasq:** the service writes the name to `/tmp/hosts/unifi-unplugged` and tells dnsmasq to read it again, rather than editing `/etc/config/dhcp`, in case the GL UI rewrites it. Not `/tmp/dnsmasq.d`, as planned before: OpenWrt 25.12 no longer reads that folder, while both releases read `/tmp/hosts` (29 Dec 2026, from their dnsmasq scripts). Checked on the Mango 2 the same day (`docs/development/findings/M4-package.md`). (P1, 28 Dec 2026: a hand-added entry in `/etc/config/dhcp` survived a lease-time change in the GL UI.)
- **Interface naming:** resolve the LAN device/bridge via `ubus call network.interface.lan status`, not hard-coded names.
- **Ports in use:** pick the default inform port from P0 results.
- **Firmware upgrades remove the plugin.** On GL firmware, user-installed packages are gone after a firmware upgrade even with "Keep settings"; only config survives. With no internet they can't be re-downloaded. So:
  - on install, the package copies the file it came from to `/etc/unifi-unplugged/pkg/` (preserved by the keep list). A package installed from an online feed has no such file, so there is no copy;
  - `docs/quick-start.md` gives the one-line reinstall (`opkg install /etc/unifi-unplugged/pkg/*.ipk`). Removing the package on purpose deletes the copy;
  - while the plugin is missing the switches keep running their last config, and they're managed again as soon as it's reinstalled, because the keys survived;
  - optional experiment X3: a boot script in the keep list that reinstalls automatically.
- **LuCI presence:** if LuCI isn't installed, the package still works headless via `unplugged`, with a post-install message pointing to GL admin → System → Advanced Settings.

## 9. Packaging and build
- Repo layout:
  ```
  /daemon            Go module (cmd: the controller and bench tools; internal: controller, wire, flexmini, vlans, firmware, store and others)
  /luci              the web pages: src (shared), wrappers (GL, LuCI), files, test
  /openwrt           package Makefiles (daemon: unifi-unplugged, page: luci-app-unifi-unplugged)
  /docs              this spec, user guides, findings
  /test              golden packets, a script that fetches test tools
  ```
- One OpenWrt package Makefile per package, built by `openwrt/build.sh` (no CI while the repo is private):
  - OpenWrt **22.03.4** SDK (`ramips/mt7621`) → `.ipk` for GL firmware and OpenWrt up to 24.10;
  - OpenWrt **25.12.x** SDK (`ramips/mt7621`) → `.apk`. Each makes the packages for all five architectures, since the program is built by Go alone (31 Dec 2026). The name of the daemon's file ends in the architecture. The pages are the same for all.
- The daemon package installs the prebuilt binary from the Go build step (package type: binary-only), so Go isn't needed inside the SDK.
- A build script on the PC for now; no automatic builds yet (decided 28 Dec 2026). Later: GitHub Actions, artefacts per target, release tags.
- Post-install: enable the service, `rpcd` reload, LuCI cache clear (`rm -f /tmp/luci-indexcache*`).
- **Uninstall:**
  - Removing the package leaves switches adopted to a controller that no longer exists; they keep their last config but can't be managed until factory-reset.
  - **Forget** (Matt, 30 Dec 2026) does what UniFi's own Forget does: it factory-resets the switch, then deletes its key, config and snapshots. An offline switch cannot be reset, so only what the router holds is deleted, and the switch then needs its button pressed.
  - The Settings page lists every switch the router has something saved for, there or not, with **Forget** for each, **Reset all** (config kept) and **Forget all** (nothing kept). Both send `setdefault` to each online switch and confirm each one returned to factory state. Offline ones are skipped and named.
  - The package's pre-remove script prints a warning if any switch is still adopted, but doesn't block removal.
- **Crew quick-start:** `docs/quick-start.md`, also as a one-page printable PDF for the kit lid. It covers:
  - plug in the router, then the switches;
  - open the page (bookmark URL);
  - what the port colours, T, dashed and amber outline mean;
  - Locate;
  - "a switch shows Waiting for adoption: press Adopt";
  - the clock banner;
  - a factory reset (pin-hole, 10s) and that it must then be adopted again on the page, which puts its settings back.

### 9.1 Open-source release
The project will be public on GitHub.
- **Name:** UniFi Unplugged. Repo and packages `unifi-unplugged` and `luci-app-unifi-unplugged`; the UCI config file, Go identifiers and RPC object are `unplugged` (no hyphen, which Go package names forbid and UCI names are safer without). Settled on 31 Dec 2026 (Matt). Earlier names considered and dropped: unifi-lite (reads as a Ubiquiti product tier), Un-iffy (clumsy), Understudy, informd. The name is defined in one place in the build (a single variable feeding the package name, config file name, data folder and socket path), so a rename is one edit plus a config migration on the router. Because the name contains Ubiquiti's mark, the non-affiliation line below is mandatory, and "Unplugged for UniFi" is the fallback wording if the mark in the name ever draws an objection.
- **Licence:** MIT, matching unifi-emu and Flex Direct so linked and ported code carries over. **dragoman is GPL-3.0:** use its protocol document for facts, never its code, tests or fixtures. disunified is MIT. Check unifi-openwrt's and OpenInform's licences before lifting anything from them.
- **README must say:** "UniFi Unplugged is an independent project. It is not affiliated with, endorsed by or supported by Ubiquiti Inc. UniFi is a trademark of Ubiquiti Inc." Describe it as "a lightweight controller for UniFi switches". No Ubiquiti logos, icons or product photos anywhere in the repo or UI.
- **Where the protocol knowledge comes from**, stated accurately in the README: published community documentation and open-source projects (credited in `THIRD_PARTY_NOTICES.md`), plus traffic observed from the author's own switch. This project contains no Ubiquiti code and its authors did not disassemble Ubiquiti firmware. Note honestly that one of the sources it relies on (Flex Direct) derived its list of Flex Mini config keys from static analysis of the firmware binary.
- **No Ubiquiti firmware** in the repo, releases or packages (6.4.1).
- **Captures and golden files** committed as test data must be scrubbed first: device keys and authkeys replaced with fixed test values, MAC addresses and serials replaced with documentation ranges, IP addresses and hostnames from the author's network replaced, and any SSIDs, usernames or admin hashes removed. This is done by hand. A Go test (`TestNoRealAddresses`) fails if a MAC address outside the documentation and test ranges appears in the repo.
- **Security reports:** a `SECURITY.md` with a contact, since the tool holds switch keys.

## 10. Test devices
No simulator is written from scratch.
- **unifi-emu** provides the fake devices: as a Go library in unit and integration tests, and as a container in CI. Its fleet includes a `USMINI`. This covers inform, adoption over inform, key handling, cfgversion confirmation, commands, the pretended upgrade and reboot, and multi-switch.
- **A small Flex Mini shim** in `daemon/internal/flexminitest` (moved from `test/flexmini` on 28 Dec 2026, because Go only lets the daemon's own module use its internal packages) adds what unifi-emu's generic device doesn't have: the TLS listener on port 22 that accepts the adopt message (Path B), and a check that the `system_cfg` it's sent contains only keys the Flex Mini firmware knows (6.3). Offer the port-22 behaviour upstream to unifi-emu if P1 confirms it's real.
- **dragoman's simulated switch** is a second device for the v2 driver.
- The LuCI UI is developed on a PC against the daemon plus unifi-emu.
- Real Flex Mini informs and replies captured in P2 become golden files (scrubbed, 9.1).

## 11. Test plan
1. **Unit:** codec round-trips (CBC/GCM, zlib) against golden captures; config builder output against captured `system_cfg`; UCI validation.
2. **Simulator integration:** adopt → provision → change → confirm; reboot daemon mid-adoption; key rotation; reset and recovery; 3 simulated switches.
3. **Hardware: GL firmware on Mango 2.**
   - Install `.ipk`.
   - Adopt a factory Flex Mini.
   - Port 1 trunk (VLAN 1 untagged, the rest tagged) to the Mango 2; port 2 access VLAN 20; verify with a laptop on each VLAN and a tagged sub-interface on the trunk.
   - Power-cycle switch and router; config persists, no re-adoption needed.
   - Factory-reset the switch with its button; it waits, and after Adopt its saved config is back.
   - Daisy-chain a second Flex Mini via a trunk on port 5; both managed.
   - Mirror session works.
   - Add a VLAN in LuCI: it appears in the plugin's port pickers without restarting anything. Rename it: the new name shows and nothing else changes. Delete it: affected ports are flagged.
   - Firmware: with WAN, download a version to the router; with no WAN, upload one; upgrade from the copy with no WAN; version confirmed after restart (6.4.1).
   - GL firmware upgrade with "keep settings": the plugin is gone, keys and config survive; reinstall from `/etc/unifi-unplugged/pkg/` with no internet, and the switches are managed again without re-adoption.
   - **Tagged leak:** on a port set to Access, send frames tagged for another VLAN; they must not reach other ports (or the result is documented, 6.7).
   - **Address change:** change the router's LAN IP; the switches keep checking in (6.2.1). Change the inform port from Settings; online switches follow.
   - **Wrong-VLAN adoption:** plug a factory switch into an access port on another VLAN; it isn't adopted and the hint appears (6.2.2).
   - **Cut-off link:** make the trunk to a second switch an access port; the confirm dialog appears, and reverting brings the second switch back.
   - GL's themes, and LuCI's light and dark ones, desktop and phone width.
4. **Hardware/VM: stock OpenWrt 25.12.** Install the `.apk` on another MT7621 device (or x86 VM, with a switch on a USB NIC); run the same functional steps. **Done in an x86-64 VM with simulated switches, 31 Dec 2026** (`docs/development/findings/M8-openwrt-25.12.md`). Still open with a real switch.
5. **Resource check:** RSS and CPU on the Mango 2 with 3 switches, checking in every 10 seconds (the Flex Mini ignores shorter intervals, P2).
6. **Offline clock:** boot the Mango 2 with no WAN.
   - Check-in ages and timeouts still behave.
   - The clock banner appears; "Set from this device" fixes it, and snapshot times taken earlier in the boot are corrected.
7. **Spare router:** take a LuCI backup, restore it onto a second Mango 2 and swap it in. The switches check in and stay managed, with no reset.
8. **Uninstall:** "Forget all" leaves each switch at factory defaults; removing the package without it shows the warning.

## 12. Router-side notes
1. The Mango 2 has one LAN port. A trunk to the Flex Mini needs VLANs on that port, with one OpenWrt interface (and DHCP) per VLAN. In v1 this is set up in LuCI by hand and read by the plugin (5.5). From v1.x the helper (5.5.3) can create it.
2. GL firmware 4.11.2 on the Mango 2 uses DSA: `br-lan` contains the port `lan` (P0, 28 Dec 2026). How it does VLANs, and what its pages make of LuCI's, is in 5.5.1.
3. The router's untagged network on the LAN port must be VLAN 1 (5.5).

## 13. Prerequisite tasks (before implementation)

Ordered so the least-supported claim is tested first (section 0).

**P1 — how does a factory Flex Mini reach a controller? (first; ~30 min; needs only the switch and a laptop)**
This tests the one claim that rests on a single source, and its better-supported alternative.
1. Factory-reset the Flex Mini. Put it on a network where the laptop is the DHCP and DNS server (or use the Mango 2 with a dnsmasq host record), with the name `unifi` answering the laptop's address.
2. On the laptop, log every HTTP request to port 8080 (any tiny HTTP server that prints the request line and body length will do) and run Wireshark.
3. **Path A:** within a minute or two, does the switch POST to `/inform` by itself? Does the body start with `TNBU`? Does it look up `unifi` in DNS?
4. **Port 22:** is TCP 22 open on the factory switch (`openssl s_client -connect <switch>:22`)? Does it present a TLS certificate?
5. **Path B:** only if you want to test it at this stage, send the adopt message from 6.2 with a URL on a different port and see whether informs arrive there.
6. Save the capture. A default-key inform can be decrypted by anyone, so this also gives the first real Flex Mini payload (does it list a MAC table? LLDP?).

Outcomes are in the decision rule in 6.2.

**P0 — hardware facts (Matt, ~15 min; any time)**
- Flex Mini exact firmware build (expected 2.1.6.762; the P1 inform reports it).
- On the Mango 2 over SSH:
  - `netstat -ltnp` (or `ss -ltnp`). Path A needs port 8080 free on the LAN side;
  - `cat /etc/glversion` (or the equivalent);
  - `opkg list-installed | grep -i -E "luci|gl-"`;
  - `ls /etc/dnsmasq.d /tmp/dnsmasq.d 2>/dev/null`;
  - `uci show network`;
  - `ubus call network.interface.lan status`.
- Edit something in `/etc/config/dhcp`, change an unrelated setting in the GL UI, and check whether the edit survives.
- Which LuCI theme(s) GL ships, and whether the LAN port is DSA or swconfig (from `uci show network`).

**P2 — full adoption and the Flex Mini specifics (~2 hours)**
Run Flex Direct (Docker) on a laptop against the switch, or the early daemon once M2 exists.
1. Adopt, and change a port's PVID and name. Confirm the cfgversion comes back.
2. **Tagged-frame tests (6.7):** both of them.
3. Port off (`status`), isolation, a mirror session, LED off: find the value formats that work.
4. Locate: send `set-locate`, then `unset-locate`. Does the LED flash and does `locating` appear in the inform?
5. Change the inform URL on the adopted switch (6.2.1): which method works?
6. (Moved to M7, 28 Dec 2026.) Firmware: send `upgrade` pointing at the same version served over plain HTTP from the laptop. Then once with the 2.7MB file.
7. Shortest inform interval the switch honours.
8. Save real informs and replies as golden files (scrubbed).
9. Reset the switch to factory state.

**No capture against the official UniFi controller is planned.** What it was for is now documented by unifi-emu and dragoman or covered by P1 and P2. It comes back only if P1 shows neither adoption path works, or P2 leaves the tagged-VLAN question unclear; then run the Network Application in Docker, adopt the switch from the first packet (including any port-22 traffic), and compare "Allow All" with "Block All" on one port.

## 14. Milestones
**Order changed on 30 Dec 2026:** Matt owns one Flex Mini and several US-8 and US-8-60W, so the full-firmware driver (5.7, until now v2) comes straight after M6, and firmware upgrades after that. In the end firmware came first (M7), and the driver waits for the hardware.

1. **M1 — foundations:** unifi-emu wired in as codec and test fleet; the controller answers a fake device's informs (404 while waiting). **Done 28 Dec 2026.**
2. **M2 — adoption:** adoption over inform against unifi-emu's `USMINI`, then the real switch by whichever path P1 showed works; Path B handoff and the Flex Mini shim if needed. **Done 28 Dec 2026,** including one real adoption (`docs/development/findings/M2-real-adoption.md`).
3. **M3 — provisioning:** Flex Mini `system_cfg`/`mgmt_cfg` (VLAN, name, LED, mirror, isolation, port on/off); cfgversion confirmation; snapshots. **Built 28 Dec 2026** and checked on the real switch (`docs/development/findings/M3-port-config.md`).
4. **M4 — OpenWrt packaging:** procd, UCI, rpcd, both SDKs built by a script; runs headless on the Mango 2. **Built 29 Dec 2026** and checked on the Mango 2 the same day (`docs/development/findings/M4-package.md`).
5. **M5 — VLAN read-through (5.5.1–5.5.2)** and the web pages, in GL's interface and in LuCI (`docs/development/m5-scope.md`).
6. **M6 — reset/recovery, several Flex Minis (simulated)**, typed VLANs and a wording pass (`docs/development/m6-scope.md`). Then the `usw` driver, starting with a bench check of a US-8-60W, and several real switches together.
7. **M7 — firmware upgrades (6.4.1).**
8. **M8 — hardware test plan pass on GL firmware;** stock 25.12 pass on stand-in hardware.
9. **M9 (v1.x) — "Add VLAN" helper (5.5.3).**

## 15. Optional experiments
- **X1 — restricted trunks** is now test 2 in 6.7.
- **X2 — DNS-only adoption** is now Path A in 6.2.
- **X3 — self-reinstall after a GL firmware upgrade:** a small script in the keep list that installs `/etc/unifi-unplugged/pkg/*.ipk` on first boot if the package is missing.

## 16. Open questions
Answered by P1 on 28 Dec 2026 (1: yes; 2: real, not needed; 3: yes, both):
1. Does a factory Flex Mini inform to `unifi:8080` by itself (Path A)?
2. Is the port-22 TLS channel real, and is it needed (Path B)?
3. Does the Flex Mini's inform include a MAC table and LLDP neighbours?

Answered by P2 on 28 Dec 2026 (4: only on a port with no `pvid` line, and `exclude` did nothing; 5: see 6.3; 6: `set-locate` yes, `upgrade` moved to M7; 8: none shorter than about 10 seconds):
4. Do tagged frames pass on a PVID port, and does an `exclude` line change that? (6.7)
5. Value formats for `status`, `isolation` and the mirror keys.
6. Does the Flex Mini honour `set-locate`, `upgrade` over plain HTTP, and the 2.7MB image?
8. Shortest inform interval the firmware honours.

Still open:
7. How to change the inform URL on an adopted Flex Mini.

Answered by P0 on 28 Dec 2026 (9: DSA, Bootstrap theme, LuCI on 8080; 10: a dhcp edit survived, network and firewall not tested):
9. GL firmware: DSA or swconfig on the LAN port; LuCI theme; what's on port 8080.
10. Does the GL UI revert UCI network/firewall/dhcp changes made outside it?

Settled in M4 (29 Dec 2026):
- Does the GL UI keep the port 8080 redirect when it changes firewall settings? Yes, for a port forward added and deleted. The redirect is not in UCI (6.2.1).

Settled in M5 step 1 (29 Dec 2026):
- Question 10 for the network file: GL's pages leave VLANs made elsewhere alone, but do not show them (5.5.1).

Desk work before M1 (11: yes; 12: 8.3 MB for the M2 daemon; unifi-emu's `inform` package is about 0.26 MB of that):
11. Do unifi-emu's exported `inform` functions cover the controller's direction (decode requests, encode replies)?
12. Binary size on the Mango 2 with unifi-emu linked in.
13. Check the licences of unifi-openwrt and OpenInform before reusing anything from them.

Settled since the last revision (kept for the record):
- The adoption key is the classic shared authkey sent in `mgmt_cfg`, not a public-key exchange.
- The command forms for Locate, upgrade and reboot.
- The Flex Mini's config key names.
- Why the Flex Mini's firmware is ~500KB inside a 2.7MB download.
