package tgbot

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/mhsanaei/3x-ui/v3/internal/database"
	"github.com/mhsanaei/3x-ui/v3/internal/database/model"
	"github.com/mhsanaei/3x-ui/v3/internal/web/service"
	"github.com/mymmrac/telego"
)

func latestShopOrderFor(t *testing.T, buyerID int64) *model.ShopOrder {
	t.Helper()
	var order model.ShopOrder
	if err := database.GetDB().Where("buyer_telegram_id = ?", buyerID).Order("id desc").First(&order).Error; err != nil {
		t.Fatalf("load latest order for %d: %v", buyerID, err)
	}
	return &order
}

func assertCopyableCardPayment(t *testing.T, calls []apiCall, order *model.ShopOrder, cardNumber string) {
	t.Helper()
	body := ""
	for i := len(calls) - 1; i >= 0; i-- {
		text := calls[i].text()
		if strings.Contains(text, fmt.Sprintf("#%d", order.Id)) {
			body = text
			break
		}
	}
	if body == "" {
		t.Fatalf("card payment screen not found in calls: %+v", calls)
	}
	if !strings.Contains(body, fmt.Sprintf("<code>%d</code>", order.AmountToman)) {
		t.Fatalf("amount %d is not copyable <code>: %s", order.AmountToman, body)
	}
	if !strings.Contains(body, fmt.Sprintf("<code>%s</code>", cardNumber)) {
		t.Fatalf("card number is not copyable <code>: %s", body)
	}
	for _, want := range []string{
		"با کلیک روی مبلغ، مبلغ کپی می‌شود",
		"با کلیک روی شماره کارت، شماره کارت کپی می‌شود",
		"مبلغ را دقیقاً تا آخرین رقم واریز کنید",
		"تأیید پرداخت به‌صورت خودکار انجام نمی‌شود",
	} {
		if !strings.Contains(body, want) {
			t.Fatalf("payment description is missing %q: %s", want, body)
		}
	}
}

func TestShopCardPaymentScreensMakeAmountAndCardCopyable(t *testing.T) {
	tb, calls := newScreenTgbot(t, false)
	initReportDB(t)
	shops := &service.ShopService{}
	const cardNumber = "6037123456789012"
	if err := shops.SaveConfig(service.ShopConfig{
		ShopName: "HEDRA", CardNumber: cardNumber, CardHolder: "Holder", Currency: "Toman",
		PerGBPriceToman: 5000, MinCustomGB: 1, StarUSD: 0.013, StarsEnabled: true,
	}); err != nil {
		t.Fatal(err)
	}
	plan := model.ShopPlan{
		Name: "Ready", TrafficBytes: 1024, DurationDays: 30,
		PriceToman: 100_000, GroupId: 1, Enable: true,
	}
	if err := database.GetDB().Create(&plan).Error; err != nil {
		t.Fatal(err)
	}

	// Purchase/renewal card order.
	before := len(calls())
	tb.startShopCardOrder(555, chatUser{chatID: 555, userID: 555}, service.ShopOrderRequest{
		BuyerTelegramID: 555, BuyerFirstName: "Buyer", PlanId: plan.Id, Type: model.ShopOrderTypePurchase,
	})
	purchase := latestShopOrderFor(t, 555)
	if purchase.AmountToman >= plan.PriceToman {
		t.Fatalf("purchase card amount = %d, want below %d", purchase.AmountToman, plan.PriceToman)
	}
	assertCopyableCardPayment(t, calls()[before:], purchase, cardNumber)

	// Wallet top-up card order.
	before = len(calls())
	tb.startShopTopupMethod(556, telego.User{ID: 556, FirstName: "Buyer"}, 50_000, model.ShopPaymentCard)
	topup := latestShopOrderFor(t, 556)
	if topup.AmountToman >= 50_000 {
		t.Fatalf("topup card amount = %d, want below 50000", topup.AmountToman)
	}
	assertCopyableCardPayment(t, calls()[before:], topup, cardNumber)

	// Custom volume card order.
	expiry := time.Now().Add(10 * 24 * time.Hour).UnixMilli()
	record := &model.ClientRecord{Email: "card-custom@shop", TgID: 557, Enable: true, TotalGB: 2 * 1024, ExpiryTime: expiry}
	if err := database.GetDB().Create(record).Error; err != nil {
		t.Fatal(err)
	}
	before = len(calls())
	tb.startShopCustomPayment(557, telego.User{ID: 557, FirstName: "Buyer"}, record.Id, 3, model.ShopPaymentCard)
	custom := latestShopOrderFor(t, 557)
	if custom.AmountToman >= 15_000 {
		t.Fatalf("custom card amount = %d, want below 15000", custom.AmountToman)
	}
	assertCopyableCardPayment(t, calls()[before:], custom, cardNumber)
}
