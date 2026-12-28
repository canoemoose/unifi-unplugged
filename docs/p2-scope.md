# P2: what the real Flex Mini does with settings

**Mode: interactive**, Matt at the bench. Small steps, and ask before anything marked amber.

**Objective:** find out how the Flex Mini behaves and which setting formats it accepts, so M3 (port config) can be built without guessing. The spec for this is section 13 (P2), with 6.3, 6.4 and 6.7.

**Not in P2:** building M3, LuCI pages or packaging. Test tools only.

## Where things stand (28 Dec 2026)

- Mango 2 LAN port to Flex Mini port 1; laptop Ethernet to port 5; WAN unplugged; laptop internet over Wi-Fi. `ssh mango` works.
- The switch is adopted by our daemon and in sync.
- The daemon runs from RAM on the Mango 2. **A router reboot loses it and the redirect.** To bring them back, from `daemon/` after building (README):

  ```
  ssh mango 'mkdir -p -m 700 /tmp/unplugged /tmp/unplugged/state'
  scp -O bin/unifi-unplugged-mipsle mango:/tmp/unplugged/unifi-unplugged
  scp -O ../test/captures/raw/bench-switch-devices.json mango:/tmp/unplugged/state/devices.json
  ```

  Then on the router:

  ```
  chmod 755 /tmp/unplugged/unifi-unplugged; chmod 600 /tmp/unplugged/state/devices.json
  start-stop-daemon -S -b -m -p /tmp/unplugged/pid -x /bin/sh -- -c 'exec /tmp/unplugged/unifi-unplugged daemon -debug -listen 192.168.8.1:8088 -luci http://127.0.0.1:8080 -inform-url http://unifi:8080/inform -state-dir /tmp/unplugged/state -socket /tmp/unplugged/sock -leases "" 2>/tmp/unplugged/daemon.log'
  iptables -t nat -I PREROUTING -i br-lan -d 192.168.8.1 -p tcp --dport 8080 -m comment --comment unplugged-p1 -j REDIRECT --to-ports 8088
  ```

  Status: `/tmp/unplugged/unifi-unplugged cli -socket /tmp/unplugged/sock status`

- The switch's key is backed up in `test/captures/raw/bench-switch-devices.json` (git-ignored). **Copy it off the router again after any re-adoption**, or the switch needs another factory reset.

## Rules

The bench rules in `CLAUDE.md` apply. Also:

- **Port 1 is the switch's link to the router. No test changes its VLAN, on/off or isolation**, or `switch.managementvlan`.
- **Port 5 is the laptop's link.** A bad setting there cuts off SSH, not the switch, so the daemon can still undo it. Use ports 2 to 4 where possible, and only change port 5 with a timed undo.
- Never loop a cable between two switch ports: the Flex Mini has no STP.
- Recovery if the switch goes quiet: wait 2 minutes, then Matt factory-resets it and we run `cli adopt` again.

| Mark | Meaning |
|---|---|
| Green | Cannot cut anything off. Go ahead. |
| Amber | Could cut off the laptop or need a factory reset. Ask first. |

## The second test device: the Mango 2's own WAN port

Matt agreed on 28 Dec 2026 to use the WAN port as the device on Flex Mini port 2 (port 3 for the mirror test). It is a separate port from LAN, so the router can send tagged frames out of one and listen on the other. **This is the one exception to "WAN stays unplugged": the cable goes to the Flex Mini and nowhere else.**

Do this in order:

1. With the cable out, turn the WAN connection off: `ifdown wan`. Otherwise it asks its own LAN for an address, which could confuse the router's routing and cut off SSH.
2. Check that `ubus call network.interface.wan status` says `"up": false` and `"autostart": false`, and that `wan` is not in `br-lan` (that would be a loop).
3. Matt plugs in the cable: Mango 2 WAN to Flex Mini port 2.
4. Check again straight away, and after a minute, that WAN is still off and has no address. GL's software reacts to cables and may turn it back on. **If it does, unplug the cable first**, then work out why.
5. At the end: unplug the cable, then `ifup wan`.

`ifdown` does not survive a reboot, so **unplug this cable before restarting the router**.

For the isolation test (2c), the two devices can be the WAN port and the laptop, with isolation on port 2 only if port 5 has to be left alone.

**Backup if this does not work:** Matt has spare USB network adapters. One can be handed to WSL with `usbipd-win` (needs installing on Windows), which gives WSL a real Linux network port. WSL's kernel has the module for ASIX AX88179 adapters; check others first. That adapter connects only to the Flex Mini.

## Before the bench: tools to build

- [ ] **Bench commands in the daemon**, only present when it is started with `-bench`:
  - send extra `system_cfg` lines with a new cfgversion, with an optional timed undo. It refuses lines for port 1 and `switch.managementvlan`;
  - send one raw command (`set-locate`, `reboot` and so on), but not `upgrade`;
  - set the check-in interval;
  - save decoded informs to a folder.

  The timed undo works because the switch still reaches the daemon through port 1. It is a bench aid, not the automatic rollback that spec section 2 rules out.
- [ ] **`cmd/vlanprobe`**, because the Mango 2 has no `tcpdump` or `arping`. It sends a counted burst of VLAN-tagged test frames, and listens for them and reports the tag. It uses raw frames on a named port (`lan` or `wan`), so no VLANs need setting up on the router.
- [ ] Tests for both, against the fake switch.

## Tests

### 1. Tagged VLANs (first: it decides the port design)

- [ ] **1a. Green. Router to port 5, everything on VLAN 1.** Send 1,000 frames tagged VLAN 30 into port 1. Does port 5's `tx_broadcast` counter rise by about 1,000? Repeat untagged as a control. This shows whether tagged frames get through, but not whether they keep their tag.
- [ ] **1b. Green. Same, listening on the WAN port, with port 2 on PVID 20.** Does the VLAN 30 burst still reach it, and is it still tagged 30? With the cable out nothing should arrive: check that first.
- [ ] **1c. Green. The other way, and the tag itself.** The WAN port sends VLAN 30 frames into port 2 while the LAN port listens. Do they arrive still tagged 30? This is the test in spec 6.7.
- [ ] **1d. Amber. Full-firmware `switch.vlan.*` lines** with `exclude` for VLAN 30 on port 2, then repeat 1b and 1c.

| Result | Port design (spec 6.7) |
|---|---|
| Tagged frames pass everywhere | One VLAN per port, no Access/Trunk choice. The UI says VLANs are not a security barrier. |
| Tagged frames are dropped | No trunks through a Flex Mini. Each port carries one VLAN. |
| `exclude` changes the behaviour | Keep the Access/Trunk choice as in the mockups. |

1b to 1d use the WAN port, set up as above.

### 2. Port settings

For each: send it, check the cfgversion comes back, and check the effect as well as the report.

- [ ] **2a. Green.** Port 2 name, and PVID 20 then back to 1. Does leaving the `pvid` line out reset it to 1?
- [ ] **2b. Green.** Port 3 off and on. Try `switch.port.3.status=disabled`, then other forms. The inform's `enable` field and the link light show the result.
- [ ] **2c. Green.** Isolation on ports 2 and 3: can they reach each other, and the router?
- [ ] **2d. Green.** Mirror to port 3 (`switch.port.3.opmode=mirror`, `switch.port.3.mirror_port=5`). Move the WAN cable to port 3 to listen, and use port 5 (the laptop) as the source instead of port 2.
- [ ] **2e. Green.** LED off and on (`led_enabled` in `mgmt_cfg`).
- [ ] **2f. Amber.** An invalid value on port 4. Is it ignored, or does the whole config fail? The daemon stops after 3 tries.
- [ ] **2g. Green.** Power-cycle the switch. Do the settings survive, and is it still in sync?

### 3. Commands

- [ ] **3a. Green.** `set-locate`, then `unset-locate`. Does the LED flash, and does `locating` change?
- [ ] **3b. Green.** Check-in interval of 5, 2 and 1 seconds. Which are honoured?
- [ ] **3c. Green.** `reboot`. How long is it away?
- [ ] **3d. Amber.** Change the inform URL with `inform_url=` in `mgmt_cfg`, to `http://192.168.8.1:8088/inform`, then back. If that does nothing, try `set-adopt` with a `uri`. Does the change survive a power cycle?

### 4. Loose ends from Phase A

- [ ] **4a. Amber.** Factory-reset, with the `unifi` DNS entry removed for the test and the port 22 fallback on. Does the daemon bring the switch in by itself after 60 seconds? This changes the router's DNS, so put the entry back afterwards.
- [ ] **4b. Green.** Memory after an hour with LuCI in use (it was 7 MB, then 10 MB; the limit is 15 MB).

### 5. Firmware: moved to M7

Matt decided on 28 Dec 2026 to leave the firmware tests until the firmware feature is built. They are in spec section 13, P2, item 6.

### 6. Finish

- [ ] Factory-reset or keep adopted: Matt's choice. Back up the key if kept.
- [ ] Scrubbed copies of an adopted inform, and one with ports configured, in `test/golden/`. Check them for keys first.
- [ ] Write `docs/findings/P2-flex-mini.md`, make dated spec edits (6.2.1, 6.3, 6.4, 6.7, 16), and flag anything that needs a design choice.

## Good stopping points

After test 1 (the port design is decided) and after test 2 (M3 can start). Tests 3 and 4 can wait for another day.

## Decided

- Second device: the Mango 2's WAN port first, a USB adapter in WSL as the backup.
- Firmware tests: M7.
