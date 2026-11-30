package store

import (
	"encoding/json"
	"os"
	"testing"
)

// 업데이트 확인 선택: 처음과 예전 settings.json 은 켜짐, 끈 것·건너뛴 버전은 저장되고 다른 설정은 그대로.
func TestUpdateSettings(t *testing.T) {
	t.Setenv("GODSEONSYNC_HOME", t.TempDir())
	if s := LoadSettings(); !s.UpdateCheck || s.SkippedUpdate != "" {
		t.Fatalf("처음: %+v", s)
	}
	old := `{"client_id":"pc-1","client_name":"맥북","interval_minutes":30,"start_in_tray":false,"configured":true}`
	if err := os.WriteFile(SettingsFile(), []byte(old), 0o644); err != nil {
		t.Fatal(err)
	}
	if s := LoadSettings(); !s.UpdateCheck || s.StartInTray || s.IntervalMinutes != 30 {
		t.Fatalf("키가 없는 예전 파일은 켜짐: %+v", s)
	}

	s := LoadSettings()
	s.UpdateCheck, s.SkippedUpdate = false, "0.1.5"
	if err := SaveSettings(s); err != nil {
		t.Fatal(err)
	}
	var disk map[string]any
	b, _ := os.ReadFile(SettingsFile())
	if err := json.Unmarshal(b, &disk); err != nil || disk["update_check"] != false || disk["skipped_update"] != "0.1.5" {
		t.Fatalf("파일: %s", b)
	}
	if s := LoadSettings(); s.UpdateCheck || s.SkippedUpdate != "0.1.5" || s.ClientName != "맥북" || s.IntervalMinutes != 30 || !s.Configured {
		t.Fatalf("다시 읽기: %+v", s)
	}

	s.UpdateCheck, s.SkippedUpdate = true, ""
	if err := SaveSettings(s); err != nil {
		t.Fatal(err)
	}
	b, _ = os.ReadFile(SettingsFile())
	disk = nil
	_ = json.Unmarshal(b, &disk)
	if _, has := disk["skipped_update"]; has || disk["update_check"] != true {
		t.Fatalf("건너뛰기 취소: %s", b)
	}
}
