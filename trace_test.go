package main

import (
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestAuthTrace(t *testing.T) {
	prev := state
	defer func() { state = prev }()
	for _, m := range []string{"smart", "debug", "silent", ""} {
		c, e := parseSettings(Settings{Embedded: true, YZU: true, Carrier: carriers[2], Mode: m})
		if e != nil || modes[c.Mode] == "" {
			t.Fatal(m)
		}
	}
	if _, e := parseSettings(Settings{Embedded: true, YZU: true, Carrier: carriers[2], Mode: "other"}); e == nil {
		t.Fatal("unknown mode")
	}
	state.Config.Portal = "secret.example.invalid"
	state.Logs = []string{"secret"}
	state.Notice = "secret"
	state.Waiting = true
	for seq, expect := range map[string]byte{"WLSH": 'I', "WSLYVZH": 'Z', "WSLK": 'K', "WVb": 'D', "WVp": 'p', "WVg": 'g', "WVc": 'c', "WVm": 'm', "WVs": 's', "WVk": 'k', "WVi": 'i', "WVw": 'w', "WVf": 'f', "WSLQ": 'Q', "WSLHt": 't', "WSLHu": 'u', "WSLHl": 'l', "WSLHr": 'r', "WSLHv": 'v', "WSLHd": 'd', "WSLHo": 'o', "WSLHa": 'a', "WSLHj": 'j', "WLV": 'D', "WH": 'M', "WSGH": 'G', "WSCH": 'C', "WSLR": 'R', "F": 'F'} {
		resetTrace("silent")
		for _, k := range []byte(seq) {
			receive(attempt, k)
		}
		receive(attempt-1, 'F')
		if failure() != expect {
			t.Fatal(seq, failure())
		}
		traceStep(failure())
		r := httptest.NewRequest("POST", base+"/report", nil)
		r.Header.Set("Origin", base)
		r.Header.Set("X-Local", "1")
		w := httptest.NewRecorder()
		serve(w, r)
		if w.Code != 200 || strings.Contains(w.Body.String(), "secret") || !strings.Contains(w.Body.String(), messages[expect]) {
			t.Fatal("report")
		}
	}
}

func TestUnmatchedSilent(t *testing.T) {
	prev := state
	defer func() { state = prev; inspectNetwork = check; delay = time.Sleep; openURL = launch }()
	delay = func(time.Duration) {}
	inspectNetwork = func(string) (string, bool, string) { return jump, false, "" }
	openURL = func(string) error { t.Fatal("unexpected external browser"); return nil }
	state.Config = Settings{Embedded: true, YZU: true, Carrier: carriers[2], Mode: "silent", Auto: true}
	for _, action := range []string{"auto", "connect"} {
		perform(action, state.Config)
		if state.Busy || !strings.Contains(authReport(), messages['U']) {
			t.Fatal(authReport())
		}
	}
}
