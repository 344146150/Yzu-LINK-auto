package main

import (
	"syscall"
	"unsafe"
)

var wlan = syscall.NewLazyDLL("wlanapi.dll")
var iphlp = syscall.NewLazyDLL("iphlpapi.dll")

// Query the Windows profile name only. Never read its key or export the profile.
func wifi(index int, reconnect string) (string, bool) {
	var luid uint64
	var guid syscall.GUID
	rc, _, _ := iphlp.NewProc("ConvertInterfaceIndexToLuid").Call(uintptr(index), uintptr(unsafe.Pointer(&luid)))
	if rc != 0 {
		return "", false
	}
	rc, _, _ = iphlp.NewProc("ConvertInterfaceLuidToGuid").Call(uintptr(unsafe.Pointer(&luid)), uintptr(unsafe.Pointer(&guid)))
	if rc != 0 || wlan.Load() != nil {
		return "", false
	}
	var version, size uint32
	var handle uintptr
	rc, _, _ = wlan.NewProc("WlanOpenHandle").Call(2, 0, uintptr(unsafe.Pointer(&version)), uintptr(unsafe.Pointer(&handle)))
	if rc != 0 {
		return "", false
	}
	defer wlan.NewProc("WlanCloseHandle").Call(handle, 0)
	var data unsafe.Pointer
	opcode := uintptr(7) // wlan_intf_opcode_current_connection
	if reconnect != "" {
		opcode = 6
	} // wlan_intf_opcode_interface_state
	rc, _, _ = wlan.NewProc("WlanQueryInterface").Call(handle, uintptr(unsafe.Pointer(&guid)), opcode, 0, uintptr(unsafe.Pointer(&size)), uintptr(unsafe.Pointer(&data)), 0)
	if rc != 0 || data == nil {
		return "", false
	}
	defer wlan.NewProc("WlanFreeMemory").Call(uintptr(data))
	if reconnect == "" {
		conn := (*struct {
			state, mode uint32
			profile     [256]uint16
		})(data)
		if uintptr(size) >= unsafe.Sizeof(*conn) && conn.state == 1 && conn.mode == 0 {
			return syscall.UTF16ToString(conn.profile[:]), true
		}
		return "", false
	}
	if size < 4 || *(*uint32)(data) != 4 || routeInfo().IP != "" {
		return "", false
	} // disconnected
	params := struct {
		mode        uint32
		profile     *uint16
		ssid, bssid uintptr
		bss, flags  uint32
	}{profile: ptr(reconnect), bss: 1}
	rc, _, _ = wlan.NewProc("WlanConnect").Call(handle, uintptr(unsafe.Pointer(&guid)), uintptr(unsafe.Pointer(&params)), 0)
	return "", rc == 0
}

func adapter(index int) (string, string) {
	r := syscall.MibIfRow{Index: uint32(index)}
	if index > 0 && syscall.GetIfEntry(&r) == nil {
		switch r.Type {
		case 6:
			return "有线", ""
		case 71:
			profile, _ := wifi(index, "")
			return "Wi-Fi", profile
		case 243, 244:
			return "移动数据", ""
		case 131, 23:
			return "隧道或拨号", ""
		}
	}
	return "其他网卡", ""
}
