package main

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"net/http/httptest"
	"testing"
	"time"
)

func TestPortal(t *testing.T) {
	prev, op, ts := state, opened, lastOpen
	defer func() { state, opened, lastOpen = prev, op, ts }()
	opened = false
	lastOpen = time.Time{}
	for _, s := range []string{"http://login.example", "https://user:pass@host", "javascript:bad", "https://abc/*", "https://abc/a?token=x", "https://abc/#x"} {
		if _, e := parseSettings(Settings{Portal: s}); e == nil {
			t.Fatal(s)
		}
	}
	c, e := parseSettings(Settings{Portal: "https://Login.Example", Auto: true, Submit: true})
	if e != nil || target(c) != "https://login.example/#campuslink-once" || sameHost("http://login.example.fake/a", c.Portal) || !sameHost("http://login.example/x", c.Portal) {
		t.Fatal(c)
	}
	if interval != 300*time.Second {
		t.Fatal(interval)
	}
	state.Config = c
	n := time.Now()
	if shouldOpen(jump, false, n) || !shouldOpen(jump, true, n) || shouldOpen(jump, true, n.Add(time.Hour)) {
		t.Fatal("repeat")
	}
	shouldOpen("联网检测正常", false, n)
	if shouldOpen(jump, true, n.Add(time.Minute)) || !shouldOpen(jump, true, n.Add(time.Hour)) {
		t.Fatal("cooldown")
	}
	r := httptest.NewRecorder()
	addon(r, c.Portal)
	z, e := zip.NewReader(bytes.NewReader(r.Body.Bytes()), int64(r.Body.Len()))
	if e != nil || len(z.File) != 2 {
		t.Fatal(e)
	}
	f, _ := z.File[0].Open()
	var m map[string]any
	if json.NewDecoder(f).Decode(&m) != nil || m["manifest_version"] != float64(3) {
		t.Fatal(m)
	}
}
