# Quick start

## Install

1. Take a backup first. In LuCI: System, Backup / Flash Firmware, Generate archive. (On GL.iNet firmware, LuCI is under System, Advanced Settings.)
2. Copy both packages over and install them together. No internet is needed.

   ```
   scp -O dist/*-openwrt-22.03.ipk root@192.168.8.1:/tmp/
   ssh root@192.168.8.1
   opkg install /tmp/*unifi-unplugged-*.ipk
   ```

   On plain OpenWrt 25.12 use the `.apk` files and `apk add --allow-untrusted /tmp/*unifi-unplugged-*.apk`.

It starts by itself, now and at every boot. Reload the router's page in your browser to see the new menu entry.

## Open the page

Log in to the router as usual, then **Network › Switches**. It is in the same place on GL.iNet firmware and in LuCI, and it works on a phone.

## Adopt a switch

1. Factory-reset it: hold the pin-hole button for 10 seconds.
2. Plug it into the router. After about a minute it shows under **Waiting for adoption**.
3. Press **Adopt**, give it a name, and choose its starting settings. It takes about 30 seconds.

A switch that was adopted here before gets its settings back when you adopt it again.

## Set the ports

1. Make your VLANs on the router first: **Network › LAN** and **Network › Ethernet Port** on GL.iNet firmware, or **Network › Interfaces** on plain OpenWrt. The network without a tag must be VLAN 1.
2. Open the switch. Give each port a name, and choose:
   - **Access** for a computer, desk or other device, then pick its VLAN;
   - **Trunk** for another switch or an access point. It carries VLAN 1 untagged and all the others tagged.
3. Your edits wait in the bar at the bottom. Nothing is sent until you press **Apply**. The switch confirms within about 10 seconds.

There is no automatic undo. The old settings are kept under **Snapshots**.

## What the signs mean

| Sign | Meaning |
|---|---|
| Colour of a port | Its VLAN. Grey is a trunk, or the untagged VLAN |
| T | Trunk |
| Dashed | Nothing is plugged in, or it is switched off |
| Amber outline | Edited, not applied yet |
| **Locate** | Flashes the light on that switch for 2 minutes |
| "The router's clock isn't set" | Press **Set from this device**. It only matters for snapshot times and the log |

## If something is wrong

| What you see | What to do |
|---|---|
| "The switch controller is not answering" | Wait a minute. Then, over SSH: `/etc/init.d/unifi-unplugged restart`. The switches carry on meanwhile |
| "Offline" | Check its power and cable. Its settings are kept |
| "Other controller" | Another controller has the switch. Factory-reset it |
| A warning about VLAN 1 | The router's untagged network must be VLAN 1. The message says where to change it |
| Not sent, and nothing was saved | The switch did not check in for 30 seconds. Your edits are still there: try again |
| The page is missing from GL's menu | It is also in LuCI, under Network › Switches |
| Anything odd | Over SSH: `logread -e unifi-unplugged`. For more detail, Settings › Log on the page |

## After a firmware upgrade

The upgrade removes the packages but keeps the settings, the switch keys and a copy of both packages. Put them back, no internet needed:

```
opkg install /etc/unifi-unplugged/pkg/*.ipk
```

Until then the switches keep working with their last settings.

## Remove

```
opkg remove luci-app-unifi-unplugged unifi-unplugged
```

This leaves the settings (`/etc/config/unplugged`) and the keys (`/etc/unifi-unplugged/`), so installing it again picks up where it was. **Deleting the keys means factory-resetting every switch.** A router backup contains the keys too, so treat it as a secret.
