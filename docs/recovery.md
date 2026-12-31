# Recovery

What to do when a switch does not come back.

## After a firmware upgrade

1. **Wait 10 minutes** with the power on. If the switch comes back later than that, the controller still notices and shows its new version.
2. **Power cycle the switch** and wait 1 minute.
3. **Factory reset:** hold the reset button for 10 seconds with the power on. Then adopt it: its saved config is restored.
4. **Recovery mode**, below.

## Recovery mode on USW-Flex-Mini

> **Not tested by this project.** The steps come from the [Ubiquiti Community Wiki](https://ubntwiki.com/products/unifi/unifi_switch_mini). Ubiquiti has its own guide on [help.ui.com](https://help.ui.com/hc/en-us/articles/360043360253): use that where the two differ.

In recovery mode the switch fetches `fwupdate.bin` from a web server at 192.168.1.99.

1. Download the firmware for USW-Flex-Mini from [ui.com](https://www.ui.com/download/software/usw-flex-mini), and rename it to `fwupdate.bin`.
2. Give a computer the address 192.168.1.99, netmask 255.255.255.0. Turn its Wi-Fi off.
3. Serve the folder with that file from a web server on port 80. Allow it through the computer's firewall.
4. Connect the computer straight to the switch.
5. Disconnect the power of the switch. Hold the reset button, connect the power, and keep holding for 10 seconds.
6. Watch the web server's log for the request. Leave the power on until the switch has restarted.

The wiki does not give the netmask, the port or the time needed. The netmask and port here are the usual ones.

## After a config change

- **Another switch went offline:** press Revert on the page, or run `unplugged <switch> revert` with the switch that was changed, not the one that went offline.
- **The switch itself went offline:** factory reset it by button and adopt it, then restore a snapshot from before the change.
