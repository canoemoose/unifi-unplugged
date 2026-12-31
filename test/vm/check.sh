#!/bin/sh
# Goes through the release checks in virtual machines, with simulated switches:
# install without internet, adopt, change a port, update a switch, kill the
# daemon, restart, remove. Prints what failed.
#
# usage: test/vm/check.sh [architecture/release...]     (all in the list, if none)
#
# Needs what vm.sh needs, Go, and the packages in dist/. Runs four at a time, or
# $JOBS: each needs about 300 MB of memory and one or two processor cores.
set -eu

here=$(cd "$(dirname "$0")" && pwd)
repo=${here%/test/vm}
. "$repo/openwrt/name"

# The first is made to look like a new GL.iNet router, where nobody has opened LuCI.
all='
aarch64_cortex-a53/21.02.7/gl
aarch64_cortex-a53/22.03.4
x86_64/22.03.4
x86_64/23.05.6
x86_64/24.10.8
mipsel_24kc/24.10.8
mips_24kc/24.10.8
arm_cortex-a7_neon-vfpv4/24.10.8
x86_64/25.12.7
mipsel_24kc/25.12.7
mips_24kc/25.12.7
aarch64_cortex-a53/25.12.7
arm_cortex-a7_neon-vfpv4/25.12.7
'
image=2.9.2.952 # a version that does not exist: the file is made up

vm() { c=$1; shift; "$here/vm.sh" "$c" -n "$number" "$@"; }

# expect tries a command in the machine until its output has the text.
expect() { # what it is about, seconds, text, command
	end=$(($(date +%s) + $2))
	while :; do
		got=$(vm ssh "$4" 2>&1 || true)
		case $got in *"$3"*) echo "ok: $1"; return ;; esac
		[ "$(date +%s)" -lt "$end" ] || break
		sleep 2
	done
	echo "FAILED: $1. Wanted '$3', got:"
	echo "$got" | tail -n 15
	exit 1
}

# one ends the shell it runs in at the first failure. It cannot leave that to
# "set -e", which does nothing inside an "if".
one() { # number, architecture/release[/gl], work folder
	number=$1 what=$2 work=$3
	arch=${what%%/*} rest=${what#*/}
	release=${rest%%/*} port=$((18000 + number))
	redirect='{ nft list table ip '$ID'; iptables -t nat -S; } 2>/dev/null | grep -ic redirect'
	online="$ID list | grep -c ' online '"
	trap 'exit 1' INT TERM HUP # which runs the next line too
	trap 'kill "${switches:-}" 2>/dev/null; "$here/vm.sh" stop -n "$number" 2>/dev/null' EXIT

	vm start -a "$arch" -r "$release" >/dev/null || exit 1
	hops=0
	if [ "$rest" != "$release" ]; then
		hops=1
		vm ssh 'echo 4 >/etc/glversion; /etc/init.d/rpcd stop; /etc/init.d/rpcd disable; /etc/init.d/uhttpd stop'
	fi
	vm install >"$work/$number.install"
	expect "installed" 30 "\"$VERSION-$RELEASE\"" "ubus call $ID status"
	expect "port 8080 redirect: $hops" 15 "$hops" "$redirect"

	"$work/fakeswitch" -url "http://127.0.0.1:$port/inform" -n 2 -chain -every 2s >"$work/$number.switches" 2>&1 &
	switches=$!
	expect "two switches found" 60 2 "$ID list | grep -c 'waiting for adoption'"
	vm ssh "$ID adopt 0000 FOH; $ID adopt 0100 Stage" >/dev/null
	expect "adopted" 90 2 "$online"
	expect "port change" 60 "switch confirmed" "$ID Stage port 2 off >/dev/null; $ID -y Stage apply"
	if [ $hops = 1 ]; then
		# What GL.iNet's firmware does when someone opens LuCI.
		vm ssh 'uci -q delete uhttpd.main.listen_http; uci add_list uhttpd.main.listen_http=0.0.0.0:8080; uci commit uhttpd
			/etc/init.d/rpcd restart; /etc/init.d/uhttpd restart' >/dev/null 2>&1
		expect "LuCI beside it" 30 "<" "uclient-fetch -q -O - http://127.0.0.1:8080/"
		curl -sf -m 10 -o /dev/null "http://127.0.0.1:$port/" || { echo "FAILED: LuCI through port 8080"; exit 1; }
	fi
	vm ssh "cat >/tmp/a.bin; $ID firmware add /tmp/a.bin" <"$work/image" >/dev/null
	expect "switch update" 240 "$image" "$ID -y Stage upgrade $image >/dev/null; $ID list | grep Stage"
	vm ssh "for p in \$(pidof $NAME); do grep VmHWM /proc/\$p/status; done" | sort -k 2n | tail -n 1 | awk '{ print "peak memory: " $2 " kB" }'
	expect "back after a crash" 90 2 "[ -e /tmp/killed ] || { touch /tmp/killed; kill -9 \$(pidof $NAME); }; sleep 2; $online"
	expect "no errors in the log" 1 "0 errors" "echo \"\$($ID log | grep -cE 'panic|level=ERROR') errors\""
	vm ssh 'touch /tmp/before; reboot'
	expect "back after a restart" 180 "2 after" "[ -e /tmp/before ] || echo \"\$($online) after\""
	case $release in 25.*) remove='apk del' ;; *) remove='opkg remove' ;; esac
	vm ssh "$remove luci-app-$NAME $NAME" >/dev/null 2>&1
	expect "removed" 15 "0 0 0" "echo \$(pidof $NAME | wc -w) \$(ls /usr/sbin/$NAME 2>/dev/null | wc -l) \$($redirect)"
}

if [ "${1:-}" = -one ]; then
	name=$(echo "$3" | tr / ' ')
	if (one "$2" "$3" "$4") >"$4/$2.out" 2>&1; then
		echo "passed: $name, $(grep 'peak memory' "$4/$2.out")"
	else
		echo "FAILED: $name"
		sed 's/^/    /' "$4/$2.out"
		touch "$4/failed"
	fi
	exit
fi

work=$(mktemp -d)
trap 'exit 1' INT TERM HUP
trap 'rm -rf "$work"' EXIT
(cd "$repo/daemon" && go build -o "$work/fakeswitch" ./cmd/fakeswitch)
"$work/fakeswitch" -image "$image" >"$work/image"
[ $# -gt 0 ] || { # shellcheck disable=SC2086 # a list
	set -- $all; }
# Numbers from 50, out of the way of machines that someone is using.
i=49
for w in "$@"; do i=$((i + 1)); echo "$i $w $work"; done | xargs -P "${JOBS:-4}" -L 1 "$here/check.sh" -one
[ ! -e "$work/failed" ]
