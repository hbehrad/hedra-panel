package tgbot

import (
	"fmt"
	"strconv"
	"strings"
	"testing"

	"github.com/mhsanaei/3x-ui/v3/internal/database"
	"github.com/mhsanaei/3x-ui/v3/internal/database/model"
	"github.com/mhsanaei/3x-ui/v3/internal/web/service"
	"github.com/mymmrac/telego"
)

func TestShopBuyCallbackRendersEnabledPlans(t *testing.T) {
	tb, calls := newScreenTgbot(t, false)
	initReportDB(t)
	setTestAdmins(t, 31337)
	plan := model.ShopPlan{
		Name: "Ready 30GB", TrafficBytes: 1024, DurationDays: 30,
		PriceToman: 1000, GroupId: 1, Enable: true,
	}
	if err := database.GetDB().Create(&plan).Error; err != nil {
		t.Fatal(err)
	}
	query := &telego.CallbackQuery{
		ID: "buy-callback", Data: shopCallbackBuy,
		From:    telego.User{ID: 119712966, FirstName: "Buyer"},
		Message: &telego.Message{MessageID: 5913, Chat: telego.Chat{ID: 119712966, Type: telego.ChatTypePrivate}},
	}
	if _, ok := tb.gateCallback(query); !ok {
		t.Fatal("an enabled plan must admit a first-time buyer to the shop callback")
	}
	tb.answerCallback(query, false)
	got := calls()
	if countMethod(got, "answerCallbackQuery") == 0 {
		t.Fatalf("callback was not acknowledged: %+v", got)
	}
	if countMethod(got, "sendPhoto")+countMethod(got, "editMessageMedia")+countMethod(got, "editMessageCaption") == 0 {
		t.Fatalf("Buy did not render the plan screen: %+v", got)
	}
	foundPlan := false
	for _, call := range got {
		if strings.Contains(fmt.Sprint(call.Payload), "Ready 30GB") {
			foundPlan = true
			break
		}
	}
	if !foundPlan {
		t.Fatalf("rendered screen does not contain the enabled plan: %+v", got)
	}
}

func TestShopBuyCallbackWithInlineMessageIDUsesPrivateChat(t *testing.T) {
	tb, calls := newScreenTgbot(t, false)
	initReportDB(t)
	setTestAdmins(t, 31337)
	plan := model.ShopPlan{
		Name: "Ready 30GB", TrafficBytes: 1024, DurationDays: 30,
		PriceToman: 1000, GroupId: 1, Enable: true,
	}
	if err := database.GetDB().Create(&plan).Error; err != nil {
		t.Fatal(err)
	}
	query := &telego.CallbackQuery{
		ID: "inline-buy-callback", Data: shopCallbackBuy, InlineMessageID: "inline-message",
		From: telego.User{ID: 119712966, FirstName: "Buyer"},
	}
	if _, ok := tb.gateCallback(query); !ok {
		t.Fatal("an enabled plan must admit an inline callback")
	}
	tb.answerCallback(query, false)
	got := calls()
	if countMethod(got, "answerCallbackQuery") == 0 {
		t.Fatalf("inline callback was not acknowledged: %+v", got)
	}
	foundPlan := false
	for _, call := range got {
		if strings.Contains(fmt.Sprint(call.Payload), "Ready 30GB") {
			foundPlan = true
			if fmt.Sprint(call.Payload["chat_id"]) != "119712966" {
				t.Fatalf("inline response used the wrong chat: %+v", call.Payload)
			}
		}
	}
	if !foundPlan {
		t.Fatalf("inline callback did not render plans: %+v", got)
	}
}

func TestShopReceiptUsesExistingBotAndForwardsOnce(t *testing.T) {
	tb, calls := newScreenTgbot(t, false)
	initReportDB(t)
	setTestAdmins(t, 31337)
	plan := model.ShopPlan{
		Name: "Ready", TrafficBytes: 1024, DurationDays: 30,
		PriceToman: 1000, GroupId: 1, Enable: true,
	}
	if err := database.GetDB().Create(&plan).Error; err != nil {
		t.Fatal(err)
	}
	shops := &service.ShopService{}
	order, err := shops.CreateOrder(service.ShopOrderRequest{
		BuyerTelegramID: 55, BuyerFirstName: "Buyer", PlanId: plan.Id,
		Type: model.ShopOrderTypePurchase, PaymentMethod: model.ShopPaymentCard,
	})
	if err != nil {
		t.Fatal(err)
	}
	message := &telego.Message{
		MessageID: 91,
		Chat:      telego.Chat{ID: 55, Type: telego.ChatTypePrivate},
		From:      &telego.User{ID: 55, FirstName: "Buyer"},
		Photo:     []telego.PhotoSize{{FileID: "receipt-file"}},
	}
	actor := chatUser{chatID: 55, userID: 55}
	// Use the real order id in the conversation state; no token or network other
	// than the recording Bot API server is involved.
	state := shopReceiptState + strconv.Itoa(order.Id)
	tb.handleShopReceipt(message, actor, state)
	stored, err := shops.GetOrder(order.Id)
	if err != nil || stored.Status != model.ShopStatusPendingReview || stored.ReceiptFileID != "receipt-file" {
		t.Fatalf("stored receipt = %+v, %v", stored, err)
	}
	sent := 0
	for _, call := range calls() {
		if call.Method != "sendPhoto" {
			continue
		}
		if fmt.Sprint(call.Payload["chat_id"]) != "31337" {
			t.Fatalf("receipt sent to unexpected admin: %+v", call.Payload)
		}
		if fmt.Sprint(call.Payload["photo"]) != "receipt-file" {
			t.Fatalf("receipt photo missing from admin message: %+v", call.Payload)
		}
		raw := fmt.Sprint(call.Payload)
		if !strings.Contains(raw, fmt.Sprintf("shop_approve:%d", order.Id)) || !strings.Contains(raw, fmt.Sprintf("shop_reject:%d", order.Id)) {
			t.Fatalf("receipt is missing the approve/reject buttons: %s", raw)
		}
		sent++
	}
	if sent != 1 {
		t.Fatalf("admin receipt messages = %d, want 1, calls=%+v", sent, calls())
	}
	rows, err := shops.ListOrderMessages(order.Id)
	if err != nil || len(rows) != 1 || rows[0].Kind != "receipt_review" || rows[0].ChatId != 31337 {
		t.Fatalf("tracked receipt message = %+v, %v", rows, err)
	}

	tb.handleShopReceipt(message, actor, state)
	resent := 0
	for _, call := range calls() {
		if call.Method == "sendPhoto" && fmt.Sprint(call.Payload["chat_id"]) == "31337" {
			resent++
		}
	}
	if resent != sent {
		t.Fatalf("same receipt was forwarded again: %+v", calls())
	}
}
