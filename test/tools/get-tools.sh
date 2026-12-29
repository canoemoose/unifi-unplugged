#!/bin/sh
# Fetches the programs the tests and the package build use, into
# ~/openwrt-sdk/host. Run it once.
#
# uci, jshn, jsonfilter and uclient-fetch are built from the exact source OpenWrt
# uses. The others come from this PC's own Ubuntu/Debian packages, unpacked rather
# than installed, so this needs no password. Needs: git, curl, cmake, gcc, make,
# libjson-c-dev.
set -eu

top=${UNPLUGGED_TOOLS:-$HOME/openwrt-sdk/host}
git=https://git.openwrt.org/project
mkdir -p "$top/src" "$top/bin" "$top/deb"

fetch() { # folder, repository, commit
	[ -d "$top/src/$1" ] && return
	rm -rf "$top/src/$1.new"
	git init -q "$top/src/$1.new"
	git -C "$top/src/$1.new" fetch -q --depth 1 "$git/$2.git" "$3"
	git -C "$top/src/$1.new" checkout -q FETCH_HEAD
	mv "$top/src/$1.new" "$top/src/$1"
}

build() { # source folder, install folder, static or not
	b=$top/src/$1-build
	rm -rf "$b"
	cp -r "$top/src/$1" "$b" # jsonfilter only builds in its own folder
	(
		cd "$b"
		# jsonfilter's old parser generator needs an older C than gcc's default.
		if [ -f contrib/lemon.c ]; then gcc -std=gnu17 -w -o contrib/lemon contrib/lemon.c; fi
		cmake -Wno-dev -DCMAKE_POLICY_VERSION_MINIMUM=3.5 -DCMAKE_INSTALL_PREFIX="$2" -DCMAKE_PREFIX_PATH="$2" \
			-DBUILD_LUA=OFF -DBUILD_EXAMPLES=OFF -DBUILD_STATIC="${3:-ON}" \
			-DCMAKE_C_FLAGS="-Wno-error -I$2/include" -DCMAKE_INSTALL_RPATH="$2/lib" -DCMAKE_EXE_LINKER_FLAGS="-L$2/lib" .
		make install
	) >"$b.log" 2>&1 || { tail -20 "$b.log"; exit 1; }
}

uci() { # release, libubox commit, uci commit
	[ -x "$top/uci-$1/bin/uci" ] && return
	fetch "libubox-$1" libubox "$2"
	fetch "uci-$1" uci "$3"
	build "libubox-$1" "$top/uci-$1"
	build "uci-$1" "$top/uci-$1"
}

# The commits are PKG_SOURCE_VERSION in each release's package Makefiles.
uci 22.03 d2223ef9da7172a84d1508733dc58840e1381e3c f84f49f00fb70364f58b4cce72f1796a7190d370
uci 25.12 ff13b89e82e64cdd7853419504e51ec0c7e487e0 66127cd76c5d0bd46d5a90302cc6110f53a4e2f8

if [ ! -x "$top/uci-22.03/bin/uclient-fetch" ]; then
	fetch uclient-22.03 uclient 6a6011df3429ffa5958d12b1327eeda4fd9daa47
	# Only its header: https is never used here.
	fetch ustream-ssl-22.03 ustream-ssl 9217ab46536353c7c792951b57163063f5ec7a3b
	cp "$top/src/ustream-ssl-22.03/ustream-ssl.h" "$top/uci-22.03/include/libubox/"
	build uclient-22.03 "$top/uci-22.03" OFF
fi
ln -sf "$top/uci-22.03/bin/uclient-fetch" "$top/bin/uclient-fetch"

# A small folder tree for each release, for running the service script with
# OpenWrt's own shell libraries: the scripts, and the programs they call.
root() { # release, tag, jsonfilter commit
	r=$top/root-$1
	[ -d "$r" ] && return
	rm -rf "$r.new"
	fetch "jsonfilter-$1" jsonpath "$3"
	build "jsonfilter-$1" "$top/uci-$1"
	raw=https://raw.githubusercontent.com/openwrt/openwrt/$2/package
	base='base-files/files'
	while read -r from to; do
		mkdir -p "$r.new/${to%/*}"
		curl -sSf -o "$r.new/$to" "$raw/$from"
	done <<EOF
$base/etc/rc.common etc/rc.common
$base/lib/functions.sh lib/functions.sh
$base/lib/functions/service.sh lib/functions/service.sh
$base/lib/functions/network.sh lib/functions/network.sh
system/uci/files/lib/config/uci.sh lib/config/uci.sh
system/procd/files/procd.sh lib/functions/procd.sh
EOF
	mkdir -p "$r.new/usr/share/libubox" "$r.new/sbin" "$r.new/usr/bin"
	chmod 755 "$r.new/etc/rc.common"
	cp "$top/src/libubox-$1/sh/jshn.sh" "$r.new/usr/share/libubox/"
	cp "$top/uci-$1/bin/uci" "$r.new/sbin/"
	cp "$top/uci-$1/bin/jshn" "$r.new/usr/bin/"
	cp "$top/uci-$1/bin/jsonpath" "$r.new/usr/bin/jsonfilter" # as OpenWrt's package does
	for p in uci jshn jsonpath; do
		LD_LIBRARY_PATH=$top/uci-$1/lib ldd "$top/uci-$1/bin/$p" | grep -o '/[^ ]*' | while read -r lib; do
			case "$lib" in
				/lib64/*) mkdir -p "$r.new/lib64"; cp -L "$lib" "$r.new/lib64/" ;;
				*) cp -L "$lib" "$r.new/lib/" ;;
			esac
		done
	done
	mv "$r.new" "$r"
}
root 22.03 v22.03.4 c7e938d6582a436dddc938539e72dd1320625c54
root 25.12 v25.12.7 b9034210bd331749673416c6bf389cccd4e23610

debs="nftables libnftables1 libnftnl11 busybox-static shellcheck dnsmasq-base"
if [ ! -x "$top/bin/nft" ]; then
	# shellcheck disable=SC2086 # a list of packages
	(cd "$top/deb" && apt-get download $debs)
	for d in "$top"/deb/*.deb; do dpkg-deb -x "$d" "$top/deb"; done
	for p in nft busybox shellcheck dnsmasq; do
		f=$(find "$top/deb/usr" -type f -name "$p" -perm -u+x | head -n 1)
		[ -n "$f" ] || { echo "$p was not in the packages"; exit 1; }
		lib=$(dirname "$(find "$top/deb/usr" -name 'libnftables.so.1' | head -n 1)")
		printf '#!/bin/sh\nLD_LIBRARY_PATH=%s exec %s "$@"\n' "$lib" "$f" >"$top/bin/$p"
		chmod 755 "$top/bin/$p"
	done
fi
# The OpenWrt SDKs refuse to start without ncurses' headers. openwrt/build.sh
# points them here.
if [ ! -e "$top/ncurses/include/ncurses.h" ]; then
	rm -rf "$top/ncurses"
	mkdir -p "$top/ncurses/deb"
	(cd "$top/ncurses/deb" && apt-get download libncurses-dev libncurses6 libtinfo6)
	for d in "$top"/ncurses/deb/*.deb; do dpkg-deb -x "$d" "$top/ncurses/deb"; done
	ln -s "deb/usr/lib/$(gcc -print-multiarch)" "$top/ncurses/lib"
	ln -s deb/usr/include "$top/ncurses/include"
fi
echo "ready: $top"
