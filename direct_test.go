package main

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestDirectQuery(t *testing.T) {
	ip := "10.2.3.4"
	raw := "wlanuserip=" + ip + "&ssid=A%2BB"
	entry := yzuPortal + "?" + raw
	if portalQuery(entry, ip) != raw || portalQuery("https://sso.yzu.edu.cn/login?service="+url.QueryEscape(entry), ip) != raw {
		t.Fatal("lost portal query")
	}
	for _, s := range []string{entry + "&ticket=T", entry + "&wlanuserip=" + ip, entry + "#fake", strings.Replace(entry, ".20/", ".200/", 1), demoPortal, entry + "&token=test", entry + "&password=secret"} {
		if portalQuery(s, ip) != "" {
			t.Fatal("untrusted entry")
		}
	}
}
func TestPortalHTTPS(t *testing.T) {
	const query = "wlanuserip=10.2.3.4&ssid=lab%2B"
	var calls atomic.Int32
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if r.Method != "POST" || r.Host != "10.245.2.20" || r.URL.RequestURI() != "/eportal/InterFace.do?method=login" || r.TLS == nil ||
			r.PostFormValue("password") != "dummy&+%" || r.PostFormValue("queryString") != query || r.PostFormValue("service") != carriers[2] {
			t.Error("wrong target or form")
		}
		switch r.PostFormValue("userId") {
		case "ok":
			fmt.Fprint(w, `{"result":"success"}`)
		case "reject":
			fmt.Fprint(w, `{"result":"fail","message":"dummy"}`)
		case "limit":
			w.WriteHeader(429)
		case "redirect":
			http.Redirect(w, r, "https://other.invalid/", 307)
		case "missing":
			w.WriteHeader(404)
		case "unknown":
			fmt.Fprint(w, "bad reply")
		}
	}))
	defer srv.Close()
	tr := srv.Client().Transport.(*http.Transport).Clone()
	tr.TLSClientConfig.ServerName = "127.0.0.1"
	tr.DialContext = func(ctx context.Context, network, addr string) (net.Conn, error) {
		if addr != "10.245.2.20:443" {
			t.Error("unexpected network destination")
		}
		return (&net.Dialer{}).DialContext(ctx, network, srv.Listener.Addr().String())
	}
	defer tr.CloseIdleConnections()
	for id, want := range map[string]byte{"ok": 'x', "reject": 'q', "limit": 'q', "redirect": 'n', "missing": 'n', "unknown": 'z'} {
		if got := postPortal(tr, query, carriers[2], id, "dummy&+%"); got != want {
			t.Errorf("%s got %c", id, got)
		}
	}
	bad := tr.Clone()
	bad.TLSClientConfig.ServerName = "wrong.invalid"
	if postPortal(bad, query, carriers[2], "ok", "dummy&+%") != 'n' || calls.Load() != 6 {
		t.Fatal("certificate mismatch or redirect leaked credentials")
	}
}
func TestRetryPolicy(t *testing.T) {
	old, op, ts, m, a := state, opened, lastOpen, misses, retryAt
	defer func() { state, opened, lastOpen, misses, retryAt = old, op, ts, m, a }()
	cfg, _ := parseSettings(Settings{YZU: true, Auto: true, Embedded: true, Carrier: carriers[2]})
	if period(cfg) != 15*time.Second || period(Settings{}) != 5*time.Minute {
		t.Fatal("default period")
	}
	cfg.CheckSeconds = 10
	if _, err := parseSettings(cfg); err != nil || period(cfg) != 10*time.Second {
		t.Fatal("period")
	}
	if _, err := parseSettings(Settings{YZU: true, CheckSeconds: -1}); err == nil {
		t.Fatal("invalid period")
	}
	state.Config = cfg
	state.Paused = false
	resetRetry()
	now := time.Now()
	for i := 1; i <= 8; i++ {
		retryLater('c', now)
		wait := 15 * time.Second
		if i == 8 {
			wait = time.Minute
		}
		if shouldOpen(jump, true, now.Add(wait-1)) || !shouldOpen(jump, true, now.Add(wait)) {
			t.Fatalf("retry %d", i)
		}
		now = now.Add(wait)
	}
	for _, code := range []byte("GKRqz") {
		retryLater(code, now)
		if shouldOpen(jump, true, now.Add(time.Hour)) {
			t.Fatal("unexpected credential retry")
		}
	}
	resetRetry()
	state.Paused = true
	if shouldOpen(jump, true, now) {
		t.Fatal("paused")
	}
}
func TestDirectFlow(t *testing.T) {
	oldAccount := accountReady
	defer func() { accountReady = oldAccount }()
	accountReady = func() bool { return true }
	old, op, ts, m, a, seq := state, opened, lastOpen, misses, retryAt, attempt
	defer func() {
		state, opened, lastOpen, misses, retryAt, attempt = old, op, ts, m, a, seq
		directLogin = tryPortal
		inspectNetwork = check
		openEmbedded = startAuth
		delay = time.Sleep
	}()
	cfg, _ := parseSettings(Settings{YZU: true, Auto: true, Embedded: true, Carrier: carriers[2]})
	state.Config = cfg
	state.Paused = false
	delay = func(time.Duration) {}
	for _, test := range []struct {
		code                   byte
		restored, web, blocked bool
	}{
		{'x', true, false, false}, {'x', false, false, false}, {'n', true, true, false}, {'n', false, true, false}, {'q', false, false, true}, {'z', false, false, true},
	} {
		resetRetry()
		checks, requests, windows := 0, 0, 0
		inspectNetwork = func(string) (string, bool, string) {
			checks++
			if checks > 2 && test.restored {
				return online, false, ""
			}
			return jump, true, demoPortal
		}
		directLogin = func(raw, svc string) byte {
			if raw != demoPortal || svc != carriers[2] {
				t.Fatal("stale request")
			}
			requests++
			return test.code
		}
		openEmbedded = func(_ Settings, id uint64, _ string) (func(), <-chan struct{}, error) {
			windows++
			receive(id, 'V')
			receive(id, 'c')
			ch := make(chan struct{})
			close(ch)
			return func() {}, ch, nil
		}
		perform("auto", cfg)
		if (state.Status == online) != test.restored || opened != test.blocked || requests != 1 || (windows == 1) != test.web || state.Waiting || strings.Contains(authReport(), "wlanuserip") {
			t.Fatalf("flow %+v, %s", test, authReport())
		}
		if !test.restored && !test.blocked {
			retryAt = time.Now().Add(-time.Second)
			checks = 0
			perform("auto", cfg)
			if requests != 2 {
				t.Fatal("retry stalled")
			}
		}
	}
}
