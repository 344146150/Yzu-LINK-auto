package main

import (
	_ "embed"
	"encoding/json"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

var carriers = []string{"学校互联网服务", "联通互联网服务", "移动互联网服务", "电信互联网服务", "校内免费服务"}

func validCarrier(s string) bool {
	for _, v := range carriers {
		if v == s {
			return true
		}
	}
	return false
}
func stage(raw string) int {
	if len(raw) > 16384 {
		return 0
	}
	u, e := url.Parse(raw)
	if e != nil || u.User != nil || u.Fragment != "" || u.RawPath != "" {
		return 0
	}
	if u.Scheme == "https" && u.Host == "sso.yzu.edu.cn" && u.Path == "/login" {
		q, err := url.ParseQuery(u.RawQuery)
		if err != nil || len(q["service"]) != 1 {
			return 0
		}
		v, e := url.Parse(q.Get("service"))
		if e == nil && v.User == nil && v.Fragment == "" && v.RawPath == "" && (portalPage(v) || v.Scheme == "https" && v.Host == "sso.yzu.edu.cn" && v.Path == "/oauth2.0/callbackAuthorize") {
			return 1
		}
	}
	if portalPage(u) {
		return 2
	}
	return 0
}

func portalPage(u *url.URL) bool {
	return (u.Scheme == "http" || u.Scheme == "https") && u.Host == "10.245.2.20" &&
		(u.Path == "/eportal/index.jsp" || strings.HasPrefix(u.Path, "/eportal/index.jsp;jsessionid=") && !strings.Contains(u.Path[len("/eportal/index.jsp;"):], "/"))
}

//go:embed login.js
var loginJS string

func js(s string) string { b, _ := json.Marshal(s); return string(b) }
func carrierJS(s string) string {
	b, _ := files.ReadFile("mobile/choose.js")
	return strings.Replace(strings.Replace(string(b), "!await chrome.runtime.sendMessage('mobile')||", "", 1), "const label='移动互联网服务'", "const label="+js(s), 1)
}

type authRequest struct {
	Hidden         bool
	Carrier, Entry string
	Slot           int
}

func startAuth(cfg Settings, id uint64, entry string) (func(), <-chan struct{}, error) {
	exe, e := os.Executable()
	if e != nil {
		return nil, nil, e
	}
	cmd := exec.Command(exe, "--auth")
	pipe, e := cmd.StdinPipe()
	if e != nil {
		return nil, nil, e
	}
	out, e := cmd.StdoutPipe()
	if e != nil {
		pipe.Close()
		return nil, nil, e
	}
	if e = cmd.Start(); e != nil {
		pipe.Close()
		return nil, nil, e
	}
	done := make(chan struct{})
	go func() {
		defer close(done)
		var b [32]byte
		for {
			n, err := out.Read(b[:])
			for _, k := range b[:n] {
				receive(id, k)
			}
			if err != nil {
				break
			}
		}
		if cmd.Wait() != nil {
			receive(id, 'F')
		}
	}()
	if stage(entry) == 0 {
		entry = landing
	}
	if e = json.NewEncoder(pipe).Encode(authRequest{Hidden: cfg.Mode != "debug", Carrier: cfg.Carrier, Entry: entry, Slot: cfg.Slot}); e != nil {
		pipe.Close()
		return nil, nil, e
	}
	return func() { pipe.Close() }, done, nil
}

// Keep the original credential target, login guard and cookies for slot zero.
func slotSuffix() string { return suffixFor(state.Config.Slot) }
func suffixFor(slot int) string {
	if slot == 0 {
		return ""
	}
	return "-" + string(rune('1'+slot))
}
func guard() string { return filepath.Join(filepath.Dir(configFile), "auth.pending"+slotSuffix()) }
func arm() bool {
	f, e := os.OpenFile(guard(), os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if e != nil {
		return false
	}
	f.Close()
	return true
}

var authLifetime = 120 * time.Second
