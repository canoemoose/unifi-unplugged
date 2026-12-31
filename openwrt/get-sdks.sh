#!/bin/sh
# Fetches the OpenWrt SDKs that build.sh uses into ~/openwrt-sdk (or $OPENWRT_SDKS),
# and checks them. About 400 MB. OpenWrt's server can be very slow or break off, so
# each new try goes on from where the last one stopped, from the next server. What is there already is not fetched again.
set -eu

sdks=${OPENWRT_SDKS:-$HOME/openwrt-sdk}
# OpenWrt's own, and two public mirrors. The checksums below decide what is good.
sites=${OPENWRT_SITES:-https://downloads.openwrt.org https://ftp.halifax.rwth-aachen.de/openwrt https://ftp.snt.utwente.nl/pub/software/openwrt}
mkdir -p "$sdks"
cd "$sdks"

good() { # checksum, file
	[ -f "$2" ] && echo "$1  $2" | sha256sum --status -c -
}

# site prints the server for a try.
site() {
	# shellcheck disable=SC2086 # a list
	set -- "$1" $sites
	shift $((1 + ($1 - 1) % ($# - 1)))
	echo "$1"
}

while read -r sum release file; do
	try=0
	until good "$sum" "$file"; do
		try=$((try + 1))
		[ "$try" -le 40 ] || { echo "$file could not be fetched" >&2; exit 1; }
		from=$(site "$try")
		echo "fetching $file from $from, try $try"
		# Leaves a server that gives less than 300 kB/s for 30 seconds.
		if curl -sSf --http1.1 --connect-timeout 20 --speed-limit 300000 --speed-time 30 -C - -o "$file.part" \
			"$from/releases/$release/targets/ramips/mt7621/$file"; then
			mv "$file.part" "$file"
			good "$sum" "$file" || { echo "$file has the wrong checksum" >&2; rm "$file"; exit 1; }
		else
			# Nothing to go on from: the server has no more, but it was not moved.
			if good "$sum" "$file.part"; then mv "$file.part" "$file"; else sleep "${RETRY_WAIT:-2}"; fi
		fi
	done
	echo "$file: OK"
done <<EOF
dde91385eb64fbcbb78268b813e6886addd3b6066857aa20637d7196bbad7fa2 22.03.4 openwrt-sdk-22.03.4-ramips-mt7621_gcc-11.2.0_musl.Linux-x86_64.tar.xz
9d11a54d3cebc81879a9c4b1a68e871cbeba230ac89a4502ee36a21bbd888077 25.12.7 openwrt-sdk-25.12.7-ramips-mt7621_gcc-14.3.0_musl.Linux-x86_64.tar.zst
EOF
