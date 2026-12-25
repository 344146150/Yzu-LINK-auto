package main

import (
	"syscall"
	"testing"
	"unsafe"
)

func TestNativeCounters(t *testing.T) {
	var r interfaceRow
	if unsafe.Sizeof(r) != 1360 || unsafe.Offsetof(r.In) != 1208 || unsafe.Offsetof(r.Out) != 1280 {
		t.Fatal("MIB_IF_ROW2 layout")
	}
	p := routeInfo()
	if p.Index == 0 {
		return
	}
	d, u, ok := octets(p.Index)
	before := syscall.MibIfRow{Index: uint32(p.Index)}
	if !ok || syscall.GetIfEntry(&before) != nil {
		t.Fatal("cannot read interface")
	}
	d2, u2, _ := octets(p.Index)
	if uint64(before.InOctets-uint32(d)) > d2-d+65536 || uint64(before.OutOctets-uint32(u)) > u2-u+65536 {
		t.Fatal("counter offset mismatch")
	}
}
func TestFloatPositionAndText(t *testing.T) {
	area := rect{-1920, 0, 0, 1040}
	x, y := snap(area, -1918, 1190, 300, 38)
	if x != -1920 || y != 1002 {
		t.Fatal(x, y)
	}
	if speedText(1048576) != "1.0 MB/s" || speedText(2048) != "2.0 KB/s" {
		t.Fatal("speed scale")
	}
}
