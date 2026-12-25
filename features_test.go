package main

import (
	"net"
	"strings"

	"context"
	"io"
	"net/http"
	"net/http/httptest"

	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestAccountIsolation(t *testing.T) {
	old, file := state.Config, configFile
	defer func() { state.Config = old; configFile = file }()
	configFile = filepath.Join(t.TempDir(), "settings.json")
	for i := 0; i < 5; i++ {
		s, e := parseSettings(Settings{YZU: true, Slot: i, Quiet: true})
		if e != nil || s.Slot != i || !s.Quiet {
			t.Fatal("configuration lost", s)
		}
		state.Config = s
		if !arm() || arm() {
			t.Fatal("overlapping login guard", i)
		}
	}
	if _, e := os.Stat(filepath.Join(filepath.Dir(configFile), "auth.pending")); e != nil {
		t.Fatal("legacy guard")
	}
	for _, i := range []int{-1, 5} {
		if _, e := parseSettings(Settings{YZU: true, Slot: i}); e == nil {
			t.Fatal("invalid slot")
		}
	}
}
func TestAlertEdges(t *testing.T) {
	var a alerts
	now := time.Now()
	for i, status := range []string{noRoute, online, "部分可达", jump, noRoute, online, jump, online} {
		got := a.change(status, now.Add(time.Duration(i)*time.Second))
		if got != (i == 3 || i == 5) {
			t.Fatal(i, status, got)
		}
	}
}

func TestThroughput(t *testing.T) {
	for _, bad := range []bool{false, true} {
		s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if bad {
				http.Redirect(w, r, "/login", 302)
				return
			}
			if r.Method == "GET" {
				w.Header().Set("Content-Type", "application/octet-stream")
				w.Write(make([]byte, 4<<20))
				return
			}
			if n, _ := io.Copy(io.Discard, r.Body); n != 1<<20 {
				w.WriteHeader(400)
			}
		}))
		v := measure(context.Background(), s.URL)
		s.Close()
		if bad && (v.Down != 0 || v.Up != 0) || !bad && (v.Down <= 0 || v.Up <= 0) {
			t.Fatal("invalid result", v)
		}
	}
}
func TestToolOrigin(t *testing.T) {
	for _, path := range []string{"/apps", "/speed", "/share", "/unshare", "/account", "/forget"} {
		w := httptest.NewRecorder()
		serve(w, httptest.NewRequest("POST", base+path, nil))
		if w.Code != 403 {
			t.Fatal(path, w.Code)
		}
	}
}

func TestReadOnlyPhone(t *testing.T) {
	_, subnet, _ := net.ParseCIDR("192.168.1.0/24")
	h := phoneView("/private-key", subnet, time.Now().Add(time.Minute))
	for _, v := range []struct {
		method, path, ip string
		ok               bool
	}{
		{"GET", "/private-key", "192.168.1.5", true}, {"GET", "/private-key", "192.168.2.1", false}, {"GET", "/state", "192.168.1.5", false}, {"POST", "/private-key", "192.168.1.5", false}, {"GET", "/", "192.168.1.5", false}} {
		w := httptest.NewRecorder()
		r := httptest.NewRequest(v.method, "http://192.168.1.1"+v.path, nil)
		r.RemoteAddr = v.ip + ":3000"
		h.ServeHTTP(w, r)
		if (w.Code == 200) != v.ok || strings.Contains(w.Body.String(), "Config") || strings.Contains(w.Body.String(), "192.168.") {
			t.Fatal(v, w.Code)
		}
	}
}
func TestQualitySummary(t *testing.T) {
	var m meter
	now := time.Now()
	if m.quality().Score != -1 {
		t.Fatal("missing samples")
	}
	for i := 0; i < 5; i++ {
		m.ping(now, 20)
	}
	if m.quality().Score != 100 {
		t.Fatal(m.quality())
	}
	m.ping(now, -1)
	if s := m.quality().Score; s >= 90 || s < 0 {
		t.Fatal("loss not reflected", s)
	}
	m.check(now, false)
	for i := 0; i < 5; i++ {
		m.ping(now, -1)
	}
	if m.quality().Score != -1 {
		t.Fatal("filtered ICMP must not imply offline")
	}
}

func TestLocalAdvice(t *testing.T) {
	for _, v := range []struct {
		status string
		q      quality
		count  int
		want   string
	}{
		{"DNS 解析失败", quality{}, 4, "DNS"},
		{online, quality{Sent: 5, Lost: 5}, 0, "ICMP"},
		{online, quality{Sent: 20, Lost: 3}, 0, "丢包"},
		{online, quality{Sent: 20}, 3, "反复"},
	} {
		if s := advice(v.status, "", v.q, v.count); !strings.Contains(s, v.want) {
			t.Fatal(v, s)
		}
	}
}
