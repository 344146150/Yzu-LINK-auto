package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestStages(t *testing.T) {
	good := "https://sso.yzu.edu.cn/login?service=https%3A%2F%2Fsso.yzu.edu.cn%2Foauth2.0%2FcallbackAuthorize%3Fclient_id%3Ddemo"
	if stage(good) != 1 || stage(yzuPortal+";jsessionid=demo?x=1") != 2 {
		t.Fatal("stage")
	}
	for _, u := range []string{strings.Replace(good, "https:", "http:", 1), strings.Replace(good, ".cn/", ".cn.invalid/", 1), strings.Replace(good, ".cn%2F", ".cn.invalid%2F", 1), yzuPortal + ".invalid"} {
		if stage(u) != 0 {
			t.Fatal("untrusted")
		}
	}
	for _, v := range carriers {
		cfg, e := parseSettings(Settings{YZU: true, Embedded: true, Mobile: true, Carrier: v})
		if e != nil || cfg.Mobile || cfg.Carrier != v || strings.Contains(carrierJS(v), "chrome.runtime") || !strings.Contains(carrierJS(v), "const label="+js(v)) {
			t.Fatal(v)
		}
		if p := os.Getenv("MOCK_OUT"); p != "" {
			os.WriteFile(filepath.Join(p, v+".js"), []byte(carrierJS(v)), 0600)
		}
	}
	if _, e := parseSettings(Settings{YZU: true, Embedded: true, Carrier: "unknown"}); e == nil {
		t.Fatal("invalid")
	}
	prev := configFile
	defer func() { configFile = prev }()
	configFile = filepath.Join(t.TempDir(), "settings.json")
	if !arm() || arm() {
		t.Fatal("repeat")
	}
}
