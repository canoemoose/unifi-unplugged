#!/bin/sh
# Checks that the daemon answers, and restarts it if it does not. Where another
# program has the port switches look for (LuCI, on GL.iNet firmware), it also
# keeps a redirect from there to the daemon, but only while the daemon answers.
# Otherwise a frozen daemon would take LuCI down with it.
#
# The redirect has an nftables table of its own. OpenWrt's firewall only ever
# replaces its own table, so a firewall reload does not touch this one. If
# something clears every table, the next round puts it back.
#
# usage: watchdog.sh <LAN address> <port switches use> <daemon's port> <LAN device>

ip=$1 port=$2 own=$3 dev=$4
url=http://$ip:$own/@NAME@/health

every=${WATCHDOG_EVERY:-5}         # seconds between checks
timeout=${WATCHDOG_TIMEOUT:-5}     # seconds to wait for an answer
restart=${WATCHDOG_RESTART:-30}    # seconds without one before a restart

log() {
	logger -t @NAME@ -p "daemon.$1" "watchdog: $2"
}

now() {
	local t rest
	read -r t rest </proc/uptime
	echo "${t%%.*}"
}

redirect_on() {
	[ "$own" = "$port" ] && return
	nft list table ip @ID@ >/dev/null 2>&1 && return
	if nft -f - <<EOF
table ip @ID@ {
	chain prerouting {
		type nat hook prerouting priority -101; policy accept;
		iifname "$dev" ip daddr $ip tcp dport $port redirect to :$own
	}
}
EOF
	then
		log info "port $port on $dev now goes to the daemon"
	else
		log err "could not redirect port $port to the daemon"
	fi
}

redirect_off() {
	nft delete table ip @ID@ 2>/dev/null &&
		log notice "port $port no longer goes to the daemon"
}

trap 'redirect_off; exit 0' TERM INT

# One left by a watchdog that was killed may be for another port or address.
redirect_off
last=$(now)

while :; do
	if [ "$(uclient-fetch -q -T "$timeout" -O - "$url" 2>/dev/null)" = ok ]; then
		redirect_on
		last=$(now)
	else
		redirect_off
		if [ $(($(now) - last)) -ge "$restart" ]; then
			log err "the daemon has not answered for $restart seconds, restarting it"
			# procd starts it again. A frozen program ignores a polite stop.
			ubus call service signal '{"name":"@NAME@","instance":"daemon","signal":9}' 2>/dev/null
			last=$(now)
		fi
	fi
	# Waiting this way lets a stop take effect at once.
	sleep "$every" &
	wait $!
done
