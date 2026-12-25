package main

import (
	"crypto/rand"
	"fmt"
	"net"
	"net/http"
	"time"
)

// A separate listener cannot dispatch any of the desktop control routes.
func phoneView(path string, subnet *net.IPNet, until time.Time) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		host, _, _ := net.SplitHostPort(r.RemoteAddr)
		if r.Method != "GET" || r.URL.Path != path || !subnet.Contains(net.ParseIP(host)) || !time.Now().Before(until) {
			http.NotFound(w, r)
			return
		}
		mu.Lock()
		status := "等待检测"
		switch {
		case state.Paused:
			status = "监测已暂停"
		case state.Status == online:
			status = "网络正常"
		case state.Status == jump:
			status = "需要认证"
		case state.Status == noRoute:
			status = "网络未连接"
		case state.Status == "DNS 解析失败":
			status = "域名解析失败"
		case state.Status != "等待检测":
			status = "连接不稳定"
		}
		mu.Unlock()
		usage.Lock()
		v, q := usage.speed, usage.quality()
		usage.Unlock()
		speed, score := "等待网速采样", "等待质量采样"
		if v.OK {
			speed = "↓ " + speedText(v.Down) + "　↑ " + speedText(v.Up)
		}
		if q.Score >= 0 {
			score = fmt.Sprintf("网络质量 %d 分", q.Score)
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("Referrer-Policy", "no-referrer")
		w.Header().Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'; frame-ancestors 'none'")
		fmt.Fprintf(w, `<!doctype html><html lang="zh-CN"><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1"><meta http-equiv="refresh" content="5"><title>CampusLink</title><style>body{background:#18191b;color:#fff;font:16px system-ui;margin:12vh 7vw}h1{font-size:clamp(28px,8vw,56px);color:#8beacc}b{color:#ff956e}small{color:#bbb}</style><b>CampusLink　/　只读</b><h1>%s</h1><h2>%s</h2><p>%s</p><small>%s 更新 · %s 到期</small></html>`, status, speed, score, time.Now().Format("15:04:05"), until.Format("15:04:05"))
	}
}

var sharing *http.Server

// Called with mu held. Only a private IPv4 interface on this computer is eligible.
func changeShare(start bool) string {
	if sharing != nil {
		sharing.Close()
		sharing = nil
		state.ShareURL = ""
	}
	if !start {
		return ""
	}
	p := routeInfo()
	ip := net.ParseIP(p.IP)
	nic, e := net.InterfaceByIndex(p.Index)
	if e != nil || !ip.IsPrivate() {
		return ""
	}
	addrs, _ := nic.Addrs()
	for _, a := range addrs {
		n, ok := a.(*net.IPNet)
		if !ok || !n.IP.Equal(ip) {
			continue
		}
		l, e := net.Listen("tcp4", net.JoinHostPort(p.IP, "0"))
		if e != nil {
			return ""
		}
		key := "/" + rand.Text()[:12]
		until := time.Now().Add(10 * time.Minute)
		s := &http.Server{Handler: phoneView(key, n, until), ReadHeaderTimeout: 3 * time.Second, WriteTimeout: 5 * time.Second, IdleTimeout: 8 * time.Second, MaxHeaderBytes: 8192}
		sharing = s
		time.AfterFunc(time.Until(until), func() {
			mu.Lock()
			defer mu.Unlock()
			if sharing == s {
				changeShare(false)
			}
		})
		go s.Serve(l)
		state.ShareURL = "http://" + l.Addr().String() + key
		return state.ShareURL
	}
	return ""
}
