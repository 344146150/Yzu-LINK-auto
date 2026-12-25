package main

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"
)

type link struct {
	IP, Name string
	Index    int
}

func routeInfo() link {
	c, e := net.Dial("udp4", "223.5.5.5:53")
	if e != nil {
		return link{}
	}
	defer c.Close()
	a := c.LocalAddr().(*net.UDPAddr).IP
	ifaces, _ := net.Interfaces()
	for _, i := range ifaces {
		if i.Flags&net.FlagUp == 0 {
			continue
		}
		aa, _ := i.Addrs()
		for _, ip := range aa {
			if n, ok := ip.(*net.IPNet); ok && n.IP.Equal(a) {
				return link{a.String(), i.Name, i.Index}
			}
		}
	}
	return link{IP: a.String()}
}

type report struct {
	Link                                                                link
	Gateway, DNS, MS, Mi, Elapsed, Advice, Fault, Environment, Recovery string
}

const noRoute = "未接入网络"

func diagnosis(status string, confirmed bool) (string, string) {
	switch {
	case status == online:
		return "正常", "两个检测点均可访问。"
	case status == noRoute:
		return "无可用网络", "等待网线、Wi-Fi 或 IPv4 地址恢复。"
	case strings.HasPrefix(status, "部分可达"):
		return "部分可达", "仅一个站点正常，继续监测，避免重复认证。"
	case status == jump && confirmed:
		return "校园网待认证", "已识别学校入口，请查看认证过程。"
	case status == jump:
		return "其他认证门户", "未确认学校入口，已跳过自动认证。"
	case status == "DNS 解析失败":
		return status, "域名解析失败，请检查 DNS，程序会重新检测。"
	default:
		return "外网不可达", "请检查网关、代理或上游网络，暂不提交账号。"
	}
}
func advice(status, fault string, q quality, starts int) string {
	if status == "等待检测" {
		return "正在确认网络，首次检测后显示建议。"
	}
	if status != online {
		if status == jump && fault != "" && fault != "校园网待认证" && fault != "其他认证门户" {
			return fault + "。请在认证过程中核对最后一步，避免重复提交。"
		}
		_, msg := diagnosis(status, fault == "校园网待认证")
		return msg
	}
	switch {
	case q.Sent >= 5 && q.Sent == q.Lost:
		return "两个站点可达，但 ICMP 无应答，可能受网络策略限制。暂不评分。"
	case q.Sent >= 5 && q.Lost*10 >= q.Sent:
		return "探测丢包较多。暂停大流量任务后复测，并比较有线与无线连接。"
	case q.Jitter > 30 || q.Average > 150:
		return "延迟或抖动偏高。请检查后台下载和 Wi-Fi 信号，再进行测速。"
	case starts >= 3:
		return "今天反复断网。可在连接记录中对照 IP 变化与掉线时间，检查网线或无线漫游。"
	default:
		return "两个检测点均可访问。若只有个别应用异常，请检查其代理和服务状态。"
	}
}

func diagnose() report {
	var r report
	var mi, ms result
	var wg sync.WaitGroup
	wg.Add(3)
	go func() { defer wg.Done(); mi = inspect("http://connect.rom.miui.com/generate_204", 204, "") }()
	go func() {
		defer wg.Done()
		ms = inspect("http://www.msftconnecttest.com/connecttest.txt", 200, "Microsoft Connect Test")
	}()
	go func() {
		defer wg.Done()
		ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
		defer cancel()
		name := "www.msftconnecttest.com"
		a, e := net.DefaultResolver.LookupHost(ctx, name)
		if e != nil || len(a) == 0 {
			r.DNS = "解析失败"
			return
		}
		r.DNS = "解析成功"
		start := time.Now()
		c, e := (&net.Dialer{}).DialContext(ctx, "tcp", net.JoinHostPort(a[0], "80"))
		if e == nil {
			r.Elapsed = strconv.FormatInt(time.Since(start).Milliseconds(), 10) + " ms"
			c.Close()
		}
	}()
	p := currentNetwork()
	r.Link, r.Gateway = p.link, p.gateway
	wg.Wait()
	r.Mi, r.MS = mi.label, ms.label
	status := classify(mi, ms)
	if r.Link.IP == "" {
		status = noRoute
	} else if strings.HasPrefix(status, "网络异常") && r.DNS == "解析失败" {
		status = "DNS 解析失败"
	}
	mu.Lock()
	cfg := state.Config
	r.Recovery = state.Recovery
	known := p == campusPath
	hold, problem, notice := opened, state.Fault, state.Notice
	mu.Unlock()
	match := sameHost(mi.loc, cfg.Portal) && sameHost(ms.loc, cfg.Portal)
	if cfg.YZU {
		match = !otherPortal(mi) && !otherPortal(ms) && (stage(mi.loc) != 0 || stage(ms.loc) != 0)
	}
	r.Environment = p.label(cfg.YZU && (known || match && status == jump))
	r.Fault, r.Advice = diagnosis(status, match)
	if hold && cfg.Embedded && status == jump && match && notice != "" && problem != "" {
		r.Fault, r.Advice = problem, notice
	}
	return r
}

var testingLink = make(chan struct{}, 1)

type rates struct{ Down, Up float64 }

// A one-shot transfer. Include setup and response time, and reject portal redirects.
func measure(ctx context.Context, endpoint string) rates {
	c := http.Client{Timeout: 12 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	var v rates
	req, e := http.NewRequestWithContext(ctx, "GET", endpoint+"/__down?bytes=4194304", nil)
	if e != nil {
		return v
	}
	req.Header.Set("Accept-Encoding", "identity")
	req.Header.Set("Cache-Control", "no-cache")
	start := time.Now()
	r, e := c.Do(req)
	if e != nil {
		return v
	}
	n, e := io.Copy(io.Discard, io.LimitReader(r.Body, 4194305))
	r.Body.Close()
	if e != nil || n != 4194304 || r.StatusCode != 200 || !strings.HasPrefix(r.Header.Get("Content-Type"), "application/octet-stream") {
		return v
	}
	v.Down = float64(n) * 8e-6 / time.Since(start).Seconds()
	req, e = http.NewRequestWithContext(ctx, "POST", endpoint+"/__up", bytes.NewReader(make([]byte, 1<<20)))
	if e != nil {
		return v
	}
	req.Header.Set("Content-Type", "application/octet-stream")
	start = time.Now()
	r, e = c.Do(req)
	if e == nil {
		r.Body.Close()
		if r.StatusCode == 200 && !strings.HasPrefix(r.Header.Get("Content-Type"), "text/html") {
			v.Up = 1048576 * 8e-6 / time.Since(start).Seconds()
		}
	}
	return v
}

func metrics(w http.ResponseWriter, r *http.Request) bool {
	path := r.URL.Path
	switch path {
	case "/apps", "/speed":
		select {
		case testingLink <- struct{}{}:
			defer func() { <-testingLink }()
		default:
			http.Error(w, "请等待当前检测完成", 409)
			return true
		}
		ctx, cancel := context.WithTimeout(r.Context(), 25*time.Second)
		defer cancel()
		if path == "/speed" {
			json.NewEncoder(w).Encode(measure(ctx, "https://speed.cloudflare.com"))
		} else if b := appUsage(ctx); b != nil {
			w.Write(b)
		} else {
			http.Error(w, "系统统计不可用", 503)
		}
	case "/statistics":
		w.Header().Set("Content-Type", "application/json")
		w.Write(usage.summary())
	case "/traffic":
		usage.Lock()
		usage.liveUntil = time.Now().Add(3 * time.Second)
		v := usage.speed
		usage.Unlock()
		json.NewEncoder(w).Encode(v)
	case "/address":
		json.NewEncoder(w).Encode(routeInfo())
	case "/events":
		json.NewEncoder(w).Encode(book.snapshot())
	case "/diagnose":
		select {
		case testingLink <- struct{}{}:
			defer func() { <-testingLink }()
			json.NewEncoder(w).Encode(diagnose())
		default:
			http.Error(w, "诊断进行中", 409)
		}
	default:
		return false
	}
	return true
}
