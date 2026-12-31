# M6: several switches

Several Flex Minis are simulated with `daemon/cmd/fakeswitch` on the PC, as there is only one real one.

## Memory per switch, 30 Dec 2026

Version 0.5.0-15, on the Mango 2. Four spare daemons ran from `/tmp` for 25 minutes, on ports 8201, 8202, 8205 and 8210, with 1, 2, 5 and 10 simulated switches. Each switch had 12 devices and checked in every 10 seconds. The switch list, one switch's page and its snapshots were asked for about every 3 seconds. The spare daemons and their files have been removed.

After the first 10 minutes:

| Switches | Total, average | Total, peak of the run | Working memory, average |
|---|---|---|---|
| 1 | 11.1 MB | 11.8 MB | 3.9 MB |
| 2 | 11.7 MB | 12.2 MB | 4.5 MB |
| 5 | 12.4 MB | 12.8 MB | 5.1 MB |
| 10 | 12.6 MB | 13.0 MB | 5.5 MB |

- Ten switches peak 1.3 MB above one.
- About 7 MB of the total is the program file, which Linux can drop and read again from flash. Working memory is the part that cannot be dropped.
- The spare daemons did not pass anything on to LuCI or read DHCP leases, and ran for a shorter time, so their totals are lower than the real one's. The real one, with one switch, peaked at 13.8 MB overnight (`M5-web-pages.md`). Adding the difference gives an **estimate** of 14.8 MB for five switches and 15.0 for ten, against the limit of 15.
- The router had 24 MB free with all five daemons running, and has 54 MB free with one.

## Changes on the Mango 2

- Four simulated switches (`02:00:00:c8:00:00` to `:03:00`) check in to the real daemon, for Matt to adopt. A fifth, `02:00:00:c9:00:00`, checks in only every 30 seconds, so that its adoption is slow enough to watch; it has been removed again. **Undone 30 Dec 2026:** `fakeswitch` stopped, all four forgotten, none of their settings or snapshots left on the router.
- 30 Dec 2026, for the wrong-VLAN hint: a VLAN 20 "show" (10.20.0.1/24, DHCP on) was added through GL's calls, the LAN port set to carry it, and a made-up line for `02:00:04:c8:01:00` (a simulated device) put in `/tmp/dhcp.leases`. **Undone the same day:** every file in `/etc/config` matched the copy from before, but for the daemon's own, which was not compared.

## Factory reset and Forget all, 30 Dec 2026

Simulated switches only: four in a chain, each away for 25 seconds when it resets.

- Factory reset of the first one, on the Mango 2: it was waiting for adoption within 48 seconds, with its name and settings kept. The three behind it went quiet for a while and came back by themselves.
- Forget all (then called Release all, and keeping the config), with a separate daemon on the PC, as it would also have reset the real switch: all four were back in factory state after 42 seconds, and no keys were left.

### On the real Flex Mini, 30 Dec 2026

Firmware 2.1.6.762, on the Mango 2 with 0.5.0-35. WAN unplugged. Factory reset was asked for once, then the switch was adopted again.

| Time | What happened |
|---|---|
| 0 s | Factory reset asked for |
| 2 s | `{"_type":"setdefault"}` sent, once |
| 20-22 s | Back on the default key, waiting for adoption, reporting its fallback address 192.168.1.20. Its key was gone from the router |
| 53 s | On its own key, with its usual address |
| 65 s | In sync |

- **A real Flex Mini obeys `setdefault`**, at the first attempt.
- The config was the same before and after, but it was all defaults (five trunks, no names), so this does not show that changed settings come back. That was seen in M5, after a reset by the button, and on the simulated switches.
- Nothing on the Mango 2 was changed but the switch's key.
- Not tried on the real switch: Forget, Reset all and Forget all. They send the same command.
