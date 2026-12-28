# P1: how a factory Flex Mini reaches a controller

**Outcome: Path A works. Path B works too.** Clean-up on the router is done (see the change list).

## Setup

- Date: 28 Dec 2026. The Mango 2's own clock is wrong (it says 16 Dec 2026), so log times from it are only good for intervals.
- Router: see `P0-mango2.md`.
- Cabling: Mango 2 LAN port to Flex Mini, laptop Ethernet to another Flex Mini port, WAN unplugged. This is the brief's stage 2 cabling, used from the start; stage 1 was skipped.
- Before the reset the switch was adopted by a controller that is no longer present.

## What was done

### Changes on the Mango 2

**State at the end of Phase A:** only the `unifi` address entry remains. Everything else in this table was undone and checked, LuCI answers on 8080 again, and the lease time Matt changed for the GL test is back to 12h. `/tmp/informlog/` and `/tmp/dhcp.before-p1` are still in RAM until the next reboot.

| Change | Lasts | How to undo |
|---|---|---|
| `list address '/unifi/192.168.8.1'` in the dnsmasq section of `/etc/config/dhcp` | Permanent | `uci del_list dhcp.@dnsmasq[0].address='/unifi/192.168.8.1'; uci commit dhcp; /etc/init.d/dnsmasq restart` |
| `option logqueries '1'` in the same section | Permanent, to be removed in A5 | `uci delete dhcp.@dnsmasq[0].logqueries; uci commit dhcp; /etc/init.d/dnsmasq restart` |
| iptables redirect, LAN port 8080 to 8088, comment `unplugged-p1` | Until reboot | `iptables -t nat -D PREROUTING -i br-lan -d 192.168.8.1 -p tcp --dport 8080 -m comment --comment unplugged-p1 -j REDIRECT --to-ports 8088` |
| `informlog` running from `/tmp/informlog.bin` on port 8088 | Until reboot | `start-stop-daemon -K -p /tmp/informlog.pid` |
| `logread` copying dnsmasq messages to `/tmp/informlog/dns.log` | Until reboot | `start-stop-daemon -K -p /tmp/dnslog.pid` |
| `/tmp/dhcp.before-p1`, a copy of the original DHCP config | Until reboot | Delete it |

The redirect was not in the brief. LuCI already holds 8080 on all addresses (P0), so Matt approved it for this test. While it is in place LuCI is reached at `https://192.168.8.1:8443`.

### Listener (desk check, spec 6.1)

- unifi-emu v0.7.0's exported `inform.Decode` reads a device's request, and `Packet.Encode` / `EncodeGCM` build replies in the same format. No wrapper was needed.
- `Encode` and `EncodeGCM` always compress with zlib. Spec 6.1 plans uncompressed replies for the Flex Mini, which these functions cannot produce. Whether the switch accepts zlib replies is untested.
- unifi-emu v0.7.0 needs Go 1.27.4 or later.
- Size for the Mango 2: `informlog` 7,012,543 bytes; a bare Go HTTP server built the same way 6,750,399 bytes. The dependency adds about 0.26 MB. Memory in use at idle: about 5.4 MB.

### Checks before the switch was reset

- From the laptop, GET and POST to `http://192.168.8.1:8080/inform` got an empty 404 and appeared in the log.
- `unifi` resolves to 192.168.8.1. `unifi.lan` gives NXDOMAIN, although the router gives clients the domain `lan`.

### The test

- Matt factory-reset the switch with its button, cabled as above. No port-22 message was sent until the Path B test, after 15 check-ins by itself.
- Port 22 was checked from WSL with `openssl s_client -connect <switch>:22`, which opens TLS and closes without sending any application data.

## What was seen

### Path A: the switch finds the router by itself

Times are from the router's clock.

| Time | Event |
|---|---|
| 18:39:29 | Before the reset: the still-adopted switch looks up `unifi` and POSTs to `http://unifi:8080/inform`. The default key does not decode it, as expected. |
| 18:40:45 | After the reset: DHCP lease, hostname `USW-Flex-Mini`, same address as before |
| 18:40:50 | DNS query for `unifi` (type A) |
| 18:40:51 | **First inform by itself**, decoded with the default key |
| 18:41:21, 18:41:51 | Further informs, each answered 404. The interval is about 30 seconds. |

- Every lookup was for plain `unifi`. It never asked for `unifi.lan`, so the missing `unifi.lan` record does not matter.
- Request: `POST /inform`, `Content-Type: application/x-binary`, `User-Agent: AirControl Agent v1.0`.
- Packet: starts with `TNBU`, header version **0** (unifi-emu writes 1 and does not check it on decode), **no compression**. The first six factory check-ins used flags `0x09` (encrypted + AES-GCM). From the seventh, still getting 404s, it alternated `0x01` (AES-CBC) and `0x09`. The daemon must accept both.
- The LED flashes in factory state.

### What the inform contains

Model `USMINI`, firmware `2.1.6.762`, bootrom `1.0.8`, board revision 13. In factory state it reports `default: true`, `state: 1`, `cfgversion: "?"`.

| Item | Reported? |
|---|---|
| MAC table per port | **Yes**: `port_table[].mac_table`, with `mac`, `static`, `vlan`. Absent on ports with no link. |
| LLDP neighbours | **Yes**: `lldp_table`, with `chassis_id`, `port_id`, `local_port_idx`. It listed the laptop; the Mango 2 was not listed. |
| Per-port counters | **Yes**: bytes, packets, broadcast, multicast, errors, dropped, each way |
| Uplink port | **Yes**: `port_table[].is_uplink` |
| `locating` | Yes, `false` |
| Mirroring limit | `switch_caps.max_mirror_sessions: 1` |

Top-level fields: `bootrom_version hostname mac serial model model_display board_rev manufacturer_id version required_version time inform_url inform_ip uptime last_inform cfgversion default state selfrun_beacon discovery_response fingerprint anon_id locating isolated ip netmask system-stats first_error_conn last_error_conns fw_caps hw_caps sys_error_caps has_speaker ever_crash ever_recovery has_eth1 reboot_duration update_duration switch_caps port_table lldp_table if_table`

A scrubbed copy is in `test/golden/flexmini-2.1.6.762-factory-inform.json`.

### Port 22 on the factory switch

Open, and it speaks TLS 1.2 (`ECDHE-RSA-AES256-GCM-SHA384`). Self-signed RSA 2048 certificate, subject `C=TW, ST=TW, L=Taipei, O=ui.com, OU=<mac>, CN=<mac><6 characters>`, valid 2 Aug 2025 to 31 Jul 2035. This confirms the TLS listener. It does not show that the listener accepts the adopt message (Path B).

### Traffic through a factory switch

It passes traffic between ports like a plain switch: the laptop on port 5 reached the router on port 1 throughout.

### Path B: telling it over port 22

`daemon/cmd/handoff` sent the adopt message from spec 6.2 with the URL `http://192.168.8.1:8088/inform`, a different host and port from Path A so the two can't be confused.

- The switch accepted it and sent nothing back.
- Its next check-in, within 4 seconds, went to `192.168.8.1:8088`, and so did the one after. Its reported `inform_url` changed to match.
- The first inform afterwards also carried `inform_username: "adopt"` and an `inform_password` (redacted in the log). The second did not.
- It still used the default key and still reported `default: true`, so the handoff only changes the address; adoption itself still has to follow.
- Left unadopted, the switch does not stay on the new URL. Its next seven check-ins went: new, `unifi:8080`, `unifi:8080`, new, `unifi:8080`, `unifi:8080`, new. So an unanswered handoff cannot strand a switch on a wrong address, but a handed-over switch may take up to about 90 seconds to come back to the new URL.
- After a factory reset it went straight back to `unifi:8080` (first check-in 14 seconds after boot).

### GL web UI and `/etc/config/dhcp` (P0, question 10)

Matt changed the LAN DHCP lease time in the GL web UI (12h to 11h). GL edited that one value in `/etc/config/dhcp`; the `unifi` address entry and `logqueries` survived, and the name still resolved. Network and firewall edits were not tested.

## Outcome

Against the decision rule in spec 6.2: **Path A works**, so it is the default, with Path B as the automatic fallback.

Spec sections changed: 0, 3, 6.1, 6.2, 6.2.1, 6.6, 8, 12, 16.

**Needs a decision:** LuCI holds port 8080 on GL firmware, and Path A only works on 8080. Options are a permanent LAN-only redirect (what this test used), moving LuCI to another port, or relying on Path B with another port.
