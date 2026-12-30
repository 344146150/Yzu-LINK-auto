package main

import (
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// Local documents only. Supply the URL object explicitly, never navigate to campus.
func TestPortalBrowser(t *testing.T) {
	bin := os.Getenv("CL_CHROMIUM")
	if bin == "" {
		t.Skip("set CL_CHROMIUM to chrome-headless-shell.exe for browser tests")
	}
	run := func(name, where, html, script, want string) {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			path := filepath.Join(dir, "local.html")
			doc := `<!doctype html><meta charset=utf-8><title>校园网</title><body data-clicks="0"><script>
function clicked(value){document.body.dataset.clicks=Number(document.body.dataset.clicks)+1;document.body.dataset.picked=value}
</script>` + html + `<script>
addEventListener("load",()=>{ (function(location){return (` + script + `)
})(new URL(` + js(where) + `)).then(code=>document.body.dataset.reason=code) })
</script></body>`
			if err := os.WriteFile(path, []byte(doc), 0600); err != nil {
				t.Fatal(err)
			}
			cmd := exec.Command(bin, "--disable-background-networking", "--disable-gpu", "--user-data-dir="+filepath.Join(dir, "profile"), "--virtual-time-budget=50000", "--dump-dom", "file:///"+filepath.ToSlash(path))
			out, err := cmd.Output()
			if err != nil {
				t.Fatal(err)
			}
			check := `data-clicks="1" data-picked="` + want + `"`
			if want == "" {
				check = `data-clicks="0"`
			}
			if strings.HasPrefix(want, "hold-") {
				check = `data-clicks="0" data-reason="` + strings.TrimPrefix(want, "hold-") + `"`
			}
			if !strings.Contains(string(out), check) {
				result := "none"
				if _, rest, found := strings.Cut(string(out), `data-reason="`); found {
					result, _, _ = strings.Cut(rest, `"`)
				}
				t.Fatalf("expected %s, got status %s", check, result)
			}
		})
	}
	const header = `<h1>校园网</h1><p>欢迎使用扬州大学校园网</p><h2>连接网络</h2>`
	const selectBox = `<select id="svc"><option>学校互联网服务</option><option>移动互联网服务</option><option>联通互联网服务</option></select><button onclick="clicked(svc.selectedOptions[0].textContent)">连接 Login</button>`
	const combo = `<div id="box" onclick="list.hidden=false"><p id="chosen">学校互联网服务</p></div><ul hidden id="list"><li>联通互联网服务</li><li onclick="chosen.textContent=this.textContent;list.hidden=true">移动互联网服务</li><li>学校互联网服务</li></ul><div onclick="clicked(chosen.textContent)"><span>连接 Login</span></div>`
	const login = `<h2>统一身份认证</h2><form method=post action="https://sso.yzu.edu.cn/login"><input type=text id=username><input type=password id=pw><button type=button onclick="if(username.value==='fixture'&&pw.value==='dummy')clicked('ok')">登 录</button></form>`
	sso := "https://sso.yzu.edu.cn/login?service=" + url.QueryEscape(demoPortal)
	sign := loginJS + `("fixture","dummy")`
	mobile := carriers[2]
	script := carrierJS(mobile)
	run("video-login", sso, login, sign, "ok")
	const form = `<h2>统一身份认证</h2><app-login-normal><form id="main" action="https://sso.yzu.edu.cn/login" method="post" onsubmit="event.preventDefault()"><input placeholder="请输入学工号" id="username"><input type="password" id="pw" placeholder="首次登录前请先进行账号激活"><button id="send" class="login-button ant-btn" type="submit" onclick="if(username.value==='fixture'&&pw.value==='dummy')clicked('ok')"><span>登    录</span></button></form></app-login-normal>`
	run("plain-portal", sso, form, sign, "ok")
	// Simulate same-document navigation during the original wait, without sending a request.
	change := func(name, jsChange, want string) {
		script := "(location=>{setTimeout(()=>{" + jsChange + "},350);return " + sign + "})(location)"
		markup := form
		if strings.HasPrefix(want, "hold-") {
			markup += `<script>document.addEventListener("input",()=>clicked("unsafe"))</script>`
		}
		run(name, sso, markup, script, want)
	}
	change("encoded-colon", "location.search=location.search.replace('%3A',':')", "ok")
	change("lowercase-escapes", "location.search=location.search.replaceAll('%2F','%2f')", "ok")
	change("removed-service", "location.search=''", "hold-j")
	change("external-redirect", "location.searchParams.set('redirect_uri','https://other.invalid')", "hold-j")
	change("unrelated-fragment", "location.hash='#/reset'", "hold-a")
	change("changed-form-path", "main.action='https://sso.yzu.edu.cn/reset'", "hold-Q")
	change("updated-locale", "location.searchParams.set('locale','zh_CN')", "ok")
	change("fragment-only", "location.hash='#/login'", "ok")
	change("other-origin", "location.hostname='other.invalid'", "hold-o")
	change("other-path", "location.pathname='/unrelated'", "hold-a")
	change("bad-service", "location.searchParams.set('service','https://other.invalid/return')", "hold-j")
	change("two-services", "location.searchParams.append('service','https://other.invalid/return')", "hold-j")
	change("other-device", "location.searchParams.set('service','http://10.245.2.20/eportal/index.jsp?wlanuserip=other')", "hold-j")
	change("form-redirect", "main.action='https://sso.yzu.edu.cn/login?service=https://other.invalid/return'", "hold-j")
	run("after-fill-reencoded", sso, form, `(location=>{pw.oninput=()=>{location.search=location.search.replace('%3A',':')};return `+sign+`})(location)`, "ok")
	run("after-fill-service-change", sso, form, `(location=>{pw.oninput=()=>location.searchParams.delete('service');return `+sign+`})(location)`, "hold-j")
	run("after-fill-action-change", sso, form, `(location=>{pw.oninput=()=>{main.action='https://other.invalid/login'};return `+sign+`})(location)`, "hold-Q")
	run("method-initializing", sso, strings.Replace(form, `method="post"`, `method="get"`, 1)+`<script>setTimeout(()=>main.method='post',900)</script>`, sign, "ok")
	run("enable-after-fill", sso, strings.Replace(form, `id="send"`, `id="send" disabled`, 1)+`<script>pw.oninput=()=>setTimeout(()=>send.disabled=false,1200)</script>`, sign, "ok")
	run("transient-reset", sso, form+`<script>setTimeout(()=>{username.value='';pw.value=''},200)</script>`, sign, "ok")
	run("rerender-on-input", sso, form+`<script>pw.oninput=()=>{pw.oninput=null;setTimeout(()=>{username.value='';pw.value=''},100)}</script>`, sign, "ok")
	run("dynamic-login", sso, `<div id="slot"></div><script>setTimeout(()=>slot.innerHTML=`+js(form)+`,20800)</script>`, sign, "ok")
	run("wrong-origin", sso, strings.Replace(form, "https://sso.yzu.edu.cn/login", "https://example.invalid/login", 1)+`<script>document.addEventListener("input",()=>clicked("unsafe"))</script>`, sign, "")
	run("get-disallowed", sso, strings.Replace(form, `method="post"`, `method="get"`, 1)+`<script>document.addEventListener("input",()=>clicked("unsafe"))</script>`, sign, "")
	run("existing-input", sso, strings.Replace(form, `id="username"`, `id="username" value="other"`, 1), sign, "ok")
	withExisting := strings.NewReplacer(`id="username"`, `id="username" value="fixture"`, `id="pw"`, `id="pw" value="dummy"`).Replace(form)
	run("existing-matching", sso, withExisting, sign, "ok")
	run("existing-wrong-password", sso, strings.Replace(form, `id="pw"`, `id="pw" value="stale"`, 1), sign, "ok")
	run("existing-both-wrong", sso, strings.NewReplacer(`id="username"`, `id="username" value="other"`, `id="pw"`, `id="pw" value="stale"`).Replace(form), sign, "ok")
	run("manual-input-before-auto", sso, form+`<script>username.value="other";pw.value="stale";username.dispatchEvent(new InputEvent("input",{bubbles:true}));</script>`, sign, "ok")
	run("manual-input-during-auto", sso, form+`<script>setTimeout(()=>{username.value="other";pw.value="stale";pw.dispatchEvent(new InputEvent("input",{bubbles:true}))},900)</script>`, sign, "ok")
	run("manual-correct-during-auto", sso, form+`<script>setTimeout(()=>{username.value="fixture";pw.value="dummy";pw.dispatchEvent(new InputEvent("input",{bubbles:true}))},900)</script>`, sign, "ok")
	run("delayed-form", sso, `<div id="holder"></div><script>setTimeout(()=>holder.innerHTML=`+js(login)+`,900)</script>`, sign, "ok")
	run("password-not-found", sso, "<h2>统一身份认证</h2>", sign, "hold-t")
	run("ambiguous-input", sso, strings.Replace(form, "</form>", "<input type=text></form>", 1), sign, "hold-u")
	run("button-not-found", sso, strings.Replace(form, "登    录", "其他", 1), sign, "hold-l")
	run("disabled-button", sso, strings.Replace(form, `id="send"`, `id="send" disabled`, 1), sign, "hold-d")
	run("captcha", sso, strings.Replace(login, "</form>", `<input placeholder="请输入验证码"></form>`, 1), sign, "hold-K")
	run("wrong-return", strings.Replace(sso, "10.245.2.20", "10.245.2.201", 1), login, sign, "")
	run("school-to-mobile", demoPortal, header+selectBox, script, mobile)
	const blue = `<header>校园网 <span>Campus Network</span></header><h2>连接网络</h2>`
	const picker = `<select id="svc"><option>学校互联网服务</option><option>移动互联网服务</option></select>`
	const act = `onclick="event.preventDefault();clicked(svc.selectedOptions[0].textContent)"`
	// The photo shows a label, but an image or CSS can paint it without DOM text.
	const green = `style="display:block;width:250px;height:52px;background:#46cb76;border-radius:26px;cursor:pointer;margin-top:18px"`
	already := strings.Replace(picker, "<select", `<select style="width:260px;height:30px"`, 1)
	already = strings.Replace(already, "<option>移动", "<option selected>移动", 1)
	session := strings.NewReplacer("const useSession=false", "const useSession=true", "const once=''", "const once='unit'").Replace(script)
	const mock = `<script>window.fetch=async(path,opt)=>{
  const b=opt.body
  if(path!='/eportal/InterFace.do?method=login'||opt.method!=='POST'||opt.mode!=='same-origin'||opt.redirect!=='error'||b.get('password')||b.get('userId')||b.get('service')!=='移动互联网服务'||!b.get('queryString').includes('wlanuserip='))clicked('unsafe');
  RESULT
 }</script>`
	api := func(result string) string { return strings.Replace(mock, "RESULT", result, 1) }
	ok := api(`clicked('session');return new Response('{"result":"success"}')`)
	run("session-no-button", demoPortal, header+picker+ok, session, "session")
	run("session-success-no-second-click", demoPortal, header+selectBox+ok, session, "session")
	run("session-fallback", demoPortal, header+selectBox+api(`return new Response('',{status:404})`), session, mobile)
	run("session-reject-challenge", demoPortal, header+selectBox+api(`return new Response('{"result":"fail","message":"验证码"}')`), session, "hold-k")
	run("session-rate-limit", demoPortal, header+selectBox+api(`return new Response('',{status:429})`), session, "hold-k")
	run("session-wrong-page", demoPortal, header+selectBox+ok+`<input type=password>`, session, "hold-k")
	run("session-service-reverted", demoPortal, header+strings.Replace(selectBox, "<select", `<select onchange="setTimeout(()=>this.selectedIndex=0,400)"`, 1)+ok, session, "hold-Z")
	run("session-already-submitted", demoPortal, header+selectBox+ok+`<script>sessionStorage.setItem('CampusLink-attempt','unit')</script>`, session, "")
	run("session-changed-device", demoPortal, header+selectBox+ok, `(location=>{setTimeout(()=>location.searchParams.set('wlanuserip','other'),100);return `+session+`})(location)`, "hold-g")
	run("photo-image-link", demoPortal, header+already+`<a id="loginLink" `+green+" "+act+`></a>`, script, mobile)
	run("photo-css-label", demoPortal, header+already+`<style>#go:after{content:"连接 Login"}</style><div id=go `+green+" "+act+`></div>`, script, mobile)
	run("photo-icon-text", demoPortal, header+already+`<button `+act+`><i aria-hidden=true>●</i>连接 Login</button>`, script, mobile)
	run("photo-service-first", demoPortal, header+picker+`<button hidden `+act+`>连接 Login</button><script>svc.onchange=()=>document.querySelector("button").hidden=false</script>`, script, mobile)
	run("photo-no-guess", demoPortal, header+already+`<a `+green+" "+act+`>断开连接</a>`, script, "hold-c")
	run("photo-blank-unrelated", demoPortal, header+already+`<a `+green+" "+act+`></a>`, script, "hold-c")
	run("photo-two-links", demoPortal, header+already+`<a id="loginLink" `+green+" "+act+`></a><button `+act+`>连接 Login</button>`, script, "hold-m")
	run("photo-change-before-click", demoPortal, header+already+`<script>setTimeout(()=>svc.selectedIndex=0,380)</script><button `+act+`>连接 Login</button>`, script, "hold-Z")
	run("photo-image-disconnect", demoPortal, header+already+`<a id=loginLink `+green+" "+act+`><img alt="断开连接"></a>`, script, "hold-c")
	run("photo-image-button", demoPortal, header+already+`<input type=image id="loginLink_div" `+green+" "+act+`>`, script, mobile)
	run("photo-new-picker", demoPortal, header+strings.Replace(picker, "<select", `<select onchange="this.outerHTML='<select id=svc><option>移动互联网服务</option></select>'"`, 1)+`<button `+act+`>连接 Login</button>`, script, mobile)
	run("photo-alt-link", demoPortal, header+already+`<a href="#" `+act+`><img alt="连接 Login"></a>`, script, mobile)
	run("photo-ambiguous-service", demoPortal, header+already+picker+`<button `+act+`>连接 Login</button>`, script, "hold-s")
	run("blue-header", demoPortal, blue+selectBox, script, mobile)
	run("screenshot-header-only", demoPortal, "<header>校园网 Campus Network</header>"+selectBox, script, mobile)
	run("image-heading", demoPortal, "<h2>连接网络</h2>"+selectBox, script, mobile)
	run("css-login", demoPortal, header+picker+`<div id="loginBtn" style="width:90px;height:30px" `+act+`></div>`, script, mobile)
	run("frame-service", demoPortal, `<iframe style="width:650px;height:320px" srcdoc="`+strings.NewReplacer("&", "&amp;", "\"", "&quot;").Replace(blue+strings.Replace(selectBox, "clicked(", "parent.clicked(", 1))+`"></iframe>`, script, mobile)
	run("hidden-frame", demoPortal, `<iframe hidden srcdoc="`+strings.NewReplacer("&", "&amp;", "\"", "&quot;").Replace(blue+strings.Replace(selectBox, "clicked(", "parent.clicked(", 1))+`"></iframe>`, script, "")
	run("custom-in-row", demoPortal, blue+strings.Replace(combo, "<div id=\"box\"", "<ul><li><div id=\"box\"", 1)+"</li></ul>", script, mobile)
	run("carrier-reverted", demoPortal, header+strings.Replace(selectBox, "<select", `<select onchange="setTimeout(()=>this.selectedIndex=0,300)"`, 1), script, "hold-Z")
	run("already-clicked", demoPortal, header+selectBox+`<script>sessionStorage.setItem('CampusLink-attempt','test')</script>`, strings.Replace(script, "const once=''", "const once='test'", 1), "")
	run("late-option", demoPortal, blue+strings.Replace(selectBox, "<option>移动互联网服务</option>", "", 1)+`<script>setTimeout(()=>svc.add(new Option('移动互联网服务')),2800)</script>`, script, mobile)
	run("slow-service", demoPortal, blue+`<div id=slot></div><script>setTimeout(()=>slot.innerHTML=`+js(header+selectBox)+`,21000)</script>`, script, mobile)
	run("graphic-button", demoPortal, header+picker+`<button aria-label="连接 Login" `+act+`><i>→</i></button>`, script, mobile)
	run("input-image", demoPortal, header+picker+`<input type=image alt="连接 Login" `+act+`>`, script, mobile)
	run("split-button", demoPortal, header+picker+`<a href="#" `+act+`><span>连接</span><span>Login</span></a>`, script, mobile)
	run("nested-button", demoPortal, header+picker+`<button `+act+`><strong>连接 Login</strong></button>`, script, mobile)
	run("select-enables-button", demoPortal, header+strings.Replace(picker, "<select", `<select onchange="document.getElementById('go').disabled=false"`, 1)+`<button disabled id=go `+act+`>连接 Login</button>`, script, mobile)
	run("portal-equivalent-url", demoPortal, header+selectBox, `(location=>{setTimeout(()=>location.search=location.search.replace('%2B','%2b'),100);return `+script+`})(location)`, mobile)
	run("portal-changed-device", demoPortal, header+selectBox, `(location=>{setTimeout(()=>location.searchParams.set('wlanuserip','other'),100);return `+script+`})(location)`, "hold-g")
	run("unrelated-page", demoPortal, `<header>Campus Network</header>`+selectBox, script, "hold-p")
	run("ambiguous-connect", demoPortal, header+selectBox+`<button onclick="clicked('bad')">连接 Login</button>`, script, "hold-m")
	run("new-button-after-change", demoPortal, header+strings.Replace(selectBox, "<select", `<select onchange="const b=document.querySelector('button');b.hidden=true;setTimeout(()=>b.hidden=false,1300)"`, 1), script, mobile)
	run("button-missing", demoPortal, header+picker, script, "hold-c")
	run("challenge-page", demoPortal, header+`<input placeholder="验证码">`+selectBox, script, "hold-k")
	run("no-picker", demoPortal, header+`<button onclick="clicked('bad')">连接 Login</button>`, script, "hold-s")
	run("no-click-disabled", demoPortal, header+picker+`<button disabled `+act+`>连接 Login</button>`, script, "hold-i")
	run("custom-hidden-password", demoPortal, header+`<div hidden><input type=password></div>`+combo, script, mobile)
	run("already-mobile", demoPortal, header+strings.Replace(combo, carriers[0], mobile, 1), script, mobile)
	run("other-configured-service", demoPortal, header+selectBox, carrierJS(carriers[1]), carriers[1])
	run("password-visible", demoPortal, header+`<input type=password>`+selectBox, script, "")
	run("no-mobile", demoPortal, header+strings.Replace(selectBox, mobile, "未知服务", 1), script, "")
	run("not-school", demoPortal, selectBox, script, "")
}
