package config

import (
	"strings"
	"testing"
)

func TestNormDrivePath(t *testing.T) {
	cases := map[string]string{
		" /GodseonSync//문서/ ": "GodseonSync/문서",
		`a\b\c`:               "a/b/c",
		"":                    "",
	}
	for in, want := range cases {
		if got := NormDrivePath(in); got != want {
			t.Errorf("NormDrivePath(%q) = %q, want %q", in, got, want)
		}
	}
}

var testPCs = []PC{
	{ID: "pc-mac", Name: "맥", OS: "mac"},
	{ID: "pc-win1", Name: "윈도우1", OS: "windows"},
	{ID: "pc-win2", Name: "윈도우2", OS: "windows"},
}

func TestValidate(t *testing.T) {
	ok := &Config{PCs: testPCs, Folders: []Folder{
		{ID: "1", Name: "문서", DrivePath: "GodseonSync/문서", Paths: map[string]string{
			"pc-mac": "/Users/me/문서", "pc-win1": `D:\문서`, "pc-win2": `C:\Users\me\문서`}},
		{ID: "2", Name: "사진", DrivePath: "사진 백업", Paths: map[string]string{
			"pc-mac": "~/Pictures", "pc-win1": `D:\사진`}},
	}}
	_ = ok.Normalize()
	if errs := Validate(ok); len(errs) != 0 {
		t.Fatalf("문제가 없어야 함: %v", errs)
	}

	bad := &Config{PCs: testPCs, Folders: []Folder{
		{ID: "1", Name: "a", DrivePath: "X/a", Paths: map[string]string{"pc-win1": `D:\work`, "pc-mac": "relative/path"}},
		{ID: "2", Name: "A", DrivePath: "X/a/b", Paths: map[string]string{"pc-win1": `d:/WORK/sub`}},
		{ID: "3", Name: "", DrivePath: ""},
		{ID: "4", Name: "root", DrivePath: "GodseonSync"},
		{ID: "5", Name: "status", DrivePath: "GodseonSync/.status/x"},
		{ID: "6", Name: "setting", DrivePath: "GodseonSync/setting.json"},
	}}
	_ = bad.Normalize()
	errs := strings.Join(Validate(bad), "\n")
	for _, want := range []string{"겹칩니다", "절대 경로", "이름이 비어", "드라이브 경로를 입력", "폴더 자체는", ".status/x 는 GodseonSync", "setting.json 는 GodseonSync"} {
		if !strings.Contains(errs, want) {
			t.Errorf("오류에 %q 가 있어야 함:\n%s", want, errs)
		}
	}
	// 같은 윈도우라도 PC 가 다르면 같은 경로를 써도 된다
	same := &Config{PCs: testPCs, Folders: []Folder{
		{ID: "1", Name: "a", DrivePath: "X/a", Paths: map[string]string{"pc-win1": `D:\work`, "pc-win2": `D:\work`}},
	}}
	_ = same.Normalize()
	if errs := Validate(same); len(errs) != 0 {
		t.Fatalf("PC 가 다르면 경로가 같아도 됨: %v", errs)
	}
}

func TestFiltersText(t *testing.T) {
	c := &Config{Exclude: []string{".DS_Store", "node_modules/", "- *.bak"}}
	f := &Folder{DrivePath: "GodseonSync/x", Exclude: []string{"*.tmp"}}
	got := FiltersText(c, f)
	for _, want := range []string{"- .DS_Store\n", "- node_modules/**\n", "- *.bak\n", "- *.tmp\n"} {
		if !strings.Contains(got, want) {
			t.Errorf("필터에 %q 가 있어야 함:\n%s", want, got)
		}
	}
}

func TestSameFoldersIgnoresPCs(t *testing.T) {
	a := Default()
	a.Folders = []Folder{{ID: "1", Name: "a", DrivePath: "X/a", Paths: map[string]string{"pc-mac": "/a"}}}
	_ = a.Normalize()
	b := Default()
	b.Folders = []Folder{{ID: "1", Name: "a", DrivePath: "X/a", Paths: map[string]string{"pc-mac": "/a"}}}
	b.PCs = testPCs
	b.Revision = 9
	_ = b.Normalize()
	if !SameFolders(a, b) {
		t.Fatal("PC 목록·revision 이 달라도 폴더 목록이 같으면 같다고 봐야 함")
	}
	b.Folders[0].Paths["pc-win1"] = `D:\a`
	if SameFolders(a, b) {
		t.Fatal("경로가 다르면 달라야 함")
	}
}

func TestNewerSchemaRejected(t *testing.T) {
	c := &Config{Version: SchemaVersion + 1}
	if err := c.Normalize(); err != ErrNewerSchema {
		t.Fatalf("새 버전 설정은 거부해야 함: %v", err)
	}
}

func TestGroupsNormalizeAndValidate(t *testing.T) {
	c := &Config{
		PCs: testPCs,
		Groups: []Group{
			{ID: " g-1 ", Name: " 업무 "},
			{ID: "g-1", Name: "중복ID"},
			{ID: "g-2", Name: "백업"},
		},
		Folders: []Folder{
			{ID: "f-1", Name: "문서", Group: " g-1 ", DrivePath: "GodseonSync/문서", Paths: map[string]string{"pc-mac": "/a"}},
			{ID: "f-2", Name: "사진", Group: "g-missing", DrivePath: "GodseonSync/사진", Paths: map[string]string{"pc-mac": "/b"}},
		},
	}
	if err := c.Normalize(); err != nil {
		t.Fatal(err)
	}
	if len(c.Groups) != 2 || c.Groups[0].ID != "g-1" || c.Groups[0].Name != "업무" {
		t.Fatalf("그룹 정규화 실패: %+v", c.Groups)
	}
	if c.Folders[0].Group != "g-1" || c.Folders[1].Group != "" {
		t.Fatalf("폴더 그룹 참조 정리 실패: %+v", c.Folders)
	}
	if errs := Validate(c); len(errs) != 0 {
		t.Fatalf("문제가 없어야 함: %v", errs)
	}

	// 빈 이름·중복 이름 검사
	bad := &Config{Groups: []Group{{ID: "g-1", Name: ""}, {ID: "g-2", Name: "Work"}, {ID: "g-3", Name: "work"}}}
	_ = bad.Normalize()
	errs := strings.Join(Validate(bad), "\n")
	for _, want := range []string{"이름이 비어 있는 그룹", "그룹 이름 'work' 이(가) 겹칩니다"} {
		if !strings.Contains(errs, want) {
			t.Errorf("오류에 %q 가 있어야 함:\n%s", want, errs)
		}
	}

	// SameFolders 는 그룹 변경·순서 변경·폴더의 그룹 이동을 감지해야 한다
	a := Default()
	a.Groups = []Group{{ID: "g-1", Name: "업무"}, {ID: "g-2", Name: "개인"}}
	a.Folders = []Folder{{ID: "f-1", Name: "문서", Group: "g-1", DrivePath: "GodseonSync/문서"}}
	_ = a.Normalize()
	b := Default()
	b.Groups = []Group{{ID: "g-1", Name: "업무"}, {ID: "g-2", Name: "개인"}}
	b.Folders = []Folder{{ID: "f-1", Name: "문서", Group: "g-1", DrivePath: "GodseonSync/문서"}}
	_ = b.Normalize()
	if !SameFolders(a, b) {
		t.Fatal("같은 그룹·폴더는 같다고 봐야 함")
	}
	b.Groups = []Group{{ID: "g-2", Name: "개인"}, {ID: "g-1", Name: "업무"}}
	if SameFolders(a, b) {
		t.Fatal("그룹 순서가 다르면 달라야 함")
	}
	b.Groups = []Group{{ID: "g-1", Name: "업무"}, {ID: "g-2", Name: "개인"}}
	b.Folders[0].Group = "g-2"
	if SameFolders(a, b) {
		t.Fatal("폴더의 그룹이 다르면 달라야 함")
	}
}
