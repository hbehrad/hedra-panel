package tgbot

import (
	"strconv"
	"testing"

	"github.com/mhsanaei/3x-ui/v3/internal/database"
	"github.com/mhsanaei/3x-ui/v3/internal/database/model"
	"github.com/mhsanaei/3x-ui/v3/internal/web/service"
	"github.com/mymmrac/telego"
)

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
	copies := 0
	for _, call := range calls() {
		if call.Method == "copyMessage" {
			copies++
			if call.Payload["chat_id"] != float64(31337) && call.Payload["chat_id"] != "31337" {
				t.Fatalf("receipt sent to unexpected admin: %+v", call.Payload)
			}
		}
	}
	if copies != 1 {
		t.Fatalf("copyMessage calls = %d, calls=%+v", copies, calls())
	}

	tb.handleShopReceipt(message, actor, state)
	copies = 0
	for _, call := range calls() {
		if call.Method == "copyMessage" {
			copies++
		}
	}
	if copies != 1 {
		t.Fatalf("same receipt was forwarded again: %+v", calls())
	}
}
