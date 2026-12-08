// Package update 는 GitHub 릴리스로 새 버전이 나왔는지 확인한다.
// 요청은 최신 릴리스를 묻는 하나뿐이고 앱 버전·파일·사용 정보는 넣지 않는다. 받기는 브라우저로 열고, 설치는 사용자가 한다.
package update

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/afy0817/GodseonSync/internal/i18n"
)

// LatestAPI 는 이 앱의 워크플로가 게시하는 릴리스 중 최신 것을 주는 주소다 (초안·미리 릴리스는 빠진다).
const LatestAPI = "https://api.github.com/repos/afy0817/GodseonSync/releases/latest"

// githubPrefix 로 시작하는 주소만 브라우저로 연다.
const githubPrefix = "https://github.com/"

// Asset 은 릴리스에 올린 파일 하나다.
type Asset struct {
	Name string `json:"name"`
	URL  string `json:"url"`
}

// Release 는 최신 릴리스다.
type Release struct {
	Version string  `json:"version"` // "0.1.5" — 태그에서 v 를 뗀 것
	Tag     string  `json:"tag"`
	Page    string  `json:"page"`           // 릴리스 페이지 (노트와 모든 파일)
	Date    string  `json:"date,omitempty"` // "2026-12-03", GitHub 이 안 주면 빈 문자열
	Assets  []Asset `json:"-"`
}

// ---------------------------------------------------------------- 버전

type version struct {
	num [3]int
	pre string // "-" 뒤 (미리 릴리스·개발 빌드), 없으면 정식
}

var (
	versionRe  = regexp.MustCompile(`^v?(\d+)\.(\d+)\.(\d+)(?:-([0-9A-Za-z.-]+))?(?:\+[0-9A-Za-z.-]+)?$`)
	describeRe = regexp.MustCompile(`-\d+-g[0-9a-f]+$`) // git describe 가 태그 뒤 커밋에 붙이는 "-3-gabc1234"
)

func parse(s string) (version, bool) {
	m := versionRe.FindStringSubmatch(strings.TrimSpace(s))
	if m == nil {
		return version{}, false
	}
	var v version
	for i := range v.num {
		n, err := strconv.Atoi(m[i+1])
		if err != nil {
			return version{}, false
		}
		v.num[i] = n
	}
	v.pre = m[4]
	return v, true
}

// current 는 이 앱의 버전이다. 태그 뒤 커밋으로 만든 빌드(0.1.4-3-gabc1234)는 그 태그(0.1.4)로 본다.
func current(s string) (version, bool) {
	return parse(describeRe.ReplaceAllString(strings.TrimSpace(s), ""))
}

// DevBuild 는 새 버전을 확인하지 않는 개발 빌드인지다: x.y.z 가 아니거나(태그 없는 git 해시) -dev 가 붙은 버전.
func DevBuild(cur string) bool {
	v, ok := current(cur)
	return !ok || strings.Contains(v.pre, "dev")
}

// IsNewer 는 latest 가 cur 보다 높은 버전인지다. x.y.z 숫자로 견주고, 숫자가 같으면 미리 릴리스(-beta)가 정식보다 낮다.
// x.y.z 가 아닌 쪽이 있으면 false.
func IsNewer(latest, cur string) bool {
	a, ok1 := parse(latest)
	b, ok2 := current(cur)
	if !ok1 || !ok2 {
		return false
	}
	for i := range a.num {
		if a.num[i] != b.num[i] {
			return a.num[i] > b.num[i]
		}
	}
	return a.pre == "" && b.pre != ""
}

// ---------------------------------------------------------------- GitHub 응답

// ReleaseOf 는 GitHub releases/latest 응답을 읽는다. 초안이거나 태그가 x.y.z 가 아니거나 페이지가 GitHub 이 아니면 nil
// (새 버전 없음으로 본다). 받을 파일도 GitHub 주소인 것만 남긴다.
func ReleaseOf(body []byte) (*Release, error) {
	var r struct {
		TagName     string `json:"tag_name"`
		HTMLURL     string `json:"html_url"`
		Draft       bool   `json:"draft"`
		PublishedAt string `json:"published_at"`
		Assets      []struct {
			Name string `json:"name"`
			URL  string `json:"browser_download_url"`
		} `json:"assets"`
	}
	if err := json.Unmarshal(body, &r); err != nil {
		return nil, fmt.Errorf(i18n.T("응답을 읽지 못함: %v"), err)
	}
	if _, ok := parse(r.TagName); !ok || r.Draft || !strings.HasPrefix(r.HTMLURL, githubPrefix) {
		return nil, nil
	}
	rel := &Release{Version: strings.TrimPrefix(strings.TrimSpace(r.TagName), "v"), Tag: r.TagName, Page: r.HTMLURL}
	if d := r.PublishedAt; len(d) >= 10 {
		if _, err := time.Parse("2006-01-02", d[:10]); err == nil {
			rel.Date = d[:10]
		}
	}
	for _, a := range r.Assets {
		if a.Name != "" && strings.HasPrefix(a.URL, githubPrefix) {
			rel.Assets = append(rel.Assets, Asset{Name: a.Name, URL: a.URL})
		}
	}
	return rel, nil
}

// DownloadURL 은 받기가 여는 주소다: 이 OS·아키텍처에 맞는 릴리스 파일, 못 고르면 릴리스 페이지.
// 윈도우는 설치판(installed)이면 설치 파일, 아니면 포터블 zip.
func DownloadURL(r *Release, goos, goarch string, installed bool) string {
	ending := ""
	switch goos {
	case "darwin":
		ending = "-mac.dmg"
	case "windows":
		ending = "-windows-portable.zip"
		if installed {
			ending = "-windows-setup.exe"
		}
	case "linux":
		ending = "-linux-" + goarch + ".tar.gz"
	}
	for _, a := range r.Assets {
		if ending != "" && strings.HasSuffix(a.Name, ending) {
			return a.URL
		}
	}
	return r.Page
}

// DownloadHere 는 이 PC(OS·아키텍처, 윈도우는 설치판인지)에서 받기가 여는 주소다. exe 는 이 프로그램 실행 파일.
func DownloadHere(r *Release, exe string) string {
	return DownloadURL(r, runtime.GOOS, runtime.GOARCH, runtime.GOOS == "windows" && Installed(exe))
}

// Installed 는 윈도우에서 설치 파일로 설치한 GodseonSync 인지다 (실행 파일 옆에 Inno Setup 제거 프로그램이 있다).
func Installed(exe string) bool {
	m, _ := filepath.Glob(filepath.Join(filepath.Dir(exe), "unins*.exe"))
	return len(m) > 0
}

// Fetch 는 최신 릴리스를 묻는다. 저장소에 릴리스가 없으면(404) nil.
// 실패 이유는 짧게 (HTTP 403, timeout, 연결 오류).
func Fetch(ctx context.Context, api string) (*Release, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, api, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("User-Agent", "GodseonSync") // GitHub API 는 User-Agent 가 없으면 거절한다 (앱 이름만)
	resp, err := (&http.Client{Timeout: 15 * time.Second}).Do(req)
	if err != nil {
		var ne net.Error
		if errors.As(err, &ne) && ne.Timeout() {
			return nil, errors.New("timeout")
		}
		var ue *url.Error
		if errors.As(err, &ue) {
			return nil, ue.Err
		}
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusNotFound {
		return nil, nil
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return nil, err
	}
	return ReleaseOf(body)
}

// ---------------------------------------------------------------- 확인 상태

// Check 는 이번 실행에서 마지막으로 확인한 결과다.
type Check struct {
	State   string    `json:"state"`             // idle / checking / done / failed
	Release *Release  `json:"release,omitempty"` // done: 최신 릴리스 (저장소에 릴리스가 없으면 nil)
	At      time.Time `json:"at"`                // done / failed 시각
	Detail  string    `json:"detail,omitempty"`  // failed: 이유
}

// Checker 는 확인 결과를 들고 있다 (에이전트 하나에 하나).
type Checker struct {
	API      string // 묻는 주소 (테스트는 바꾼다)
	OnChange func() // 확인이 끝날 때마다 (트레이 메뉴를 바꾼다)

	mu      sync.Mutex
	check   Check
	running chan struct{}
	notice  string // 켤 때 확인으로 찾은 버전: 설정 창에 떠 있는 알림을 띄운다 (닫으면 비운다)
}

// NewChecker 는 아직 확인하지 않은 Checker 다.
func NewChecker() *Checker { return &Checker{API: LatestAPI, check: Check{State: "idle"}} }

// Run 은 wait 만큼 기다렸다가 최신 릴리스를 묻고 결과를 남긴다. atStart 는 켤 때 확인 (떠 있는 알림을 띄운다).
// 이미 묻는 중이면 그 결과를 기다린다.
func (c *Checker) Run(atStart bool, wait time.Duration) Check {
	c.mu.Lock()
	if ch := c.running; ch != nil {
		c.mu.Unlock()
		<-ch
		return c.Snapshot()
	}
	ch := make(chan struct{})
	c.running = ch
	c.check = Check{State: "checking"}
	c.mu.Unlock()

	time.Sleep(wait)
	rel, err := Fetch(context.Background(), c.API)

	c.mu.Lock()
	if err != nil {
		c.check = Check{State: "failed", At: time.Now(), Detail: err.Error()}
	} else {
		c.check = Check{State: "done", Release: rel, At: time.Now()}
		if atStart && rel != nil {
			c.notice = rel.Version
		}
	}
	c.running = nil
	close(ch)
	out := c.check
	c.mu.Unlock()
	if c.OnChange != nil {
		c.OnChange()
	}
	return out
}

// Snapshot 은 지금 결과다.
func (c *Checker) Snapshot() Check {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.check
}

// Notice 는 떠 있는 알림을 띄울 버전이다 (없으면 빈 문자열).
func (c *Checker) Notice() string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.notice
}

// DismissNotice 는 떠 있는 알림을 이번 실행 동안 숨긴다.
func (c *Checker) DismissNotice() {
	c.mu.Lock()
	c.notice = ""
	c.mu.Unlock()
}

// ---------------------------------------------------------------- 화면

// Pending 은 알려야 할 새 버전이다: 지금 버전보다 높고 사용자가 건너뛰지 않은 최신 릴리스 (없으면 nil, 개발 빌드도 nil).
func Pending(c Check, cur, skipped string) *Release {
	if c.State != "done" || c.Release == nil || DevBuild(cur) || !IsNewer(c.Release.Version, cur) || c.Release.Version == skipped {
		return nil
	}
	return c.Release
}

// Line 은 설정 › 일반 › 앱 업데이트 칸의 글이다.
type Line struct {
	Tone    string   `json:"tone"` // ok / new / busy / muted / bad
	Title   string   `json:"title"`
	Detail  string   `json:"detail"`
	Release *Release `json:"release,omitempty"` // 지금보다 새 버전 (건너뛴 것 포함): 받기·릴리스 노트를 보인다
	Skipped bool     `json:"skipped"`           // 그 버전을 건너뛰었다
}

// CardLine 은 앱 업데이트 칸에 보일 글이다. now 는 확인 시각을 '15:04' 로 쓸지 '1월 2일 15:04' 로 쓸지 정한다.
func CardLine(c Check, cur, skipped string, auto bool, now time.Time) Line {
	name := "Godseon Sync " + cur
	switch {
	case DevBuild(cur):
		return Line{Tone: "muted", Title: name, Detail: i18n.T("개발 빌드라 새 버전을 확인하지 않습니다.")}
	case c.State == "checking":
		return Line{Tone: "busy", Title: name, Detail: i18n.T("새 버전을 확인하는 중…")}
	case c.State == "failed":
		return Line{Tone: "bad", Title: name, Detail: i18n.T("확인하지 못했습니다 (%s) — 인터넷 연결을 확인하고 다시 시도하세요.", c.Detail)}
	case c.State == "done":
		if r := c.Release; r != nil && IsNewer(r.Version, cur) {
			detail := i18n.T("지금 쓰는 버전 %s", cur)
			if r.Date != "" {
				detail = i18n.T("지금 쓰는 버전 %s · %s 공개", cur, r.Date)
			}
			if r.Version == skipped {
				return Line{Tone: "muted", Title: i18n.T("새 버전 %s", r.Version), Detail: detail + " · " + i18n.T("건너뛴 버전이라 알리지 않습니다"), Release: r, Skipped: true}
			}
			return Line{Tone: "new", Title: i18n.T("새 버전 %s", r.Version), Detail: detail, Release: r}
		}
		return Line{Tone: "ok", Title: i18n.T("%s — 최신 버전입니다", name), Detail: i18n.T("%s에 GitHub 릴리스에서 확인", clock(c.At, now))}
	}
	if auto {
		return Line{Tone: "muted", Title: name, Detail: i18n.T("다음에 Godseon Sync 가 켜질 때 확인합니다 — ‘지금 확인’을 누르면 바로 확인합니다.")}
	}
	return Line{Tone: "muted", Title: name, Detail: i18n.T("켤 때 확인이 꺼져 있습니다 — ‘지금 확인’을 누르면 확인합니다.")}
}

// clock 은 확인 시각이다: 오늘이면 '15:04', 아니면 '1월 2일 15:04'.
func clock(at, now time.Time) string {
	at, now = at.Local(), now.Local()
	if at.YearDay() == now.YearDay() && at.Year() == now.Year() {
		return at.Format("15:04")
	}
	return at.Format(i18n.T("1월 2일 15:04"))
}
