package main

import (
	"archive/zip"
	_ "embed"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"
)

const interval = 5 * time.Minute
const landing = "http://www.msftconnecttest.com/redirect"
const jump = "疑似认证跳转，需人工确认"

type Settings struct {
	Slot          int
	Quiet         bool
	Portal        string
	Auto, Submit  bool
	YZU, Mobile   bool
	Embedded      bool
	Carrier, Mode string
	CheckSeconds  int
	RestoreWiFi   bool
}

var configFile string
var opened bool
var lastOpen time.Time
var retryAt time.Time
var misses int

func resetRetry() {
	opened = false
	retryAt = time.Time{}
	misses = 0
}
func retryLater(code byte, now time.Time) {
	state.Fault = authFault(code)
	switch code {
	case 'C', 'G', 'R', 'K', 'k', 'v', 'o', 'a', 'j', 'Q', 'q', 'z':
		opened = true
		state.Recovery = "已暂停自动提交，请核对认证提示"
		return
	}
	opened = false
	misses++
	pause := 15 * time.Second
	if misses >= 8 {
		pause = time.Minute
		misses = 0
	}
	retryAt = now.Add(pause)
	state.Recovery = "临时故障，" + retryAt.Format("15:04:05") + " 后允许重试"
}
func period(cfg Settings) time.Duration {
	if !cfg.YZU || !cfg.Auto {
		return interval
	}
	if cfg.CheckSeconds == 0 {
		return 15 * time.Second
	}
	return time.Duration(cfg.CheckSeconds) * time.Second
}

var openURL = launch
var setStart = autostart

func parseSettings(s Settings) (Settings, error) {
	if s.Slot < 0 || s.Slot >= 5 {
		return Settings{}, errors.New("账号位置无效")
	}
	if s.YZU {
		if s.CheckSeconds == 0 {
			s.CheckSeconds = 15
		}
		switch s.CheckSeconds {
		case 10, 15, 30, 60:
		default:
			return Settings{}, errors.New("检测间隔无效")
		}
		if s.Embedded && !validCarrier(s.Carrier) {
			return Settings{}, errors.New("请选择服务商")
		}
		if s.Embedded {
			s.Mobile = false
			if s.Mode == "" {
				s.Mode = "smart"
			}
			if modes[s.Mode] == "" {
				return Settings{}, errors.New("请选择认证模式")
			}
		} else {
			s.Carrier = ""
			s.Mode = ""
		}
		return Settings{YZU: true, Slot: s.Slot, Quiet: s.Quiet, RestoreWiFi: s.RestoreWiFi, CheckSeconds: s.CheckSeconds, Embedded: s.Embedded, Mode: s.Mode, Carrier: s.Carrier, Auto: s.Auto, Mobile: s.Mobile, Portal: yzuPortal}, nil
	}
	s.RestoreWiFi = false
	s.CheckSeconds = 0
	s.Mobile = false
	s.Embedded = false
	s.Carrier = ""
	s.Mode = ""
	bad := errors.New("请填写固定的 HTTPS 登录地址，去掉问号、井号及其后内容。")
	s.Portal = strings.TrimSpace(s.Portal)
	if s.Portal == "" && !s.Auto && !s.Submit {
		return s, nil
	}
	u, e := url.Parse(s.Portal)
	if e != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil || len(s.Portal) > 1024 || strings.ContainsAny(s.Portal, "?#*\\%\"<> ") || strings.Contains(u.Host, ":") || strings.Contains(u.Path, "..") {
		return Settings{}, bad
	}
	for _, r := range u.Hostname() {
		if !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '.' || r == '-') {
			return Settings{}, bad
		}
	}
	if u.Path == "" {
		u.Path = "/"
	}
	u.Host = strings.ToLower(u.Host)
	s.Portal = u.String()
	return s, nil
}
func loadConfig() {
	state.Config = Settings{YZU: true, Portal: yzuPortal}
	d, e := os.UserConfigDir()
	if e != nil {
		return
	}
	configFile = filepath.Join(d, "CampusLink", "settings.json")
	b, e := os.ReadFile(configFile)
	var s Settings
	if e == nil && json.Unmarshal(b, &s) == nil {
		if !s.YZU && (s.Portal == "" || sameHost(s.Portal, "https://sso.yzu.edu.cn")) {
			s = Settings{YZU: true, Quiet: s.Quiet, Slot: s.Slot}
		}
		state.Config, _ = parseSettings(s)
	}
}
func saveConfig(s Settings) error {
	if configFile == "" {
		return errors.New("无法访问配置目录")
	}
	if e := os.MkdirAll(filepath.Dir(configFile), 0700); e != nil {
		return e
	}
	b, _ := json.Marshal(s)
	if e := os.WriteFile(configFile+".tmp", b, 0600); e != nil {
		return e
	}
	return os.Rename(configFile+".tmp", configFile)
}
func shouldOpen(s string, match bool, now time.Time) bool {
	if s == online {
		resetRetry()
	}
	if state.AwaitClick || s != jump || !match || state.Paused || !state.Config.Auto || opened || state.Config.Embedded && now.Before(retryAt) || !state.Config.Embedded && now.Sub(lastOpen) < 15*time.Minute {
		return false
	}
	opened = true
	lastOpen = now
	return true
}
func target(s Settings) string {
	if s.YZU || s.Portal == "" {
		return landing
	}
	if s.Submit {
		return s.Portal + "#campuslink-once"
	}
	return s.Portal
}
func sameHost(loc, p string) bool {
	a, e := url.Parse(loc)
	b, f := url.Parse(p)
	return e == nil && f == nil && a.Hostname() != "" && strings.EqualFold(a.Hostname(), b.Hostname())
}

//go:embed submit.js
var script string

func addon(w http.ResponseWriter, p string) {
	u, e := url.Parse(p)
	if e != nil || u.Host == "" {
		http.Error(w, "Save HTTPS address first", 400)
		return
	}
	w.Header().Set("Content-Type", "application/zip")
	w.Header().Set("Content-Disposition", "attachment; filename=CampusLink-Site.zip")
	z := zip.NewWriter(w)
	defer z.Close()
	m, _ := json.Marshal(map[string]any{"name": "CampusLink · " + u.Host, "version": "0.4", "manifest_version": 3, "content_scripts": []any{map[string]any{"matches": []string{p}, "js": []string{"submit.js"}, "run_at": "document_idle"}}})
	a, _ := z.Create("manifest.json")
	a.Write(m)
	q, _ := json.Marshal(p)
	a, _ = z.Create("submit.js")
	a.Write([]byte("const approvedPage=" + string(q) + ";\n" + script))
}
