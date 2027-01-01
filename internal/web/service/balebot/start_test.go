package balebot

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/mhsanaei/3x-ui/v3/internal/database/dbtest"
	"github.com/mhsanaei/3x-ui/v3/internal/web/service"
)

// startTestSettings prepares a Bale configuration in a throwaway database.
func startTestSettings(t *testing.T, token, chatId string) *service.SettingService {
	t.Helper()
	dir := t.TempDir()
	t.Setenv("XUI_DB_FOLDER", dir)
	dbtest.InitDB(t, filepath.Join(dir, "x-ui.db"))
	settings := &service.SettingService{}
	if err := settings.SetBaleBotEnabled(true); err != nil {
		t.Fatal(err)
	}
	if err := settings.SetBaleBotToken(token); err != nil {
		t.Fatal(err)
	}
	if err := settings.SetBaleBotChatId(chatId); err != nil {
		t.Fatal(err)
	}
	if err := settings.SetBaleBotProxy(""); err != nil {
		t.Fatal(err)
	}
	return settings
}

// An empty token must fail Start with a descriptive error instead of the old
// silent nil return, which left the panel reporting "bot is not running"
// with no clue why.
func TestBalebotStartRequiresToken(t *testing.T) {
	startTestSettings(t, "", "")
	bot := (&Balebot{}).NewBalebot()
	err := bot.Start(os.DirFS("../.."))
	if err == nil {
		t.Fatal("Start with empty token returned nil error")
	}
	if !strings.Contains(strings.ToLower(err.Error()), "token") {
		t.Fatalf("Start error should mention the token, got: %v", err)
	}
	if bot.IsRunning() {
		t.Fatal("bot must not be running after a failed start")
	}
}

// A configured bot must come up (IsRunning) and shut down cleanly again.
func TestBalebotStartAndStop(t *testing.T) {
	startTestSettings(t, "1234567890:abcdefghijklmnopqrstuvwxyzABCDEFGHI", "1590778634")
	bot := (&Balebot{}).NewBalebot()
	if err := bot.Start(os.DirFS("../..")); err != nil {
		t.Fatalf("Start failed: %v", err)
	}
	t.Cleanup(bot.Stop)

	deadline := time.Now().Add(5 * time.Second)
	for !bot.IsRunning() {
		if time.Now().After(deadline) {
			t.Fatal("bot never started receiving")
		}
		time.Sleep(20 * time.Millisecond)
	}
	if liveBot() == nil {
		t.Fatal("live bot instance is nil while running")
	}

	bot.Stop()
	if bot.IsRunning() {
		t.Fatal("bot still reports running after Stop")
	}
	// The instance itself is intentionally kept (stoppableCaller makes any
	// in-flight call fail cleanly), but it must no longer accept traffic.
	if b := liveBot(); b != nil {
		if _, err := b.GetMe(context.Background()); err == nil {
			t.Fatal("stopped bot still answers API calls")
		}
	}
}
