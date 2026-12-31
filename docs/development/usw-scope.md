# US-8 and US-8-60W: the full-firmware driver

Written 30 Dec 2026, before any bench work. The design is spec 5.7.

## Objective

Adopt a US-8-60W and a US-8 beside the Flex Mini, and set their ports from the same pages: access or trunk, name, on or off, and PoE.

## Constraints

- **Never on a network with another UniFi controller, above all after a factory reset.** Only the Mango 2 and the laptop, WAN unplugged.
- Nothing is sent to the switch in part 1 of the bench session.
- Facts only from dragoman (GPL-3.0). unifi-emu (MIT) may be used with its notice.
- No unscrubbed captures in git. `system.cfg` can hold keys and password hashes.

## What is known

| | US-8 | US-8-60W | Source |
|---|---|---|---|
| Model it reports | `US8` | `US8P60` | unifi-emu catalogue |
| Ports | 8, all 1 GbE | 8, all 1 GbE | same |
| PoE out | 8 | 5 to 8 | same |
| Powered by PoE | Yes, on port 1 | No | same |
| Newest firmware | Not looked up | 7.6.11, 23 Nov 2026 | ui.com download page, from a search extract |

- They run Linux, so unlike the Flex Mini they have an SSH login (`ubnt`/`ubnt` from the factory, spec 5.7).
- Same check-ins and commands: `setparam`, `reboot`, `setdefault`, `set-locate`, and also `power-cycle` with a `port`.
- Same style of port lines (`switch.port.N.status=disabled`), plus one table per VLAN: `switch.vlan.<slot>.port.N.mode` is `tagged`, `untagged` or `exclude`. So a trunk can carry chosen VLANs.
- Today the daemon lists one but refuses to adopt it (`model not supported`).

## What is not known

1. Does one find the router by itself after a factory reset, by the name `unifi`, or does it need telling over SSH?
2. What is in its factory config, and which lines must be sent back so that it is not cut off? A sent config replaces the old one, as far as we know.
3. Does it still take the SSH login after adoption, and with which password?
4. The exact lines for access, trunk, native VLAN, port off, isolation, mirroring and PoE.
5. Does a config change drop all ports for a moment, as STP may?
6. Does it undo a bad config by itself?
7. How big are its check-ins, and what does it do to memory on the router?

## Bench session

Mango 2 LAN to US-8-60W port 1, laptop on port 2, Flex Mini left out. Physical steps are Matt's.

**Part 1, only looking**

1. Matt factory-resets it on the bench.
2. See if it checks in by itself (question 1). Save one check-in.
3. Over SSH, read `/tmp/system.cfg`, `mca-cli` information and the firmware version (question 2).

**Part 2, with Matt's go-ahead**

4. Adopt with its own factory config sent back unchanged. Check that it stays reachable (questions 3 and 7).
5. One change at a time on port 3 or 4: name, access VLAN, off, trunk with chosen VLANs. Read `/tmp/system.cfg` after each (questions 4 and 5).
6. PoE off, on and power-cycle on port 5, with something plugged in that needs it.
7. Factory reset by command.

If it is cut off, its reset button puts it right.

## Building it

1. Done 30 Dec 2026, in 0.5.0-36: how config is written is behind a driver (`daemon/internal/controller/driver.go`). The real Flex Mini gets the same config as before, byte for byte. The number of ports is still fixed at five, in `desired`.
2. The `usw` driver, and a simulated US-8-60W in `flexminitest` and `fakeswitch`.
3. Page: eight cards, two rows of four where narrow; a table above 8 ports. A trunk's chosen VLANs. PoE.
4. Its hostname in the wrong-VLAN hint, and memory measured again.
5. A US-8-60W and the Flex Mini together.

The number of ports and the page (step 3) do not depend on the bench session.

## Open questions for Matt

- What should PoE show: on or off, power cycle, watts used?
- Should a trunk carry all VLANs unless told otherwise, as on the Flex Mini?

## The simulator

`daemon/cmd/fakeswitch` acts as several Flex Minis. On the PC, in `daemon/`:

```
go run ./cmd/fakeswitch -url http://192.168.8.1:8080/inform -n 4 -group 200 -chain -devices 3
```

`-chain` plugs each into port 5 of the one before, so that a wrong setting cuts off those behind it. Restarting it loses their keys: they come back as new and get their saved config on adoption. When done, stop it and use Forget on each in Settings.
