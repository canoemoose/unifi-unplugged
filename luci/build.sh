#!/bin/sh
# Joins the shared page to each wrapper, and fills in the names. There is no
# other build step.
#
# usage: luci/build.sh <folder>
#
# makes, in that folder:
#   luci/  the view and menu file for LuCI
#   gl/    the view, menu file, RPC file and its validator for GL's own interface
set -eu

here=$(cd "$(dirname "$0")" && pwd)
. "$here/../openwrt/name"
out=$1
# LuCI's page has the version in its name, so that a browser cannot keep using
# the old one after an upgrade.
page=page-$(echo "$VERSION-$RELEASE" | tr . -)
mkdir -p "$out/luci" "$out/gl"

names() {
	sed "s/@NAME@/$NAME/g; s/@ID@/$ID/g; s/@PAGE@/$page/g" "$@"
}

shared() {
	echo "var App = (function () {"
	echo "'use strict';"
	echo "var VERSION = '$VERSION-$RELEASE';"
	echo "var CSS ="
	sed 's/^[[:space:]]*//; s/\\/\\\\/g; s/"/\\"/g; s/.*/"&\\n" +/' "$here/src/style.css"
	echo "'';"
	for f in logic dom app switches switch snapshots firmware settings; do
		cat "$here/src/$f.js"
	done
	echo "return { mount: mount };"
	echo "})();"
}

{
	echo "'use strict';"
	echo "'require view';"
	echo "'require rpc';"
	shared
	names "$here/wrappers/luci.js"
} >"$out/luci/$page.js"
names "$here/files/luci-menu.json" >"$out/luci/menu.json"

{
	echo "(function () {"
	shared
	names "$here/wrappers/gl.js"
	echo "})()"
} >"$out/gl/view.js"
names "$here/files/gl-menu.json" >"$out/gl/menu.json"
names "$here/files/gl-rpc.lua" >"$out/gl/rpc.lua"
cp "$here/files/gl-validator.lua" "$out/gl/validator.lua"
