# Quick start

## Install

1. Take a backup first. In LuCI: System, Backup / Flash Firmware, Generate archive. (On GL.iNet firmware, LuCI is under System, Advanced Settings.)
2. Download both packages for your OpenWrt version, copy them to the router and install them together. The router needs no internet connection.

   ```
   scp -O *-openwrt-22.03*.ipk root@192.168.8.1:/tmp/
   ssh root@192.168.8.1
   opkg install /tmp/*unifi-unplugged-*.ipk
   ```

   On plain OpenWrt 22.03 to 24.10 it is the same, usually at `192.168.1.1`. On 25.12 use the `.apk` files and `apk add --allow-untrusted /tmp/*unifi-unplugged-*.apk`.

It starts by itself, now and at every boot. Reload the router's page in your browser to see the new menu entry.

## Open the page

Log in to the router as usual, then **Network › Switches**. It is in the same place on GL.iNet firmware and in LuCI, and it works on a phone.

## Adopt a switch

1. Factory-reset it: hold the pin-hole button for 10 seconds.
2. Plug it into the router. After about a minute it shows under **Waiting for adoption**.
3. Press **Adopt...**, give it a name, and choose its config: default, or a copy from another switch. It takes about 30 seconds.

A switch that was adopted here before gets its settings back when you adopt it again.

## Set the ports

1. Make your VLANs on the router first: **Network › LAN** and **Network › Ethernet Port** on GL.iNet firmware, or **Network › Interfaces** on plain OpenWrt. The network without a tag must be VLAN 1.
2. Open the switch. Give each port a name, and choose:
   - **Access** for a computer, desk or other device, then pick its VLAN;
   - **Trunk** for another switch or an access point. It carries VLAN 1 untagged and all the others tagged.
3. Your edits wait in the bar at the bottom. Nothing is sent until you press **Apply**. The switch confirms within about 10 seconds.

There is no automatic undo. If a change cuts a switch off from the router, the page offers **Revert**. Earlier config is kept under **Snapshots**.

## What the signs mean

| Sign | Meaning |
|---|---|
| Colour of a port | Its VLAN. Grey is a trunk, or the untagged VLAN |
| T | Trunk |
| Dashed | Nothing is plugged in, or it is switched off |
| Amber outline | Edited, not applied yet |
| **Locate** | Flashes the light on that switch for 2 minutes |
| Banner about the router clock | Press **Set from this device**. It only matters for snapshot times and the log |

## If something is wrong

| What you see | What to do |
|---|---|
| "Controller not responding" | Wait a minute. Then, over SSH: `/etc/init.d/unifi-unplugged restart`. The switches carry on meanwhile |
| A new switch does not appear | Wait a minute. The router must be the DHCP and DNS server on that network. If the switch was used before, factory-reset it |
| "Offline" | Check its power and cable. Its settings are kept |
| "Other controller" | Another controller has the switch. Factory-reset it |
| A warning about VLAN 1 | The router's untagged network must be VLAN 1. The message says where to change it |
| "Not applied: no check-in from switch" | The switch did not check in for 30 seconds. Your edits are still there: try again |
| The page is missing from GL's menu | It is also in LuCI, under Network › Switches |
| Anything odd | Over SSH: `logread -e unifi-unplugged`. For more detail, change **Log level** on the Settings page |

## Reboot, reset or forget a switch

These are in the **⋯** menu on the switch's page. Each one drops all ports for a short time.

| Action | Switch | Config on router |
|---|---|---|
| **Reboot** | Restarts | Kept |
| **Factory reset** | Wiped | Kept, and restored on re-adoption |
| **Forget** | Wiped | Deleted |

**Settings** lists every saved switch, online or not, with **Forget...** for each, **Reset all...** and **Forget all...**. An offline switch cannot be wiped: Forget deletes what the router holds, and the switch then needs a factory reset by button.

## When something has an update

| What | What to do |
|---|---|
| **Switch firmware** | See [Switch firmware](#switch-firmware). It needs no new version of UniFi Unplugged |
| **UniFi Unplugged** | Install both new packages over the old ones, as in [Install](#install). Settings and adoption are kept. Ports stay up |
| **Router firmware, same series** (such as 25.12.6 to 25.12.7) | Upgrade the router, then put the packages back as below |
| **Router firmware, new series** (such as 25.12 to the next, or a GL.iNet version on a newer OpenWrt) | First check that there is a [release](../../../releases) for it. The copy on the router may not install |

Do not upgrade a router just before a show.

### After a router firmware upgrade

The upgrade removes the packages but keeps the settings, the switch keys and a copy of both packages. Put them back, no internet needed:

```
opkg install /etc/unifi-unplugged/pkg/*.ipk                              # GL.iNet firmware
apk add --allow-untrusted --no-network /etc/unifi-unplugged/pkg/*.apk    # OpenWrt 25.12
```

Until then the switches keep working with their last settings.

Tested with OpenWrt 25.12 in a virtual machine, not yet with GL.iNet firmware. Take a backup first.

## Remove

To hand the switches on, use **Forget all...** in Settings first. Then:

```
opkg remove luci-app-unifi-unplugged unifi-unplugged    # GL.iNet firmware
apk del luci-app-unifi-unplugged unifi-unplugged        # OpenWrt 25.12
```

This leaves the settings (`/etc/config/unplugged`) and the keys (`/etc/unifi-unplugged/`), so installing it again picks up where it was. **Deleting the keys means factory-resetting every switch.** A router backup contains the keys too, so treat it as a secret.

## Switch firmware

Tested on one real USW-Flex-Mini, between 2.1.6 and 2.1.3. It took up to 80 seconds.

1. In **Settings**, **Cached firmware**, download a version while the router has internet, or upload the file from [ui.com](https://www.ui.com/download/software/usw-flex-mini), which needs no internet on the router. It stays there.
2. In **Settings**, **Switches**, press **Update...** beside a switch, or **Update all...** to take them in turn, the furthest from the router first. All ports of a switch drop while it restarts. Do not power it off meanwhile.
3. For an older version, open the switch, then **⋯**, **Firmware...**.

A version marked **not tested** has not been tried on a real switch by this project. Try it on one switch first, and check its ports.

If the switch does not come back, see [recovery.md](recovery.md).
