package update

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/afy0817/GodseonSync/internal/i18n"
)

// github 은 줄인 releases/latest 응답이다 (v0.1.4 와 같은 파일 이름).
const github = `{
  "tag_name": "v0.1.5",
  "html_url": "https://github.com/afy0817/GodseonSync/releases/tag/v0.1.5",
  "draft": false, "prerelease": false,
  "published_at": "2026-12-03T06:30:50Z",
  "body": "고친 것",
  "assets": [
    {"name": "GodseonSync-0.1.5-linux-amd64.tar.gz", "browser_download_url": "https://github.com/afy0817/GodseonSync/releases/download/v0.1.5/GodseonSync-0.1.5-linux-amd64.tar.gz"},
    {"name": "GodseonSync-0.1.5-linux-arm64.tar.gz", "browser_download_url": "https://github.com/afy0817/GodseonSync/releases/download/v0.1.5/GodseonSync-0.1.5-linux-arm64.tar.gz"},
    {"name": "GodseonSync-0.1.5-mac.dmg", "browser_download_url": "https://github.com/afy0817/GodseonSync/releases/download/v0.1.5/GodseonSync-0.1.5-mac.dmg"},
    {"name": "GodseonSync-0.1.5-windows-portable.zip", "browser_download_url": "https://github.com/afy0817/GodseonSync/releases/download/v0.1.5/GodseonSync-0.1.5-windows-portable.zip"},
    {"name": "GodseonSync-0.1.5-windows-setup.exe", "browser_download_url": "https://github.com/afy0817/GodseonSync/releases/download/v0.1.5/GodseonSync-0.1.5-windows-setup.exe"}
  ]
}`

func release(t *testing.T) *Release {
	t.Helper()
	r, err := ReleaseOf([]byte(github))
	if err != nil || r == nil {
		t.Fatalf("ReleaseOf: %v %v", r, err)
	}
	return r
}

func TestVersions(t *testing.T) {
	for _, c := range []struct {
		latest, cur string
		want        bool
	}{
		{"0.1.5", "0.1.4", true},
		{"v0.1.10", "0.1.9", true}, // 글자가 아니라 숫자로
		{"1.0.0", "0.99.99", true},
		{"0.1.4", "0.1.4", false},
		{"0.1.3", "0.1.4", false}, // 릴리스보다 앞선 로컬 빌드
		{"0.2.0-beta", "0.2.0", false},
		{"0.2.0", "0.2.0-beta", true},
		{"0.2.0-beta", "0.1.4", true}, // 숫자가 높으면 새 버전
		{"v1", "0.1.4", false},        // 버전이 아님
		{"0.1.5", "a157933", false},   // 태그 없는 빌드
		{"0.1.4", "0.1.4-3-gabc1234", false},
		{"0.1.5", "0.1.4-3-gabc1234", true}, // 태그 뒤 커밋 빌드는 그 태그로 본다
		{"0.2.0", "0.2.0-beta-2-g1234567", true},
	} {
		if got := IsNewer(c.latest, c.cur); got != c.want {
			t.Errorf("IsNewer(%q, %q) = %v", c.latest, c.cur, got)
		}
	}
	for v, dev := range map[string]bool{
		"0.1.4": false, "0.1.4-3-gabc1234": false, "0.2.0-beta": false,
		"0.1.0-dev": true, "0.0.0-dev": true, "0.1.1-dev.60": true, "a157933": true, "": true,
	} {
		if DevBuild(v) != dev {
			t.Errorf("DevBuild(%q) = %v", v, !dev)
		}
	}
}

func TestReleaseOf(t *testing.T) {
	r := release(t)
	if r.Version != "0.1.5" || r.Tag != "v0.1.5" || r.Date != "2026-12-03" || len(r.Assets) != 5 ||
		r.Page != "https://github.com/afy0817/GodseonSync/releases/tag/v0.1.5" {
		t.Fatalf("%+v", r)
	}
	for name, body := range map[string]string{
		"GitHub 오류":    `{"message": "API rate limit exceeded"}`,
		"초안":           `{"tag_name": "v0.1.5", "html_url": "https://github.com/x", "draft": true}`,
		"버전 아닌 태그":     `{"tag_name": "nightly", "html_url": "https://github.com/x"}`,
		"GitHub 밖 페이지": `{"tag_name": "v0.1.5", "html_url": "https://example.com/x"}`,
	} {
		if r, err := ReleaseOf([]byte(body)); r != nil || err != nil {
			t.Errorf("%s: %+v %v", name, r, err)
		}
	}
	odd, err := ReleaseOf([]byte(`{"tag_name": "v0.1.5", "html_url": "https://github.com/x",
		"assets": [{"name": "x", "browser_download_url": "https://evil.example/x"}, {"name": "", "browser_download_url": "https://github.com/y"}]}`))
	if err != nil || odd.Date != "" || len(odd.Assets) != 0 {
		t.Fatalf("GitHub 주소인 파일만, 날짜 없음: %+v %v", odd, err)
	}
	if _, err := ReleaseOf([]byte(`<html>`)); err == nil {
		t.Fatal("JSON 이 아니면 오류")
	}
}

func TestDownloadURL(t *testing.T) {
	r := release(t)
	base := "https://github.com/afy0817/GodseonSync/releases/download/v0.1.5/GodseonSync-0.1.5-"
	for _, c := range []struct {
		goos, goarch string
		installed    bool
		want         string
	}{
		{"darwin", "arm64", false, base + "mac.dmg"},
		{"darwin", "amd64", false, base + "mac.dmg"},
		{"windows", "amd64", true, base + "windows-setup.exe"},
		{"windows", "amd64", false, base + "windows-portable.zip"},
		{"linux", "amd64", false, base + "linux-amd64.tar.gz"},
		{"linux", "arm64", false, base + "linux-arm64.tar.gz"},
		{"linux", "riscv64", false, r.Page}, // 맞는 파일이 없으면 릴리스 페이지
		{"freebsd", "amd64", false, r.Page},
	} {
		if got := DownloadURL(r, c.goos, c.goarch, c.installed); got != c.want {
			t.Errorf("%s/%s installed=%v: %s", c.goos, c.goarch, c.installed, got)
		}
	}
	if got := DownloadURL(&Release{Page: r.Page}, "darwin", "arm64", false); got != r.Page {
		t.Errorf("파일 없는 릴리스: %s", got)
	}
}

func TestInstalled(t *testing.T) {
	dir := t.TempDir()
	exe := filepath.Join(dir, "GodseonSync.exe")
	if Installed(exe) {
		t.Fatal("포터블 (제거 프로그램 없음)")
	}
	if err := os.WriteFile(filepath.Join(dir, "unins000.exe"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	if !Installed(exe) {
		t.Fatal("설치판 (unins000.exe)")
	}
}

func TestFetch(t *testing.T) {
	var mu sync.Mutex
	var got *http.Request
	status, body := http.StatusOK, github
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		got = r
		s, b := status, body
		mu.Unlock()
		w.WriteHeader(s)
		_, _ = w.Write([]byte(b))
	}))
	defer srv.Close()

	r, err := Fetch(t.Context(), srv.URL+"/repos/afy0817/GodseonSync/releases/latest")
	if err != nil || r == nil || r.Version != "0.1.5" {
		t.Fatalf("%+v %v", r, err)
	}
	// 앱 이름만: 버전·쿠키·인증·쿼리 없음
	if got.Header.Get("User-Agent") != "GodseonSync" || got.Header.Get("Accept") != "application/vnd.github+json" ||
		got.Header.Get("Authorization") != "" || got.Header.Get("Cookie") != "" || got.URL.RawQuery != "" {
		t.Fatalf("요청: %v %v", got.Header, got.URL)
	}

	mu.Lock()
	status, body = http.StatusNotFound, `{"message":"Not Found"}`
	mu.Unlock()
	if r, err := Fetch(t.Context(), srv.URL); r != nil || err != nil {
		t.Fatalf("404 = 릴리스 없음: %+v %v", r, err)
	}
	mu.Lock()
	status, body = http.StatusForbidden, `{"message":"API rate limit exceeded"}`
	mu.Unlock()
	if _, err := Fetch(t.Context(), srv.URL); err == nil || err.Error() != "HTTP 403" {
		t.Fatalf("403: %v", err)
	}
	srv.Close()
	if _, err := Fetch(t.Context(), srv.URL); err == nil || err.Error() == "" {
		t.Fatalf("연결 실패: %v", err)
	}
}

func TestChecker(t *testing.T) {
	hits := 0
	var mu sync.Mutex
	gate := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		hits++
		mu.Unlock()
		<-gate
		_, _ = w.Write([]byte(github))
	}))
	defer srv.Close()

	c := NewChecker()
	c.API = srv.URL
	changed := 0
	c.OnChange = func() { changed++ }
	if c.Snapshot().State != "idle" {
		t.Fatal("처음은 idle")
	}
	var wg sync.WaitGroup
	results := make([]Check, 2)
	wg.Add(1)
	go func() { defer wg.Done(); results[0] = c.Run(true, 0) }()
	for c.Snapshot().State != "checking" {
		time.Sleep(time.Millisecond)
	}
	wg.Add(1)
	go func() { defer wg.Done(); results[1] = c.Run(false, 0) }() // 묻는 중에 누른 '지금 확인' 은 그 결과를 기다린다
	time.Sleep(20 * time.Millisecond)
	close(gate)
	wg.Wait()
	if hits != 1 || changed != 1 || results[0].State != "done" || results[1].State != "done" || results[1].Release.Version != "0.1.5" {
		t.Fatalf("요청 %d번, 바뀜 %d번, %+v", hits, changed, results)
	}
	if c.Notice() != "0.1.5" {
		t.Fatal("켤 때 찾으면 떠 있는 알림")
	}
	c.DismissNotice()
	if c.Notice() != "" {
		t.Fatal("닫으면 이번 실행 동안 숨김")
	}
	if c.Run(false, 0); c.Notice() != "" {
		t.Fatal("'지금 확인' 은 떠 있는 알림을 띄우지 않는다")
	}

	c.API = srv.URL + "/x"
	srv.Close()
	if f := c.Run(false, 0); f.State != "failed" || f.Detail == "" || f.At.IsZero() {
		t.Fatalf("실패: %+v", f)
	}
}

func TestPending(t *testing.T) {
	r := release(t)
	done := Check{State: "done", Release: r}
	for _, c := range []struct {
		check        Check
		cur, skipped string
		want         *Release
	}{
		{done, "0.1.4", "", r},
		{done, "0.1.4", "0.1.5", nil}, // 건너뜀
		{done, "0.1.4", "0.1.4", r},   // 옛 버전을 건너뛴 것은 새 버전을 가리지 않는다
		{done, "0.1.5", "", nil},      // 최신
		{done, "0.1.0-dev", "", nil},  // 개발 빌드
		{Check{State: "done"}, "0.1.4", "", nil},
		{Check{State: "checking"}, "0.1.4", "", nil},
		{Check{State: "failed", Detail: "HTTP 403"}, "0.1.4", "", nil},
	} {
		if got := Pending(c.check, c.cur, c.skipped); got != c.want {
			t.Errorf("Pending(%s, %s, %q) = %v", c.check.State, c.cur, c.skipped, got)
		}
	}
}

func TestCardLine(t *testing.T) {
	t.Cleanup(func() { i18n.SetLang(i18n.Korean) })
	i18n.SetLang(i18n.Korean)
	r := release(t)
	now := time.Date(2026, 12, 3, 18, 0, 0, 0, time.Local)
	at := time.Date(2026, 12, 3, 9, 5, 0, 0, time.Local)
	for _, c := range []struct {
		name                string
		check               Check
		cur, skipped        string
		auto                bool
		tone, title, detail string
	}{
		{"개발 빌드", Check{State: "idle"}, "0.1.0-dev", "", true, "muted", "Godseon Sync 0.1.0-dev", "개발 빌드라 새 버전을 확인하지 않습니다."},
		{"켤 때 확인 꺼짐", Check{State: "idle"}, "0.1.4", "", false, "muted", "Godseon Sync 0.1.4", "켤 때 확인이 꺼져 있습니다 — ‘지금 확인’을 누르면 확인합니다."},
		{"켰지만 아직", Check{State: "idle"}, "0.1.4", "", true, "muted", "Godseon Sync 0.1.4", "다음에 Godseon Sync 가 켜질 때 확인합니다 — ‘지금 확인’을 누르면 바로 확인합니다."},
		{"묻는 중", Check{State: "checking"}, "0.1.4", "", true, "busy", "Godseon Sync 0.1.4", "새 버전을 확인하는 중…"},
		{"실패", Check{State: "failed", Detail: "HTTP 403", At: at}, "0.1.4", "", true, "bad", "Godseon Sync 0.1.4", "확인하지 못했습니다 (HTTP 403) — 인터넷 연결을 확인하고 다시 시도하세요."},
		{"최신", Check{State: "done", Release: r, At: at}, "0.1.5", "", true, "ok", "Godseon Sync 0.1.5 — 최신 버전입니다", "09:05에 GitHub 릴리스에서 확인"},
		{"어제 확인", Check{State: "done", Release: r, At: at.AddDate(0, 0, -1)}, "0.1.5", "", true, "ok", "Godseon Sync 0.1.5 — 최신 버전입니다", "12월 2일 09:05에 GitHub 릴리스에서 확인"},
		{"릴리스 없음", Check{State: "done", At: at}, "0.1.4", "", true, "ok", "Godseon Sync 0.1.4 — 최신 버전입니다", "09:05에 GitHub 릴리스에서 확인"},
		{"새 버전", Check{State: "done", Release: r, At: at}, "0.1.4", "", true, "new", "새 버전 0.1.5", "지금 쓰는 버전 0.1.4 · 2026-12-03 공개"},
		{"날짜 없음", Check{State: "done", Release: &Release{Version: "0.1.5"}, At: at}, "0.1.4", "", true, "new", "새 버전 0.1.5", "지금 쓰는 버전 0.1.4"},
		{"건너뜀", Check{State: "done", Release: r, At: at}, "0.1.4", "0.1.5", true, "muted", "새 버전 0.1.5", "지금 쓰는 버전 0.1.4 · 2026-12-03 공개 · 건너뛴 버전이라 알리지 않습니다"},
	} {
		l := CardLine(c.check, c.cur, c.skipped, c.auto, now)
		if l.Tone != c.tone || l.Title != c.title || l.Detail != c.detail {
			t.Errorf("%s: %+v", c.name, l)
		}
	}
	fresh := CardLine(Check{State: "done", Release: r, At: at}, "0.1.4", "", true, now)
	skipped := CardLine(Check{State: "done", Release: r, At: at}, "0.1.4", "0.1.5", true, now)
	latest := CardLine(Check{State: "done", Release: r, At: at}, "0.1.5", "", true, now)
	if fresh.Release != r || fresh.Skipped || skipped.Release != r || !skipped.Skipped || latest.Release != nil {
		t.Fatal("받기·릴리스 노트는 지금보다 새 버전일 때만, 건너뛰기 취소는 건너뛴 버전일 때")
	}

	i18n.SetLang(i18n.English)
	en := CardLine(Check{State: "done", Release: r, At: at}, "0.1.4", "0.1.5", true, now)
	if en.Title != "New version 0.1.5" || en.Detail != "You have 0.1.4 · released 2026-12-03 · skipped, so no notice" {
		t.Fatalf("영어: %+v", en)
	}
	if l := CardLine(Check{State: "done", Release: r, At: at.AddDate(0, 0, -1)}, "0.1.5", "", true, now); l.Detail != "Checked GitHub releases at Dec 2 09:05" {
		t.Fatalf("영어 날짜: %q", l.Detail)
	}
}
