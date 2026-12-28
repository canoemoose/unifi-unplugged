# Phase B scope: M1 and M2

**Objective:** a controller that adopts a (fake) Flex Mini over inform, survives a restart part-way, and can fall back to the port-22 handoff. `brief.md` has the definition of done.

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

- [ ] Codec wrapper and store
- [ ] Controller and adoption, with unit tests
- [ ] CLI over the unix socket
- [ ] Path B fallback and the fake port-22 switch
- [ ] End-to-end tests against unifi-emu's `USMINI`
- [ ] Cross-compile and record the size
- [ ] One real adoption on the Mango 2 (Matt approved this on 28 Dec 2026; no port config)

## Open questions

- Permanent answer for port 8080 on GL firmware (spec 16). Not needed for Phase B.
