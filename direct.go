package main

import (
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/http/httptrace"
	"net/url"
	"os"
	"strings"
	"sync/atomic"
	"time"
)

// Use only the current device's portal query. Never post to a redirect-supplied host.
func portalQuery(entry, ip string) string {
	if stage(entry) == 1 {
		u, _ := url.Parse(entry)
		entry = u.Query().Get("service")
	}
	if stage(entry) != 2 || net.ParseIP(ip) == nil {
		return ""
	}
	u, _ := url.Parse(entry)
	q, err := url.ParseQuery(u.RawQuery)
	if err != nil || len(q["wlanuserip"]) != 1 || q.Get("wlanuserip") != ip {
		return ""
	}
	for k := range q {
		switch strings.ToLower(k) {
		case "ticket", "password", "token", "code", "jsessionid":
			return ""
		}
	}
	return u.RawQuery
}

var directLogin = tryPortal

func tryPortal(entry, service string) byte {
	query := portalQuery(entry, routeInfo().IP)
	if query == "" || !validCarrier(service) || configFile == "" {
		return 'n'
	}
	if _, err := os.Stat(guard()); err == nil {
		return 'n'
	}
	account, password := readCredential()
	if account == "" || password == "" || !arm() {
		return 'n'
	}
	result := postPortal(&http.Transport{DisableKeepAlives: true, TLSHandshakeTimeout: 4 * time.Second}, query, service, account, password)
	if result == 'n' || result == 'x' {
		os.Remove(guard())
	}
	return result
}

// A failed handshake permits the web fallback. An uncertain POST must not be repeated.
func postPortal(transport http.RoundTripper, query, service, account, password string) byte {
	const endpoint = "https://10.245.2.20/eportal/InterFace.do?method=login"
	form := url.Values{"userId": {account}, "password": {password}, "service": {service}, "queryString": {query},
		"passwordEncrypt": {"false"}, "operatorPwd": {""}, "operatorUserId": {""}, "validcode": {""}}
	req, err := http.NewRequest(http.MethodPost, endpoint, strings.NewReader(form.Encode()))
	if err != nil {
		return 'n'
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Accept", "application/json")
	var connected atomic.Bool
	trace := &httptrace.ClientTrace{GotConn: func(httptrace.GotConnInfo) { connected.Store(true) }}
	client := http.Client{Transport: transport, Timeout: 7 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	r, err := client.Do(req.WithContext(httptrace.WithClientTrace(req.Context(), trace)))
	if err != nil {
		if connected.Load() {
			return 'z'
		}
		return 'n'
	}
	defer r.Body.Close()
	switch r.StatusCode {
	case 404, 405, 501, 301, 302, 303, 307, 308:
		return 'n'
	case 401, 403, 429:
		return 'q'
	case 200:
		var reply struct{ Result string }
		data, err := io.ReadAll(io.LimitReader(r.Body, 64<<10))
		if err == nil && json.Unmarshal(data, &reply) == nil {
			switch strings.ToLower(reply.Result) {
			case "success":
				return 'x'
			case "fail", "failed", "failure":
				return 'q'
			}
		}
		if strings.HasPrefix(strings.TrimSpace(string(data)), "<") {
			return 'n'
		}
	}
	return 'z'
}
