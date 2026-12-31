#!/bin/sh
# Runs OpenWrt in a virtual machine, to try a build without a router.
#
# usage: test/vm/vm.sh <command> [-a architecture] [-r release] [-n number] [...]
#
#   start           from a fresh disk, and wait until it is up
#   install         the packages in dist/, over what is there
#   ssh [command]   a shell, or one command
#   stop
#
# Without options: x86_64, OpenWrt 25.12.7 and number 0. The number sets the ports
# on this PC, so that several can run at once: 0 to 99.
#
# The machine is on a network of its own. This PC can reach it, and it can reach
# nothing: no internet, and no real switch.
#
# Needs QEMU: qemu-system-x86, and for other architectures qemu-system-arm or
# qemu-system-mips. Images go into ~/openwrt-sdk/vm-images (or $OPENWRT_VMS).
set -eu

here=$(cd "$(dirname "$0")" && pwd)
repo=${here%/test/vm}
base=${OPENWRT_VMS:-$HOME/openwrt-sdk/vm-images}
. "$repo/openwrt/name"

usage() { sed -n '4,13s/^# \{0,1\}//p' "$0" >&2; exit 2; }
fail() { echo "$*" >&2; exit 1; }

[ $# -gt 0 ] || usage
command=$1
shift
arch=x86_64 release=25.12.7 number=0
while getopts a:r:n: o; do
	case $o in
		a) arch=$OPTARG ;;
		r) release=$OPTARG ;;
		n) number=$OPTARG ;;
		*) usage ;;
	esac
done
shift $((OPTIND - 1))
case $number in '' | *[!0-9]* | ???*) usage ;; esac

run=$base/run/$number
ssh_port=$((2200 + number)) switch_port=$((18000 + number)) web_port=$((18100 + number))

# remote runs a command in the machine, which has no password.
remote() {
	ssh -p "$ssh_port" -o StrictHostKeyChecking=no -o UserKnownHostsFile=/dev/null -o LogLevel=ERROR \
		-o ConnectTimeout=5 -o PreferredAuthentications=none,publickey root@127.0.0.1 "$@"
}

running() {
	[ -f "$run/pid" ] && kill -0 "$(cat "$run/pid")" 2>/dev/null
}

# image fetches a file of this release once, and checks it.
image() { # target, file
	[ -f "$base/$2" ] && return
	url=https://downloads.openwrt.org/releases/$release/targets/$1
	echo "fetching $2" >&2
	part=$base/$2.$$
	curl -sSf --retry 5 -o "$part" "$url/$2" || { rm -f "$part"; fail "there is no $2"; }
	sum=$(curl -sSf --retry 5 "$url/sha256sums" | awk -v f="*$2" '$2 == f { print $1 }')
	echo "$sum  $part" | sha256sum --status -c - || { rm -f "$part"; fail "$2 has the wrong checksum"; }
	mv "$part" "$base/$2"
}

start() {
	running && fail "number $number is running already"
	mkdir -p "$run"
	kernel='' target=armsr/armv8
	virtio="-drive file=$run/disk.img,format=raw,if=virtio -device virtio-net-pci,netdev=lan,romfile="
	ide="-drive file=$run/disk.img,format=raw,if=ide -device pcnet,netdev=lan,romfile="
	case $arch in
		x86_64)
			target=x86/64 disk=x86-64-generic-squashfs-combined
			qemu="qemu-system-x86_64 -M pc -cpu max -accel kvm -accel tcg -smp 2 $virtio" ;;
		aarch64_cortex-a53)
			disk=armsr-armv8-generic-ext4-rootfs kernel=armsr-armv8-generic-kernel.bin
			case $release in 2[12].*) target=armvirt/64 disk=armvirt-64-rootfs-ext4 kernel=armvirt-64-Image ;; esac
			qemu="qemu-system-aarch64 -M virt -cpu cortex-a53 -smp 2 $virtio" append='root=/dev/vda rootwait console=ttyAMA0' ;;
		arm_cortex-a7_neon-vfpv4)
			target=armsr/armv7 disk=armsr-armv7-generic-ext4-rootfs kernel=armsr-armv7-generic-kernel.bin
			qemu="qemu-system-arm -M virt -cpu cortex-a7 -smp 2 $virtio" append='root=/dev/vda rootwait console=ttyAMA0' ;;
		mips_24kc)
			target=malta/be disk=malta-be-rootfs-ext4 kernel=malta-be-vmlinux.elf
			qemu="qemu-system-mips -M malta -cpu 24Kc $ide" append='root=/dev/sda rootwait console=ttyS0' ;;
		mipsel_24kc)
			target=malta/le disk=malta-le-rootfs-ext4 kernel=malta-le-vmlinux.elf
			qemu="qemu-system-mipsel -M malta -cpu 24Kc $ide" append='root=/dev/sda rootwait console=ttyS0' ;;
		*) fail "no virtual machine for $arch" ;;
	esac
	command -v "${qemu%% *}" >/dev/null || fail "${qemu%% *} is missing: see the top of this script"
	image "$target" "openwrt-$release-$disk.img.gz"
	[ -z "$kernel" ] || image "$target" "openwrt-$release-$kernel"
	# gzip complains about what OpenWrt adds after the end.
	gzip -dcq "$base/openwrt-$release-$disk.img.gz" >"$run/disk.img" || [ $? = 2 ]
	echo "$arch $release" >"$run/what"
	forward=hostfwd=tcp:127.0.0.1
	# shellcheck disable=SC2086 # the settings are several words
	set -- $qemu -m 256 -display none -monitor none -serial "file:$run/console.log" -pidfile "$run/pid" -netdev \
		"user,id=lan,net=192.168.1.0/24,host=192.168.1.2,restrict=on,$forward:$ssh_port-192.168.1.1:22,$forward:$switch_port-192.168.1.1:8080,$forward:$web_port-192.168.1.1:80"
	[ -z "$kernel" ] || set -- "$@" -kernel "$base/openwrt-$release-$kernel" -append "$append"
	rm -f "$run/pid"
	setsid nohup "$@" >"$run/qemu.log" 2>&1 </dev/null &
	i=0
	until [ -f "$run/pid" ] && remote 'pidof uhttpd >/dev/null && ubus -t 1 wait_for network.interface.lan' >/dev/null 2>&1; do
		i=$((i + 1))
		if [ "$i" -gt 180 ] || { [ "$i" -gt 5 ] && ! running; }; then
			cat "$run/qemu.log" >&2
			fail "it did not start: see $run/console.log"
		fi
		sleep 1
	done
	cat <<EOF
OpenWrt $release for $arch is up, as number $number.
  Web interface:         http://127.0.0.1:$web_port  (user root, no password)
  For simulated switches: http://127.0.0.1:$switch_port/inform
EOF
}

install() {
	case $release in 25.*) type=apk from=25.12 ;; *) type=ipk from=22.03-24.10 ;; esac
	set -- "$repo/dist/$NAME-$VERSION-$RELEASE-openwrt-$from-$arch.$type" "$repo/dist/luci-app-$NAME-$VERSION-$RELEASE-openwrt-$from.$type"
	[ -f "$1" ] && [ -f "$2" ] || fail "not in dist/: run openwrt/build.sh $arch first"
	# Some images are for a sister of our architecture. The processor is ours.
	if [ $type = apk ]; then
		remote "grep -qx $arch /etc/apk/arch || echo $arch >>/etc/apk/arch"
		do='apk add --allow-untrusted --no-network'
	else
		remote ". /etc/openwrt_release; [ \$DISTRIB_ARCH = $arch ] || grep -q 'arch $arch ' /etc/opkg.conf ||
			printf 'arch all 1\narch noarch 1\narch %s 10\narch $arch 9\n' \$DISTRIB_ARCH >>/etc/opkg.conf"
		do='opkg install --force-reinstall'
	fi
	tar -C "$repo/dist" -cf - "${1##*/}" "${2##*/}" |
		remote "rm -rf /tmp/new && mkdir /tmp/new && cd /tmp/new && tar xf - && $do ./*.$type 2>&1 | grep -v 'opening from cache'; rm -r /tmp/new"
}

case $command in
	start) start ;;
	install | ssh | stop)
		running || fail "number $number is not running"
		read -r arch release <"$run/what"
		case $command in
			install) install ;;
			ssh) remote "$@" ;;
			stop) kill "$(cat "$run/pid")"; rm -f "$run/disk.img" "$run/pid" ;;
		esac ;;
	*) usage ;;
esac
