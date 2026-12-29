# Quick start

There is no web page yet (that is M5). Everything here is typed on the router over SSH.

## Install

1. In LuCI, take a backup first: System, Backup / Flash Firmware, Generate archive.
2. Copy the package over and install it. No internet is needed.

   ```
   scp -O dist/unifi-unplugged-*-openwrt-22.03.ipk root@192.168.8.1:/tmp/
   ssh root@192.168.8.1
   opkg install /tmp/unifi-unplugged-*.ipk
   ```

   On stock OpenWrt 25.12 use the `.apk` file and `apk add --allow-untrusted /tmp/unifi-unplugged-*.apk`.

It starts by itself, now and at every boot.

## Adopt a switch

1. Plug a factory-reset switch into the router. Factory reset: hold the pin-hole button for 10 seconds.
2. After about a minute, `unifi-unplugged cli status` lists it as "waiting".
3. `unifi-unplugged cli adopt <mac>`. After a few check-ins it says "in sync".

A switch that was adopted here before gets its settings back when you adopt it again.

## If something is wrong

| What you see | What to do |
|---|---|
| Anything odd | `logread -e unifi-unplugged` |
| Is it running? | `/etc/init.d/unifi-unplugged status` |
| Start it afresh | `/etc/init.d/unifi-unplugged restart`. The switches carry on meanwhile. |
| More detail in the log | `uci set unplugged.main.log_level=debug; uci commit unplugged; reload_config` |
| "other key" in the status | Another controller has the switch. Factory-reset it. |

## After a firmware upgrade

The upgrade removes the package but keeps the settings, the switch keys and a copy of the package. Put it back, no internet needed:

```
opkg install /etc/unifi-unplugged/pkg/*.ipk
```

Until then the switches keep working with their last settings.

## Remove

```
opkg remove unifi-unplugged
```

This leaves the settings (`/etc/config/unplugged`) and the keys (`/etc/unifi-unplugged/`), so installing it again picks up where it was. **Deleting the keys means factory-resetting every switch.** A LuCI backup contains the keys too, so treat it as a secret.
