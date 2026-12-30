package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestVersionCompare(t *testing.T) {
	cases := []struct {
		latest, current string
		want            bool
	}{
		{"v0.9.23", "0.9.19", true},
		{"0.10.0", "0.9.19", true},
		{"v0.9.19", "0.9.19", false},
		{"0.9.18", "0.9.19", false},
		{"1.0", "0.9.19", true},
		{"0.9.20-beta", "0.9.19", true},
		{"nightly", "0.9.19", false},
		{"", "0.9.19", false},
	}
	for _, c := range cases {
		if got := newerVersion(c.latest, c.current); got != c.want {
			t.Errorf("newerVersion(%q, %q) = %v, want %v", c.latest, c.current, got, c.want)
		}
	}
}

func TestPickUpdateAsset(t *testing.T) {
	a, ok := pickUpdateAsset([]updateAsset{
		{Name: "notes.txt", ID: 123},
		{Name: "other.exe", ID: 123},
		{Name: "CampusLink-0.9.23.exe", ID: 123},
	})
	if !ok || a.Name != "CampusLink-0.9.23.exe" {
		t.Fatalf("pickUpdateAsset = %+v, %v", a, ok)
	}
	if _, ok := pickUpdateAsset([]updateAsset{{Name: "notes.txt", ID: 123}}); ok {
		t.Fatal("picked an asset without an EXE")
	}
}

func withUpdateAPI(t *testing.T, handler http.HandlerFunc) {
	t.Helper()
	srv := httptest.NewServer(handler)
	prev := updateAPI
	updateAPI = srv.URL
	t.Cleanup(func() {
		updateAPI = prev
		srv.Close()
	})
}

func TestFetchLatest(t *testing.T) {
	withUpdateAPI(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/repos/"+updateRepo+"/releases/latest" {
			http.NotFound(w, r)
			return
		}
		if r.Header.Get("User-Agent") == "" {
			t.Error("missing User-Agent")
		}
		json.NewEncoder(w).Encode(map[string]any{
			"tag_name":     "v0.9.23",
			"name":         "CampusLink 0.9.23",
			"body":         "修复显示问题",
			"html_url":     releasesPage + "/tag/v0.9.23",
			"published_at": "2026-12-24T08:00:00Z",
			"assets": []map[string]any{
				{"name": "CampusLink-0.9.23.exe", "id": 123, "size": 12345},
			},
		})
	})
	info, err := fetchLatest()
	if err != nil {
		t.Fatal(err)
	}
	if !info.Available || info.Latest != "v0.9.23" || info.Asset == "" || info.Download != updateAPI+"/repos/"+updateRepo+"/releases/assets/123" {
		t.Fatalf("unexpected info: %+v", info)
	}
	if info.Published != "2026-12-24" {
		t.Errorf("Published = %q", info.Published)
	}
}

func TestFetchLatestFallsBackToPrerelease(t *testing.T) {
	withUpdateAPI(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/repos/" + updateRepo + "/releases/latest":
			http.NotFound(w, r)
		case "/repos/" + updateRepo + "/releases":
			json.NewEncoder(w).Encode([]map[string]any{
				{"tag_name": "v0.9.23", "draft": true},
				{"tag_name": "v0.9.23-rc1", "prerelease": true},
			})
		default:
			http.NotFound(w, r)
		}
	})
	info, err := fetchLatest()
	if err != nil {
		t.Fatal(err)
	}
	if info.Latest != "v0.9.23-rc1" || info.Name != "v0.9.23-rc1（预发布）" {
		t.Fatalf("unexpected info: %+v", info)
	}
}

func TestNoWebFallback(t *testing.T) {
	for _, code := range []int{403, 429, 500, 404} {
		withUpdateAPI(t, func(w http.ResponseWriter, r *http.Request) {
			if !strings.HasPrefix(r.URL.Path, "/repos/"+updateRepo+"/releases") {
				t.Error(r.URL.Path)
			}
			w.WriteHeader(code)
		})
		if _, err := fetchLatest(); err == nil {
			t.Fatal("expected API error", code)
		}
	}
}

func testPE() []byte {
	b := make([]byte, 68)
	b[0], b[1] = 'M', 'Z'
	b[0x3c] = 0x40 // e_lfanew
	copy(b[0x40:], "PE\x00\x00")
	return b
}

func TestDownloadUpdate(t *testing.T) {
	body := testPE()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("User-Agent") == "" {
			t.Error("missing User-Agent")
		}
		w.Write(body)
	}))
	defer srv.Close()
	dir := t.TempDir()
	var seen int64
	path, err := downloadUpdate(updateAsset{Name: "CampusLink-0.9.23.exe", URL: srv.URL, Size: int64(len(body))}, dir, func(n int64) { seen = n })
	if err != nil {
		t.Fatal(err)
	}
	if filepath.Dir(path) != dir || filepath.Base(path) != "CampusLink-0.9.23.exe" {
		t.Fatalf("unexpected path %q", path)
	}
	if seen != int64(len(body)) {
		t.Errorf("progress = %d, want %d", seen, len(body))
	}
	if _, err := os.Stat(path + ".part"); err == nil {
		t.Error("part file was left behind")
	}
}

func TestDownloadUpdateRejectsHTML(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte("<html>rate limited</html>"))
	}))
	defer srv.Close()
	_, err := downloadUpdate(updateAsset{Name: "CampusLink-0.9.23.exe", URL: srv.URL}, t.TempDir(), nil)
	if err == nil {
		t.Fatal("accepted an HTML response as an update")
	}
}

func TestSwapExecutable(t *testing.T) {
	dir := t.TempDir()
	exe := filepath.Join(dir, "CampusLink.exe")
	src := filepath.Join(dir, "CampusLink-0.9.23.exe")
	if err := os.WriteFile(exe, []byte("OLD"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(src, []byte("NEW"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := swapExecutable(exe, src); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(exe); string(b) != "NEW" {
		t.Errorf("executable = %q, want NEW", b)
	}
	if b, _ := os.ReadFile(exe + ".old"); string(b) != "OLD" {
		t.Errorf("backup = %q, want OLD", b)
	}
	if _, err := os.Stat(src); err == nil {
		t.Error("downloaded file was not moved")
	}
}

func TestMoveFileAcrossDirs(t *testing.T) {
	dir := t.TempDir()
	src := filepath.Join(dir, "a.bin")
	dst := filepath.Join(dir, "sub", "b.bin")
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(src, []byte("data"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := moveFile(src, dst); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(dst); string(b) != "data" {
		t.Errorf("dst = %q", b)
	}
}

func TestCleanupUpdate(t *testing.T) {
	dir := t.TempDir()
	old := configFile
	configFile = filepath.Join(dir, "settings.json")
	defer func() { configFile = old }()
	if err := os.MkdirAll(updateDir(), 0o755); err != nil {
		t.Fatal(err)
	}
	part := filepath.Join(updateDir(), "CampusLink-0.9.23.exe.part")
	if err := os.WriteFile(part, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	cleanupUpdate()
	if _, err := os.Stat(part); err == nil {
		t.Error("stale part file was not removed")
	}
}

func TestUpdateStatusEndpoint(t *testing.T) {
	mu.Lock()
	prev := state.Update
	state.Update = updateInfo{Current: version, Latest: "v0.9.23", Available: true, Stage: "发现新版本"}
	mu.Unlock()
	defer func() {
		mu.Lock()
		state.Update = prev
		mu.Unlock()
	}()
	w := httptest.NewRecorder()
	updateRoute(w, httptest.NewRequest("POST", "/update/status", nil))
	if w.Code != 200 {
		t.Fatalf("status = %d", w.Code)
	}
	var got updateInfo
	if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if !got.Available || got.Latest != "v0.9.23" {
		t.Fatalf("unexpected body: %s", w.Body.String())
	}
}

func TestGitHubAssetRedirect(t *testing.T) {
	for _, tc := range []struct {
		url     string
		allowed bool
	}{
		{"https://release-assets.githubusercontent.com/file", true},
		{"https://objects.githubusercontent.com/file", true},
		{"http://release-assets.githubusercontent.com/file", false},
		{"https://example.org/file", false},
		{"https://github.com/owner/repo/releases", false},
	} {
		req, err := http.NewRequest("GET", tc.url, nil)
		if err != nil {
			t.Fatal(err)
		}
		if (assetRedirect(req, nil) == nil) != tc.allowed {
			t.Fatal(tc.url)
		}
	}
}
