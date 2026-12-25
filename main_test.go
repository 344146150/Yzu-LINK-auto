package main

import (
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestProbe(t *testing.T) {
	for _, v := range []struct {
		code       int
		body, want string
	}{{204, "", "正常"}, {302, "", "跳转"}, {200, "login", "响应异常"}, {500, "", "响应异常"}} {
		s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Location", "/")
			w.WriteHeader(v.code)
			io.WriteString(w, v.body)
		}))
		if probe(s.URL, 204, "") != v.want {
			t.Fatal(v)
		}
		s.Close()
	}
}
func TestForeignOrigin(t *testing.T) {
	w := httptest.NewRecorder()
	r := httptest.NewRequest("POST", base+"/pause", nil)
	r.Header.Set("Origin", "https://example.com")
	r.Header.Set("X-Local", "1")
	serve(w, r)
	if w.Code != 403 {
		t.Fatal(w.Code)
	}
}
