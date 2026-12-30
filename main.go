package main

import (
	_ "embed"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
)

//go:embed panel.html
var panel string

//go:embed licenses.txt
var licenses string

const addr = "127.0.0.1:39172"
const base = "http://" + addr

const accountSaved = "凭据已保存，请选择服务并保存设置"

type accountInput struct{ User, Password string }

var editing bool
var mu sync.Mutex
var state = struct {
	AwaitClick                                       bool
	ShareURL                                         string
	Floating                                         bool
	Steps                                            []Event
	Mode                                             string
	Status                                           string
	Logs                                             []string
	Paused, Busy, Startup, Tray, Connecting, Waiting bool
	Environment, Fault, Recovery                     string
	Notice                                           string
	Config                                           Settings
	Update                                           updateInfo
}{Status: "等待检测", Logs: []string{}, Update: updateInfo{Current: version}}

// Caller holds mu, including when the tray initiates the change.
func togglePause() {
	state.Paused = !state.Paused
	if state.Paused {
		usage.Lock()
		usage.recent = nil
		usage.Unlock()
	}
}

func logEvent(s string, p network) {
	wasOnline := state.Status == online
	state.Status = s
	if state.Config.Quiet || state.Paused || !state.Tray {
		transitions = alerts{}
	} else if transitions.change(s, time.Now()) {
		notifyStatus(s == online, state.Fault)
	}
	book.address(time.Now(), p.link)
	book.observe(time.Now(), s)
	usage.check(time.Now(), s == online)
	if s == online && !wasOnline {
		select {
		case firstPing <- struct{}{}:
		default:
		}
	}
	state.Logs = append([]string{time.Now().Format("15:04:05") + "   " + s}, state.Logs...)
	if len(state.Logs) > 60 {
		state.Logs = state.Logs[:60]
	}
}

type result struct{ label, loc string }

func probe(url string, code int, body string) string { return inspect(url, code, body).label }
func inspect(url string, code int, body string) result {
	c := http.Client{Timeout: 5 * time.Second, Transport: &http.Transport{DisableKeepAlives: true}, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	r, e := c.Get(url)
	if e != nil {
		var dns *net.DNSError
		if errors.As(e, &dns) {
			return result{"DNS 失败", ""}
		}
		return result{"无响应", ""}
	}
	defer r.Body.Close()
	b, e := io.ReadAll(io.LimitReader(r.Body, 128<<10))
	if e == nil && r.StatusCode == code && strings.TrimSpace(string(b)) == body {
		return result{"正常", ""}
	}
	if r.StatusCode >= 300 && r.StatusCode < 400 {
		return result{"跳转", r.Header.Get("Location")}
	}
	if e == nil && r.StatusCode == 200 {
		if dest := portalInHTML(string(b)); dest != "" {
			return result{"跳转", dest}
		}
		if url == yzuPortal && strings.Contains(string(b), "扬州大学校园网") && strings.Contains(string(b), "连接网络") {
			return result{"跳转", yzuPortal}
		}
	}
	return result{"响应异常", ""}
}
func check(portal string) (string, bool, string) {
	if routeInfo().IP == "" {
		return noRoute, false, ""
	}
	ch := make(chan result, 1)
	go func() { ch <- inspect("http://www.msftconnecttest.com/connecttest.txt", 200, "Microsoft Connect Test") }()
	a := inspect("http://connect.rom.miui.com/generate_204", 204, "")
	b := <-ch
	if portal == yzuPortal {
		return campusResult(a, b, inspect)
	}
	return classify(a, b), sameHost(a.loc, portal) && sameHost(b.loc, portal), ""
}
func otherPortal(r result) bool {
	return r.label == "跳转" && !yzuRedirect(r.loc)
}
func campusResult(a, b result, get func(string, int, string) result) (string, bool, string) {
	status := classify(a, b)
	if status == online || strings.HasPrefix(status, "部分可达") {
		return status, false, ""
	}
	if otherPortal(a) || otherPortal(b) {
		return status, false, ""
	}
	for _, r := range []result{b, a} {
		if stage(r.loc) != 0 {
			return jump, true, r.loc
		}
	}
	// The Windows redirect path may be the only probe intercepted by the portal.
	for _, probe := range []string{landing, "http://123.123.123.123"} {
		if r := get(probe, 204, ""); stage(r.loc) != 0 {
			return jump, true, r.loc
		}
	}
	if a.label != "正常" && b.label != "正常" {
		r := get(yzuPortal, 204, "")
		if stage(r.loc) != 0 {
			return jump, true, r.loc
		}
	}
	if yzuRedirect(a.loc) && yzuRedirect(b.loc) {
		return jump, true, ""
	}
	return status, false, ""
}
func classify(x, y result) string {
	a, b := x.label, y.label
	if a == "正常" && b == "正常" {
		return "联网检测正常"
	}
	if a == "正常" || b == "正常" {
		return "部分可达 · 小米" + a + " / 微软" + b
	}
	if a == "DNS 失败" && b == "DNS 失败" {
		return "DNS 解析失败"
	}
	if a == "跳转" || b == "跳转" {
		return "疑似认证跳转，需人工确认"
	}
	return "网络异常 · 小米" + a + " / 微软" + b
}

const online = "联网检测正常"

var accountReady = hasAccount
var inspectNetwork = check
var delay = time.Sleep
var openEmbedded = startAuth

// Reserve the action while holding mu, including requests from other tabs.
func begin(action string) bool {
	if state.Busy || editing || action == "auto" && state.Paused {
		return false
	}
	connect := action == "connect" || action == "portal" || action == "redirect"
	if connect && state.Status == online {
		return false
	}
	if action == "connect" {
		state.AwaitClick = false
	}
	state.Busy = true
	state.Connecting = connect
	if action != "auto" || !opened {
		state.Notice = ""
	}
	go perform(action, state.Config)
	return true
}
func run(manual bool) {
	mu.Lock()
	defer mu.Unlock()
	if manual {
		begin("check")
	} else {
		begin("auto")
	}
}
func perform(action string, cfg Settings) {
	mu.Lock()
	changed := routeChanged
	mu.Unlock()
	path := currentNetwork()
	s, match, entry := inspectNetwork(cfg.Portal)
	first := s
	if s != online {
		delay(3 * time.Second)
		var again bool
		s, again, entry = inspectNetwork(cfg.Portal)
		match = again && (match || cfg.YZU && stage(entry) != 0)
	}
	invalid := stale(changed, path)
	mu.Lock()
	if invalid || changed != routeChanged {
		abandon()
		return
	}
	describe(path, s, match, cfg)
	logEvent(s, path)
	if s == online {
		state.Notice = ""
		if strings.HasSuffix(state.Recovery, "重新检测网络") {
			state.Recovery = strings.TrimSuffix(state.Recovery, "重新检测网络") + "外网正常"
		}
		if first != online {
			state.Recovery = "短暂波动，复查已恢复"
		}
		resetRetry()
		if cfg.Embedded && configFile != "" {
			os.Remove(guard())
		}
	}
	open := false
	link := target(cfg)
	if cfg == state.Config && s != online {
		switch action {
		case "auto":
			open = shouldOpen(s, match, time.Now())
		case "connect":
			open = (first == jump || cfg.YZU && match) && s == jump && (!cfg.YZU || match)
			if !open {
				state.Notice = "未确认认证跳转，请检查 Wi-Fi 或网线，必要时手动打开登录页。"
			}
			if !match {
				link = landing
			}
		case "portal", "redirect":
			open = true
			if action == "redirect" {
				link = landing
			}
		}
	}
	track := action == "connect" || action == "portal" || action == "redirect" || open || action == "auto" && cfg.Auto && s == jump && !match && !opened
	if track {
		mode := ""
		if cfg.Embedded && action != "redirect" {
			mode = cfg.Mode
		}
		resetTrace(mode)
		if s == online {
			traceStep('N')
		} else if cfg.YZU && match {
			traceStep('J')
		}
		if cfg.Embedded && action == "connect" && !match {
			open = false
		}
		if !open && s != online {
			if cfg.YZU && cfg.Embedded {
				traceStep('U')
				state.Notice = messages['U']
			} else {
				traceStep('X')
			}
		}
	}
	if !open {
		if s != online && s != jump {
			_, state.Notice = diagnosis(s, match)
		}
		finish()
		return
	}
	if cfg.YZU && cfg.Embedded && (action == "connect" || action == "auto") && !accountReady() {
		state.Notice = "请先配置账号密码"
		state.Fault = "凭据待核对"
		traceStep('C')
		opened = true
		finish()
		return
	}
	opened = true
	lastOpen = time.Now()
	consentUntil = time.Time{}
	if cfg.YZU && cfg.Mobile {
		consentUntil = time.Now().Add(120 * time.Second)
	}
	id := attempt
	embedded := cfg.Embedded && action != "redirect" && (match || action == "portal")
	state.Recovery = "已启动认证，等待外网复查"
	state.Waiting = true
	state.Connecting = true
	limit, wait := 6, 6*time.Second
	if cfg.YZU {
		limit = 20
	}
	var err error
	var done <-chan struct{}
	code := byte('n')
	if embedded && match && action != "portal" {
		mu.Unlock()
		code = directLogin(entry, cfg.Carrier)
		invalid = stale(changed, path)
		mu.Lock()
		traceStep(code)
		if invalid || changed != routeChanged {
			opened = code == 'q' || code == 'z'
			abandon()
			return
		}
		if code == 'n' && (cfg != state.Config || action == "auto" && state.Paused) {
			opened = false
			finish()
			return
		}
	}
	switch {
	case code != 'n':
		mu.Unlock()
		limit, wait = 3, 2*time.Second
		if code == 'q' {
			limit, wait = 1, 0
		}
	case embedded:
		traceStep('A')
		mu.Unlock()
		var stop func()
		windowCfg := cfg
		if action == "connect" && cfg.Mode == "debug" {
			windowCfg.Mode = "smart"
		}
		stop, done, err = openEmbedded(windowCfg, id, entry)
		if err == nil {
			defer stop()
		}
	default:
		traceStep('B')
		mu.Unlock()
		err = openURL(link)
	}
	// All routes require independent confirmation from both external probes.
	if err == nil {
		for i := 0; i < limit; i++ {
			ended := false
			if done == nil {
				delay(wait)
			} else {
				select {
				case <-changed:
					mu.Lock()
					opened = false
					abandon()
					return
				case <-done:
					ended = true
				case <-time.After(wait):
				}
			}
			if i == 0 || ended {
				mu.Lock()
				if ended {
					traceStep('E')
				} else {
					traceStep('T')
				}
				mu.Unlock()
			}
			s, match, _ = inspectNetwork(cfg.Portal)
			if stale(changed, path) {
				mu.Lock()
				opened = code == 'q' || code == 'z'
				abandon()
				return
			}
			if s == online || ended {
				break
			}
		}
	}
	mu.Lock()
	if err != nil {
		state.Fault = authFault('F')
		if embedded && state.Config == cfg {
			retryLater('F', time.Now())
		}
		traceStep('F')
		state.Notice = "认证窗口启动失败，请检查 WebView2 或使用默认浏览器。"
	} else {
		describe(path, s, match, cfg)
		logEvent(s, path)
		if s == online {
			state.Recovery = "认证完成，两个检测点均已恢复"
			if cfg.YZU && cfg.RestoreWiFi && path == campusPath && state.Config == cfg {
				wireless.remember(path)
			}
			connected(cfg)
		} else {
			k := failure()
			state.Fault = authFault(k)
			state.Recovery = "请核对浏览器登录状态"
			if embedded && state.Config == cfg {
				retryLater(k, time.Now())
			}
			traceStep(k)
			state.Notice = messages[k]
		}
	}
	finish()
}
func connected(cfg Settings) {
	traceStep('O')
	resetRetry()
	if cfg.Embedded && configFile != "" {
		os.Remove(guard())
	}
}
func finish() { state.Busy = false; state.Connecting = false; state.Waiting = false; mu.Unlock() }
func serve(w http.ResponseWriter, r *http.Request) {
	if r.Host != addr {
		http.Error(w, "host", 403)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Frame-Options", "DENY")
	w.Header().Set("Content-Security-Policy", "default-src 'none'; script-src 'unsafe-inline'; style-src 'unsafe-inline'; img-src data: blob:; connect-src 'self'; form-action 'none'")
	if r.URL.Path == "/mobile-once" {
		mobileOnce(w, r)
		return
	}
	if r.Method == "GET" && r.URL.Path == "/licenses" {
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		io.WriteString(w, licenses)
		return
	}
	if r.Method == "GET" && r.URL.Path == "/" {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		io.WriteString(w, panel)
		return
	}
	if r.Method == "GET" && r.URL.Path == "/addon.zip" {
		mu.Lock()
		p := state.Config.Portal
		if state.Config.YZU {
			p = ""
		}
		mu.Unlock()
		addon(w, p)
		return
	}
	if r.Method != "POST" || r.Header.Get("Origin") != base || r.Header.Get("X-Local") != "1" {
		http.Error(w, "denied", 403)
		return
	}
	if r.URL.Path == "/account" || r.URL.Path == "/forget" {
		mu.Lock()
		slot, err := strconv.Atoi(r.Header.Get("X-Slot"))
		if err != nil || slot < 0 || slot >= 5 {
			mu.Unlock()
			http.Error(w, "账号位置无效", 400)
			return
		}
		if editing || state.Busy {
			mu.Unlock()
			http.Error(w, "请等待检测或账号操作结束。", 409)
			return
		}
		editing = true
		mu.Unlock()
		defer func() { mu.Lock(); editing = false; mu.Unlock() }()
		var input accountInput
		if r.URL.Path == "/account" {
			if json.NewDecoder(http.MaxBytesReader(w, r.Body, 8192)).Decode(&input) != nil || strings.TrimSpace(input.User) == "" || input.Password == "" {
				http.Error(w, "请填写学号和密码", 400)
				return
			}
		}
		reply := vault(r.URL.Path, slot, input)
		if reply == accountSaved {
			w.Header().Set("X-Saved", "1")
		}
		io.WriteString(w, reply)
		return
	}
	if r.URL.Path == "/report" {
		mu.Lock()
		body := authReport()
		mu.Unlock()
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		io.WriteString(w, body)
		return
	}
	if r.URL.Path == "/update/check" || r.URL.Path == "/update/apply" || r.URL.Path == "/update/status" {
		updateRoute(w, r)
		return
	}
	if metrics(w, r) {
		return
	}
	var input Settings
	if r.URL.Path == "/settings" || r.URL.Path == "/verify" {
		if json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&input) != nil {
			http.Error(w, "配置格式错误", 400)
			return
		}
		var err error
		input, err = parseSettings(input)
		if err != nil {
			http.Error(w, err.Error(), 400)
			return
		}
	}
	if r.URL.Path == "/verify" {
		msg := "未设置固定地址，使用手动跳转"
		if input.Portal != "" {
			select {
			case testingLink <- struct{}{}:
				defer func() { <-testingLink }()
			default:
				http.Error(w, "请等本轮诊断结束", 409)
				return
			}
			result, match, _ := inspectNetwork(input.Portal)
			switch {
			case result == online:
				msg = "当前联网正常，无法比对认证跳转"
			case result == jump && match && input.YZU:
				msg = "已识别扬大校园网跳转"
			case result == jump && match:
				msg = "本次双站点跳转主机与配置一致"
			case result == jump && input.YZU:
				msg = "未识别到扬大认证入口"
			case result == jump:
				msg = "跳转主机未同时匹配，请核对官方地址"
			default:
				msg = "未检测到可比对的认证跳转"
			}
		}
		json.NewEncoder(w).Encode(map[string]string{"result": msg})
		return
	}
	mu.Lock()
	defer mu.Unlock()
	switch r.URL.Path {
	case "/export-mobile":
		if exportMobile() != nil {
			http.Error(w, "无法打开扩展目录", 500)
			return
		}
	case "/settings":
		if r.Header.Get("X-Guide") == "1" && (!input.YZU || !input.Embedded || accountName(input.Slot) == "") {
			http.Error(w, "请核对所选账号并重新保存凭据。", 409)
			return
		}
		if editing || state.Connecting || state.Busy && input.Slot != state.Config.Slot {
			http.Error(w, "检测或认证中，请稍后保存。", 409)
			return
		}
		if saveConfig(input) != nil {
			http.Error(w, "保存失败，请检查用户配置目录", 500)
			return
		}
		consentUntil = time.Time{}
		if state.Config != input {
			resetRetry()
		}
		if !input.RestoreWiFi {
			wireless = wirelessRecovery{}
		}
		if state.Config.Slot != input.Slot {
			consentUntil = time.Time{}
			state.Notice = ""
			state.Steps = nil
		}
		start := !state.AwaitClick && input.YZU && input.Embedded && input.Auto && (input != state.Config || r.Header.Get("X-Guide") == "1")
		state.Config = input
		if start {
			if r.Header.Get("X-Guide") == "1" {
				resetRetry()
			}
			begin("auto")
		}
	case "/share", "/unshare":
		url := changeShare(r.URL.Path == "/share")
		json.NewEncoder(w).Encode(map[string]string{"URL": url})
		return
	case "/float":
		if !requestFloat() {
			http.Error(w, "悬浮窗暂不可用，请检查托盘", 409)
			return
		}
	case "/show":
		go showPanel()
	case "/update/open":
		url := state.Update.URL
		if url == "" {
			url = releasesPage
		}
		go launch(url)
	case "/startup":
		raw, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 32))
		if err != nil || (string(raw) != "true" && string(raw) != "false") {
			http.Error(w, "启动选项无效", 400)
			return
		}
		enabled := string(raw) == "true"
		if setStart(enabled) != nil {
			http.Error(w, "Windows 未能修改登录启动项", 500)
			return
		}
		state.Startup = enabled
	case "/accounts":
		var names [5]string
		for i := range names {
			names[i] = accountName(i)
		}
		json.NewEncoder(w).Encode(names)
		return
	case "/connect":
		if state.Status != online {
			switch {
			case state.Config.YZU && !accountReady():
				http.Error(w, "请先配置账号密码", 409)
				return
			case currentNetwork().IP == "":
				http.Error(w, "尚未接入网络，请连接校园 Wi-Fi 或插入网线。", 409)
				return
			case state.Config.YZU && !state.Config.Embedded:
				http.Error(w, "请先开启内嵌认证", 409)
				return
			case !begin("connect"):
				http.Error(w, "正在检测或管理账号，请稍后重试。", 409)
				return
			}
		}
	case "/portal", "/redirect", "/check":
		begin(strings.TrimPrefix(r.URL.Path, "/"))
	case "/pause":
		togglePause()

	case "/quit":
		time.AfterFunc(300*time.Millisecond, shutdown)
	case "/state":
	default:
		http.NotFound(w, r)
		return
	}
	json.NewEncoder(w).Encode(state)
}
func main() {
	secureDLLs()
	if len(os.Args) > 1 && os.Args[1] == "--restart" {
		restartAfter(os.Args[2:]...)
		return
	}
	if len(os.Args) > 1 && os.Args[1] == "--auth" {
		authWindow()
		return
	}
	if len(os.Args) > 1 && os.Args[1] == "--window" {
		childWindow()
		return
	}
	background := len(os.Args) > 1 && os.Args[1] == "--background"
	l, e := net.Listen("tcp4", addr)
	if e != nil {
		if background {
			return
		}
		c := http.Client{Timeout: 2 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
		r, err := c.Get(base)
		if err == nil {
			b, _ := io.ReadAll(io.LimitReader(r.Body, int64(len(panel)+1)))
			r.Body.Close()
			if string(b) == panel {
				allowForeground()
				req, _ := http.NewRequest("POST", base+"/show", nil)
				req.Header.Set("Origin", base)
				req.Header.Set("X-Local", "1")
				resp, err := c.Do(req)
				if err == nil {
					resp.Body.Close()
					if resp.StatusCode == 200 {
						return
					}
				}
			}
		}
		alert("本机端口 39172 已被占用。请先从托盘退出旧版 CampusLink，再重新启动。")
		return
	}
	loadConfig()
	cleanupUpdate()
	book.load()
	if configFile != "" {
		usage.load(filepath.Join(filepath.Dir(configFile), "usage.json"))
	}
	usage.route = routeInfo()
	go usage.collect()
	go usage.probe()
	state.AwaitClick = true
	state.Startup = startEnabled()
	go tray()
	go monitor()
	srv := http.Server{Handler: http.HandlerFunc(serve), ReadHeaderTimeout: 5 * time.Second}
	if !background {
		go showPanel()
	}
	srv.Serve(l)
}
