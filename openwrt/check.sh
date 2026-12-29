#!/bin/sh
# Checks a finished package: exactly the expected files, with the right modes,
# owner, scripts and dependencies, and the same program that was built.
#
# usage: check.sh <package> <program> <the SDK's apk>     (run by build.sh)
set -eu

pkg=$1 program=$2 apk=$3
. "$(dirname "$0")/name"
t=$(mktemp -d)
trap 'rm -rf "$t"' EXIT
mkdir "$t/data" "$t/control"

fail() {
	echo "$(basename "$pkg"): $1"
	exit 1
}

case "$pkg" in
	*.ipk)
		tar -xzf "$pkg" -C "$t"
		tar -xzf "$t/data.tar.gz" -C "$t/data"
		tar -xzf "$t/control.tar.gz" -C "$t/control"
		tar --numeric-owner -tvzf "$t/data.tar.gz" | awk '{ print $2 }' | sort -u >"$t/owners"
		[ "$(cat "$t/owners")" = 0/0 ] || fail "files belong to $(cat "$t/owners")"
		grep -qx "Architecture: mipsel_24kc" "$t/control/control" || fail "wrong architecture"
		grep -qx "Package: $NAME" "$t/control/control" || fail "wrong name"
		sed -n 's/^Depends: //p' "$t/control/control" | tr -d ' ' | tr ',' '\n' | sort >"$t/depends"
		grep -qx "/etc/config/$ID" "$t/control/conffiles" || fail "the settings are not marked as settings"
		cat "$t/control/"*-pkg "$t/control/postrm" >"$t/scripts"
		extra=
		;;
	*.apk)
		"$apk" extract --allow-untrusted --no-chown --destination "$t/data" "$pkg" >/dev/null
		"$apk" adbdump "$pkg" >"$t/dump"
		grep -q "^  arch: mipsel_24kc" "$t/dump" || fail "wrong architecture"
		grep -q "^  name: $NAME\$" "$t/dump" || fail "wrong name"
		sed -n '/^  depends:/,/^  [a-z]/s/^    - //p' "$t/dump" | sort >"$t/depends"
		grep -qx "/etc/config/$ID" "$t/data/lib/apk/packages/$NAME.conffiles" || fail "the settings are not marked as settings"
		cp "$t/dump" "$t/scripts"
		# OpenWrt's own notes about the package.
		extra="644 ./lib/apk/packages/$NAME.conffiles
644 ./lib/apk/packages/$NAME.conffiles_static
644 ./lib/apk/packages/$NAME.list"
		;;
esac

{
	cat <<EOF
600 ./etc/config/$ID
755 ./etc/init.d/$NAME
644 ./lib/upgrade/keep.d/$NAME
755 ./usr/lib/$NAME/keep-package.sh
755 ./usr/lib/$NAME/watchdog.sh
755 ./usr/libexec/rpcd/$ID
755 ./usr/sbin/$NAME
644 ./usr/share/rpcd/acl.d/$NAME.json
EOF
	[ -z "$extra" ] || echo "$extra"
} | sort -k 2 >"$t/want"
(cd "$t/data" && find . ! -type d -printf '%m %p\n') | sort -k 2 >"$t/have"
diff "$t/want" "$t/have" || fail "the files are not the expected ones (< expected, > found)"

printf '%s\n' libc nftables uci uclient-fetch >"$t/want"
diff "$t/want" "$t/depends" || fail "the dependencies are not the expected ones"

cmp "$program" "$t/data/usr/sbin/$NAME" || fail "the program was changed on the way"
for want in keep-package.sh 'rpcd reload' 'still adopted' "rm -rf /etc/$NAME/pkg" "rmdir /usr/lib/$NAME"; do
	grep -q -- "$want" "$t/scripts" || fail "the install scripts lack '$want'"
done
if grep -rlE '@(NAME|ID)@' "$t/data"; then fail "a name was not filled in"; fi

size=$(du -cb "$t/data"/etc "$t/data"/lib "$t/data"/usr | tail -n 1 | cut -f 1)
[ "$size" -lt 10000000 ] || fail "$size bytes installed: the limit is 10 MB"
echo "$(basename "$pkg"): ok, $(stat -c %s "$pkg") bytes, $size installed"
