# M6 scope: wording, typed VLANs, recovery and several switches

**Mode: interactive** for the wording and the page layout, **autonomous** for the rest unless Matt says otherwise.

**Objective:** the pages read as if written for a network technician, a port can use a VLAN the router does not have, and a kit of several Flex Minis works and recovers, as far as simulated switches can show.

Matt owns one Flex Mini and a few US-8-60W and US-8 (30 Dec 2026). So several Flex Minis are tested with simulated switches only, and the US-8 driver comes straight after M6, ahead of firmware upgrades.

## Steps

- [ ] 1. **Wording.** Agree `docs/wording-review.md` with Matt, then change the pages, the daemon's messages and the tests together.
- [ ] 2. **Typed VLANs**, below.
- [ ] 3. **Memory per switch.** Run the daemon with 1, 2, 5 and 10 simulated switches and pages open. The limit is 15 MB on the router; one switch peaked at 13.8 MB. Measure on the Mango 2, as the PC's figures differ. Reduce it if five switches do not fit.
- [ ] 4. **Several simulated Flex Minis:** adopting many, links between them, the confirm dialog, "Revert that change" (5.3.4), the wrong-VLAN hint (6.2.2), copying settings.
- [ ] 5. **Recovery:** factory reset from the page, Release all switches. Simulated first, then on the real Flex Mini with Matt.
- [ ] 6. On the router, with Matt.

## Typed VLANs

Asked for by Matt on 30 Dec 2026, for a VLAN between switch ports, or between switches, that the router takes no part in. It changes spec 5.5: the router stays the only source of VLAN **names**, but a port may use any number from 1 to 4094.

- The VLAN menu gets a last entry, "Other...", which turns it into a number field.
- Apply no longer refuses a VLAN the router does not have.
- The port says "Not on router: no gateway or DHCP" in ordinary text. It is not a warning, as it may be meant.
- The same text shows when a VLAN is deleted from the router, because the daemon cannot tell the two apart. The amber warning at the top of the page and in the switch list goes.
- Trunks need no change: on a Flex Mini they carry every VLAN.

## Ports card with more ports

For the US-8 step, not M6, but agreed here:

- Up to 8 ports: cards. Eight go in two rows of four where the page is too narrow for one row.
- More than 8: a table with one row per port.
- The phone keeps its rows for any number.

## After M6

1. Bench session with a US-8-60W, to learn how it behaves, before building anything. **Never on the home network, above all after a factory reset.**
2. The `usw` driver (spec 5.7).
3. A US-8-60W and the Flex Mini together: the real several-switch checks.
4. Firmware upgrades (M7), for both families.
