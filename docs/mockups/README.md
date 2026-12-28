# Mockups

Screen images of the planned LuCI pages. They show layout, wording and behaviour; they are not pixel specifications. The spec (section 5.3) is the authority where the two differ.

| File | Screens |
|---|---|
| `01-switch-detail_and_switches-overview.png` | Switch detail (desktop); Switches overview |
| `02-phone-switch-detail_and_adopt-dialog.png` | Switch detail at phone width (its own layout, spec 5.3.5); Adopt dialog |
| `03-firmware_and_snapshots.png` | Firmware; Snapshots |
| `04-settings.png` | Settings |

`source/` holds the mockup source files. They are HTML with inline styles, written for a design tool, and three of them (`Main`, `Overview`, `Phone`) use that tool's templating, so they won't render correctly opened directly in a browser. Read them for exact text, colours, spacing and the interaction logic in their script blocks.

## Known differences from the spec

- **The Access/Trunk toggle is still drawn.** Whether it survives depends on the tagged-frame test (spec 6.7). Build the port card so the toggle is switched on by a per-model capability flag.
- **The "Connected" column** depends on the switch reporting a MAC table (spec 6.6). Build it so the column is absent when the model doesn't report one.
- The grey surround and file-name labels in the images are from the capture, not part of the design.
