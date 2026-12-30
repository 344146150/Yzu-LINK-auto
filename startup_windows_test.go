package main

import (
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestStartupRoundTrip(t *testing.T) {
	path := fmt.Sprintf(`Software\CampusLink-Test-%d`, time.Now().UnixNano())
	defer func() {
		if err := reg("delete", `HKCU\`+path, "/f").Run(); err != nil {
			t.Error(err)
		}
	}()
	for _, exe := range []string{`C:\旧目录\Campus Link.exe`, `C:\新目录\Campus Link.exe`} {
		if err := writeStartup(path, exe, true); err != nil {
			t.Fatal(err)
		}
		if got, err := readStartup(path); err != nil || got != `"`+exe+`" --background` {
			t.Fatal(got, err)
		}
	}
	for range 2 {
		if err := writeStartup(path, "", false); err != nil {
			t.Fatal(err)
		}
	}
}

func TestLocalAccountSlots(t *testing.T) {
	old, previous, file := credentialPrefix, state, configFile
	oldOpened, oldRetry, oldMisses := opened, retryAt, misses
	credentialPrefix = fmt.Sprintf("CampusLink-Test/%d", time.Now().UnixNano())
	configFile = filepath.Join(t.TempDir(), "settings.json")
	state.Config.Slot = 0
	defer func() {
		for i := range 5 {
			deleteAccount(i)
		}
		credentialPrefix, state, configFile = old, previous, file
		opened, retryAt, misses = oldOpened, oldRetry, oldMisses
	}()
	post := func(op string, i int, user string) *httptest.ResponseRecorder {
		r := httptest.NewRequest("POST", base+"/"+op, strings.NewReader(fmt.Sprintf(`{"User":%q,"Password":"dummy-value"}`, user)))
		r.Header.Set("Origin", base)
		r.Header.Set("X-Local", "1")
		r.Header.Set("X-Slot", fmt.Sprint(i))
		w := httptest.NewRecorder()
		serve(w, r)
		return w
	}
	for i := range 5 {
		if w := post("account", i, fmt.Sprint(i)); w.Header().Get("X-Saved") != "1" {
			t.Fatal(w.Body.String())
		}
	}
	if post("account", 5, "extra").Code != 400 {
		t.Fatal("sixth slot accepted")
	}
	post("account", 4, "updated")
	w := post("accounts", 0, "")
	var names []string
	if json.Unmarshal(w.Body.Bytes(), &names) != nil || strings.Join(names, ",") != "0,1,2,3,updated" || strings.Contains(w.Body.String(), "dummy-value") {
		t.Fatal("unexpected list")
	}
	if id, pw := credentialData(4, false); id != "updated" || pw != "dummy-value" {
		t.Fatal("wrong credential")
	}
	if !deleteAccount(4) || accountName(4) != "" {
		t.Fatal("delete")
	}
	post("account", 4, "reused")
	if accountName(4) != "reused" || accountName(0) != "0" || state.Config.Slot != 0 {
		t.Fatal("slot isolation")
	}
}
