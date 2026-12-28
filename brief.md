# brief.md — first session

> **This brief is finished (28 Dec 2026).** Phase A, M1 and M2 are done. The current task is P2: read `docs/p2-scope.md` instead. The rest of this file is kept for the record.

Read `CLAUDE.md` first, then this. `docs/SPEC.md` is the full design; this brief says which part of it to do now.

## What this session is for

1. **Phase A (interactive, Matt at the bench):** run the two hardware checks the design is waiting on, P1 and P0 (spec section 13), and write down what was found.
2. **Phase B (autonomous):** build milestones M1 and M2 (spec section 14) on the PC against fake switches. Stop there.

Nothing after M2 is in scope for this session. No packaging, no LuCI, no provisioning.

## Phase A — bench checks

**Mode: interactive.** Matt does the physical steps (cabling, the reset button). Ask him before each one and wait. Batch questions where you can.

### The bench, and the rules for it

Matt's laptop is also on his home network, which is a managed UniFi network with a real controller. The Flex Mini must never see that network while it's in factory state, or the real controller will adopt it.

- The Flex Mini connects **only** to the Mango 2's LAN port and Matt's laptop. Nothing else plugs into it, and it never connects to the home network.
- The Mango 2's **WAN port stays unplugged** for the whole of Phase A.
- Factory-reset the Flex Mini **only after** it's cabled to the Mango 2.
- Talk only to the Mango 2 and the Flex Mini. Don't scan, probe or SSH to anything on the home network, and don't touch the home UniFi controller.
- Changes allowed on the Mango 2: one dnsmasq address entry, temporary DNS query logging, and files under `/tmp`. Anything else, ask first. Record every change in the findings file so it can be undone.
- Don't install packages on the Mango 2 (it has no internet in this phase anyway).
- Don't "forget" the switch in the home controller. Leaving its record there is how it gets back afterwards.

### How the bench is cabled

The laptop gets its internet from the home Wi-Fi, so it reaches the Mango 2 by Ethernet. The Mango 2 has one LAN port, so the cabling changes between stages:

- **Stage 1 (A1 to A3, no switch yet):** laptop Ethernet straight into the Mango 2 LAN port.
- **Stage 2 (A4 onwards):** Mango 2 LAN port to Flex Mini port 1, laptop Ethernet to another Flex Mini port. A factory Flex Mini should pass traffic like a plain switch, so the laptop still reaches the Mango 2 through it.

Because the laptop's route to the Mango 2 runs through the switch under test in stage 2:

- Start `informlog` on the Mango 2 so it survives the SSH session dropping (`nohup` or `start-stop-daemon -b`), logging to a file under `/tmp/informlog/`. Start it **before** the cables are moved.
- Expect SSH to drop while the switch resets and boots. Reconnect and read the log file.
- Record whether the factory switch did pass traffic between its ports. That is a finding in its own right.
- If the laptop can't reach the Mango 2 through the switch at all, don't change anything else. Ask Matt to join the Mango 2's Wi-Fi for a few minutes (he loses internet while he does) so the log can be copied off, then stop and report.

Windows keeps using Wi-Fi for internet as long as the Mango 2 hands out no better route. If the laptop loses internet when the Ethernet cable goes in, tell Matt; the fix is the interface metric on the Ethernet adapter, and it is his machine to change.

Before starting, confirm with Matt: the Mango 2's LAN address (GL default is 192.168.8.1), that the laptop can reach it, and the root password or key arrangement for SSH.

### A1. Mango 2 facts (P0) — do these first, they're read-only

Over SSH as root, save the output of each into `docs/findings/P0-mango2.md`:

```
uname -a
cat /etc/glversion 2>/dev/null; cat /etc/openwrt_release
opkg print-architecture
netstat -ltnp 2>/dev/null || ss -ltnp
opkg list-installed | grep -i -E "luci|gl-"
ls /etc/dnsmasq.d /tmp/dnsmasq.d 2>/dev/null
uci show network
uci show dhcp
ubus call network.interface.lan status
df -h; free -m
```

Answer in the findings file:
- Is TCP 8080 free on the LAN side? If not, what holds it?
- CPU architecture. The spec expects `mipsel_24kc` (MT7621A), which means `GOARCH=mipsle GOMIPS=softfloat`. Confirm before cross-compiling.
- Is the LAN port DSA or swconfig (from `uci show network`)?
- Which LuCI theme(s) are installed?

Leave the "does the GL UI overwrite hand edits to `/etc/config/dhcp`" check for the end of Phase A (A5), because it needs Matt in the GL web UI.

### A2. Build the listener

BusyBox `nc` on OpenWrt is often built without listen mode, so don't rely on it. Build a small logger instead; it's also the first slice of M1.

- `daemon/cmd/informlog`: listens on `:8080`, and for every request:
  - logs time, source address, method, path, headers and body length;
  - saves the raw body to `/tmp/informlog/<unixtime>-<n>.bin`;
  - if the body starts with `TNBU`, parses the 40-byte header (spec 6.1) and logs MAC, flags and lengths;
  - tries to decrypt with the default key and, if that works, logs the JSON and saves it beside the `.bin`;
  - **replies 404 with an empty body**, which is what a real controller sends to a device it hasn't adopted.
- Use unifi-emu's `inform` package for the packet and crypto work if its exported functions can decode a device's request. This is the desk check from spec 6.1: note in the findings whether it covers the controller's direction, and what the dependency adds to the binary size. If it doesn't fit, write the minimum needed here and say so.
- Cross-compile static: `CGO_ENABLED=0 GOOS=linux GOARCH=mipsle GOMIPS=softfloat` (subject to A1).
- Copy to the Mango 2's `/tmp` (RAM, not flash). OpenWrt's SSH server has no SFTP, so use `scp -O`.
- Test it before the switch is involved: `curl -v http://192.168.8.1:8080/inform` from the laptop should get a 404 and appear in the log.

### A3. Point the name `unifi` at the Mango 2

```
uci add_list dhcp.@dnsmasq[0].address='/unifi/<mango-lan-ip>'
uci set dhcp.@dnsmasq[0].logqueries='1'
uci commit dhcp
/etc/init.d/dnsmasq restart
nslookup unifi <mango-lan-ip>
```

Query the Mango 2 by address as shown. The laptop's own resolver may answer `unifi` with the home controller.

### A4. The test (P1)

1. Start `informlog` on the Mango 2 and `logread -f` in a second session.
2. Ask Matt to move to the stage 2 cabling, power the Flex Mini, and factory-reset it (reset button, held about 10 seconds). Wait for his go-ahead.
3. Watch for up to 5 minutes. Record:
   - the switch's DHCP lease (`cat /tmp/dhcp.leases`): MAC, address, hostname;
   - whether it looks up `unifi` in DNS (dnsmasq query log);
   - **Path A:** does it POST to `/inform` by itself? How often? Does the body start with `TNBU`? Which flags?
   - the decoded payload if the default key works: firmware version and build, model string, and whether it carries a MAC table, LLDP data and per-port counters. List the top-level field names.
4. **Port 22**, from WSL: `openssl s_client -connect <switch-ip>:22 </dev/null`. Is it open? Does it present a TLS certificate? Save the certificate subject and dates.
5. **Path B**: only if Path A showed nothing after 5 minutes, or Matt wants it tested anyway. Send the adopt message from spec 6.2 over TLS to port 22 (no certificate verification), with the URL `http://<mango-lan-ip>:8080/inform`, then close the socket and watch for informs. Write a small Go command for this (`daemon/cmd/handoff`); it's needed later regardless.
6. Copy the `.bin` files back into `test/captures/raw/` (git-ignored). Write a scrubbed copy of one decoded inform into `test/golden/` per the rules in `CLAUDE.md`.

### A5. Wrap up Phase A

- With Matt: change an unrelated setting in the GL web UI, then check whether the `unifi` address entry in `/etc/config/dhcp` survived. Record the answer.
- Turn DNS query logging back off and restart dnsmasq. Leave the `unifi` address entry in place unless Matt says otherwise, and note that it's there.
- Stop `informlog`.
- Write `docs/findings/P1-adoption-path.md`: what was done, what was seen, and the outcome against the decision rule in spec 6.2 (Path A works / only Path B works / neither).
- Update `docs/SPEC.md`: the evidence table in section 0, the decision in 6.2, and any P0 facts that change sections 3, 8 or 12. Keep the edits small and dated.
- Tell Matt the outcome in a few lines and confirm he's happy for Phase B to run unattended. The switch can stay on the Mango 2 or go back to the home network; if it goes back, the home controller should re-adopt it.

**If neither path works, stop after A5.** The design has a fallback for that (spec 6.2 and the last paragraph of section 13) and it needs a decision from Matt, not a workaround.

## Phase B — M1 and M2 on the PC

**Mode: autonomous.** Work through without check-ins. Finish with the report described at the end.

### Scope

- **M1, foundations.** Go module under `daemon/`. unifi-emu wired in as the codec (or the thin wrapper from A2) and as the test fleet. A controller process that listens for informs, tracks devices by MAC in memory and on disk, and answers 404 to devices that aren't adopted.
- **M2, adoption against fake devices.** The adoption sequence in spec 6.2 steps 1–5, against unifi-emu's fake Flex Mini (`USMINI`):
  - adopt on request (a CLI command is enough: `unifi-unplugged cli adopt <mac>`), and automatically for MACs on an auto-adopt list;
  - new key generated, **persisted before it's sent**, both keys accepted until the device uses the new one;
  - `mgmt_cfg` built per spec 6.2 and the gotcha in section 4 (`authkey=` and `cfgversion=` start a line);
  - a minimal `system_cfg` and cfgversion confirmation, enough to reach "adopted and in sync". Full port config is M3, not now;
  - Path B handoff as a library function plus the small port-22 test listener described in spec section 10, so the fallback is tested without hardware;
  - the default path order set by the Phase A outcome.
- State lives where spec 5.6 says, behind an interface so tests use a temp directory.
- CLI: `status`, `adopt`, `forget` (spec 5.1).

### Definition of done

- `go test ./...` passes on the PC, including an end-to-end test that starts the controller, starts a fake `USMINI`, adopts it, and sees it report the confirmed cfgversion under its new key.
- A test for the crash case: key persisted, process restarted before the device switches keys, adoption still completes.
- A test that a second, unlisted device stays in "waiting" and keeps getting 404.
- The binary cross-compiles for the Mango 2 and its size is recorded against the budget in spec section 3.
- `informlog` and `handoff` from Phase A still build.
- `README.md` says how to build and run the tests.

If the real switch is still on the Mango 2 and Matt has agreed, the last step may be one real adoption using the built daemon copied to `/tmp` on the Mango 2. Treat it as a bonus. Don't let it block the rest, and don't push port config to the real switch in this session.

### Not in this session

- OpenWrt packaging, procd, UCI, rpcd, LuCI (M4, M5).
- Port, VLAN, mirror, isolation or LED config beyond what adoption needs (M3).
- Firmware upgrades (M7).
- The tagged-frame tests and the other P2 items. Those come next and decide whether the Access/Trunk toggle survives (spec 6.7).
- Creating a public repo. Ask Matt before creating any GitHub remote, and make it private.

## End-of-session report

One summary for Matt, in this order:

1. Phase A outcome in one line (which adoption path works), with the two or three facts that matter most.
2. What was built in Phase B and how to run it.
3. Assumptions made, each with where it's recorded.
4. Anything that contradicts the spec, and whether the spec was updated.
5. Flags: things that need Matt's decision or hands.
6. Suggested next step (normally P2 on the real switch, then M3).
