package main

import (
	"embed"
	"errors"
	"html"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

const yzuPortal = "http://10.245.2.20/eportal/index.jsp"

func yzuRedirect(link string) bool {
	u, e := url.Parse(link)
	if e != nil || u.User != nil || u.Scheme != "http" && u.Scheme != "https" {
		return false
	}
	return u.Host == "10.245.2.20" && strings.HasPrefix(u.Path, "/eportal/") || u.Scheme == "https" && u.Host == "sso.yzu.edu.cn" && u.Path == "/login"
}

// Read only explicit redirect targets. Never evaluate a probe's HTML.
var redirectPattern = regexp.MustCompile("(?i)(?:\\blocation(?:\\.href)?\\s*=\\s*|\\blocation\\.(?:assign|replace)\\s*\\(\\s*|\\burl\\s*=\\s*)['\"]?(https?://[^\\s'\"<>]+)")

func portalInHTML(s string) string {
	s = html.UnescapeString(strings.ReplaceAll(s, "\\/", "/"))
	for _, m := range redirectPattern.FindAllStringSubmatch(s, 16) {
		if stage(m[1]) != 0 {
			return m[1]
		}
	}
	return ""
}

//go:embed mobile/*
var files embed.FS

func exportMobile() error {
	if configFile == "" {
		return errors.New("unavailable")
	}
	d := filepath.Join(filepath.Dir(configFile), "YZU-Mobile")
	if e := os.MkdirAll(d, 0700); e != nil {
		return e
	}
	for _, name := range []string{"manifest.json", "worker.js", "choose.js"} {
		b, e := files.ReadFile("mobile/" + name)
		if e != nil {
			return e
		}
		if e = os.WriteFile(filepath.Join(d, name), b, 0600); e != nil {
			return e
		}
	}
	return launch(d)
}

var consentUntil time.Time

func mobileOnce(w http.ResponseWriter, r *http.Request) {
	o, e := url.Parse(r.Header.Get("Origin"))
	if e != nil || o.Scheme != "chrome-extension" || len(o.Host) != 32 || r.Method != "POST" || r.Header.Get("X-Local") != "1" {
		http.Error(w, "denied", 403)
		return
	}
	mu.Lock()
	defer mu.Unlock()
	if state.Waiting && state.Config.YZU && state.Config.Mobile && time.Now().Before(consentUntil) {
		consentUntil = time.Time{}
		w.Write([]byte("allow"))
		return
	}
	w.Write([]byte("off"))
}
