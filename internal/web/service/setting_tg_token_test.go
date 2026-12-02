package service

import (
	"github.com/mhsanaei/3x-ui/v3/internal/database/dbtest"
	"path/filepath"
	"testing"
)

func TestDebugTokenPreservedAcrossRedactedProxySave(t *testing.T) {
	t.Setenv("XUI_DB_FOLDER", t.TempDir())
	dbtest.InitDB(t, filepath.Join(t.TempDir(), "x-ui.db"))
	s := &SettingService{}
	if err := s.SetTgBotToken("secret-token"); err != nil {
		t.Fatal(err)
	}
	all, err := s.GetAllSetting()
	if err != nil {
		t.Fatal(err)
	}
	all.TgBotToken = ""
	all.TgBotProxy = "socks5://127.0.0.1:1060"
	if err := s.UpdateAllSetting(all, SecretClears{}); err != nil {
		t.Fatal(err)
	}
	got, err := s.GetTgBotToken()
	if err != nil {
		t.Fatal(err)
	}
	if got != "secret-token" {
		t.Fatalf("token=%q", got)
	}
}
