# P0: Mango 2 facts

## Setup

- Date: 28 Dec 2026
- Router: GL.iNet GL-MG1300 (Mango 2), GL firmware 4.11.2, OpenWrt 22.03.4 base, kernel 5.10.176
- Cabling: Mango 2 LAN port to Flex Mini, laptop Ethernet to another Flex Mini port. WAN had no link. The Flex Mini was not in factory state: it was still adopted by a controller that is no longer present.

## What was done

Read-only commands over SSH (listed with their output below). **No configuration was changed.**

One recursive search I ran for references to port 8080 hung on the router and was stopped. It only read files.

## What was seen

| Question | Answer |
|---|---|
| Is TCP 8080 free on the LAN side? | **No.** `uhttpd` (LuCI) listens on 8080 and 8443, on all addresses. GL's own web UI is nginx on 80 and 443. |
| Does GL depend on LuCI being on 8080? | Probably. GL's `/usr/lib/oui-httpd/rpc/luci` contains `127.0.0.1:8080`, and its firewall and VLAN modules list 8080 and 8443 as management ports. What each does with the value was not checked. |
| Architecture | `mipsel_24kc`, MT7621, as expected: `GOARCH=mipsle GOMIPS=softfloat` |
| DSA or swconfig? | **DSA.** `lan` and `wan` are separate DSA devices, and `br-lan` contains `lan`. The `swconfig` binary is installed but the ports are not configured through it. |
| LuCI themes | Bootstrap (selected), BootstrapDark, BootstrapLight |
| Memory and flash | 120 MB RAM total, about 55 MB available. 66.6 MB free on the overlay. |
| Firewall tooling | `iptables` 1.8.7 (nf_tables backend); both `fw3` and `fw4` binaries are present |
| dnsmasq extra config folder | `/tmp/dnsmasq.d` exists and is empty; it is set as `confdir`. `/etc/dnsmasq.d` does not exist. |

Also seen: the adopted Flex Mini holds a DHCP lease with the hostname `USW-Flex-Mini`, and passes traffic between its ports. The factory-state answer to that belongs in P1.

### Ways to reach LuCI (checked later on 28 Dec 2026)

| Address | Result |
|---|---|
| `http://192.168.8.1:8080/cgi-bin/luci/` | Works. This is what GL's Advanced Settings button opens. |
| `http://192.168.8.1/cgi-bin/luci` | The login page loads, then "Error: No related RPC reply". LuCI tries `/ubus/`, and GL's nginx answers with its home page instead of an error. |
| `https://192.168.8.1:8443/cgi-bin/luci/` | Works with command-line tools. The certificate is self-signed and expired on 8 Apr 2025, so browsers warn. Plain `http://` on this port hangs. |

GL's `/usr/bin/init_luci.sh` sets `uhttpd` to 8080 and 8443, so a LuCI port changed by hand would probably be put back.

**Sharing 8080, tested the same day:** the daemon ran on 8088 with `-luci http://127.0.0.1:8080` and the P1 redirect. Matt opened LuCI from GL's button, logged in and used it normally, while the adopted Flex Mini stayed managed on the same port.

## Outcome

- Path A needs port 8080, so the clash with LuCI needed a design decision, made in spec 6.2.1.
- The GL web UI kept a hand-added dnsmasq entry in `/etc/config/dhcp` when the LAN lease time was changed (details in `P1-adoption-path.md`).

## Command output

MAC addresses are replaced with documentation values, and the IPv6 local prefix with a documentation prefix.

```

### uname -a
Linux GL-MG1300 5.10.176 #0 SMP Sun Apr 9 12:27:46 2023 mips GNU/Linux

### cat /etc/glversion; cat /etc/openwrt_release
4.11.2
DISTRIB_ID='OpenWrt'
DISTRIB_RELEASE='22.03.4'
DISTRIB_REVISION='r20123-38ccc47687'
DISTRIB_TARGET='ramips/mt7621'
DISTRIB_ARCH='mipsel_24kc'
DISTRIB_DESCRIPTION='OpenWrt 22.03.4 r20123-38ccc47687'
DISTRIB_TAINTS='busybox override'

### opkg print-architecture
arch all 1
arch noarch 1
arch mipsel_24kc 10

### grep -m3 -E "system type|machine|cpu model" /proc/cpuinfo
system type		: MediaTek MT7621 ver:1 eco:3
machine			: GL.iNet GL-MG1300
cpu model		: MIPS 1004Kc V2.15

### netstat -ltnp 2>/dev/null || ss -ltnp
Active Internet connections (only servers)
Proto Recv-Q Send-Q Local Address           Foreign Address         State       PID/Program name    
tcp        0      0 127.0.0.1:65351         0.0.0.0:*               LISTEN      6368/sms_manager
tcp        0      0 0.0.0.0:8080            0.0.0.0:*               LISTEN      30302/uhttpd
tcp        0      0 0.0.0.0:80              0.0.0.0:*               LISTEN      5645/nginx.conf -g 
tcp        0      0 127.0.0.1:53            0.0.0.0:*               LISTEN      7599/dnsmasq
tcp        0      0 192.168.8.1:53          0.0.0.0:*               LISTEN      7599/dnsmasq
tcp        0      0 0.0.0.0:22              0.0.0.0:*               LISTEN      2781/dropbear
tcp        0      0 0.0.0.0:8443            0.0.0.0:*               LISTEN      30302/uhttpd
tcp        0      0 0.0.0.0:443             0.0.0.0:*               LISTEN      5645/nginx.conf -g 
tcp        0      0 :::8080                 :::*                    LISTEN      30302/uhttpd
tcp        0      0 :::80                   :::*                    LISTEN      5645/nginx.conf -g 
tcp        0      0 ::1:53                  :::*                    LISTEN      7599/dnsmasq
tcp        0      0 :::22                   :::*                    LISTEN      2781/dropbear
tcp        0      0 :::8443                 :::*                    LISTEN      30302/uhttpd
tcp        0      0 :::443                  :::*                    LISTEN      5645/nginx.conf -g 

### opkg list-installed | grep -i -E "luci|gl-"
gl-line-graph - git-2026.167.22744-1fc63ac-1
gl-oui-rpc - git-2026.301.36883-15bf8be-1
gl-sdk4-2b - git-2025.198.07218-1f9af59-1
gl-sdk4-arp-scan - 1.0.1-1
gl-sdk4-base-files - git-2026.253.16215-6682652-1
gl-sdk4-cable - git-2026.306.11199-9beab12-1
gl-sdk4-carrier-monitor - git-2025.349.14651-3c50f20-1
gl-sdk4-cellular - git-2026.315.14763-ef81d75-1
gl-sdk4-clients - git-2026.233.13817-296bd6f-1
gl-sdk4-cloud - git-2026.323.29141-d7574f9-1
gl-sdk4-ddns - git-2026.004.37588-3a5b83f-1
gl-sdk4-dns - git-2026.258.09390-8941d49-1
gl-sdk4-firewall - git-2026.149.30233-b7a4d70-1
gl-sdk4-fullconenat - git-2025.317.28192-e972afc-1
gl-sdk4-guest - git-2026.089.05146-1309040-1
gl-sdk4-igmp - git-2026.026.36136-3e0f909-1
gl-sdk4-iot-wifi - git-2026.139.08902-a49869b-1
gl-sdk4-ipv6 - git-2026.104.29414-d5d568d-1
gl-sdk4-ksmbd - git-2026.322.27117-b0d9a0a-1
gl-sdk4-led - git-2026.073.33984-001bfce-1
gl-sdk4-local-access - git-2026.078.07200-fa95d1b-1
gl-sdk4-log - git-2024.360.32136-e57000a-1
gl-sdk4-logread - git-2026.093.07599-cda42cb-1
gl-sdk4-lua-utils - git-2026.317.07168-a61adbc-1
gl-sdk4-luci - git-2026.140.38407-72a9b95-1
gl-sdk4-mpifd - git-2026.323.28120-e1e9237-1
gl-sdk4-netmode - git-2026.243.06013-61c78be-1
gl-sdk4-network - git-2026.219.16268-a3095c4-1
gl-sdk4-network-diag - git-2025.115.13494-368898c-1
gl-sdk4-ovpn-client - git-2026.315.31365-4bc38c7-1
gl-sdk4-ovpn-server - git-2026.313.14465-c085dbd-1
gl-sdk4-p2p-daemon - git-2026.176.27114-79aa458-1
gl-sdk4-plugins - git-2026.188.29594-b35999d-1
gl-sdk4-portal - git-2026.224.24025-56d84ff-1
gl-sdk4-qos - git-2026.135.30663-7090dcf-1
gl-sdk4-repeater-v2 - git-2026.309.23835-1688ff1-1
gl-sdk4-rtty - git-2026.257.33403-a883ab6-1
gl-sdk4-s2s - git-2026.234.11415-dad9dc9-1
gl-sdk4-sip_alg - git-2025.219.32438-913177f-1
gl-sdk4-sms-forward - git-2026.064.37092-8142aa6-1
gl-sdk4-switch-button - git-2026.308.09313-6d86741-1
gl-sdk4-system - git-2026.253.15858-d97febb-1
gl-sdk4-system-check - git-2026.327.53089-863220e-1
gl-sdk4-tailscale - git-2026.183.35605-dae0baa-1
gl-sdk4-tethering - git-2026.147.24133-80329a6-1
gl-sdk4-timer - git-2026.149.24346-3b5d452-1
gl-sdk4-uci - git-2025.042.27505-7e5f319-1
gl-sdk4-ui-account - git-2026.263.15297-9bb0697-1
gl-sdk4-ui-admin-password - git-2026.231.39375-d9aa4ea-1
gl-sdk4-ui-advanced - git-2026.315.12580-4ec4c66-1
gl-sdk4-ui-bridge - git-2026.289.35377-2849023-1
gl-sdk4-ui-btnsettings - git-2026.308.26952-7dd3884-1
gl-sdk4-ui-cellular-detail - git-2026.307.32387-a7004f8-1
gl-sdk4-ui-clients - git-2026.308.26952-7dd3884-1
gl-sdk4-ui-cloud - git-2026.303.33832-3b172b1-1
gl-sdk4-ui-core - git-2026.315.08458-e39b2f2-1
gl-sdk4-ui-dnsview - git-2026.320.05948-8e87666-1
gl-sdk4-ui-dynamicdns - git-2026.224.13147-6c055a9-1
gl-sdk4-ui-ethernet-port - git-2026.259.13943-7891666-1
gl-sdk4-ui-firewallview - git-2026.195.27656-3bbb047-1
gl-sdk4-ui-goodpas - git-2026.324.07562-bfed066-1
gl-sdk4-ui-home - git-2026.316.14950-57185e7-1
gl-sdk4-ui-igmp - git-2026.195.27656-3bbb047-1
gl-sdk4-ui-internet - git-2026.324.07562-bfed066-1
gl-sdk4-ui-ipv6 - git-2026.215.13402-588cdab-1
gl-sdk4-ui-login - git-2026.308.25060-d40808d-1
gl-sdk4-ui-logview - git-2026.315.12580-4ec4c66-1
gl-sdk4-ui-management-control - git-2026.231.39375-d9aa4ea-1
gl-sdk4-ui-multiwan - git-2026.231.39375-d9aa4ea-1
gl-sdk4-ui-nasview - git-2026.263.15297-9bb0697-1
gl-sdk4-ui-netadvanced - git-2026.231.39375-d9aa4ea-1
gl-sdk4-ui-netnat - git-2026.264.09929-e2333ce-1
gl-sdk4-ui-overview - git-2026.308.27056-f28296b-1
gl-sdk4-ui-ovpnserver - git-2026.289.35377-2849023-1
gl-sdk4-ui-parental-control - git-2026.259.41352-2d4fc4a-1
gl-sdk4-ui-plugins - git-2026.173.36963-841fb2b-1
gl-sdk4-ui-process - git-2026.195.23917-af36e16-1
gl-sdk4-ui-reset - git-2026.173.36963-841fb2b-1
gl-sdk4-ui-sms - git-2026.250.14716-286dd69-1
gl-sdk4-ui-tailscaleview - git-2026.286.07712-1634f4d-1
gl-sdk4-ui-timedtask - git-2026.247.13722-45ee895-1
gl-sdk4-ui-timezone - git-2026.224.13147-6c055a9-1
gl-sdk4-ui-upgrade - git-2026.258.31485-601e952-1
gl-sdk4-ui-vlan - git-2026.316.25248-a9d76cd-1
gl-sdk4-ui-vpn-client - git-2026.322.22984-e0ac1fb-1
gl-sdk4-ui-vpndashboard - git-2026.321.05748-c41eaea-1
gl-sdk4-ui-welcome - git-2026.313.06800-16e57d3-1
gl-sdk4-ui-wgserver - git-2026.294.33447-0b25bc6-1
gl-sdk4-ui-wireless - git-2026.320.05948-8e87666-1
gl-sdk4-upgrade - git-2026.128.10617-978cf4b-1
gl-sdk4-utils - git-2026.292.09510-3cd92f5-1
gl-sdk4-vlan-subnet - git-2026.322.26905-c65abd6-1
gl-sdk4-vpn-client - git-2026.323.33055-efce71b-1
gl-sdk4-vpn-policy - git-2026.306.32059-5372004-1
gl-sdk4-vpn-utils - git-2026.197.50052-82277bb-1
gl-sdk4-wg-client - git-2026.323.11300-bdcc6c6-1
gl-sdk4-wg-server - git-2026.316.26440-ae29745-1
gl-sdk4-wifi - git-2026.322.34427-326f8f3-1
kmod-gl-sdk4-black_white_list - 5.10.176+git-2026.184.33920-6e9315f-1
kmod-gl-sdk4-dns-mark - 5.10.176+git-2026.307.12370-d97ed4a-1
kmod-gl-sdk4-hw-info - 5.10.176+git-2026.085.22538-317b10e-1
kmod-gl-sdk4-kmwan - 5.10.176+git-2026.211.29342-0e1cdef-1
kmod-gl-sdk4-mpflow_statistics - 5.10.176+git-2026.155.14957-34bbb87-1
kmod-gl-sdk4-parental-control - 5.10.176+git-2026.083.29021-5b8b089-1
kmod-gl-sdk4-repeater - 5.10.176+git-2026.309.23835-1688ff1-1
kmod-gl-sdk4-tertf - 5.10.176+git-2026.177.34583-39fdc49-1
kmod-gl-sdk4-usb-control - 5.10.176+git-2026.189.31082-413b49e-1
liblucihttp-lua - 2023-03-15-9b5b683f-1
liblucihttp0 - 2023-03-15-9b5b683f-1
luci - git-23.093.42303-d58cd69
luci-app-firewall - git-23.093.42704-1c01c64
luci-app-opkg - git-23.093.42303-e16f620
luci-base - git-23.093.57104-ce20b4a
luci-compat - git-23.093.42303-ef4cd04
luci-i18n-base-en - git-23.093.43731-b672b90
luci-i18n-base-zh-cn - git-23.093.43731-b672b90
luci-i18n-firewall-en - git-23.093.43731-b672b90
luci-i18n-firewall-zh-cn - git-23.093.43731-b672b90
luci-i18n-opkg-en - git-23.093.43731-b672b90
luci-i18n-opkg-zh-cn - git-23.093.43731-b672b90
luci-lib-base - git-20.232.39649-1f6dc29
luci-lib-ip - git-20.250.76529-62505bd
luci-lib-jsonc - git-22.097.61921-7513345
luci-lib-nixio - git-20.234.06894-c4a4e43
luci-mod-admin-full - git-19.253.48496-3f93650
luci-mod-network - git-23.093.42704-52965f4
luci-mod-status - git-23.093.42411-713f701
luci-mod-system - git-23.013.73113-588381e
luci-proto-ipv6 - git-21.148.48881-79947af
luci-proto-ppp - git-21.158.38888-88b9d84
luci-theme-bootstrap - git-23.093.42704-b47268a
rpcd-mod-luci - 20210614

### ls /etc/dnsmasq.d /tmp/dnsmasq.d
ls: /etc/dnsmasq.d: No such file or directory
/tmp/dnsmasq.d:

### uci show network | sed -E "s/((key|password|username|psk)[a-z_]*=).*/\1<redacted>/"
network.loopback=interface
network.loopback.device='lo'
network.loopback.proto='static'
network.loopback.ipaddr='127.0.0.1'
network.loopback.netmask='255.0.0.0'
network.globals=globals
network.globals.packet_steering='1'
network.globals.ula_prefix='2001:db8::/48'
network.@device[0]=device
network.@device[0].name='br-lan'
network.@device[0].type='bridge'
network.@device[0].ports='lan'
network.@device[0].bridge_empty='1'
network.@device[0].macaddr='00:00:5e:00:53:01'
network.@device[1]=device
network.@device[1].name='lan'
network.@device[1].macaddr='00:00:5e:00:53:01'
network.lan=interface
network.lan.device='br-lan'
network.lan.proto='static'
network.lan.ipaddr='192.168.8.1'
network.lan.netmask='255.255.255.0'
network.lan.ip6assign='60'
network.lan.display_name='main'
network.lan.isolate='0'
network.@device[2]=device
network.@device[2].name='wan'
network.@device[2].macaddr='00:00:5e:00:53:02'
network.wan=interface
network.wan.device='wan'
network.wan.proto='dhcp'
network.wan.force_link='0'
network.wan.ipv6='0'
network.wan.classlessroute='0'
network.wan.metric='10'
network.wan6=interface
network.wan6.proto='dhcpv6'
network.wan6.device='@wan'
network.wan6.disabled='1'
network.guest=interface
network.guest.force_link='1'
network.guest.device='br-guest'
network.guest.proto='static'
network.guest.ipaddr='192.168.9.1'
network.guest.netmask='255.255.255.0'
network.guest.ip6assign='60'
network.guest.multicast_querier='1'
network.guest.igmp_snooping='0'
network.guest.isolate='0'
network.guest.disabled='1'
network.guest.display_name='guest'
network.guest.vlan_id='9'
network.@device[3]=device
network.@device[3].name='br-guest'
network.@device[3].type='bridge'
network.@device[3].bridge_empty='1'
network.@device[3].macaddr='00:00:5e:00:53:03'
network.iot=interface
network.iot.force_link='1'
network.iot.device='br-iot'
network.iot.proto='static'
network.iot.ipaddr='192.168.10.1'
network.iot.netmask='255.255.255.0'
network.iot.ip6assign='60'
network.iot.multicast_querier='1'
network.iot.igmp_snooping='0'
network.iot.isolate='0'
network.iot.disabled='1'
network.iot.display_name='iot'
network.iot.vlan_id='10'
network.@device[4]=device
network.@device[4].name='br-iot'
network.@device[4].type='bridge'
network.@device[4].bridge_empty='1'
network.@device[4].macaddr='00:00:5e:00:53:04'
network.policy_relay_lo_rt_lan=rule
network.policy_relay_lo_rt_lan.lookup='16800'
network.policy_relay_lo_rt_lan.in='loopback'
network.policy_relay_lo_rt_lan.priority='1'
network.tethering6=interface
network.tethering6.device='@tethering'
network.tethering6.proto='dhcpv6'
network.tethering6.disabled='1'
network.wwan6=interface
network.wwan6.device='@wwan'
network.wwan6.proto='dhcpv6'
network.wwan6.disabled='1'
network.wwan=interface
network.wwan.proto='dhcp'
network.wwan.classlessroute='0'
network.wwan.metric='20'
network.secondwan=interface
network.secondwan.ipv6='0'
network.secondwan.proto='dhcp'
network.secondwan.metric='15'
network.secondwan.force_link='0'
network.secondwan.classlessroute='0'
network.secondwan6=interface
network.secondwan6.proto='dhcpv6'
network.secondwan6.device='@secondwan'
network.secondwan6.disabled='1'
network.modem_1_1_s1_6=interface
network.modem_1_1_s1_6.ifname='@modem_1_1_s1'
network.modem_1_1_s1_6.proto='dhcpv6'
network.modem_1_1_s1_6.disabled='1'
network.modem_2_1_s1_6=interface
network.modem_2_1_s1_6.ifname='@modem_2_1_s1'
network.modem_2_1_s1_6.proto='dhcpv6'
network.modem_2_1_s1_6.disabled='1'

### uci show dhcp
dhcp.@dnsmasq[0]=dnsmasq
dhcp.@dnsmasq[0].domainneeded='1'
dhcp.@dnsmasq[0].boguspriv='1'
dhcp.@dnsmasq[0].filterwin2k='0'
dhcp.@dnsmasq[0].localise_queries='1'
dhcp.@dnsmasq[0].rebind_localhost='1'
dhcp.@dnsmasq[0].local='/lan/'
dhcp.@dnsmasq[0].domain='lan'
dhcp.@dnsmasq[0].expandhosts='1'
dhcp.@dnsmasq[0].nonegcache='0'
dhcp.@dnsmasq[0].cachesize='1000'
dhcp.@dnsmasq[0].authoritative='1'
dhcp.@dnsmasq[0].readethers='1'
dhcp.@dnsmasq[0].leasefile='/tmp/dhcp.leases'
dhcp.@dnsmasq[0].resolvfile='/tmp/resolv.conf.d/resolv.conf.auto'
dhcp.@dnsmasq[0].nonwildcard='1'
dhcp.@dnsmasq[0].localservice='1'
dhcp.@dnsmasq[0].ednspacket_max='1232'
dhcp.@dnsmasq[0].filter_a='0'
dhcp.@dnsmasq[0].confdir='/tmp/dnsmasq.d'
dhcp.@dnsmasq[0].rebind_protection='0'
dhcp.@dnsmasq[0].filter_aaaa='1'
dhcp.lan=dhcp
dhcp.lan.interface='lan'
dhcp.lan.start='100'
dhcp.lan.limit='150'
dhcp.lan.leasetime='12h'
dhcp.lan.dhcpv4='server'
dhcp.lan.ra_slaac='1'
dhcp.lan.force='1'
dhcp.lan.dhcpv6='disabled'
dhcp.lan.ra='disabled'
dhcp.wan=dhcp
dhcp.wan.interface='wan'
dhcp.wan.ignore='1'
dhcp.guest=dhcp
dhcp.guest.interface='guest'
dhcp.guest.start='100'
dhcp.guest.limit='150'
dhcp.guest.leasetime='12h'
dhcp.guest.dhcpv6='disabled'
dhcp.guest.ra='disabled'
dhcp.guest.force='1'
dhcp.iot=dhcp
dhcp.iot.interface='iot'
dhcp.iot.start='100'
dhcp.iot.limit='150'
dhcp.iot.leasetime='12h'
dhcp.iot.dhcpv6='disabled'
dhcp.iot.ra='disabled'
dhcp.iot.force='1'
dhcp.odhcpd=odhcpd
dhcp.odhcpd.maindhcp='0'
dhcp.odhcpd.leasefile='/tmp/hosts/odhcpd'
dhcp.odhcpd.leasetrigger='/usr/sbin/odhcpd-update'
dhcp.odhcpd.loglevel='4'
dhcp.@domain[0]=domain
dhcp.@domain[0].name='console.gl-inet.com'
dhcp.@domain[0].ip='192.168.8.1'
dhcp.@domain[1]=domain
dhcp.@domain[1].name='console.gl-inet.com'
dhcp.@domain[1].ip='::ffff:192.168.8.1'
dhcp.secondwan=dhcp
dhcp.secondwan.interface='secondwan'
dhcp.secondwan.ignore='1'

### ubus call network.interface.lan status
{
	"up": true,
	"pending": false,
	"available": true,
	"autostart": true,
	"dynamic": false,
	"uptime": 4395,
	"l3_device": "br-lan",
	"proto": "static",
	"device": "br-lan",
	"updated": [
		"addresses"
	],
	"metric": 0,
	"dns_metric": 0,
	"delegation": true,
	"ipv4-address": [
		{
			"address": "192.168.8.1",
			"mask": 24
		}
	],
	"ipv6-address": [
		
	],
	"ipv6-prefix": [
		
	],
	"ipv6-prefix-assignment": [
		{
			"address": "2001:db8::",
			"mask": 60,
			"local-address": {
				
			}
		}
	],
	"route": [
		
	],
	"dns-server": [
		
	],
	"dns-search": [
		
	],
	"neighbors": [
		
	],
	"inactive": {
		"ipv4-address": [
			
		],
		"ipv6-address": [
			
		],
		"route": [
			
		],
		"dns-server": [
			
		],
		"dns-search": [
			
		],
		"neighbors": [
			
		]
	},
	"data": {
		
	}
}

### df -h; free -m
Filesystem                Size      Used Available Use% Mounted on
/dev/root                32.8M     32.8M         0 100% /rom
tmpfs                    58.6M      1.1M     57.5M   2% /tmp
/dev/ubi0_2              72.2M      2.0M     66.6M   3% /overlay
overlayfs:/overlay       72.2M      2.0M     66.6M   3% /
tmpfs                   512.0K         0    512.0K   0% /dev
              total        used        free      shared  buff/cache   available
Mem:         119996       49892       31752        1156       38352       54976
Swap:         59388           0       59388

### for i in /sys/class/net/*; do echo "${i##*/} carrier=$(cat $i/carrier 2>/dev/null) state=$(cat $i/operstate)"; done
br-lan carrier=1 state=up
eth0 carrier=1 state=up
lan carrier=1 state=up
lo carrier=1 state=unknown
wan carrier=0 state=lowerlayerdown
wlan0 carrier=1 state=up
wlan1 carrier=1 state=up

### ubus call network.interface.wan status | grep -E "\"up\"|\"device\""
	"up": false,
	"device": "wan",
```
