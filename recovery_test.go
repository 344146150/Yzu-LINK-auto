package main

import (
	"strings"
	"testing"
	"time"
)

func TestPartialDoesNotTriggerAuthentication(t *testing.T) {
	for _, other := range []result{{"跳转", demoPortal}, {"无响应", ""}, {"DNS 失败", ""}} {
		s, ok, entry := campusResult(result{"正常", ""}, other, func(string, int, string) result { return result{"跳转", demoPortal} })
		if ok || entry != "" || !strings.HasPrefix(s, "部分可达") {
			t.Error("a working probe must suppress automatic login")
		}
	}
}
func TestDiagnosisSeparatesNetworkFaults(t *testing.T) {
	for _, c := range []struct {
		s      string
		campus bool
		fault  string
	}{
		{"未接入网络", false, "无可用网络"}, {jump, false, "其他认证门户"}, {jump, true, "校园网待认证"},
		{"部分可达 · 小米正常 / 微软无响应", false, "部分可达"},
		{classify(result{"DNS 失败", ""}, result{"DNS 失败", ""}), false, "DNS 解析失败"},
		{online, false, "正常"}, {"网络异常", false, "外网不可达"},
	} {
		fault, advice := diagnosis(c.s, c.campus)
		if c.fault != fault || advice == "" {
			t.Errorf("%q got %s", c.s, fault)
		}
	}
}

func TestNetworkIdentityDoesNotGrantTrust(t *testing.T) {
	p := network{link: link{IP: "192.168.1.10", Index: 3}, medium: "Wi-Fi", profile: "YZU"}
	if strings.Contains(p.label(false), "扬大") {
		t.Fatal("name alone was trusted")
	}
	if p.label(true) != "扬大校园网 · Wi-Fi" {
		t.Error(p.label(true))
	}
	p.profile = "iPhone 热点"
	if !strings.Contains(p.label(false), "热点") {
		t.Error("missing hotspot hint")
	}
	p.profile = "home"
	if !strings.Contains(p.label(false), "Wi-Fi") {
		t.Fatal("home Wi-Fi")
	}
	p.medium = "有线"
	if p.label(true) != "扬大校园网 · 有线" {
		t.Error("wired portal")
	}
	if (network{}).label(false) != "未接入网络" {
		t.Error("missing adapter")
	}
}

func TestWakeAndRouteChanges(t *testing.T) {
	now := time.Now()
	p := network{link: link{IP: "10.0.0.2", Index: 5}, medium: "有线"}
	var w watcher
	if !w.due(now, p, false, time.Minute) {
		t.Fatal("startup missed")
	}
	if w.due(now.Add(time.Second), p, false, time.Minute) {
		t.Fatal("too early")
	}
	if !w.due(now.Add(2*time.Second), p, true, time.Minute) {
		t.Fatal("wake missed")
	}
	if w.due(now.Add(3*time.Second), p, true, time.Minute) {
		t.Fatal("wake duplicate")
	}
	if !w.due(now.Add(5*time.Second), network{}, false, time.Minute) {
		t.Fatal("link lost")
	}
	if !w.due(now.Add(8*time.Second), p, false, time.Minute) {
		t.Fatal("DHCP restored")
	}
	p.gateway = "new"
	if !w.due(now.Add(9*time.Second), p, false, time.Minute) {
		t.Fatal("gateway changed")
	}
}

func TestOldPortalDiscardedOnSwitch(t *testing.T) {
	prev, op, ts, seq := state, opened, lastOpen, attempt
	defer func() {
		state, opened, lastOpen, attempt = prev, op, ts, seq
		delay = time.Sleep
		inspectNetwork = check
		directLogin = tryPortal
		currentNetwork = readNetwork
	}()
	cfg, _ := parseSettings(Settings{YZU: true, Auto: true, Embedded: true, Carrier: carriers[2]})
	state.Config = cfg
	state.Paused = false
	opened = false
	p := network{link: link{IP: "10.0.0.2", Index: 3}, medium: "Wi-Fi", profile: "campus"}
	currentNetwork = func() network { return p }
	delay = func(time.Duration) { p.profile = "home" }
	inspectNetwork = func(string) (string, bool, string) { return jump, true, demoPortal }
	directLogin = func(string, string) byte { t.Fatal("old portal used after switch"); return 'q' }
	perform("auto", cfg)
	if state.Busy || state.Waiting || !strings.Contains(state.Recovery, "切换") {
		t.Fatal("stale attempt")
	}
}

func TestWiFiRecoveryLimitedToLastCampusProfile(t *testing.T) {
	now := time.Now()
	p := network{link: link{IP: "10.0.0.2", Index: 6}, medium: "Wi-Fi", profile: "school"}
	var r wirelessRecovery
	cfg := Settings{YZU: true, Auto: true, RestoreWiFi: true}
	if r.request(now, network{}, cfg, false) {
		t.Fatal("unconfirmed wireless profile")
	}
	r.remember(p)
	if r.request(now, p, cfg, false) || r.request(now, network{}, cfg, true) {
		t.Fatal("connected or paused")
	}
	if !r.request(now, network{}, cfg, false) || r.request(now.Add(time.Second), network{}, cfg, false) {
		t.Fatal("repeated restore")
	}
	if !r.request(now.Add(35*time.Second), network{}, cfg, false) || r.request(now.Add(time.Minute), network{}, cfg, false) {
		t.Fatal("retry limit")
	}
	r.remember(p)
	home := p
	home.profile = "home"
	if r.request(now, home, cfg, false) || r.request(now, network{}, cfg, false) {
		t.Fatal("changed network")
	}
	r.remember(p)
	cfg.RestoreWiFi = false
	if r.request(now, network{}, cfg, false) {
		t.Fatal("disabled")
	}
}

func TestRecoveryReport(t *testing.T) {
	old := state
	defer func() { state = old }()
	for code, want := range map[byte]string{'q': "认证被拒", 'K': "需要验证", 'G': "凭据待核对", 'c': "选服异常", 'D': "认证后未联网", 'F': "认证窗口异常"} {
		state.Fault = authFault(code)
		state.Environment = "扬大校园网 · Wi-Fi"
		state.Recovery = "已暂停自动提交"
		s := authReport()
		if !strings.Contains(s, want) || !strings.Contains(s, "Wi-Fi") || !strings.Contains(s, "已暂停自动提交") {
			t.Errorf("missing %s", want)
		}
	}
}

func TestConflictingPortalDoesNotOpenLogin(t *testing.T) {
	other := result{"跳转", "https://welcome.example.invalid/login"}
	for _, probe := range []result{{"跳转", demoPortal}, {"无响应", ""}} {
		status, ok, entry := campusResult(other, probe, func(string, int, string) result { return result{"跳转", demoPortal} })
		if ok || entry != "" || status != jump {
			t.Fatal("unrelated hotspot must not trigger campus login")
		}
	}
}
