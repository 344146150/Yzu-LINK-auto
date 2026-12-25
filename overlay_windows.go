package main

import (
	"fmt"
	"syscall"
	"unsafe"
)

// This popup shares the tray's message thread. It never hosts a browser.
var gdi = syscall.NewLazyDLL("gdi32.dll")
var floating uintptr
var options overlayPrefs

type rect struct{ Left, Top, Right, Bottom int32 }

const floatMessage = 0x8002

func requestFloat() bool {
	if !state.Tray {
		return false
	}
	ok, _, _ := user.NewProc("PostMessageW").Call(note.hwnd, floatMessage, 0, 0)
	return ok != 0
}

func drawFloat(h uintptr) {
	var ps [12]uintptr
	dc, _, _ := user.NewProc("BeginPaint").Call(h, uintptr(unsafe.Pointer(&ps)))
	defer user.NewProc("EndPaint").Call(h, uintptr(unsafe.Pointer(&ps)))
	var r rect
	user.NewProc("GetClientRect").Call(h, uintptr(unsafe.Pointer(&r)))
	brush, _, _ := gdi.NewProc("CreateSolidBrush").Call(0x201c1b)
	user.NewProc("FillRect").Call(dc, uintptr(unsafe.Pointer(&r)), brush)
	gdi.NewProc("DeleteObject").Call(brush)
	font, _, _ := gdi.NewProc("CreateFontW").Call(uintptr(-r.Bottom*2/5), 0, 0, 0, 600, 0, 0, 0, 1, 0, 0, 5, 0, uintptr(unsafe.Pointer(ptr("Segoe UI"))))
	old, _, _ := gdi.NewProc("SelectObject").Call(dc, font)
	gdi.NewProc("SetBkMode").Call(dc, 1)
	draw := func(x, w int32, s string, c uintptr) {
		box := rect{x * r.Right / 320, 0, (x + w) * r.Right / 320, r.Bottom}
		gdi.NewProc("SetTextColor").Call(dc, c)
		user.NewProc("DrawTextW").Call(dc, uintptr(unsafe.Pointer(ptr(s))), ^uintptr(0), uintptr(unsafe.Pointer(&box)), 0x25)
	}
	mu.Lock()
	status, paused := state.Status, state.Paused
	mu.Unlock()
	usage.Lock()
	cur, q := usage.speed, usage.quality()
	usage.Unlock()
	dot, latency := uintptr(0x4063ff), "Offline"
	if status == online {
		dot, latency = 0xacdc55, "— ms"
		if q.Last >= 0 {
			latency = fmt.Sprintf("%d ms", q.Last)
		}
	}
	if paused {
		dot, latency = 0xa7a7a7, "Paused"
	}
	down, up := "—", "—"
	if cur.OK {
		down, up = speedText(cur.Down), speedText(cur.Up)
	}
	draw(6, 18, "●", dot)
	draw(24, 104, "↓ "+down, 0xe1ef82)
	draw(130, 104, "↑ "+up, 0x79b1ff)
	draw(235, 80, latency, 0xf3f1fc)
	gdi.NewProc("SelectObject").Call(dc, old)
	gdi.NewProc("DeleteObject").Call(font)
}
func snap(a rect, x, y, w, h int32) (int32, int32) {
	edge := func(v, minV, maxV int32) int32 {
		if v <= minV+12 {
			return minV
		}
		if v >= maxV-12 {
			return maxV
		}
		return v
	}
	return edge(x, a.Left, a.Right-w), edge(y, a.Top, a.Bottom-h)
}
func monitorRect(h uintptr) (rect, rect) {
	m, _, _ := user.NewProc("MonitorFromWindow").Call(h, 2)
	var info struct {
		size       uint32
		full, work rect
		flags      uint32
	}
	info.size = uint32(unsafe.Sizeof(info))
	user.NewProc("GetMonitorInfoW").Call(m, uintptr(unsafe.Pointer(&info)))
	return info.full, info.work
}
func placeFloat(h uintptr) {
	var r rect
	user.NewProc("GetWindowRect").Call(h, uintptr(unsafe.Pointer(&r)))
	_, area := monitorRect(h)
	w, height := r.Right-r.Left, r.Bottom-r.Top
	x, y := r.Left, r.Top
	if !options.Placed {
		x = area.Right - w - 20
		y = area.Top + 24
	}
	options.X, options.Y = snap(area, x, y, w, height)
	options.Placed = true
	user.NewProc("SetWindowPos").Call(h, ^uintptr(0), uintptr(options.X), uintptr(options.Y), 0, 0, 0x11)
}
func covered(h uintptr) bool {
	f, _, _ := user.NewProc("GetForegroundWindow").Call()
	shellWnd, _, _ := user.NewProc("GetShellWindow").Call()
	if f == 0 || f == h || f == shellWnd {
		return false
	}
	var r rect
	user.NewProc("GetWindowRect").Call(f, uintptr(unsafe.Pointer(&r)))
	full, _ := monitorRect(h)
	return r == full
}
func updateFloat() {
	h := floating
	if h == 0 {
		return
	}
	if !options.Enabled || covered(h) {
		user.NewProc("ShowWindow").Call(h, 0)
		return
	}
	user.NewProc("ShowWindow").Call(h, 4)
	user.NewProc("InvalidateRect").Call(h, 0, 0)
}
func saveFloat() {
	usage.Lock()
	usage.Overlay = options
	usage.Unlock()
	usage.save()
}
func toggleFloat() {
	if floating == 0 {
		inst, _, _ := syscall.NewLazyDLL("kernel32.dll").NewProc("GetModuleHandleW").Call(0)
		c := wc{style: 8, proc: syscall.NewCallback(floatProc), name: ptr("CampusLinkSpeed"), instance: inst}
		c.cursor, _, _ = user.NewProc("LoadCursorW").Call(0, 32512)
		user.NewProc("RegisterClassW").Call(uintptr(unsafe.Pointer(&c)))
		dpi := uintptr(96)
		if p := user.NewProc("GetDpiForSystem"); p.Find() == nil {
			dpi, _, _ = p.Call()
		}
		w, height := 320*dpi/96, 38*dpi/96
		floating, _, _ = user.NewProc("CreateWindowExW").Call(0x08080088, uintptr(unsafe.Pointer(c.name)), uintptr(unsafe.Pointer(ptr("CampusLink Speed"))), 0x80000000, uintptr(options.X), uintptr(options.Y), w, height, 0, 0, inst, 0)
		if floating == 0 {
			return
		}
		region, _, _ := gdi.NewProc("CreateRoundRectRgn").Call(0, 0, w+1, height+1, height, height)
		user.NewProc("SetWindowRgn").Call(floating, region, 1)
		placeFloat(floating)
	}
	options.Enabled = !options.Enabled
	if options.Alpha < 120 {
		options.Alpha = 240
	}
	if options.Enabled {
		user.NewProc("SetLayeredWindowAttributes").Call(floating, 0, uintptr(options.Alpha), 2)
		user.NewProc("SetTimer").Call(floating, 1, 1000, 0)
	} else {
		user.NewProc("KillTimer").Call(floating, 1)
	}
	mu.Lock()
	state.Floating = options.Enabled
	mu.Unlock()
	updateFloat()
	saveFloat()
}
func floatProc(h, m, w, l uintptr) uintptr {
	switch m {
	case 0xf:
		drawFloat(h)
	case 0x14:
		return 1
	case 0x84:
		return 2 // caption hit-test lets Windows drag the popup
	case 0xa3:
		go showPanel()
	case 0x232, 0x7e:
		placeFloat(h)
		saveFloat()
	case 0x113:
		updateFloat()
	case 0x10:
		toggleFloat()
	case 0xa5, 0x205:
		menu, _, _ := user.NewProc("CreatePopupMenu").Call()
		defer user.NewProc("DestroyMenu").Call(menu)
		for i, label := range []string{"打开主面板", "不透明度  70%", "不透明度  85%", "不透明度  100%", "隐藏悬浮窗"} {
			user.NewProc("AppendMenuW").Call(menu, 0, uintptr(i+1), uintptr(unsafe.Pointer(ptr(label))))
		}
		var pos [2]int32
		user.NewProc("GetCursorPos").Call(uintptr(unsafe.Pointer(&pos)))
		user.NewProc("SetForegroundWindow").Call(h)
		id, _, _ := user.NewProc("TrackPopupMenu").Call(menu, 0x102, uintptr(pos[0]), uintptr(pos[1]), 0, h, 0)
		switch id {
		case 1:
			go showPanel()
		case 2, 3, 4:
			options.Alpha = []byte{179, 217, 255}[id-2]
			user.NewProc("SetLayeredWindowAttributes").Call(h, 0, uintptr(options.Alpha), 2)
			saveFloat()
		case 5:
			toggleFloat()
		}
	default:
		r, _, _ := user.NewProc("DefWindowProcW").Call(h, m, w, l)
		return r
	}
	return 0
}
