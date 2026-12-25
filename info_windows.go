package main

import (
	"strings"
	"syscall"
	"unsafe"
)

func gateway(index int) string {
	var n uint32
	syscall.GetAdaptersInfo(nil, &n)
	if n == 0 {
		return ""
	}
	buf := make([]byte, n)
	p := (*syscall.IpAdapterInfo)(unsafe.Pointer(&buf[0]))
	if syscall.GetAdaptersInfo(p, &n) != nil {
		return ""
	}
	for ; p != nil; p = p.Next {
		if int(p.Index) == index {
			g := strings.TrimRight(string(p.GatewayList.IpAddress.String[:]), "\x00")
			if g != "0.0.0.0" {
				return g
			}
		}
	}
	return ""
}

// MIB_IF_ROW2 on Windows x64. Use the 64-bit counters even on fast adapters.
type interfaceRow struct {
	Luid                 uint64
	Index                uint32
	Guid                 syscall.GUID
	Names                [514]uint16
	PhysicalLength       uint32
	Addresses            [64]byte
	Properties           [8]uint32
	Flags                byte
	Status               [3]uint32
	Network              syscall.GUID
	Connection           uint32
	TxSpeed, RxSpeed, In uint64
	_                    [8]uint64
	Out                  uint64
	_                    [9]uint64
}

var getRow = iphlp.NewProc("GetIfEntry2")

func octets(index int) (uint64, uint64, bool) {
	if index <= 0 {
		return 0, 0, false
	}
	r := interfaceRow{Index: uint32(index)}
	code, _, _ := getRow.Call(uintptr(unsafe.Pointer(&r)))
	return r.In, r.Out, code == 0
}

// Same IPv4 destination as routeInfo. ICMP can be filtered independently of HTTP.
func echo() int {
	h, _, _ := iphlp.NewProc("IcmpCreateFile").Call()
	if h == ^uintptr(0) || h == 0 {
		return -2
	}
	defer iphlp.NewProc("IcmpCloseHandle").Call(h)
	var reply [32]uint32
	var data uint32
	n, _, err := iphlp.NewProc("IcmpSendEcho").Call(h, 0x050505df, uintptr(unsafe.Pointer(&data)), 4, 0, uintptr(unsafe.Pointer(&reply)), unsafe.Sizeof(reply), 1500)
	if n == 0 && err == syscall.ERROR_ACCESS_DENIED {
		return -2
	}
	if n == 0 || reply[1] != 0 {
		return -1
	}
	return int(reply[2])
}
