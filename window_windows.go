package main

import (
	webview "github.com/jchv/go-webview2"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"unsafe"
)

const title = "CampusLink · 校园网助手"

var viewMu sync.Mutex
var panelProcess *os.Process
var dwm = syscall.NewLazyDLL("dwmapi.dll")
var uxtheme = syscall.NewLazyDLL("uxtheme.dll")

// themeWindow makes the native frame follow the dark panel instead of showing
// the default white title bar. Windows 11 also accepts an explicit caption,
// text and border color; Windows 10 at least switches to the dark frame.
func themeWindow(h uintptr) {
	if h == 0 {
		return
	}
	if p := uxtheme.NewProc("SetWindowTheme"); p.Find() == nil {
		p.Call(h, uintptr(unsafe.Pointer(ptr("DarkMode_Explorer"))), 0)
	}
	p := dwm.NewProc("DwmSetWindowAttribute")
	if p.Find() != nil {
		return
	}
	dark := int32(1)
	if r, _, _ := p.Call(h, 20, uintptr(unsafe.Pointer(&dark)), 4); int32(r) != 0 { // DWMWA_USE_IMMERSIVE_DARK_MODE
		p.Call(h, 19, uintptr(unsafe.Pointer(&dark)), 4) // pre-20H1 attribute
	}
	caption := uint32(0x00151110) // #101115
	p.Call(h, 35, uintptr(unsafe.Pointer(&caption)), 4)
	text := uint32(0x00f5f3f2) // #f2f3f5
	p.Call(h, 36, uintptr(unsafe.Pointer(&text)), 4)
	border := uint32(0x00312c2a) // #2a2c31
	p.Call(h, 34, uintptr(unsafe.Pointer(&border)), 4)
}

func alert(s string) {
	user.NewProc("MessageBoxW").Call(0, uintptr(unsafe.Pointer(ptr(s))), uintptr(unsafe.Pointer(ptr(title))), 0x30)
}

// webviewDataPath permits an explicit profile directory for support cases where
// the default %LOCALAPPDATA% profile cannot be created. The first profile keeps
// the override; later retries still use fresh folders under %LOCALAPPDATA%.
func webviewDataPath(cache, name string) string {
	if name == "WebView" {
		if v := strings.TrimSpace(os.Getenv("CAMPUSLINK_WEBVIEW_DIR")); v != "" {
			return v
		}
	}
	return filepath.Join(cache, "CampusLink", name)
}
func childWindow() {
	// The WebView2 package initializes COM on the main thread. Keep all UI on that thread.
	dir, err := os.UserCacheDir()
	if err != nil {
		os.Exit(3)
	}
	var area [4]int32
	user.NewProc("SystemParametersInfoW").Call(48, 0, uintptr(unsafe.Pointer(&area)), 0)
	width, height := int(area[2]-area[0]), int(area[3]-area[1])
	if width < 300 || height < 300 {
		width, height = 1024, 720
	}
	dpi := uintptr(96)
	if p := user.NewProc("GetDpiForSystem"); p.Find() == nil {
		if x, _, _ := p.Call(); x > 0 {
			dpi = x
		}
	}
	px := func(n int) int { return int(dpi) * n / 96 }
	w, h := min(px(1120), width*96/100), min(px(940), height*96/100)
	var app webview.WebView
	// A locked or damaged profile must not end the session: retry with a fresh
	// profile folder before reporting failure to the tray process.
	for _, name := range []string{"WebView", "WebView2", "WebView3"} {
		app = webview.NewWithOptions(webview.WebViewOptions{AutoFocus: true, DataPath: webviewDataPath(dir, name), WindowOptions: webview.WindowOptions{Title: title, Width: uint(w), Height: uint(h), IconId: 1, Center: true}})
		if app != nil {
			break
		}
	}
	if app == nil {
		os.Exit(2)
	}
	themeWindow(uintptr(app.Window()))
	webview.SetBackgroundColor(app, 0x10, 0x11, 0x15)
	app.SetSize(min(w, px(410)), min(h, px(460)), webview.HintMin)
	user.NewProc("SetWindowPos").Call(uintptr(app.Window()), 0, uintptr(int(area[0])+(width-w)/2), uintptr(int(area[1])+(height-h)/2), uintptr(w), uintptr(h), 4)
	app.Navigate(base)
	app.Run()
}
func panelHandle() uintptr {
	if panelProcess == nil {
		return 0
	}
	h, _, _ := user.NewProc("FindWindowW").Call(uintptr(unsafe.Pointer(ptr("webview"))), uintptr(unsafe.Pointer(ptr(title))))
	var pid uint32
	user.NewProc("GetWindowThreadProcessId").Call(h, uintptr(unsafe.Pointer(&pid)))
	if int(pid) != panelProcess.Pid {
		return 0
	}
	return h
}
func closeView() {
	viewMu.Lock()
	defer viewMu.Unlock()
	if h := panelHandle(); h != 0 {
		user.NewProc("PostMessageW").Call(h, 16, 0, 0)
	}
}
func showPanel() {
	viewMu.Lock()
	if panelProcess != nil {
		h := panelHandle()
		viewMu.Unlock()
		if h != 0 {
			if minimized, _, _ := user.NewProc("IsIconic").Call(h); minimized != 0 {
				user.NewProc("ShowWindowAsync").Call(h, 9)
			}
			user.NewProc("SetForegroundWindow").Call(h)
		}
		return
	}
	exe, e := os.Executable()
	if e == nil {
		cmd := exec.Command(exe, "--window")
		cmd.Dir = filepath.Dir(exe)
		e = cmd.Start()
		if e == nil {
			panelProcess = cmd.Process
			viewMu.Unlock()
			e = cmd.Wait()
			viewMu.Lock()
			panelProcess = nil
		}
	}
	viewMu.Unlock()
	if e != nil {
		if launch(base) != nil {
			alert("窗口未能启动。请检查 WebView2 或用浏览器打开 " + base)
			return
		}
		dir, _ := os.UserCacheDir()
		alert("界面窗口启动失败，已改用默认浏览器打开。\n\n请安装或修复 Microsoft Edge WebView2 Runtime；如果仍然失败，请退出程序后删除此目录再试：\n" + filepath.Join(dir, "CampusLink"))
	}
}
func allowForeground() {
	user.NewProc("AllowSetForegroundWindow").Call(uintptr(0xffffffff))
}
func secureDLLs() {
	// Exclude the download directory when the runtime resolves DLL names.
	k := syscall.NewLazyDLL("kernel32.dll")
	if p := k.NewProc("SetDefaultDllDirectories"); p.Find() == nil {
		p.Call(0x800)
	}
}
