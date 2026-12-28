package main

import (
	"encoding/binary"
	"errors"
	"fmt"
	"net"
	"syscall"
	"time"
	"unsafe"
)

// From linux/if_packet.h; the syscall package lacks some of these.
const (
	solPacket        = 263
	packetStatistics = 6
	packetAuxdata    = 8
	statusVLANValid  = 0x10
	auxdataLen       = 20
	soRcvbufForce    = 33
	pktOutgoing      = 4
)

func htons(v uint16) uint16 {
	var b [2]byte
	binary.BigEndian.PutUint16(b[:], v)
	return binary.NativeEndian.Uint16(b[:])
}

// port is a raw socket on one network port.
type port struct {
	fd    int
	iface *net.Interface
}

func openPort(name string, listen bool) (*port, error) {
	iface, err := net.InterfaceByName(name)
	if err != nil {
		return nil, fmt.Errorf("port %q: %w", name, err)
	}
	if len(iface.HardwareAddr) != 6 {
		return nil, fmt.Errorf("%s is not an Ethernet port", name)
	}
	if iface.Flags&net.FlagUp == 0 {
		return nil, fmt.Errorf("%s is switched off in the router: ip link set %s up", name, name)
	}
	// Protocol 0 receives nothing until bind, so no frames from other ports
	// get in first.
	fd, err := syscall.Socket(syscall.AF_PACKET, syscall.SOCK_RAW|syscall.SOCK_CLOEXEC, 0)
	if err != nil {
		return nil, fmt.Errorf("raw socket (needs root): %w", err)
	}
	p := &port{fd, iface}
	addr := &syscall.SockaddrLinklayer{Ifindex: iface.Index}
	if listen {
		// ETH_P_ALL, not our own type: on a bridged port such as lan, the
		// bridge takes the frame before single-type sockets see it.
		addr.Protocol = htons(syscall.ETH_P_ALL)
		// The kernel moves the VLAN tag out of the frame; this asks for it back.
		err = syscall.SetsockoptInt(fd, solPacket, packetAuxdata, 1)
		if err == nil {
			err = syscall.SetsockoptTimeval(fd, syscall.SOL_SOCKET, syscall.SO_RCVTIMEO, &syscall.Timeval{Usec: 100_000})
		}
		// Best effort: drops are reported anyway.
		syscall.SetsockoptInt(fd, syscall.SOL_SOCKET, soRcvbufForce, 2<<20)
	}
	if err == nil {
		err = syscall.Bind(fd, addr)
	}
	if err != nil {
		p.close()
		return nil, fmt.Errorf("opening %s: %w", name, err)
	}
	return p, nil
}

func (p *port) close() { syscall.Close(p.fd) }

func (p *port) hasLink() bool { return p.iface.Flags&net.FlagRunning != 0 }

func (p *port) send(frame []byte) error {
	to := &syscall.SockaddrLinklayer{Ifindex: p.iface.Index, Halen: 6}
	copy(to.Addr[:], frame[:6])
	for try := 0; ; try++ {
		err := syscall.Sendto(p.fd, frame, 0, to)
		if try < 100 && (errors.Is(err, syscall.ENOBUFS) || errors.Is(err, syscall.EINTR)) {
			time.Sleep(time.Millisecond) // the port's queue is full
			continue
		}
		return err
	}
}

// receive returns the next frame that came in, or ok=false after 0.1 s of quiet.
func (p *port) receive(buf []byte) (r received, ok bool, err error) {
	oob := make([]byte, 128)
	n, oobn, _, from, err := syscall.Recvmsg(p.fd, buf, oob, 0)
	if errors.Is(err, syscall.EAGAIN) || errors.Is(err, syscall.EINTR) {
		return r, false, nil
	}
	if err != nil {
		return r, false, err
	}
	if ll, isLL := from.(*syscall.SockaddrLinklayer); isLL && ll.Pkttype == pktOutgoing {
		return r, false, nil // our own transmissions are looped back to us
	}
	msgs, err := syscall.ParseSocketControlMessage(oob[:oobn])
	if err != nil {
		return r, false, err
	}
	tag := untagged
	for _, m := range msgs {
		// struct tpacket_auxdata: status is first, vlan_tci is at 16.
		if m.Header.Level == solPacket && m.Header.Type == packetAuxdata && len(m.Data) >= auxdataLen &&
			binary.NativeEndian.Uint32(m.Data)&statusVLANValid != 0 {
			tag = int(binary.NativeEndian.Uint16(m.Data[16:]) & 0xfff)
		}
	}
	r, ok = parse(buf[:n], tag)
	return r, ok, nil
}

// drops is how many frames this program was too slow to read.
func (p *port) drops() (uint32, error) {
	var st struct{ packets, drops uint32 }
	size := uint32(unsafe.Sizeof(st))
	_, _, e := syscall.Syscall6(syscall.SYS_GETSOCKOPT, uintptr(p.fd), solPacket, packetStatistics,
		uintptr(unsafe.Pointer(&st)), uintptr(unsafe.Pointer(&size)), 0)
	if e != 0 {
		return 0, e
	}
	return st.drops, nil
}
