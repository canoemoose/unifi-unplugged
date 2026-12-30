# Wording review

For Matt to edit. The reader is a technician who knows VLANs, trunks and DHCP. Rules used:

- No articles (a, an, the), in labels, messages and dialogs alike.
- No full stop after a single phrase. Two or more phrases each get one.
- Say it once. No sentence that repeats what the control already shows.
- Use the usual terms: untagged, tagged, uplink, link down, PVID where it helps.
- Keep a line only if it says something they could not guess: a limit, a side effect, a time.
- "Cut" means the text goes and nothing replaces it.

## Switches page

| Now | Proposed |
|---|---|
| Plug a factory-reset USW-Flex-Mini into the router's LAN port. It shows up here within about a minute. | Connect factory-default USW-Flex-Mini to LAN port. Discovery takes up to 1 min. |
| To reset one, hold its pin-hole button for 10 seconds. | Factory reset: hold reset button for 10 s |
| T = trunk (VLAN 1 untagged, all others tagged). Dashed = no link. | T = trunk, dashed = link down |
| It belongs to another controller. Factory-reset it to adopt it here. | Managed by another controller. Factory reset to adopt. |
| It was reset. Its settings are saved here, and it gets them back. | Factory default. Saved config restored on adoption. |
| Its settings are kept here. | Cut (the pill already says Offline) |
| Flashes the light on the switch for 2 minutes (tooltip) | Flash LED for 2 min |

## Adopt and Forget

| Now | Proposed |
|---|---|
| This switch was here before. It gets its saved settings back. | Saved config found, restored on adoption |
| As from the factory: every port a trunk | Default: all ports trunk |
| The same as another switch | Copy from another switch |
| This router gives the switch a key of its own. It takes about 30 seconds. | Takes about 30 s |
| This deletes its settings, its snapshots and the key that manages it. | Deletes saved config, snapshots and management key |
| The switch itself keeps working with its last settings. To manage it again it needs a factory reset. | Offline only (Forget resets one that is online): Switch offline: keeps running current config. Factory reset by button needed before re-adoption. |

## A switch's page

| Now | Proposed |
|---|---|
| The switch is still getting its settings. You can change them once it has finished. | Provisioning: config locked until complete |
| VLANs come from (link) | VLANs: (link) |
| VLAN 1 untagged, all others tagged | VLAN 1 untagged, all others tagged (keep) |
| Management port: its mode and VLAN follow the router's LAN port. | Uplink: locked to trunk |
| Cannot reach other isolated ports on this switch (under Isolate) | Blocks traffic to other isolated ports |
| The light on the front of the switch (tooltip) | Cut |
| A VLAN is a number from 1 to 4094. | VLAN ID must be 1 to 4094 |
| VLAN 20 is not on the router | Beside the VLAN label: "not on router" if typed by hand, "no longer on router" in amber if deleted |
| Nothing is known until the switch checks in. | No data yet |
| These VLANs were made in LuCI. They work, but the GL.iNet pages do not list them. | VLANs configured in LuCI, not shown in GL.iNet pages |
| Everything plugged into it loses its connection for about 10 seconds. The switch reports back after about 15. | Drops all ports for about 10 s |
| This port will drop for about 3 seconds | Port drops for about 3 s |
| Still on the network: whatever is plugged in here can reach VLAN 20 | Mirror destination still has access to VLAN 20 |

## Apply bar

| Now | Proposed |
|---|---|
| Sending... The switch picks this up within about 10 seconds. | Sending at next check-in (up to 10 s) |
| Sent. Waiting for the switch to confirm... | Sent, awaiting confirmation |
| Applied. The switch has confirmed it. | Applied |
| The switch did not confirm the change. | Not confirmed by switch |
| Not sent, and nothing was saved: the switch did not check in. | Not applied: no check-in from switch |
| The saved settings have changed since these edits were begun. Discard them and start again. | Config changed since edits began. Discard and redo. |
| The switch is offline, so nothing can be sent. | Switch offline |
| If a switch drops offline afterwards, change this back and apply. If it still does not return, factory-reset that switch and adopt it again: its saved settings go back out. | No automatic rollback. To recover: revert and apply, or factory reset and re-adopt (restores config). |

## Snapshots

| Now | Proposed |
|---|---|
| None yet. One is kept each time settings are applied. | None yet. Taken automatically on each apply. |
| The last 10 are kept for each switch, and up to 5 that you take yourself. Restoring one loads it as unsaved changes, so you can look before you apply. | Keeps last 10 automatic and 5 manual per switch. Restore stages config for review before applying. |
| What changed after it | Changes since |
| Taken by hand | Manual |
| the clock was not set | clock not set |
| This snapshot is damaged and cannot be used. | Corrupt |
| It holds the settings that are applied now, without any unsaved changes. | Saves applied config, excluding unsaved changes |
| This loads "X" as unsaved changes on Y. Nothing is sent until you press Apply there. | Stages "X" on Y. Not sent until applied. |
| It replaces the 2 unsaved changes already there. | Replaces 2 unsaved changes |
| Snapshot 3 is loaded. If no unsaved changes are shown, it is the same as the settings now. | Snapshot 3 staged (with no differences: "Snapshot 3 matches current config") |
| The snapshot is gone for good. The switch is not changed. | Cannot be undone |

## Settings, clock and banners

| Now | Proposed |
|---|---|
| It keeps itself right while the router has internet. | Synced by NTP |
| It is only used for snapshot times and the log. The router forgets it when it loses power. | Used for snapshot and log timestamps. Lost on power-off (no RTC). |
| The router's clock isn't set. It shows A, and this device says B. Snapshot times may be wrong. | Router clock not set. Router: A, this device: B. |
| They are set up in X, and reach the switches through the port "lan" | Configured in X. Uplink port: lan |
| How switches reach the router | Inform address |
| These cannot be changed here yet, because an adopted switch would not find the router again. | Read-only: changes would orphan adopted switches |
| It goes to the router's system log. "Everything" fills that quickly, so put it back afterwards. | Written to system log. Debug level fills log quickly. |
| The router's own backup holds the switch settings, the snapshots and the keys. Keep that file private. | Router backups include switch config, snapshots and management keys. Store securely. |
| The switch controller is not answering. Trying again... What is below is from 20 s ago and may be wrong. | Controller not responding, retrying. Data 20 s old. |
| The switch controller was restarted, so the unsaved changes were lost. | Controller restarted. Unsaved changes were lost. |
| The router was updated while this page was open. Reload to get the new page. | Package updated. Reload page. |
| This page is version A, but the switch controller is version B. If reloading does not help, one of the two packages was not updated: install both again. | Version mismatch: page A, controller B. Reload, or reinstall both packages. |

The trademark line stays as it is. The daemon's own error messages get the same treatment once this is agreed.

## Switch names

In a sentence, a title or a button, a switch's name has the word "switch" before it: "Open switch FOH", "switch FOH port 4" (Matt, 30 Dec 2026). A name on its own, as in a list or a heading, does not.
