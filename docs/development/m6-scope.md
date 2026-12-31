# M6 scope: wording, typed VLANs, recovery and several switches

**Mode: interactive** for the wording and the page layout, **autonomous** for the rest unless Matt says otherwise.

**Objective:** the pages read as if written for a network technician, a port can use a VLAN the router does not have, and a kit of several Flex Minis works and recovers, as far as simulated switches can show.

Matt owns one Flex Mini and a few US-8-60W and US-8 (30 Dec 2026). So several Flex Minis are tested with simulated switches only, and the US-8 driver comes straight after M6, ahead of firmware upgrades.

## Steps

- [x] 1. **Wording.** Done 30 Dec 2026, in 0.5.0-12. The list is `docs/development/wording-review.md`.
- [x] 2. **Typed VLANs**, below. Done 30 Dec 2026, in 0.5.0-14 and tried by Matt.
- [x] 3. **Memory per switch.** Done 30 Dec 2026, `docs/development/findings/M6-several-switches.md`: ten simulated switches peak 1.3 MB above one. Run the daemon with 1, 2, 5 and 10 simulated switches and pages open. The limit is 15 MB on the router; one switch peaked at 13.8 MB. Measure on the Mango 2, as the PC's figures differ. Reduce it if five switches do not fit.
- [x] 4. **Several simulated Flex Minis.** Done 30 Dec 2026, in 0.5.0-28, with a chain of four: adopting many, links between them, the confirm dialog, "Revert" (5.3.4), the wrong-VLAN hint (6.2.2), copying settings.
- [x] 5. **Recovery:** factory reset and Forget from the page, Reset all and Forget all in Settings. Simulated first, then on the real Flex Mini with Matt. Built 30 Dec 2026, in 0.5.0-35, and works on simulated switches. Factory reset works on the real Flex Mini too.
- [x] 6. On the router, with Matt. Tried by Matt step by step as each part was built, so there was no separate run-through (30 Dec 2026).

## Typed VLANs

Asked for by Matt on 30 Dec 2026, for a VLAN between switch ports, or between switches, that the router takes no part in. It changes spec 5.5: the router stays the only source of VLAN **names**, but a port may use any number from 1 to 4094.

- The VLAN menu has a last entry, "Other...", which turns it into a number field.
- A VLAN typed there is marked as manual when the router does not have it, and Apply accepts it. The port says "not on router" beside the VLAN label, in ordinary text.
- A VLAN that was chosen from the list and later deleted from the router keeps its amber warning (Matt: the two are different). Typing the same number again keeps it on purpose and ends the warning.
- Trunks need no change: on a Flex Mini they carry every VLAN.

## Ports card with more ports

For the US-8 step, not M6, but agreed here:

- Up to 8 ports: cards. Eight go in two rows of four where the page is too narrow for one row.
- More than 8: a table with one row per port.
- The phone keeps its rows for any number.

## After M6

The plan for the US-8 is in `docs/development/usw-scope.md`.

1. Bench session with a US-8-60W, to learn how it behaves, before building anything. **Never on a network with another UniFi controller, above all after a factory reset.**
2. The `usw` driver (spec 5.7).
3. A US-8-60W and the Flex Mini together: the real several-switch checks.
4. Firmware upgrades (M7), for both families.
