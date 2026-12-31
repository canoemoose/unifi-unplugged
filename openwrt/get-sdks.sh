#!/bin/sh
# Fetches the OpenWrt SDKs that build.sh uses into ~/openwrt-sdk (or $OPENWRT_SDKS),
# and checks them. About 400 MB. What is there already is not fetched again.
set -eu

sdks=${OPENWRT_SDKS:-$HOME/openwrt-sdk}
mkdir -p "$sdks"
cd "$sdks"
while read -r sum release file; do
	if [ ! -f "$file" ]; then
		echo "fetching $file"
		curl -sSf --retry 3 -o "$file.part" "https://downloads.openwrt.org/releases/$release/targets/ramips/mt7621/$file"
		mv "$file.part" "$file"
	fi
	echo "$sum  $file" | sha256sum -c -
done <<EOF
dde91385eb64fbcbb78268b813e6886addd3b6066857aa20637d7196bbad7fa2 22.03.4 openwrt-sdk-22.03.4-ramips-mt7621_gcc-11.2.0_musl.Linux-x86_64.tar.xz
9d11a54d3cebc81879a9c4b1a68e871cbeba230ac89a4502ee36a21bbd888077 25.12.7 openwrt-sdk-25.12.7-ramips-mt7621_gcc-14.3.0_musl.Linux-x86_64.tar.zst
EOF
