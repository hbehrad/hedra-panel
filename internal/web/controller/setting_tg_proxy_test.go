package controller

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/mhsanaei/3x-ui/v3/internal/database/dbtest"
	"github.com/mhsanaei/3x-ui/v3/internal/web/service"
)

// A proxy-only save must restart the receiver. Otherwise the running bot keeps
// dialing Telegram directly and the new field appears to do nothing until a
// full panel restart.
func TestUpdateSettingReloadsTgbotWhenProxyChanges(t *testing.T) {
	t.Setenv("XUI_DB_FOLDER", t.TempDir())
	dbtest.InitDB(t, filepath.Join(t.TempDir(), "x-ui.db"))
	settings := &service.SettingService{}
	if err := settings.SetTgbotEnabled(true); err != nil {
		t.Fatal(err)
	}
	if err := settings.SetTgBotToken("123456:test-token"); err != nil {
		t.Fatal(err)
	}
	if err := settings.SetTgBotChatId("123456"); err != nil {
		t.Fatal(err)
	}
	if err := settings.SetTgBotProxy(""); err != nil {
		t.Fatal(err)
	}

	reloads := 0
	SetReloadTgbotFunc(func() { reloads++ })
	t.Cleanup(func() { SetReloadTgbotFunc(nil) })

	all, err := settings.GetAllSetting()
	if err != nil {
		t.Fatal(err)
	}
	all.TgBotProxy = "socks5://127.0.0.1:1060"
	payload, err := json.Marshal(all)
	if err != nil {
		t.Fatal(err)
	}

	post := func() string {
		t.Helper()
		gin.SetMode(gin.TestMode)
		router := gin.New()
		NewSettingController(router.Group("/panel/api"))
		req := httptest.NewRequest(http.MethodPost, "/panel/api/setting/update", strings.NewReader(string(payload)))
		req.Header.Set("Content-Type", "application/json")
		resp := httptest.NewRecorder()
		router.ServeHTTP(resp, req)
		return resp.Body.String()
	}

	if body := post(); !strings.Contains(body, `"success":true`) {
		t.Fatalf("proxy update failed: %s", body)
	}
	if reloads != 1 {
		t.Fatalf("proxy-only change triggered %d reloads, want 1", reloads)
	}
	if body := post(); !strings.Contains(body, `"success":true`) {
		t.Fatalf("unchanged settings save failed: %s", body)
	}
	if reloads != 1 {
		t.Fatalf("unchanged proxy triggered another reload; count=%d", reloads)
	}
}
