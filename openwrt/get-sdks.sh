#!/bin/sh
# Fetches the OpenWrt SDKs that build.sh uses into ~/openwrt-sdk (or $OPENWRT_SDKS),
# and checks them. About 400 MB, from a slow server that sometimes breaks off, so
# it goes on from where it stopped. What is there already is not fetched again.
set -eu

sdks=${OPENWRT_SDKS:-$HOME/openwrt-sdk}
site=${OPENWRT_SITE:-https://downloads.openwrt.org}
mkdir -p "$sdks"
cd "$sdks"

good() { # checksum, file
	[ -f "$2" ] && echo "$1  $2" | sha256sum --status -c -
}

while read -r sum release file; do
	try=0
	until good "$sum" "$file"; do
		try=$((try + 1))
		[ "$try" -le 20 ] || { echo "$file could not be fetched" >&2; exit 1; }
		echo "fetching $file, try $try"
		# Gives up on a connection that is as good as dead for 30 seconds.
		if curl -sSf --http1.1 --connect-timeout 20 --speed-limit 10000 --speed-time 30 -C - -o "$file.part" \
			"$site/releases/$release/targets/ramips/mt7621/$file"; then
			mv "$file.part" "$file"
			good "$sum" "$file" || { echo "$file has the wrong checksum" >&2; rm "$file"; exit 1; }
		else
			# Nothing to go on from: the server has no more, but it was not moved.
			if good "$sum" "$file.part"; then mv "$file.part" "$file"; else sleep "${RETRY_WAIT:-5}"; fi
		fi
	done
	echo "$file: OK"
done <<EOF
dde91385eb64fbcbb78268b813e6886addd3b6066857aa20637d7196bbad7fa2 22.03.4 openwrt-sdk-22.03.4-ramips-mt7621_gcc-11.2.0_musl.Linux-x86_64.tar.xz
9d11a54d3cebc81879a9c4b1a68e871cbeba230ac89a4502ee36a21bbd888077 25.12.7 openwrt-sdk-25.12.7-ramips-mt7621_gcc-14.3.0_musl.Linux-x86_64.tar.zst
EOF
