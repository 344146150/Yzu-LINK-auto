package main

import (
	"bufio"
	"encoding/json"
	webview "github.com/jchv/go-webview2"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"

	"syscall"
	"time"
	"unsafe"
)

type credential struct {
	flags, kind     uint32
	target, comment *uint16
	written         syscall.Filetime
	size            uint32
	blob            *uint16
	persist, count  uint32
	attributes      uintptr
	alias, user     *uint16
}

var adv = syscall.NewLazyDLL("advapi32.dll")

func credentialTarget() *uint16 { return ptr("CampusLink/YZU/sso.yzu.edu.cn" + slotSuffix()) }

func vault(action string) string {
	targetName := credentialTarget()
	label := "账号 " + strconv.Itoa(state.Config.Slot+1)
	if action == "/forget" {
		if v, _, _ := user.NewProc("MessageBoxW").Call(0, uintptr(unsafe.Pointer(ptr("删除"+label+" 的扬大凭据？已登录的网页会话仍可能有效。"))), uintptr(unsafe.Pointer(ptr(title))), 0x10034); v != 6 {
			return "已取消"
		}
		ok, _, _ := adv.NewProc("CredDeleteW").Call(uintptr(unsafe.Pointer(targetName)), 1, 0)
		if ok == 0 {
			return "没有找到凭据或删除失败"
		}
		credentialsUpdated()
		return "已删除本机凭据"
	}
	type info struct {
		size         uint32
		parent       uintptr
		msg, caption *uint16
		banner       uintptr
	}
	i := info{msg: ptr("填写本人学号与密码。凭据会单独保存到当前 Windows 用户，开启内嵌认证后用于扬大 HTTPS 门户接口或统一身份认证。"), caption: ptr("CampusLink · 扬州大学 · " + label), parent: panelHandle()}
	i.size = uint32(unsafe.Sizeof(i))
	var id [514]uint16
	var pw [257]uint16
	defer clear(pw[:])
	v, _, _ := syscall.NewLazyDLL("credui.dll").NewProc("CredUIPromptForCredentialsW").Call(uintptr(unsafe.Pointer(&i)), uintptr(unsafe.Pointer(targetName)), 0, 0, uintptr(unsafe.Pointer(&id[0])), 513, uintptr(unsafe.Pointer(&pw[0])), 256, 0, 0x40082)
	if v == 1223 {
		return "已取消"
	}
	if v != 0 {
		return "Windows 凭据窗口打开失败"
	}
	n := 0
	for n < len(pw) && pw[n] != 0 {
		n++
	}
	if n == 0 || id[0] == 0 {
		return "账号与密码不能为空"
	}
	c := credential{kind: 1, target: targetName, size: uint32(n * 2), blob: &pw[0], persist: 2, user: &id[0]}
	ok, _, _ := adv.NewProc("CredWriteW").Call(uintptr(unsafe.Pointer(&c)), 0)
	runtime.KeepAlive(c)
	if ok == 0 {
		return "保存凭据失败"
	}
	credentialsUpdated()
	return accountSaved
}
func credentialsUpdated() {
	mu.Lock()
	defer mu.Unlock()
	os.Remove(guard())
	resetRetry()
}
func readCredential() (string, string) { return credentialData(false) }
func hasAccount() bool                 { id, _ := credentialData(true); return id != "" }
func credentialData(checkOnly bool) (string, string) {
	targetName := credentialTarget()
	var c *credential
	ok, _, _ := adv.NewProc("CredReadW").Call(uintptr(unsafe.Pointer(targetName)), 1, 0, uintptr(unsafe.Pointer(&c)))
	if ok == 0 || c == nil {
		return "", ""
	}
	defer adv.NewProc("CredFree").Call(uintptr(unsafe.Pointer(c)))
	if c.size < 2 || c.size > 512 || c.blob == nil || c.user == nil {
		return "", ""
	}
	b := unsafe.Slice(c.blob, c.size/2)
	defer clear(b)
	if checkOnly {
		if c.size%2 != 0 || *c.user == 0 || b[0] == 0 {
			return "", ""
		}
		return "present", ""
	}
	id := ""
	for j := 0; j < 513; j++ {
		if *(*uint16)(unsafe.Add(unsafe.Pointer(c.user), j*2)) == 0 {
			id = syscall.UTF16ToString(unsafe.Slice(c.user, j))
			break
		}
	}
	return id, syscall.UTF16ToString(b)
}
func loginScript() string {
	id, pw := readCredential()
	if id == "" || pw == "" || !arm() {
		return ""
	}
	return loginJS + "(" + js(id) + "," + js(pw) + ")"
}
func emit(k byte) { os.Stdout.Write([]byte{k}) }
func evalAuth(app webview.WebView, script string) {
	app.Eval("(" + script + ").then(k=>{if(k)document.title='CampusLink:'+k}).catch(()=>{document.title='CampusLink:e'})")
}
func authWindow() {
	in := bufio.NewReader(os.Stdin)
	line, e := in.ReadBytes('\n')
	var req authRequest
	if e != nil || json.Unmarshal(line, &req) != nil || !validCarrier(req.Carrier) || (req.Entry != landing && stage(req.Entry) == 0) {
		return
	}
	service := req.Carrier
	loadConfig()
	if configFile == "" || !state.Config.Embedded || state.Config.Carrier != service || req.Slot != state.Config.Slot {
		return
	}
	dir, e := os.UserCacheDir()
	if e != nil {
		return
	}
	mode := state.Config.Mode
	if req.Hidden && mode == "debug" {
		mode = "smart"
	}
	app := webview.NewWithOptions(webview.WebViewOptions{DataPath: filepath.Join(dir, "CampusLink", "YZUAuth"+slotSuffix()), WindowOptions: webview.WindowOptions{Hidden: mode != "debug", Title: "扬大认证 · 若未自动完成，请关闭并使用默认浏览器", Width: 1040, Height: 700, Center: true, IconId: 1}})
	if app == nil {
		emit('F')
		return
	}
	themeWindow(uintptr(app.Window()))
	webview.SetBackgroundColor(app, 0x10, 0x11, 0x15)
	tried, armed, sso := false, false, false
	once := strconv.FormatInt(time.Now().UnixNano(), 10)
	shown := false
	reveal := func() {
		if mode != "smart" || shown {
			return
		}
		shown = true
		user.NewProc("ShowWindow").Call(uintptr(app.Window()), 5)
		user.NewProc("UpdateWindow").Call(uintptr(app.Window()))
		emit('H')
	}
	if !webview.ProtectAuth(app, func(raw string) {
		step := stage(raw)
		sso = step == 1
		switch step {
		case 1:
			if !tried {
				emit('S')
				tried = true
				if s := loginScript(); s != "" {
					armed = true
					emit('L')
					app.SetTitle("扬大认证 · 等待登录表单就绪，最长 45 秒")
					evalAuth(app, s)
				} else {
					if _, err := os.Stat(guard()); err == nil {
						emit('G')
					} else {
						emit('C')
					}
					reveal()
					app.SetTitle("未配置凭据或上次未成功 · 请关闭后重新设置账号")
				}
			} else {
				emit('R')
				reveal()
			}
		case 2:
			if armed {
				os.Remove(guard())
				armed = false
			}
			emit('V')
			app.SetTitle("扬大认证 · 正在查找上网服务和连接按钮，最长等待 45 秒")
			script := strings.Replace(carrierJS(service), "const once=''", "const once="+js(once), 1)
			if portalQuery(raw, routeInfo().IP) != "" {
				script = strings.Replace(script, "const useSession=false", "const useSession=true", 1)
			}
			evalAuth(app, script)
		}
	}) {
		emit('F')
		return
	}
	// Accept only the pre-submit statuses while the trusted SSO document is active.
	var last byte
	stopped := make(chan struct{})
	defer close(stopped)
	go func() {
		tick := time.NewTicker(500 * time.Millisecond)
		defer tick.Stop()
		for {
			select {
			case <-stopped:
				return
			case <-tick.C:
				app.Dispatch(func() {
					code := webview.AuthStatus(app)
					if code == last || !strings.ContainsRune("Ybey"+formStops+serviceStops, rune(code)) {
						return
					}
					last = code
					emit(code)
					app.SetTitle("扬大认证 · " + messages[code])
					if armed && sso && strings.ContainsRune("tulrd", rune(code)) {
						os.Remove(guard())
						armed = false
					}
					if code != 'Y' && code != 'b' && code != 'y' {
						reveal()
					}
				})
			}
		}
	}()
	emit('W')
	go func() { in.ReadByte(); os.Exit(0) }()
	time.AfterFunc(authLifetime, func() { os.Exit(0) })
	app.Navigate(req.Entry)
	app.Run()
}
