package server

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/afy0817/GodseonSync/internal/buildinfo"
	"github.com/afy0817/GodseonSync/internal/store"
)

// 앱 업데이트 API: 켤 때 확인 스위치, 지금 확인, 점·떠 있는 알림, 건너뛰기·취소, 닫기, 개발 빌드.
func TestUpdateAPI(t *testing.T) {
	home(t, "nodrive")
	gh := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"tag_name":"v0.1.5","html_url":"https://github.com/afy0817/GodseonSync/releases/tag/v0.1.5","published_at":"2026-12-03T06:30:50Z",
			"assets":[{"name":"GodseonSync-0.1.5-mac.dmg","browser_download_url":"https://github.com/afy0817/GodseonSync/releases/download/v0.1.5/GodseonSync-0.1.5-mac.dmg"}]}`))
	}))
	defer gh.Close()
	was := buildinfo.Version
	t.Cleanup(func() { buildinfo.Version = was })
	buildinfo.Version = "0.1.4"
	s := newServer()
	s.Update.API = gh.URL

	view := func(out map[string]any) (line map[string]any, pending map[string]any) {
		t.Helper()
		line, _ = out["line"].(map[string]any)
		pending, _ = out["pending"].(map[string]any)
		return line, pending
	}

	if code, out := call(t, s, "POST", "/api/background", map[string]any{"update_check": true}); code != 200 || !store.LoadSettings().UpdateCheck {
		t.Fatalf("켤 때 확인 켜기: %d %v", code, out)
	}
	code, out := call(t, s, "GET", "/api/update", nil)
	if line, pending := view(out); code != 200 || out["state"] != "idle" || out["auto"] != true || out["dev"] != false || pending != nil || line["tone"] != "muted" {
		t.Fatalf("처음: %d %v", code, out)
	}
	if code, out := call(t, s, "POST", "/api/update/skip", map[string]any{"skip": true}); code != 400 || out["error"] == nil {
		t.Fatalf("확인 전에는 건너뛸 버전이 없다: %d %v", code, out)
	}

	// 지금 확인: 점은 있고 떠 있는 알림은 없다 (켤 때 찾은 경우에만)
	code, out = call(t, s, "POST", "/api/update/check", nil)
	if line, pending := view(out); code != 200 || pending["version"] != "0.1.5" || out["notice"] != false || line["tone"] != "new" || line["title"] != "새 버전 0.1.5" {
		t.Fatalf("지금 확인: %d %v", code, out)
	}
	if _, st := call(t, s, "GET", "/api/status", nil); st["update"].(map[string]any)["pending"] == nil {
		t.Fatalf("상태 폴링에도 실린다: %v", st["update"])
	}

	// 켤 때 확인으로 찾음 → 떠 있는 알림, 닫으면 이번 실행 동안 숨김 (점은 그대로)
	s.Update.Run(true, 0)
	if _, out := call(t, s, "GET", "/api/update", nil); out["notice"] != true {
		t.Fatalf("켤 때 찾으면 떠 있는 알림: %v", out)
	}
	if _, out := call(t, s, "POST", "/api/update/dismiss", nil); out["notice"] != false || out["pending"] == nil {
		t.Fatalf("닫기: %v", out)
	}

	// 건너뛰기 → 점·알림 없음, 칸에는 건너뛰기 취소. 취소하면 다시.
	s.Update.Run(true, 0)
	code, out = call(t, s, "POST", "/api/update/skip", map[string]any{"skip": true})
	if line, pending := view(out); code != 200 || pending != nil || out["notice"] != false || line["skipped"] != true || store.LoadSettings().SkippedUpdate != "0.1.5" {
		t.Fatalf("건너뛰기: %d %v", code, out)
	}
	code, out = call(t, s, "POST", "/api/update/skip", map[string]any{"skip": false})
	if _, pending := view(out); code != 200 || pending == nil || store.LoadSettings().SkippedUpdate != "" {
		t.Fatalf("건너뛰기 취소: %d %v", code, out)
	}

	// 받기·릴리스 노트는 브라우저를 열기 때문에 여기서는 잘못된 요청만 본다 (주소는 update 패키지 테스트)
	if code, out := call(t, s, "POST", "/api/update/open", map[string]any{"what": "https://example.com"}); code != 400 || out["error"] == nil {
		t.Fatalf("모르는 열기: %d %v", code, out)
	}

	if code, _ := call(t, s, "POST", "/api/background", map[string]any{"update_check": false}); code != 200 || store.LoadSettings().UpdateCheck {
		t.Fatal("켤 때 확인 끄기")
	}

	buildinfo.Version = "0.1.0-dev"
	if code, out := call(t, s, "POST", "/api/update/check", nil); code != 400 || out["error"] == nil {
		t.Fatalf("개발 빌드는 확인하지 않는다: %d %v", code, out)
	}
	if _, out := call(t, s, "GET", "/api/update", nil); out["dev"] != true || out["pending"] != nil {
		t.Fatalf("개발 빌드: %v", out)
	}
}

// 앱 정보 외부 링크 열기 API: 허용된 4개 GitHub 링크만 기본 브라우저로 열고, 그 외 값은 거절한다.
func TestAboutOpenAPI(t *testing.T) {
	home(t, "nodrive")
	s := newServer()
	orig := openBrowser
	t.Cleanup(func() { openBrowser = orig })

	var opened []string
	openBrowser = func(u string) error {
		opened = append(opened, u)
		return nil
	}

	want := map[string]string{
		"repo":     "https://github.com/afy0817/GodseonSync",
		"releases": "https://github.com/afy0817/GodseonSync/releases",
		"issues":   "https://github.com/afy0817/GodseonSync/issues",
		"privacy":  "https://github.com/afy0817/GodseonSync/blob/main/PRIVACY.md",
	}
	for _, k := range []string{"repo", "releases", "issues", "privacy"} {
		code, out := call(t, s, "POST", "/api/about/open", map[string]any{"what": k})
		if code != http.StatusOK || out["ok"] != true {
			t.Fatalf("%s 열기 실패: %d %v", k, code, out)
		}
		if got := opened[len(opened)-1]; got != want[k] {
			t.Fatalf("%s 주소: %q != %q", k, got, want[k])
		}
	}

	before := len(opened)
	for _, bad := range []string{"", "https://example.com", "download"} {
		code, out := call(t, s, "POST", "/api/about/open", map[string]any{"what": bad})
		if code != http.StatusBadRequest || out["error"] == nil {
			t.Fatalf("모르는 링크 %q 는 거절해야 함: %d %v", bad, code, out)
		}
	}
	if len(opened) != before {
		t.Fatalf("잘못된 요청으로 브라우저를 열면 안 됨: %v", opened)
	}

	openBrowser = func(u string) error { return errors.New("browser failed") }
	if code, out := call(t, s, "POST", "/api/about/open", map[string]any{"what": "repo"}); code != http.StatusBadRequest || out["error"] != "browser failed" {
		t.Fatalf("브라우저 열기 실패 전파: %d %v", code, out)
	}
}
