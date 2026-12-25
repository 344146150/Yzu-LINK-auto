package main

import (
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestClickGate(t *testing.T) {
	prev, old, route := state, accountReady, currentNetwork
	defer func() { state, accountReady, currentNetwork = prev, old, route }()
	state.Config = Settings{YZU: true, Embedded: true, Carrier: carriers[0], Mode: "smart"}
	state.Busy = false
	state.Status = noRoute
	currentNetwork = func() network { return network{} }
	for _, ready := range []bool{false, true} {
		accountReady = func() bool { return ready }
		r := httptest.NewRequest("POST", base+"/connect", nil)
		r.Header.Set("Origin", base)
		r.Header.Set("X-Local", "1")
		w := httptest.NewRecorder()
		serve(w, r)
		want := "请先配置账号密码"
		if ready {
			want = "尚未接入网络"
		}
		if w.Code != 409 || !strings.Contains(w.Body.String(), want) || state.Busy {
			t.Fatal(w.Code, w.Body.String())
		}
	}
}

func TestCampusOnlyClick(t *testing.T) {
	prevOpened, prevTime := opened, lastOpen
	defer func() { opened, lastOpen = prevOpened, prevTime }()
	prev, old, route, probe, wait, web, login := state, accountReady, currentNetwork, inspectNetwork, delay, openEmbedded, directLogin
	defer func() {
		state, accountReady, currentNetwork, inspectNetwork, delay, openEmbedded, directLogin = prev, old, route, probe, wait, web, login
	}()
	state.Config = Settings{YZU: true, Embedded: true, Carrier: carriers[0], Mode: "smart", Auto: true}
	currentNetwork = func() network { return network{link: link{IP: "10.0.0.1", Index: 1}} }
	delay = func(time.Duration) {}
	directLogin = func(string, string) byte { t.Fatal("unexpected submission"); return 'n' }
	openEmbedded = func(Settings, uint64, string) (func(), <-chan struct{}, error) {
		t.Fatal("unexpected window")
		return nil, nil, nil
	}
	for _, v := range []struct {
		ready, match bool
		action       string
	}{{true, false, "connect"}, {false, true, "auto"}, {false, true, "connect"}} {
		resetRetry()
		accountReady = func() bool { return v.ready }
		inspectNetwork = func(string) (string, bool, string) {
			if v.match {
				return jump, true, demoPortal
			}
			return jump, false, ""
		}
		perform(v.action, state.Config)
	}
}
