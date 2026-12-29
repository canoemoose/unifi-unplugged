#!/bin/sh
# Builds the packages, checks them, and puts them in dist/:
#   .ipk for GL.iNet firmware (OpenWrt 22.03), .apk for OpenWrt 25.12
#
# Run test/tools/get-tools.sh once first. Needs Go, and the two OpenWrt SDKs in ~/openwrt-sdk (or $OPENWRT_SDKS), still
# packed. They are unpacked once, into a folder there.
set -eu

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
(
	cd "$repo/daemon"
	CGO_ENABLED=0 GOOS=linux GOARCH=mipsle GOMIPS=softfloat go build -trimpath \
		-ldflags="-s -w -X $app.Name=$NAME -X $app.ID=$ID -X $app.Version=$VERSION-$RELEASE" \
		-o "$work/daemon" ./cmd/unifi-unplugged
)

# unpack prints the folder of an SDK.
unpack() { # release
	mkdir -p "$sdks/unpacked"
	set -- "$1" "$(find "$sdks/unpacked" -maxdepth 1 -name "openwrt-sdk-$1.*" ! -name '*.new' | head -n 1)"
	if [ -z "$2" ]; then
		archive=$(find "$sdks" -maxdepth 1 -name "openwrt-sdk-$1.*.tar.*" ! -name '*.part' | head -n 1)
		[ -n "$archive" ] || { echo "no OpenWrt $1 SDK in $sdks" >&2; exit 1; }
		echo "unpacking the $1 SDK, once" >&2
		tmp=$(mktemp -d "$sdks/unpacked/tmp.XXXXXX")
		tar -xf "$archive" -C "$tmp"
		mv "$tmp"/* "$sdks/unpacked/"
		rmdir "$tmp"
		set -- "$1" "$(find "$sdks/unpacked" -maxdepth 1 -name "openwrt-sdk-$1.*" | head -n 1)"
	fi
	echo "$2"
}

# compile builds one package in an SDK and checks it.
compile() { # release, file type, package, folder with its Makefile and files, architecture
	pkg=$sdk/package/$3
	log=$work/$1.log
	rm -rf "$pkg"
	cp -r "$4" "$pkg"
	cp "$here/name" "$repo/LICENSE" "$pkg/"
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
	cp "$found" "$work/$3-$VERSION-$RELEASE-openwrt-$1.$2"
}

build() { # release, file type
	sdk=$(unpack "$1") || return 1
	src=$work/src-$1
	mkdir -p "$src"
	cp -r "$here/daemon" "$src/daemon"
	mkdir -p "$src/daemon/bin"
	cp "$work/daemon" "$src/daemon/bin/daemon"
	cp -r "$here/page" "$src/page"
	"$repo/luci/build.sh" "$src/page"
	[ "$2" = ipk ] || rm -r "$src/page/gl"
	compile "$1" "$2" "$NAME" "$src/daemon" && compile "$1" "$2" "luci-app-$NAME" "$src/page" || return 1
	end=$VERSION-$RELEASE-openwrt-$1.$2
	"$here/check.sh" "$work/$NAME-$end" "$work/luci-app-$NAME-$end" "$work/daemon" "$src/page" "$sdk/staging_dir/host/bin/apk"
}

# Each SDK has its own folder, so they can work at the same time.
(build 22.03 ipk >"$work/22.out" 2>&1 || touch "$work/failed") &
(build 25.12 apk >"$work/25.out" 2>&1 || touch "$work/failed") &
wait
cat "$work/22.out" "$work/25.out"
[ ! -e "$work/failed" ] || exit 1

mkdir -p "$dist"
rm -f "$dist/$NAME"-*-openwrt-* "$dist/luci-app-$NAME"-*-openwrt-*
cp "$work"/*-openwrt-* "$dist/"
(cd "$dist" && sha256sum "$NAME"-*-openwrt-* "luci-app-$NAME"-*-openwrt-* | tee SHA256SUMS)
