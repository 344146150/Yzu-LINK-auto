package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"syscall"
	"time"

	"golang.org/x/sys/windows"
)

// The updater talks to the public GitHub Releases API of this project.
const version = "0.9.20"

const updateRepo = "344146150/Yzu-LINK-auto"

var githubWeb = "https://github.com"
var releasesPage = githubWeb + "/" + updateRepo + "/releases"

const updateAgent = "CampusLink/" + version

var updateAPI = "https://api.github.com"
var updateClient = &http.Client{Timeout: 20 * time.Second}
var updateFiles = &http.Client{Timeout: 10 * time.Minute}

// releaseAssetLink matches an EXE download link on the public release page.
var releaseAssetLink = regexp.MustCompile(`href="(/[^"]*?/releases/download/[^"]*?/([^"/]+\.exe))"`)

type updateAsset struct {
	Name string `json:"name"`
	URL  string `json:"browser_download_url"`
	Size int64  `json:"size"`
}

type updateRelease struct {
	Tag        string        `json:"tag_name"`
	Name       string        `json:"name"`
	Notes      string        `json:"body"`
	URL        string        `json:"html_url"`
	Published  time.Time     `json:"published_at"`
	Draft      bool          `json:"draft"`
	Prerelease bool          `json:"prerelease"`
	Assets     []updateAsset `json:"assets"`
}

// updateInfo is mirrored to the panel as part of /state and /update/status.
type updateInfo struct {
	Current   string `json:"Current"`
	Latest    string `json:"Latest"`
	Available bool   `json:"Available"`
	Name      string `json:"Name"`
	Notes     string `json:"Notes"`
	URL       string `json:"URL"`
	Published string `json:"Published"`
	Asset     string `json:"Asset"`
	Download  string `json:"Download"`
	Size      int64  `json:"Size"`
	Busy      bool   `json:"Busy"`
	Stage     string `json:"Stage"`
	Percent   int    `json:"Percent"`
	Message   string `json:"Message"`
}

func updateDir() string {
	if configFile != "" {
		return filepath.Join(filepath.Dir(configFile), "update")
	}
	if d, err := os.UserCacheDir(); err == nil {
		return filepath.Join(d, "CampusLink", "update")
	}
	return filepath.Join(os.TempDir(), "CampusLink-update")
}

func updateRequest(url string) (*http.Response, error) {
	r, err := http.NewRequest("GET", url, nil)
	if err != nil {
		return nil, err
	}
	r.Header.Set("User-Agent", updateAgent)
	r.Header.Set("Accept", "application/vnd.github+json")
	r.Header.Set("X-GitHub-Api-Version", "2022-11-28")
	return updateClient.Do(r)
}

// fetchLatest reads the newest published release. It prefers the stable "latest"
// endpoint and falls back to the release list when only pre-releases exist.
func fetchLatest() (updateInfo, error) {
	info := updateInfo{Current: version, URL: releasesPage}
	var rel updateRelease
	err := latestRelease(&rel)
	if err != nil {
		return info, err
	}
	info.Latest = strings.TrimSpace(rel.Tag)
	info.Name = strings.TrimSpace(rel.Name)
	if info.Name == "" {
		info.Name = info.Latest
	}
	if rel.Prerelease {
		info.Name += "（预发布）"
	}
	info.Notes = strings.TrimSpace(rel.Notes)
	if rel.URL != "" {
		info.URL = rel.URL
	}
	if !rel.Published.IsZero() {
		info.Published = rel.Published.Local().Format("2006-01-02")
	}
	if a, ok := pickUpdateAsset(rel.Assets); ok {
		info.Asset, info.Download, info.Size = a.Name, a.URL, a.Size
	}
	info.Available = newerVersion(info.Latest, version)
	return info, nil
}

func latestRelease(rel *updateRelease) error {
	resp, err := updateRequest(updateAPI + "/repos/" + updateRepo + "/releases/latest")
	if err != nil {
		return errors.New("无法连接 GitHub，请检查网络或代理后重试")
	}
	code := resp.StatusCode
	if code == 200 {
		defer resp.Body.Close()
		return decodeRelease(resp.Body, rel)
	}
	resp.Body.Close()
	switch code {
	case 404:
		// No stable release yet; accept the newest published pre-release.
		if err := releaseList(rel); err == nil {
			return nil
		}
		return releaseFromPage(rel)
	default:
		// Anonymous API calls share a 60/hour limit per address. The public
		// release page still names the newest tag and its EXE asset.
		if err := releaseFromPage(rel); err == nil {
			return nil
		}
		if code == 403 || code == 429 {
			return errors.New("GitHub 接口访问受限（可能触发限流），请稍后再试")
		}
		return fmt.Errorf("GitHub 返回状态 %d", code)
	}
}

func releaseList(rel *updateRelease) error {
	resp, err := updateRequest(updateAPI + "/repos/" + updateRepo + "/releases?per_page=10")
	if err != nil {
		return errors.New("无法连接 GitHub，请检查网络或代理后重试")
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return errors.New("仓库暂无正式发布版本")
	}
	var list []updateRelease
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&list); err != nil {
		return errors.New("无法解析 GitHub 发布信息")
	}
	for _, r := range list {
		if !r.Draft {
			*rel = r
			return nil
		}
	}
	return errors.New("仓库暂无正式发布版本")
}

// releaseFromPage reads github.com/<repo>/releases/latest without the API, so a
// rate-limited check can still find the tag and the attached EXE.
func releaseFromPage(rel *updateRelease) error {
	req, err := http.NewRequest("GET", githubWeb+"/"+updateRepo+"/releases/latest", nil)
	if err != nil {
		return err
	}
	req.Header.Set("User-Agent", updateAgent)
	resp, err := updateClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 || resp.Request == nil || resp.Request.URL == nil {
		return errors.New("无法读取 GitHub 发布页")
	}
	path := resp.Request.URL.Path
	i := strings.Index(path, "/releases/tag/")
	if i < 0 {
		return errors.New("GitHub 上还没有发布版本")
	}
	tag := strings.Trim(path[i+len("/releases/tag/"):], "/")
	if tag == "" {
		return errors.New("GitHub 上还没有发布版本")
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 2<<20))
	if err != nil {
		return errors.New("无法读取 GitHub 发布页")
	}
	rel.Tag = tag
	rel.Name = tag
	rel.URL = releasesPage + "/tag/" + tag
	if parseReleaseAsset(body, rel) {
		return nil
	}
	// Current GitHub release pages lazy-load the asset list through this
	// fragment URL; the main page no longer contains the EXE link itself.
	req2, err := http.NewRequest("GET", githubWeb+"/"+updateRepo+"/releases/expanded_assets/"+tag, nil)
	if err != nil {
		return nil
	}
	req2.Header.Set("User-Agent", updateAgent)
	resp2, err := updateClient.Do(req2)
	if err != nil {
		return nil
	}
	defer resp2.Body.Close()
	if resp2.StatusCode != 200 {
		return nil
	}
	body, err = io.ReadAll(io.LimitReader(resp2.Body, 2<<20))
	if err != nil {
		return nil
	}
	parseReleaseAsset(body, rel)
	return nil
}

func parseReleaseAsset(body []byte, rel *updateRelease) bool {
	m := releaseAssetLink.FindSubmatch(body)
	if m == nil {
		return false
	}
	href, name := string(m[1]), string(m[2])
	if strings.HasPrefix(href, "/") {
		href = githubWeb + href
	}
	rel.Assets = []updateAsset{{Name: name, URL: strings.ReplaceAll(href, "&amp;", "&")}}
	return true
}

func decodeRelease(r io.Reader, rel *updateRelease) error {
	if err := json.NewDecoder(io.LimitReader(r, 1<<20)).Decode(rel); err != nil {
		return errors.New("无法解析 GitHub 发布信息")
	}
	if strings.TrimSpace(rel.Tag) == "" {
		return errors.New("发布信息缺少版本号")
	}
	return nil
}

func pickUpdateAsset(assets []updateAsset) (updateAsset, bool) {
	var exes []updateAsset
	for _, a := range assets {
		if strings.HasSuffix(strings.ToLower(a.Name), ".exe") && a.URL != "" {
			exes = append(exes, a)
		}
	}
	for _, a := range exes {
		if strings.HasPrefix(strings.ToLower(a.Name), "campuslink") {
			return a, true
		}
	}
	if len(exes) > 0 {
		return exes[0], true
	}
	return updateAsset{}, false
}

func versionNumbers(s string) ([]int, bool) {
	s = strings.TrimSpace(s)
	s = strings.TrimPrefix(strings.TrimPrefix(s, "v"), "V")
	parts := strings.Split(s, ".")
	nums := make([]int, 0, len(parts))
	for _, p := range parts {
		i := 0
		for i < len(p) && p[i] >= '0' && p[i] <= '9' {
			i++
		}
		if i == 0 {
			return nil, false
		}
		n, err := strconv.Atoi(p[:i])
		if err != nil {
			return nil, false
		}
		nums = append(nums, n)
	}
	return nums, len(nums) > 0
}

func newerVersion(latest, current string) bool {
	a, ok := versionNumbers(latest)
	if !ok {
		return false
	}
	b, ok := versionNumbers(current)
	if !ok {
		return latest != current
	}
	for i := 0; i < len(a) || i < len(b); i++ {
		x, y := 0, 0
		if i < len(a) {
			x = a[i]
		}
		if i < len(b) {
			y = b[i]
		}
		if x != y {
			return x > y
		}
	}
	return false
}

// peFile rejects HTML error pages and incomplete downloads before they can
// replace the running program.
func peFile(path string) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	var head [64]byte
	if _, err := io.ReadFull(f, head[:]); err != nil {
		return errors.New("下载内容不是有效的 Windows 程序")
	}
	if head[0] != 'M' || head[1] != 'Z' {
		return errors.New("下载内容不是有效的 Windows 程序")
	}
	off := int(head[0x3c]) | int(head[0x3d])<<8 | int(head[0x3e])<<16 | int(head[0x3f])<<24
	if off <= 0 || off > 1<<20 {
		return errors.New("下载内容不是有效的 Windows 程序")
	}
	var sig [4]byte
	if _, err := f.ReadAt(sig[:], int64(off)); err != nil || string(sig[:]) != "PE\x00\x00" {
		return errors.New("下载内容不是有效的 Windows 程序")
	}
	return nil
}

func downloadUpdate(a updateAsset, dir string, progress func(int64)) (string, error) {
	if a.URL == "" {
		return "", errors.New("该版本未提供可直接下载的程序文件")
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", errors.New("无法创建更新目录")
	}
	r, err := http.NewRequest("GET", a.URL, nil)
	if err != nil {
		return "", err
	}
	r.Header.Set("User-Agent", updateAgent)
	r.Header.Set("Accept", "application/octet-stream")
	resp, err := updateFiles.Do(r)
	if err != nil {
		return "", errors.New("下载更新失败，请检查网络后重试")
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return "", fmt.Errorf("下载更新失败（HTTP %d）", resp.StatusCode)
	}
	name := filepath.Base(strings.ReplaceAll(a.Name, `\`, "/"))
	if name == "" || name == "." || name == "/" {
		name = filepath.Base(a.URL)
	}
	if !strings.HasSuffix(strings.ToLower(name), ".exe") {
		name = "CampusLink-" + version + ".exe"
	}
	target := filepath.Join(dir, name)
	tmp := target + ".part"
	f, err := os.Create(tmp)
	if err != nil {
		return "", errors.New("无法写入更新文件")
	}
	const limit = int64(512 << 20)
	w := &countWriter{total: a.Size, cb: progress}
	n, err := io.Copy(io.MultiWriter(f, w), io.LimitReader(resp.Body, limit+1))
	closeErr := f.Close()
	if err != nil || closeErr != nil {
		os.Remove(tmp)
		return "", errors.New("下载中断，请重试")
	}
	if n > limit {
		os.Remove(tmp)
		return "", errors.New("更新文件超出大小限制")
	}
	if a.Size > 0 && n != a.Size {
		os.Remove(tmp)
		return "", errors.New("更新文件不完整，请重试")
	}
	if err := peFile(tmp); err != nil {
		os.Remove(tmp)
		return "", err
	}
	if err := os.Rename(tmp, target); err != nil {
		os.Remove(tmp)
		return "", errors.New("无法保存更新文件")
	}
	return target, nil
}

type countWriter struct {
	n     int64
	total int64
	cb    func(int64)
}

func (w *countWriter) Write(p []byte) (int, error) {
	w.n += int64(len(p))
	if w.cb != nil {
		w.cb(w.n)
	}
	return len(p), nil
}

func moveFile(src, dst string) error {
	if err := os.Rename(src, dst); err == nil {
		return nil
	}
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o755)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		os.Remove(dst)
		return err
	}
	if err := out.Close(); err != nil {
		os.Remove(dst)
		return err
	}
	return os.Remove(src)
}

// swapExecutable renames the running program aside and moves the new build into
// its place. Windows keeps the mapped image alive after the rename.
func swapExecutable(exe, src string) error {
	backup := exe + ".old"
	os.Remove(backup)
	if err := os.Rename(exe, backup); err != nil {
		return errors.New("无法替换正在运行的程序，请到 GitHub 手动下载")
	}
	if err := moveFile(src, exe); err != nil {
		os.Rename(backup, exe)
		return errors.New("更新文件写入失败，已恢复原程序")
	}
	return nil
}

// applyUpdate swaps the running executable with the downloaded one. Windows
// allows renaming a mapped executable, which avoids a console helper window.
func applyUpdate(src string) error {
	exe, err := os.Executable()
	if err != nil {
		return errors.New("无法定位当前程序")
	}
	if exe, err = filepath.Abs(exe); err != nil {
		return errors.New("无法定位当前程序")
	}
	if err := peFile(src); err != nil {
		return err
	}
	if err := swapExecutable(exe, src); err != nil {
		return err
	}
	cmd := exec.Command(exe, "--restart", strconv.Itoa(os.Getpid()))
	cmd.Dir = filepath.Dir(exe)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	if err := cmd.Start(); err != nil {
		os.Remove(exe)
		os.Rename(exe+".old", exe)
		return errors.New("无法启动新版本，已恢复原程序")
	}
	return nil
}

// restartAfter waits for the old process to release the local port, then starts
// the freshly installed program.
func restartAfter(args ...string) {
	if len(args) > 0 {
		if pid, err := strconv.Atoi(args[0]); err == nil {
			h, err := windows.OpenProcess(windows.SYNCHRONIZE, false, uint32(pid))
			if err == nil {
				windows.WaitForSingleObject(h, 30000)
				windows.CloseHandle(h)
			}
		}
	}
	time.Sleep(400 * time.Millisecond)
	exe, err := os.Executable()
	if err != nil {
		return
	}
	cmd := exec.Command(exe)
	cmd.Dir = filepath.Dir(exe)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	if cmd.Start() == nil {
		os.Exit(0)
	}
}

// cleanupUpdate removes the previous executable and any interrupted download.
func cleanupUpdate() {
	if exe, err := os.Executable(); err == nil {
		os.Remove(exe + ".old")
	}
	entries, err := os.ReadDir(updateDir())
	if err != nil {
		return
	}
	for _, e := range entries {
		if strings.HasSuffix(e.Name(), ".part") {
			os.Remove(filepath.Join(updateDir(), e.Name()))
		}
	}
}

func updateRoute(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	switch r.URL.Path {
	case "/update/status":
		mu.Lock()
		info := state.Update
		mu.Unlock()
		json.NewEncoder(w).Encode(info)
	case "/update/apply":
		mu.Lock()
		if state.Update.Busy {
			mu.Unlock()
			http.Error(w, "正在更新，请稍候。", 409)
			return
		}
		state.Update.Busy, state.Update.Stage, state.Update.Percent, state.Update.Message = true, "正在准备更新", 0, ""
		info := state.Update
		mu.Unlock()
		go performUpdate()
		json.NewEncoder(w).Encode(info)
	default:
		mu.Lock()
		if state.Update.Busy {
			mu.Unlock()
			http.Error(w, "正在更新，请稍候。", 409)
			return
		}
		state.Update.Busy, state.Update.Stage, state.Update.Message = true, "正在检查版本", ""
		mu.Unlock()
		info, err := fetchLatest()
		if err != nil {
			info = updateInfo{Current: version, Stage: "检查失败", Message: err.Error(), URL: releasesPage}
		} else if info.Available {
			info.Stage = "发现新版本"
		} else {
			info.Stage = "已是最新版本"
		}
		mu.Lock()
		state.Update = info
		mu.Unlock()
		json.NewEncoder(w).Encode(info)
	}
}

func performUpdate() {
	mu.Lock()
	state.Update = updateInfo{Current: version, Busy: true, Stage: "正在检查版本", Message: ""}
	mu.Unlock()
	info, err := fetchLatest()
	if err != nil {
		mu.Lock()
		state.Update = updateInfo{Current: version, Stage: "更新失败", Message: err.Error(), URL: releasesPage}
		mu.Unlock()
		return
	}
	if !info.Available {
		info.Stage = "已是最新版本"
		if info.Latest == "" {
			info.Message = "GitHub 上还没有发布版本。"
		}
		mu.Lock()
		state.Update = info
		mu.Unlock()
		return
	}
	if info.Asset == "" || info.Download == "" {
		info.Stage = "需要手动下载"
		info.Message = "该版本没有附带 EXE 文件，请在浏览器中打开下载页。"
		mu.Lock()
		state.Update = info
		mu.Unlock()
		return
	}
	info.Busy, info.Stage = true, "正在下载"
	mu.Lock()
	state.Update = info
	mu.Unlock()
	progress := func(n int64) {
		if info.Size <= 0 {
			return
		}
		p := int(n * 100 / info.Size)
		if p > 99 {
			p = 99
		}
		mu.Lock()
		if state.Update.Busy && p > state.Update.Percent {
			state.Update.Percent = p
		}
		mu.Unlock()
	}
	path, err := downloadUpdate(updateAsset{Name: info.Asset, URL: info.Download, Size: info.Size}, updateDir(), progress)
	if err != nil {
		mu.Lock()
		state.Update.Busy, state.Update.Stage, state.Update.Message = false, "更新失败", err.Error()
		mu.Unlock()
		return
	}
	mu.Lock()
	state.Update.Stage = "正在安装并重启"
	state.Update.Percent = 100
	mu.Unlock()
	time.Sleep(250 * time.Millisecond)
	if err := applyUpdate(path); err != nil {
		mu.Lock()
		state.Update.Busy, state.Update.Stage, state.Update.Message = false, "更新失败", err.Error()
		mu.Unlock()
		return
	}
	time.Sleep(400 * time.Millisecond)
	shutdown()
}
