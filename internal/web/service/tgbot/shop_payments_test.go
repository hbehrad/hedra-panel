package tgbot

import (
	"fmt"
	"strings"
	"testing"

	"github.com/mhsanaei/3x-ui/v3/internal/database"
	"github.com/mhsanaei/3x-ui/v3/internal/database/model"
	"github.com/mhsanaei/3x-ui/v3/internal/web/service"
	"github.com/mymmrac/telego"
)

func seedStarsShopOrder(t *testing.T, buyerID int64, price int64) (*service.ShopService, *model.ShopOrder) {
	t.Helper()
	plan := model.ShopPlan{
		Name: "Stars Plan", TrafficBytes: 1024, DurationDays: 30,
		PriceToman: price, GroupId: 1, Enable: true,
	}
	if err := database.GetDB().Create(&plan).Error; err != nil {
		t.Fatal(err)
	}
	shops := &service.ShopService{}
	order, err := shops.CreateOrder(service.ShopOrderRequest{
		BuyerTelegramID: buyerID, BuyerFirstName: "Buyer", PlanId: plan.Id,
		Type: model.ShopOrderTypePurchase, PaymentMethod: model.ShopPaymentStars,
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := shops.SetExternalPayment(order.Id, "XTR", "10", "2904900", "", ""); err != nil {
		t.Fatal(err)
	}
	return shops, order
}

func TestShopOrderIDFromPayload(t *testing.T) {
	for _, tc := range []struct {
		payload string
		want    int
		ok      bool
	}{
		{"shop:42", 42, true},
		{" shop:7 ", 7, true},
		{"shop:0", 0, false},
		{"shop:", 0, false},
		{"other:42", 0, false},
		{"", 0, false},
	} {
		got, ok := shopOrderIDFromPayload(tc.payload)
		if got != tc.want || ok != tc.ok {
			t.Errorf("payload %q = %d, %v; want %d, %v", tc.payload, got, ok, tc.want, tc.ok)
		}
	}
}

func TestShopPreCheckoutAnswersOnlyMatchingStarsOrder(t *testing.T) {
	tb, calls := newScreenTgbot(t, false)
	initReportDB(t)
	_, order := seedStarsShopOrder(t, 555, 100_000)

	query := &telego.PreCheckoutQuery{
		ID: "pre-checkout-1", From: telego.User{ID: 555}, Currency: "XTR",
		TotalAmount: 10, InvoicePayload: fmt.Sprintf("shop:%d", order.Id),
	}
	tb.handleShopPreCheckout(query)
	got := calls()
	idx := indexOf(got, "answerPreCheckoutQuery")
	if idx < 0 {
		t.Fatalf("pre-checkout was not answered: %v", methods(got))
	}
	if fmt.Sprint(got[idx].Payload["ok"]) != "true" {
		t.Fatalf("a matching pre-checkout was refused: %+v", got[idx].Payload)
	}

	query.TotalAmount = 11
	tb.handleShopPreCheckout(query)
	got = calls()
	last := -1
	for i, call := range got {
		if call.Method == "answerPreCheckoutQuery" {
			last = i
		}
	}
	if last < 0 || fmt.Sprint(got[last].Payload["ok"]) != "false" {
		t.Fatalf("a mismatched Star count was accepted: %+v", got)
	}
	if fmt.Sprint(got[last].Payload["error_message"]) == "" {
		t.Fatalf("a refused pre-checkout must explain itself: %+v", got[last].Payload)
	}
}

func TestShopSuccessfulPaymentClaimsOnceAndIgnoresReplay(t *testing.T) {
	tb, _ := newScreenTgbot(t, false)
	initReportDB(t)
	shops, order := seedStarsShopOrder(t, 556, 100_000)

	message := &telego.Message{
		Chat: telego.Chat{ID: 556, Type: telego.ChatTypePrivate},
		From: &telego.User{ID: 556, FirstName: "Buyer"},
		SuccessfulPayment: &telego.SuccessfulPayment{
			Currency: "XTR", TotalAmount: 10,
			InvoicePayload:          fmt.Sprintf("shop:%d", order.Id),
			TelegramPaymentChargeID: "telegram-charge-556",
		},
	}
	tb.handleShopSuccessfulPayment(message)

	stored, err := shops.GetOrder(order.Id)
	if err != nil {
		t.Fatal(err)
	}
	if stored.PaymentChargeID != "telegram-charge-556" {
		t.Fatalf("stored charge = %q", stored.PaymentChargeID)
	}
	var claims int64
	if err := database.GetDB().Model(&model.ShopPaymentClaim{}).Where("order_id = ?", order.Id).Count(&claims).Error; err != nil {
		t.Fatal(err)
	}
	if claims != 1 {
		t.Fatalf("claims = %d, want 1", claims)
	}

	// Telegram retries an update until it is confirmed; the replay must neither
	// claim nor deliver again.
	tb.handleShopSuccessfulPayment(message)
	if err := database.GetDB().Model(&model.ShopPaymentClaim{}).Where("order_id = ?", order.Id).Count(&claims).Error; err != nil {
		t.Fatal(err)
	}
	if claims != 1 {
		t.Fatalf("replayed payment created %d claims, want 1", claims)
	}
}

func TestShopInvoiceOffersStarsAndGram(t *testing.T) {
	tb, calls := newScreenTgbot(t, false)
	initReportDB(t)
	plan := model.ShopPlan{
		Name: "Ready", TrafficBytes: 1024, DurationDays: 30,
		PriceToman: 100_000, GroupId: 1, Enable: true,
	}
	if err := database.GetDB().Create(&plan).Error; err != nil {
		t.Fatal(err)
	}
	shops := &service.ShopService{}
	if err := shops.SaveConfig(service.ShopConfig{
		ShopName: "HEDRA", CardNumber: "6037", CardHolder: "Holder", Currency: "Toman",
		PerGBPriceToman: 5000, MinCustomGB: 1, StarUSD: 0.013, StarsEnabled: true, GramWallet: "UQD7eXMmYO4SHKolyP0PLdtb_dGEGJQWLUjB_TL-ay0m7FDG",
	}); err != nil {
		t.Fatal(err)
	}
	tb.screenShopInvoice(555, 555, plan.Id, 0)
	body := fmt.Sprint(calls())
	for _, want := range []string{"shop_bs:", "shop_bg:"} {
		if !strings.Contains(body, want) {
			t.Fatalf("invoice screen is missing %q: %s", want, body)
		}
	}

	if err := shops.SaveConfig(service.ShopConfig{
		ShopName: "HEDRA", CardNumber: "6037", CardHolder: "Holder", Currency: "Toman",
		PerGBPriceToman: 5000, MinCustomGB: 1, StarUSD: 0.013, StarsEnabled: true, GramWallet: "",
	}); err != nil {
		t.Fatal(err)
	}
	before := len(calls())
	tb.screenShopInvoice(555, 555, plan.Id, 0)
	newCalls := calls()[before:]
	body = fmt.Sprint(newCalls)
	if !strings.Contains(body, "shop_bs:") {
		t.Fatalf("Stars must stay available without a GRAM wallet: %s", body)
	}
	if strings.Contains(body, "shop_bg:") {
		t.Fatalf("GRAM button appeared without a wallet: %s", body)
	}
}

func TestShopStarsSwitchHidesAndRefusesWhenDisabled(t *testing.T) {
	tb, calls := newScreenTgbot(t, false)
	initReportDB(t)
	plan := model.ShopPlan{
		Name: "Ready", TrafficBytes: 1024, DurationDays: 30,
		PriceToman: 100_000, GroupId: 1, Enable: true,
	}
	if err := database.GetDB().Create(&plan).Error; err != nil {
		t.Fatal(err)
	}
	shops := &service.ShopService{}
	disabled := service.ShopConfig{
		ShopName: "HEDRA", CardNumber: "6037", CardHolder: "Holder", Currency: "Toman",
		PerGBPriceToman: 5000, MinCustomGB: 1, StarUSD: 0.013, StarsEnabled: false,
		GramWallet: "UQD7eXMmYO4SHKolyP0PLdtb_dGEGJQWLUjB_TL-ay0m7FDG",
	}
	if err := shops.SaveConfig(disabled); err != nil {
		t.Fatal(err)
	}
	config, err := shops.GetConfig()
	if err != nil || config.StarsEnabled {
		t.Fatalf("disabled switch read back = %+v, %v", config, err)
	}

	tb.screenShopInvoice(555, 555, plan.Id, 0)
	body := fmt.Sprint(calls())
	if strings.Contains(body, "shop_bs:") {
		t.Fatalf("Stars button appeared while disabled: %s", body)
	}
	if !strings.Contains(body, "shop_bg:") {
		t.Fatalf("GRAM button must stay available: %s", body)
	}

	before := len(calls())
	tb.startShopStarsOrder(555, service.ShopOrderRequest{
		BuyerTelegramID: 555, BuyerFirstName: "Buyer", PlanId: plan.Id,
		Type: model.ShopOrderTypePurchase,
	})
	if got := fmt.Sprint(calls()[before:]); !strings.Contains(got, "غیرفعال") {
		t.Fatalf("disabled Stars order was not refused: %s", got)
	}
	before = len(calls())
	tb.startShopTopupMethod(555, telego.User{ID: 555, FirstName: "Buyer"}, 50_000, model.ShopPaymentStars)
	if got := fmt.Sprint(calls()[before:]); !strings.Contains(got, "غیرفعال") {
		t.Fatalf("disabled Stars top-up was not refused: %s", got)
	}
	var orders int64
	if err := database.GetDB().Model(&model.ShopOrder{}).Where("buyer_telegram_id = ?", 555).Count(&orders).Error; err != nil {
		t.Fatal(err)
	}
	if orders != 0 {
		t.Fatalf("disabled Stars created %d orders", orders)
	}

	enabled := disabled
	enabled.StarsEnabled = true
	if err := shops.SaveConfig(enabled); err != nil {
		t.Fatal(err)
	}
	before = len(calls())
	tb.screenShopInvoice(555, 555, plan.Id, 0)
	if got := fmt.Sprint(calls()[before:]); !strings.Contains(got, "shop_bs:") {
		t.Fatalf("Stars button missing after enabling: %s", got)
	}
}
