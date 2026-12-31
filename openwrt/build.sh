#!/bin/sh
# Builds the packages, checks them, and puts them in dist/:
#   .ipk for OpenWrt 22.03 to 24.10 and GL.iNet firmware based on 22.03
#   .apk for OpenWrt 25.12
#
# usage: openwrt/build.sh [architecture...]     (all of them, if none is given)
#
# Run test/tools/get-tools.sh once first. Needs Go, and the two OpenWrt SDKs below
# in ~/openwrt-sdk (or $OPENWRT_SDKS), still packed. They are unpacked once, into a
# folder there.
set -eu

# The packages for a router: what the file name says, file type, and the SDK. The
# program needs nothing from an SDK, so one can make them for any architecture.
releases='
22.03-24.10 ipk 22.03 ramips-mt7621
25.12       apk 25.12 ramips-mt7621
'

# Architecture as OpenWrt calls it, and the settings for Go.
archs='
mipsel_24kc               GOARCH=mipsle GOMIPS=softfloat
mips_24kc                 GOARCH=mips GOMIPS=softfloat
aarch64_cortex-a53        GOARCH=arm64
arm_cortex-a7_neon-vfpv4  GOARCH=arm GOARM=7
x86_64                    GOARCH=amd64
'

here=$(cd "$(dirname "$0")" && pwd)
repo=${here%/*}
sdks=${OPENWRT_SDKS:-$HOME/openwrt-sdk}
dist=$repo/dist
. "$here/name"

tools=${UNPLUGGED_TOOLS:-$HOME/openwrt-sdk/host}
[ -e "$tools/ncurses/include/ncurses.h" ] || { echo "run test/tools/get-tools.sh first" >&2; exit 1; }
export CPATH="$tools/ncurses/include" LIBRARY_PATH="$tools/ncurses/lib"

work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT

echo "program: $NAME $VERSION-$RELEASE"
app=unifi-unplugged/daemon/internal/app
program() { # architecture, settings for Go...
	arch=$1
	shift
	(
		cd "$repo/daemon"
		env CGO_ENABLED=0 GOOS=linux "$@" go build -trimpath \
			-ldflags="-s -w -X $app.Name=$NAME -X $app.ID=$ID -X $app.Version=$VERSION-$RELEASE" \
			-o "$work/daemon-$arch" ./cmd/unifi-unplugged
	)
}

# unpack prints the folder of an SDK.
unpack() { # release, target
	name="openwrt-sdk-$1.*-$2_*"
	mkdir -p "$sdks/unpacked"
	dir=$(find "$sdks/unpacked" -maxdepth 1 -name "$name" | head -n 1)
	if [ -z "$dir" ]; then
		archive=$(find "$sdks" -maxdepth 1 -name "$name.tar.*" ! -name '*.part' | head -n 1)
		[ -n "$archive" ] || { echo "no OpenWrt $1 SDK for $2 in $sdks" >&2; exit 1; }
		echo "unpacking the $1 SDK for $2, once" >&2
		tmp=$(mktemp -d "$sdks/unpacked/tmp.XXXXXX")
		tar -xf "$archive" -C "$tmp"
		mv "$tmp"/* "$sdks/unpacked/"
		rmdir "$tmp"
		dir=$(find "$sdks/unpacked" -maxdepth 1 -name "$name" | head -n 1)
	fi
	echo "$dir"
}

# compile builds one package in an SDK and checks it.
compile() { # release, file type, package, folder with its Makefile and files, finished file, architecture
	pkg=$sdk/package/$3
	log=$work/${sdk##*/}.log
	rm -rf "$pkg"
	cp -r "$4" "$pkg"
	cp "$here/name" "$repo/LICENSE" "$repo/THIRD_PARTY_NOTICES.md" "$pkg/"
	echo "ARCHITECTURE=$6" >>"$pkg/name"
	find "$sdk/bin" -name "$3[-_]*.$2" -delete 2>/dev/null || true
	if ! {
		# The package is the only one wanted, not every kernel module.
		printf '%s\n' "CONFIG_PACKAGE_$3=m" '# CONFIG_ALL is not set' '# CONFIG_ALL_KMODS is not set' \
			'# CONFIG_ALL_NONSHARED is not set' '# CONFIG_SIGNED_PACKAGES is not set' >"$sdk/.config"
		make -C "$sdk" defconfig && make -C "$sdk" "package/$3/clean" "package/$3/compile" V=s
	} >"$log" 2>&1 </dev/null; then
		tail -n 40 "$log"
		echo "the $1 build of $3 failed"
		return 1
	fi
	found=$(find "$sdk/bin" -name "$3[-_]*.$2")
	[ -f "$found" ] || { tail -n 40 "$log"; echo "the $1 build made no package $3"; return 1; }
	cp "$found" "$5"
}

# build makes and checks all packages for one kind of router, one after the other,
# because they share an SDK.
build() { # release, file type, SDK's release, SDK's target
	sdk=$(unpack "$3" "$4") || return 1
	src=$work/src-$1
	mkdir -p "$src"
	cp -r "$here/daemon" "$here/page" "$src/"
	mkdir -p "$src/daemon/bin"
	"$repo/luci/build.sh" "$src/page"
	[ "$2" = ipk ] || rm -r "$src/page/gl"
	end=$VERSION-$RELEASE-openwrt-$1
	page=$work/luci-app-$NAME-$end.$2
	compile "$1" "$2" "luci-app-$NAME" "$src/page" "$page" all || return 1
	for a in $wanted; do
		cp "$work/daemon-$a" "$src/daemon/bin/daemon"
		compile "$1" "$2" "$NAME" "$src/daemon" "$work/$NAME-$end-$a.$2" "$a" &&
			"$here/check.sh" "$work/$NAME-$end-$a.$2" "$page" "$a" "$work/daemon-$a" "$src/page" "$sdk/staging_dir/host/bin/apk" || return 1
	done
}

known=$(echo "$archs" | awk 'NF { print $1 }')
for a in "$@"; do
	echo "$known" | grep -qx -- "$a" || { echo "no such architecture: $a. There are: $(echo "$known" | tr "\n" " ")" >&2; exit 1; }
done
wanted=$(echo "${*:-$known}" | tr '\n' ' ')
for a in $wanted; do
	# shellcheck disable=SC2046 # the settings are several words
	program "$a" $(echo "$archs" | awk -v a="$a" '$1 == a { $1 = ""; print }')
done
# The SDKs have a folder each, so they can work at the same time.
echo "$releases" >"$work/releases"
while read -r release type from target; do
	[ -n "$release" ] || continue
	(build "$release" "$type" "$from" "$target" >"$work/$release.out" 2>&1 </dev/null || touch "$work/failed") &
done <"$work/releases"
wait
cat "$work"/*.out
[ ! -e "$work/failed" ] || exit 1

mkdir -p "$dist"
rm -f "$dist/$NAME"-*-openwrt-* "$dist/luci-app-$NAME"-*-openwrt-*
cp "$work"/*-openwrt-* "$dist/"
(cd "$dist" && sha256sum "$NAME"-*-openwrt-* "luci-app-$NAME"-*-openwrt-* | tee SHA256SUMS)
