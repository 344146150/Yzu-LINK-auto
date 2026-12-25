package main

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"
)

const demoPortal = yzuPortal + "?wlanuserip=demo%2Bdata&wlanacname=sample&ssid=sample"

func TestRecordingLogin(t *testing.T) {
	const login = "https://sso.yzu.edu.cn/login?service="
	live := login + url.QueryEscape(demoPortal)
	if stage(live) != 1 {
		t.Error("video: valid SSO returning directly to the campus portal was ignored")
	}
	for _, bad := range []string{live + "&service=bad", login + url.QueryEscape(yzuPortal+".fake"), login + url.QueryEscape("http://10.245.2.20@other.invalid/eportal/index.jsp"), login + url.QueryEscape("http://10.245.2.20:81/eportal/index.jsp"), login + url.QueryEscape(yzuPortal+"#wrong"), live + "#wrong"} {
		if stage(bad) != 0 {
			t.Error("untrusted SSO callback")
		}
	}
}
func TestRecordingHTML(t *testing.T) {
	for _, markup := range []string{"<script>top.location.href='%s'</script>", "<meta http-equiv='refresh' content='0;url=%s'>", "<script>location.replace(\"%s\")</script>"} {
		s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			fmt.Fprint(w, strings.Repeat(" ", 650))
			fmt.Fprintf(w, markup, strings.ReplaceAll(demoPortal, "&", "&amp;"))
		}))
		r := inspect(s.URL, 204, "")
		s.Close()
		if r.loc != demoPortal || r.label != "跳转" {
			t.Errorf("portal HTML redirect lost: %s", r.label)
		}
	}
}

func TestCampusDiscovery(t *testing.T) {
	down := result{"无响应", ""}
	healthy := result{"正常", ""}
	portal := result{"跳转", demoPortal}
	bad := result{"跳转", "https://sso.yzu.edu.cn.fake/login"}
	for _, c := range []struct {
		name  string
		a, b  result
		from  string
		match bool
	}{
		{"only-microsoft", down, portal, "", true},
		{"only-xiaomi", portal, down, "", true},
		{"windows-redirect", down, down, landing, true},
		{"portal-ip", down, down, "http://123.123.123.123", true},
		{"local-portal-when-dns-fails", down, down, yzuPortal, true},
		{"unknown-network", bad, down, "", false},
		{"no-link", down, down, "", false},
		{"healthy", healthy, healthy, landing, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			s, found, entry := campusResult(c.a, c.b, func(where string, _ int, _ string) result {
				if where == c.from {
					return portal
				}
				return down
			})
			if found != c.match || found && (entry != demoPortal || s != jump) || !found && entry != "" {
				t.Fatal("discovery decision")
			}
		})
	}
}

func TestAutoUsesLatestPortal(t *testing.T) {
	oldAccount := accountReady
	defer func() { accountReady = oldAccount }()
	accountReady = func() bool { return true }
	prior, oldOpen, oldTime, oldAttempt := state, opened, lastOpen, attempt
	defer func() {
		state, opened, lastOpen, attempt = prior, oldOpen, oldTime, oldAttempt
		openEmbedded = startAuth
		inspectNetwork = check
		delay = time.Sleep
	}()
	cfg, _ := parseSettings(Settings{YZU: true, Auto: true, Embedded: true, Carrier: carriers[2]})
	state.Config = cfg
	state.Paused = false
	opened = false
	lastOpen = time.Now()
	count, windows := 0, 0
	delay = func(time.Duration) {}
	inspectNetwork = func(string) (string, bool, string) {
		count++
		switch count {
		case 1:
			return "网络异常", false, ""
		case 2:
			return jump, true, demoPortal
		default:
			return online, false, ""
		}
	}
	openEmbedded = func(c Settings, id uint64, entry string) (func(), <-chan struct{}, error) {
		windows++
		if entry != demoPortal || c.Carrier != carriers[2] {
			t.Fatal("stale portal or carrier")
		}
		receive(id, 'W')
		receive(id, 'V')
		receive(id, 'b')
		done := make(chan struct{})
		close(done)
		return func() {}, done, nil
	}
	perform("auto", cfg)
	if windows != 1 || state.Status != online || state.Waiting || opened || !strings.Contains(authReport(), messages['O']) || strings.Contains(authReport(), "wlanuserip") {
		t.Fatal("unexpected automatic recovery or diagnostic data")
	}
}
