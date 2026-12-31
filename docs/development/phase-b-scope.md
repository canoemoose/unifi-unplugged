# Phase B scope: M1 and M2

**Objective:** a controller that adopts a (fake) Flex Mini over inform, survives a restart part-way, and can fall back to the port-22 handoff. `brief.md` (deleted on 31 Dec 2026, still in the git history) has the definition of done.

**Constraints:** spec sections 3, 5.1, 5.6, 6.1, 6.2 and 7. No UCI, LuCI, packaging or port config.

## Pieces

| Path | What |
|---|---|
| `daemon/internal/app` | The project name and the paths built from it |
| `daemon/internal/wire` | Thin wrapper on unifi-emu's codec: refuses unencrypted and snappy requests, encodes uncompressed replies |
| `daemon/internal/store` | `devices.json` behind an interface |
| `daemon/internal/flexmini` | `mgmt_cfg`, minimal `system_cfg`, port-22 handoff |
| `daemon/internal/controller` | Device tracking, adoption steps, inform HTTP handler |
| `daemon/internal/fallback` | Path B when a leased Flex Mini has not informed for 60 seconds |
| `daemon/internal/flexminitest` | Test-only fake Flex Mini with a port-22 listener |
| `daemon/cmd/unifi-unplugged` | `daemon` and `cli status/adopt/forget` |

## Steps

- [x] Codec wrapper and store
- [x] Controller and adoption, with unit tests
- [x] CLI over the unix socket
- [x] Path B fallback and the fake port-22 switch
- [x] End-to-end tests against unifi-emu's `USMINI`
- [x] Cross-compile and record the size: 8,257,727 bytes, against a 10 MB budget
- [x] One real adoption on the Mango 2: see `docs/development/findings/M2-real-adoption.md`

## Open questions

- None. Port 8080 on GL firmware was settled afterwards: see spec 6.2.1.

## Assumptions made

- Switches that are only waiting are kept in RAM, not on disk, so strangers on the network cannot cause flash writes. Adopted and part-adopted switches are saved.
- Only the model `USMINI` can be adopted. `USMINI2` (a newer Flex Mini in unifi-emu's catalogue) is refused until one has been tested.
- A config that is not confirmed after 3 sends stops being sent and shows as `failed`; `adopt` tries again. Sending it forever could trap a switch in a loop.
- An adopted switch that comes back in factory state is only re-adopted by itself if it is on the auto-adopt list. Its old key is kept until the new one is used, so a forged factory message cannot lock the real switch out.
- `forget` refuses a switch that is online unless `-force` is given, because it then needs a factory reset.
- The fallback only acts on DHCP leases named `USW-Flex-Mini`: after 60 seconds, then at most twice more, 5 minutes apart.
- The daemon listens on `127.0.0.1` unless told otherwise, so it can never be on WAN by accident. Settings are command-line flags until UCI arrives in M4.
- NTP in the switch's config points at `unifi` (the router). Whether the router answers NTP was not checked.
