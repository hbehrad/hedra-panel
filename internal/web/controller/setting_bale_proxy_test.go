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

// The Bale bot's proxy, enable switch, token and chat IDs are fully independent
// from Telegram's: a Bale-only change reloads the Bale bot and never the
// Telegram one, and an empty Bale proxy never inherits tgBotProxy.
func TestUpdateSettingReloadsBalebotIndependently(t *testing.T) {
	t.Setenv("XUI_DB_FOLDER", t.TempDir())
	dbtest.InitDB(t, filepath.Join(t.TempDir(), "x-ui.db"))
	settings := &service.SettingService{}
	if err := settings.SetBaleBotEnabled(true); err != nil {
		t.Fatal(err)
	}
	if err := settings.SetBaleBotToken("123456:bale-test-token"); err != nil {
		t.Fatal(err)
	}
	if err := settings.SetBaleBotChatId("123456"); err != nil {
		t.Fatal(err)
	}
	if err := settings.SetBaleBotProxy(""); err != nil {
		t.Fatal(err)
	}

	tgReloads, baleReloads := 0, 0
	SetReloadTgbotFunc(func() { tgReloads++ })
	SetReloadBalebotFunc(func() { baleReloads++ })
	t.Cleanup(func() {
		SetReloadTgbotFunc(nil)
		SetReloadBalebotFunc(nil)
	})

	all, err := settings.GetAllSetting()
	if err != nil {
		t.Fatal(err)
	}
	all.BaleBotProxy = "socks5://127.0.0.1:1080"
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
		t.Fatalf("bale proxy update failed: %s", body)
	}
	if baleReloads != 1 {
		t.Fatalf("bale proxy change triggered %d bale reloads, want 1", baleReloads)
	}
	if tgReloads != 0 {
		t.Fatalf("bale proxy change triggered %d telegram reloads, want 0", tgReloads)
	}

	// An unchanged save must not reload either bot.
	if body := post(); !strings.Contains(body, `"success":true`) {
		t.Fatalf("unchanged settings save failed: %s", body)
	}
	if baleReloads != 1 || tgReloads != 0 {
		t.Fatalf("unchanged save reloaded bots: tg=%d bale=%d", tgReloads, baleReloads)
	}
}

// An empty Bale proxy stays empty: saving the settings must never copy the
// Telegram proxy into the Bale one.
func TestBaleProxyNeverInheritsTelegramProxy(t *testing.T) {
	t.Setenv("XUI_DB_FOLDER", t.TempDir())
	dbtest.InitDB(t, filepath.Join(t.TempDir(), "x-ui.db"))
	settings := &service.SettingService{}
	if err := settings.SetTgBotProxy("socks5://127.0.0.1:1060"); err != nil {
		t.Fatal(err)
	}
	if err := settings.SetBaleBotProxy(""); err != nil {
		t.Fatal(err)
	}

	all, err := settings.GetAllSetting()
	if err != nil {
		t.Fatal(err)
	}
	all.TgBotProxy = "socks5://127.0.0.1:1060"
	all.BaleBotProxy = ""
	if err := settings.UpdateAllSetting(all, service.SecretClears{}); err != nil {
		t.Fatal(err)
	}

	baleProxy, err := settings.GetBaleBotProxy()
	if err != nil {
		t.Fatal(err)
	}
	if baleProxy != "" {
		t.Fatalf("bale proxy = %q, want empty (never inherits the telegram proxy)", baleProxy)
	}
	tgProxy, err := settings.GetTgBotProxy()
	if err != nil {
		t.Fatal(err)
	}
	if tgProxy != "socks5://127.0.0.1:1060" {
		t.Fatalf("telegram proxy = %q, want it preserved", tgProxy)
	}
}
