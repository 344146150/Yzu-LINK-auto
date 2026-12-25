package main

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"runtime"
	"strings"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	webview "github.com/jchv/go-webview2"
)

// The fixtures are served on loopback. No real school request or Windows credential is used.
func TestWebViewRecording(t *testing.T) {
	if os.Getenv("CL_WEBVIEW") != "1" {
		t.Skip("set CL_WEBVIEW=1 to test the installed WebView2 Runtime")
	}
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	ole := syscall.NewLazyDLL("ole32.dll")
	hr, _, _ := ole.NewProc("CoInitializeEx").Call(0, 2)
	if hr > 1 {
		t.Fatalf("COM %x", hr)
	}
	defer ole.NewProc("CoUninitialize").Call()
	var sessions atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Content-Security-Policy", "default-src 'none'; script-src 'unsafe-inline'; connect-src 'self'; form-action 'none'")
		switch r.URL.Path {
		case "/sign":
			fmt.Fprint(w, `<title>统一身份认证平台</title><h1>统一身份认证</h1><template id="login"><form method="post" action="https://sso.yzu.edu.cn/login"><input type=text id=account placeholder="请输入学工号"><input type=password id=pw placeholder="首次登录前请先进行账号激活"><button type="submit" onclick="event.preventDefault();if(account.value==='student' && pw.value==='dummy')location.href='/select'"><span>登 录</span></button></form></template><script>setTimeout(()=>document.body.append(login.content.cloneNode(true)),20800)</script>`)
		case "/select":
			fmt.Fprint(w, `<title>Campus Network</title><header>校园网 Campus Network</header><div hidden><input type=password></div><p>连接网络</p><input readonly id=svc value="学校互联网服务" onclick="menu.hidden=false">
    <ul hidden id=menu><li>学校互联网服务</li><li onclick="svc.value=this.textContent;menu.hidden=true;setTimeout(()=>document.getElementById('loginLink').hidden=false,600)">移动互联网服务</li></ul>
    <a hidden id="loginLink" href="#" onclick="event.preventDefault();if(svc.value==='移动互联网服务')location.href='/done'"><img width=240 height=50 alt=""></a>`)
		case "/eportal/InterFace.do":
			if r.Method != "POST" || r.URL.Query().Get("method") != "login" || r.PostFormValue("service") != carriers[2] || r.PostFormValue("userId") != "" || r.PostFormValue("password") != "" {
				t.Error("bad session request")
			}
			sessions.Add(1)
			http.NotFound(w, r)
		case "/done":
			fmt.Fprint(w, "<title>CampusLink:b</title><p>fixture complete</p>")
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	app := webview.NewWithOptions(webview.WebViewOptions{DataPath: t.TempDir(), WindowOptions: webview.WindowOptions{Hidden: true, Width: 1000, Height: 700}})
	if app == nil {
		t.Fatal("WebView2 unavailable")
	}
	var reached string
	wrap := func(target, script string) string { return "(location=>" + script + ")(new URL(" + js(target) + "))" }
	if !webview.ProtectAuth(app, func(raw string) {
		switch raw {
		case srv.URL + "/sign":
			reached += "S"
			sign := `(()=>{setTimeout(()=>{location.search=location.search.replace('%3A',':')},500);return ` + loginJS + `("student","dummy")})()`
			evalAuth(app, wrap("https://sso.yzu.edu.cn/login?service="+url.QueryEscape(demoPortal), sign))
		case srv.URL + "/select":
			reached += "V"
			choose := strings.Replace(carrierJS(carriers[2]), "const once=''", "const once='test'", 1)
			choose = strings.Replace(choose, "const useSession=false", "const useSession=true", 1)
			evalAuth(app, wrap(demoPortal, `(()=>{setTimeout(()=>{location.search=location.search.replace('%2B','%2b')},100);return `+choose+`})()`))
		case srv.URL + "/done":
			if webview.AuthStatus(app) == 'b' {
				reached += "B"
			}
			app.Destroy()
		}
	}) {
		t.Fatal("ProtectAuth")
	}
	timeout := time.AfterFunc(55*time.Second, func() { app.Dispatch(func() { app.Destroy() }) })
	defer timeout.Stop()
	app.Navigate(srv.URL + "/sign")
	app.Run()
	if reached != "SVB" || sessions.Load() != 1 {
		t.Fatalf("unexpected browser stages %q", reached)
	}
}
