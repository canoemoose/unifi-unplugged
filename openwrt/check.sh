#!/bin/sh
# Checks the two finished packages of one release: exactly the expected files,
# with the right modes, owner, scripts and dependencies, and the same program and
# pages that were built.
#
# usage: check.sh <daemon package> <page package> <architecture> <program> <pages> <the SDK's apk>
# (run by build.sh)
set -eu

daemon=$1 page=$2 arch=$3 program=$4 pages=$5 apk=$6
. "$(dirname "$0")/name"
t=$(mktemp -d)
trap 'rm -rf "$t"' EXIT
pkg=

fail() {
	echo "$(basename "$pkg"): $1"
	exit 1
}

# open unpacks a package into $d: data/, depends and scripts.
open() { # package, name, ipk's architecture, apk's architecture
	pkg=$1
	d=$t/$2
	mkdir -p "$d/data" "$d/control"
	case "$pkg" in
		*.ipk)
			tar -xzf "$pkg" -C "$d"
			tar -xzf "$d/data.tar.gz" -C "$d/data"
			tar -xzf "$d/control.tar.gz" -C "$d/control"
			tar --numeric-owner -tvzf "$d/data.tar.gz" | awk '{ print $2 }' | sort -u >"$d/owners"
			[ "$(cat "$d/owners")" = 0/0 ] || fail "files belong to $(cat "$d/owners")"
			grep -qx "Architecture: $3" "$d/control/control" || fail "wrong architecture"
			grep -qx "Package: $2" "$d/control/control" || fail "wrong name"
			sed -n 's/^Depends: //p' "$d/control/control" | tr -d ' ' | tr ',' '\n' | sort >"$d/depends"
			cat "$d/control/"*-pkg "$d/control/postrm" >"$d/scripts"
			extra=
			;;
		*.apk)
			"$apk" extract --allow-untrusted --no-chown --destination "$d/data" "$pkg" >/dev/null
			"$apk" adbdump "$pkg" >"$d/dump"
			grep -q "^  arch: $4\$" "$d/dump" || fail "wrong architecture"
			grep -q "^  name: $2\$" "$d/dump" || fail "wrong name"
			sed -n '/^  depends:/,/^  [a-z]/s/^    - //p' "$d/dump" | sort >"$d/depends"
			cp "$d/dump" "$d/scripts"
			# OpenWrt's own notes about the package.
			extra="644 ./lib/apk/packages/$2.list"
			;;
	esac
	if grep -rlE '@(NAME|ID|PAGE)@' "$d/data"; then fail "a name was not filled in"; fi
}

files() { # the expected ones on stdin
	{ cat; [ -z "$extra" ] || echo "$extra"; } | sort -k 2 >"$d/want"
	(cd "$d/data" && find . ! -type d -printf '%m %p\n') | sort -k 2 >"$d/have"
	diff "$d/want" "$d/have" || fail "the files are not the expected ones (< expected, > found)"
}

depends() {
	printf '%s\n' "$@" | sort >"$d/want"
	diff "$d/want" "$d/depends" || fail "the dependencies are not the expected ones"
}

scripts() {
	for want in "$@"; do
		grep -q -- "$want" "$d/scripts" || fail "the install scripts lack '$want'"
	done
}

# The daemon.
open "$daemon" "$NAME" "$arch" "$arch"
case "$daemon" in
	*.ipk) conf=$d/control/conffiles ;;
	*.apk)
		conf=$d/data/lib/apk/packages/$NAME.conffiles
		extra="$extra
644 ./lib/apk/packages/$NAME.conffiles
644 ./lib/apk/packages/$NAME.conffiles_static"
		;;
esac
grep -qx "/etc/config/$ID" "$conf" || fail "the settings are not marked as settings"
files <<EOF
600 ./etc/config/$ID
755 ./etc/init.d/$NAME
644 ./lib/upgrade/keep.d/$NAME
755 ./usr/lib/$NAME/keep-package.sh
755 ./usr/lib/$NAME/watchdog.sh
755 ./usr/libexec/rpcd/$ID
755 ./usr/sbin/$NAME
777 ./usr/sbin/$ID
644 ./usr/share/licenses/$NAME/LICENSE
644 ./usr/share/licenses/$NAME/THIRD_PARTY_NOTICES.md
644 ./usr/share/rpcd/acl.d/$NAME.json
EOF
depends ca-bundle libc uci uclient-fetch
cmp "$program" "$d/data/usr/sbin/$NAME" || fail "the program was changed on the way"
scripts "keep-package.sh /etc/$NAME/pkg $NAME" 'rpcd enable$' 'rpcd start' 'still adopted' "rm -rf /etc/$NAME/pkg\$" "rmdir /usr/lib/$NAME"

# The pages. GL's files are only for GL's release.
open "$page" "luci-app-$NAME" all noarch
view=$(cd "$pages/luci" && ls ./*.js)
view=${view#./}
{
	echo "644 ./www/luci-static/resources/view/$NAME/$view"
	echo "644 ./usr/share/luci/menu.d/luci-app-$NAME.json"
	case "$page" in *.ipk)
		echo "644 ./www/views/gl-sdk4-ui-$NAME.common.js.gz"
		echo "644 ./usr/share/oui/menu.d/$NAME.json"
		echo "644 ./usr/lib/oui-httpd/rpc/$NAME"
		echo "644 ./usr/share/gl-validator.d/$NAME.lua" ;;
	esac
} | files
case "$page" in
	*.ipk) depends libc "$NAME" ;;
	*.apk) depends libc luci-base "$NAME" ;;
esac
cmp "$pages/luci/$view" "$d/data/www/luci-static/resources/view/$NAME/$view" || fail "the page was changed on the way"
grep -q "\"path\": \"$NAME/${view%.js}\"" "$d/data/usr/share/luci/menu.d/luci-app-$NAME.json" || fail "the menu does not lead to the page"
case "$page" in *.ipk)
	gzip -dc "$d/data/www/views/gl-sdk4-ui-$NAME.common.js.gz" | cmp - "$pages/gl/view.js" || fail "GL's page was changed on the way" ;;
esac
scripts "keep-package.sh /etc/$NAME/pkg luci-app-$NAME" luci-indexcache 'rpcd reload' 'nginx.conf -s reload'

size=$(du -cb "$t/$NAME/data" "$t/luci-app-$NAME/data" | tail -n 1 | cut -f 1)
[ "$size" -lt 10000000 ] || fail "$size bytes installed in all: the limit is 10 MB"
echo "$(basename "$daemon"), $(basename "$page"): ok, $size bytes installed"
