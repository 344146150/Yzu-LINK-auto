package main

import (
	"strings"
	"time"
)

type alerts struct {
	seenOnline, down, sent bool
	last                   time.Time
}

var transitions alerts

func (a *alerts) change(s string, now time.Time) bool {
	if s == online {
		send := a.sent
		a.seenOnline, a.down, a.sent = true, false, false
		return send
	}
	if !a.seenOnline || a.down || strings.HasPrefix(s, "部分可达") {
		return false
	}
	a.down = true
	if now.Sub(a.last) < time.Minute {
		return false
	}
	a.last, a.sent = now, true
	return true
}

type network struct {
	link
	gateway, medium, profile string
}

var currentNetwork = readNetwork

func readNetwork() network {
	l := routeInfo()
	if l.IP == "" {
		return network{}
	}
	p := network{link: l, gateway: gateway(l.Index)}
	p.medium, p.profile = adapter(l.Index)
	return p
}

func (n network) label(campus bool) string {
	if n.IP == "" {
		return noRoute
	}
	if campus {
		return "扬大校园网 · " + n.medium
	}
	if n.medium == "Wi-Fi" {
		s := strings.ToLower(n.profile)
		for _, hint := range []string{"热点", "hotspot", "iphone", "androidap"} {
			if strings.Contains(s, hint) {
				return "疑似手机热点 · Wi-Fi"
			}
		}
		if strings.Contains(s, "home") || strings.Contains(s, "家庭") {
			return "疑似家庭 Wi-Fi"
		}
	}
	return "普通网络 · " + n.medium
}

// A route change invalidates the current portal URL, even on the same adapter.
type watcher struct {
	path       network
	last, wake time.Time
	reason     string
}

func (w *watcher) due(now time.Time, p network, resume bool, every time.Duration) bool {
	w.reason = ""
	switch {
	case resume && now.Sub(w.wake) > 3*time.Second:
		w.wake = now
		w.reason = "睡眠唤醒"
	case !w.last.IsZero() && p != w.path:
		w.reason = "网络切换"
	case now.Sub(w.last) < every:
		return false
	}
	w.path, w.last = p, now
	return true
}

var wake = make(chan struct{}, 1)
var routeChanged = make(chan struct{})

func monitor() {
	tick := time.NewTicker(5 * time.Second)
	defer tick.Stop()
	var w watcher
	var last time.Time
	var pending bool
	for {
		resume := false
		if !last.IsZero() {
			select {
			case <-wake:
				resume = true
			case <-tick.C:
			}
		}
		now := time.Now()
		// Also catch a missed power notification when the tray was unavailable.
		if !last.IsZero() && now.Unix()-last.Unix() > 12 {
			resume = true
		}
		last = now
		p := currentNetwork()
		usage.Lock()
		usage.route = p.link
		usage.Unlock()
		mu.Lock()
		due := w.due(now, p, resume, period(state.Config))
		if w.reason != "" {
			changeShare(false)
			close(routeChanged)
			routeChanged = make(chan struct{})
			consentUntil = time.Time{}
			if !state.Paused {
				state.Recovery = w.reason + "，重新检测网络"
			}
		}
		if !state.AwaitClick && wireless.request(now, p, state.Config, state.Paused) {
			_, ok := wifi(wireless.saved.Index, wireless.saved.profile)
			state.Recovery = "无法恢复 Wi-Fi，请检查无线开关或手动连接"
			if ok {
				state.Recovery = "已请求 Windows 恢复校园 Wi-Fi，等待分配地址"
			}
		}
		if (pending || due) && !state.Paused {
			pending = !begin("auto")
		} else if state.Paused {
			pending = false
		}
		mu.Unlock()
	}
}

var campusPath network

func describe(p network, status string, matched bool, cfg Settings) {
	if p != campusPath {
		campusPath = network{}
	}
	if cfg.YZU && matched && status == jump && p.IP != "" {
		campusPath = p
	}
	state.Environment = p.label(cfg.YZU && p == campusPath)
	if !(cfg.Embedded && opened && status == jump && matched && state.Fault != "") {
		state.Fault, _ = diagnosis(status, matched)
	}
}

func stale(ch <-chan struct{}, p network) bool {
	select {
	case <-ch:
		return true
	default:
		return currentNetwork() != p
	}
}
func abandon() {
	state.Recovery = "网络切换或唤醒，已丢弃旧认证地址"
	state.Notice = state.Recovery
	state.Environment = "正在重新确认"
	state.Fault = "网络变化"
	consentUntil = time.Time{}
	finish()
}

// Only the last confirmed campus profile is eligible, and only during this run.
type wirelessRecovery struct {
	saved network
	next  time.Time
	tries int
}

var wireless wirelessRecovery

func (r *wirelessRecovery) remember(p network) {
	if p.medium == "Wi-Fi" && p.profile != "" {
		*r = wirelessRecovery{saved: p}
	}
}
func (r *wirelessRecovery) request(now time.Time, p network, cfg Settings, paused bool) bool {
	if p.IP != "" {
		if p.Index != r.saved.Index || p.profile != r.saved.profile {
			*r = wirelessRecovery{}
		} else {
			r.tries = 0
		}
		return false
	}
	if paused || !cfg.YZU || !cfg.Auto || !cfg.RestoreWiFi || r.saved.profile == "" || r.tries >= 2 || now.Before(r.next) {
		return false
	}
	r.tries++
	r.next = now.Add(30 * time.Second)
	return true
}
