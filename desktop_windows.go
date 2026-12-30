package main

import (
	"bytes"
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"unsafe"
)

//go:embed usage_windows.ps1
var usageScript string

func appUsage(ctx context.Context) []byte {
	path := filepath.Join(os.Getenv("SystemRoot"), "System32", "WindowsPowerShell", "v1.0", "powershell.exe")
	cmd := exec.CommandContext(ctx, path, "-NoLogo", "-NoProfile", "-NonInteractive", "-Command", usageScript)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	b, err := cmd.Output()
	b = bytes.TrimPrefix(b, []byte{0xef, 0xbb, 0xbf})
	if err != nil || !json.Valid(b) {
		return nil
	}
	return b
}

var user = syscall.NewLazyDLL("user32.dll")
var shell = syscall.NewLazyDLL("shell32.dll")

func ptr(s string) *uint16 { p, _ := syscall.UTF16PtrFromString(s); return p }
func launch(s string) error {
	r, _, _ := shell.NewProc("ShellExecuteW").Call(0, 0, uintptr(unsafe.Pointer(ptr(s))), 0, 0, 1)
	if r <= 32 {
		return errors.New("browser")
	}
	return nil
}

const runKey = `Software\Microsoft\Windows\CurrentVersion\Run`

func reg(args ...string) *exec.Cmd {
	c := exec.Command(filepath.Join(os.Getenv("SystemRoot"), "System32", "reg.exe"), args...)
	c.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	return c
}
func startupCommand(exe string) string { return `"` + exe + `" --background` }

func readStartup(path string) (string, error) {
	var k syscall.Handle
	err := syscall.RegOpenKeyEx(syscall.HKEY_CURRENT_USER, ptr(path), 0, syscall.KEY_QUERY_VALUE, &k)
	if errors.Is(err, syscall.ERROR_FILE_NOT_FOUND) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	defer syscall.RegCloseKey(k)
	var buf [32768]uint16
	var kind uint32
	size := uint32(unsafe.Sizeof(buf))
	err = syscall.RegQueryValueEx(k, ptr("CampusLink"), nil, &kind, (*byte)(unsafe.Pointer(&buf[0])), &size)
	if errors.Is(err, syscall.ERROR_FILE_NOT_FOUND) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	if kind != syscall.REG_SZ {
		return "", errors.New("unexpected startup value")
	}
	return syscall.UTF16ToString(buf[:size/2]), nil
}

func startEnabled() bool {
	exe, err := os.Executable()
	cmd, e := readStartup(runKey)
	return err == nil && e == nil && strings.EqualFold(cmd, startupCommand(exe))
}

func autostart(enabled bool) error {
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	return writeStartup(runKey, exe, enabled)
}

func writeStartup(path, exe string, enabled bool) error {
	key := `HKCU\` + path
	want := ""
	if enabled {
		want = startupCommand(exe)
		if err := reg("add", key, "/v", "CampusLink", "/t", "REG_SZ", "/d", want, "/f").Run(); err != nil {
			return err
		}
	} else if err := reg("delete", key, "/v", "CampusLink", "/f").Run(); err != nil {
		if got, e := readStartup(path); e != nil || got != "" {
			return err
		}
	}
	got, err := readStartup(path)
	if err != nil {
		return err
	}
	if got != want {
		return errors.New("startup verification failed")
	}
	return nil
}

type wc struct {
	style                      uint32
	proc                       uintptr
	cls, win                   int32
	instance, icon, cursor, bg uintptr
	menu, name                 *uint16
}
type notify struct {
	size           uint32
	hwnd           uintptr
	id, flags, msg uint32
	icon           uintptr
	tip            [128]uint16
	state, mask    uint32
	info           [256]uint16
	version        uint32
	heading        [64]uint16
	level          uint32
	rest           [24]byte
}

var note notify

func notifyCall(op uintptr) uintptr {
	r, _, _ := shell.NewProc("Shell_NotifyIconW").Call(op, uintptr(unsafe.Pointer(&note)))
	return r
}

func notifyStatus(up bool, fault string) {
	n := note
	n.flags = 16
	n.level = 2
	msg := "外网连接中断 · " + fault
	if up {
		n.level = 1
		msg = "网络已恢复，两个检测点均正常。"
	}
	copy(n.info[:], syscall.StringToUTF16(msg))
	copy(n.heading[:], syscall.StringToUTF16("CampusLink · 网络状态"))
	shell.NewProc("Shell_NotifyIconW").Call(1, uintptr(unsafe.Pointer(&n)))
}

var taskbar uintptr

func wnd(h, m, w, l uintptr) uintptr {
	// WM_POWERBROADCAST: automatic resume and user-initiated resume.
	if m == 0x11 || m == 0x218 && w == 4 {
		usage.save()
		return 1
	}
	if m == 0x218 && (w == 0x12 || w == 7) {
		select {
		case wake <- struct{}{}:
		default:
		}
		return 1
	}
	if m == taskbar && taskbar != 0 {
		notifyCall(0)
		return 0
	}
	if m == floatMessage {
		toggleFloat()
		return 0
	}
	if m == 0x8001 {
		if l == 0x202 {
			go showPanel()
		}
		if l == 0x205 {
			menu, _, _ := user.NewProc("CreatePopupMenu").Call()
			defer user.NewProc("DestroyMenu").Call(menu)
			mu.Lock()
			pause := "暂停监测"
			if state.Paused {
				pause = "恢复监测"
			}
			floatLabel := "显示网速悬浮窗"
			if state.Floating {
				floatLabel = "隐藏网速悬浮窗"
			}
			mu.Unlock()
			for i, label := range strings.Split("打开面板|立即检测|"+pause+"|"+floatLabel+"|退出程序", "|") {
				user.NewProc("AppendMenuW").Call(menu, 0, uintptr(i+1), uintptr(unsafe.Pointer(ptr(label))))
			}
			var pos [2]int32
			user.NewProc("GetCursorPos").Call(uintptr(unsafe.Pointer(&pos)))
			user.NewProc("SetForegroundWindow").Call(h)
			id, _, _ := user.NewProc("TrackPopupMenu").Call(menu, 0x102, uintptr(pos[0]), uintptr(pos[1]), 0, h, 0)
			switch id {
			case 1:
				go showPanel()
			case 2:
				go run(true)
			case 3:
				mu.Lock()
				togglePause()
				mu.Unlock()
			case 4:
				toggleFloat()
			case 5:
				shutdown()
			}
		}
		return 0
	}
	r, _, _ := user.NewProc("DefWindowProcW").Call(h, m, w, l)
	return r
}
func shutdown() {
	usage.save()
	closeView()
	if note.hwnd != 0 {
		notifyCall(2)
	}
	os.Exit(0)
}
func tray() {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	inst, _, _ := syscall.NewLazyDLL("kernel32.dll").NewProc("GetModuleHandleW").Call(0)
	taskbar, _, _ = user.NewProc("RegisterWindowMessageW").Call(uintptr(unsafe.Pointer(ptr("TaskbarCreated"))))
	c := wc{proc: syscall.NewCallback(wnd), name: ptr("CampusLinkTray"), instance: inst}
	a, _, _ := user.NewProc("RegisterClassW").Call(uintptr(unsafe.Pointer(&c)))
	if a == 0 {
		return
	}
	h, _, _ := user.NewProc("CreateWindowExW").Call(0, a, 0, 0, 0, 0, 0, 0, 0, 0, inst, 0)
	if h == 0 {
		return
	}
	icon, _, _ := user.NewProc("LoadIconW").Call(inst, 1)
	note = notify{size: uint32(unsafe.Sizeof(note)), hwnd: h, id: 1, flags: 7, msg: 0x8001, icon: icon}
	copy(note.tip[:], syscall.StringToUTF16("CampusLink · 校园网助手"))
	ok := notifyCall(0)
	mu.Lock()
	state.Tray = ok != 0
	mu.Unlock()
	usage.Lock()
	options = usage.Overlay
	usage.Unlock()
	if options.Enabled {
		options.Enabled = false
		toggleFloat()
	}
	var msg [64]byte
	for {
		v, _, _ := user.NewProc("GetMessageW").Call(uintptr(unsafe.Pointer(&msg)), 0, 0, 0)
		if int32(v) <= 0 {
			break
		}
		user.NewProc("DispatchMessageW").Call(uintptr(unsafe.Pointer(&msg)))
	}
}
