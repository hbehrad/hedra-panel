package tgbot

import (
	"strings"
	"testing"

	"github.com/mhsanaei/3x-ui/v3/internal/web/service"
)

func TestShopScreensUseConfiguredShopName(t *testing.T) {
	_, _ = newScreenTgbot(t, false)
	initReportDB(t)
	if err := (&service.ShopService{}).SaveConfig(service.ShopConfig{ShopName: "Sonic Sale"}); err != nil {
		t.Fatal(err)
	}
	tb := &Tgbot{}
	screen := tb.newScreen("shop", "plans")
	if !strings.Contains(screen.header, "Sonic Sale") {
		t.Fatalf("shop header = %q, want configured name", screen.header)
	}
	if strings.Contains(screen.header, "tgbot.screens.shop") {
		t.Fatalf("shop header still uses the translation key: %q", screen.header)
	}
}
