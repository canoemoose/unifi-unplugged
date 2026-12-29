#!/bin/sh
# Keeps a copy of the package that is being installed, for putting it back with
# no internet after a firmware upgrade has removed it (spec section 8). A package
# cannot hold itself, so this looks for the file the installer was given.
#
# usage: keep-package.sh <folder> <package>     (run by the package manager, on install)

dir=$1 name=$2

is_ours() {
	case "$1" in
		*.ipk) tar -xzOf "$1" ./control.tar.gz 2>/dev/null | tar -xzO ./control 2>/dev/null | grep -qx "Package: $name" ;;
		*.apk) apk adbdump "$1" 2>/dev/null | grep -qx " *name: $name" ;;
		*) false ;;
	esac
}

keep() {
	local new
	# From LuCI's upload button the file is called upload.ipk.
	new=$dir/$name.${1##*.}
	(umask 077 && mkdir -p "$dir")
	if [ "$1" -ef "$new" ]; then
		return 0
	fi
	cp "$1" "$new.new" && mv "$new.new" "$new" && return 0
	rm -f "$new.new"
	return 1
}

pid=$$
while [ "${pid:-0}" -gt 1 ]; do
	args=$(tr '\0' '\n' <"/proc/$pid/cmdline" 2>/dev/null)
	oldifs=$IFS
	IFS='
'
	for a in $args; do
		case "$a" in
			/*) ;;
			*) a=/proc/$pid/cwd/$a ;;
		esac
		if [ -f "$a" ] && is_ours "$a"; then
			IFS=$oldifs
			if keep "$a"; then
				echo "A copy of this package is in $dir, for reinstalling without internet."
				exit 0
			fi
			echo "Could not copy this package to $dir."
			exit 1
		fi
	done
	IFS=$oldifs
	pid=$(sed -n 's/^PPid:[[:space:]]*//p' "/proc/$pid/status" 2>/dev/null)
done
echo "This package did not come from a file, so there is no copy in $dir for reinstalling without internet."
exit 1
