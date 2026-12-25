package main

import (
	"net/http/httptest"
	"testing"
	"time"
)

func TestYzu(t *testing.T) {
	cfg, _ := parseSettings(Settings{YZU: true, Portal: "https://bad.example/?token=example", Mobile: true, Auto: true, Submit: true})
	if target(cfg) != landing || cfg.Portal != yzuPortal || cfg.Submit {
		t.Fatal(cfg)
	}
	if !yzuRedirect(yzuPortal+";jsessionid=demo?x=1") || !yzuRedirect("https://sso.yzu.edu.cn/login?service=example") || yzuRedirect("https://sso.yzu.edu.cn.bad/login") || yzuRedirect("http://10.245.2.20/other") {
		t.Fatal("redirect")
	}
	prev := state
	defer func() { state = prev }()
	state.Config = cfg
	state.Waiting = true
	consentUntil = time.Now().Add(time.Minute)
	for _, want := range []string{"allow", "off"} {
		w := httptest.NewRecorder()
		r := httptest.NewRequest("POST", base+"/mobile-once", nil)
		r.Header.Set("Origin", "chrome-extension://aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa")
		r.Header.Set("X-Local", "1")
		serve(w, r)
		if w.Body.String() != want {
			t.Fatal(w.Body.String())
		}
	}
}
