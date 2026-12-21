package tgbot

import (
	"fmt"
	"testing"

	"github.com/mhsanaei/3x-ui/v3/internal/database/model"
	"github.com/mhsanaei/3x-ui/v3/internal/web/service"
	"github.com/mymmrac/telego"
)

func pendingTopupForReview(t *testing.T, buyerID int64, amount int64) (*service.ShopService, *model.ShopOrder) {
	t.Helper()
	shops := &service.ShopService{}
	order, err := shops.CreateTopupOrder(buyerID, "buyer", "Buyer", amount)
	if err != nil {
		t.Fatal(err)
	}
	if _, changed, err := shops.AttachReceipt(order.Id, buyerID, "receipt-file", buyerID, 6040); err != nil || !changed {
		t.Fatalf("attach receipt = changed %v, err %v", changed, err)
	}
	return shops, order
}

// A review button can arrive with inline_message_id and no message object. The
// order still has to be approved and the buyer notified; reading query.Message
// unconditionally panicked here and left every receipt pending.
func TestShopApproveCallbackWithoutMessageApprovesTopup(t *testing.T) {
	tb, calls := newScreenTgbot(t, false)
	initReportDB(t)
	setTestAdmins(t, 31337)
	shops, order := pendingTopupForReview(t, 55, 25000)

	query := &telego.CallbackQuery{
		ID: "approve-inline", Data: fmt.Sprintf("shop_approve:%d", order.Id),
		InlineMessageID: "inline-review", From: telego.User{ID: 31337},
	}
	tb.answerCallback(query, true)

	stored, err := shops.GetOrder(order.Id)
	if err != nil || stored.Status != model.ShopStatusCompleted {
		t.Fatalf("approved order = %+v, %v", stored, err)
	}
	user, err := shops.GetUser(55)
	if err != nil || user.BalanceToman != order.AmountToman {
		t.Fatalf("buyer wallet = %+v, want paid amount %d, err %v", user, order.AmountToman, err)
	}
	got := calls()
	if countMethod(got, "answerCallbackQuery") == 0 {
		t.Fatalf("approval was not acknowledged: %v", methods(got))
	}
	notified := false
	for _, call := range got {
		if call.Method != "sendMessage" && call.Method != "sendPhoto" {
			continue
		}
		if fmt.Sprint(call.Payload["chat_id"]) == "55" {
			notified = true
		}
	}
	if !notified {
		t.Fatalf("buyer was not notified: %v", got)
	}
}

func TestShopRejectCallbackWithoutMessageRejectsOrder(t *testing.T) {
	tb, calls := newScreenTgbot(t, false)
	initReportDB(t)
	setTestAdmins(t, 31337)
	shops, order := pendingTopupForReview(t, 56, 10000)

	query := &telego.CallbackQuery{
		ID: "reject-inline", Data: fmt.Sprintf("shop_reject:%d", order.Id),
		InlineMessageID: "inline-review", From: telego.User{ID: 31337},
	}
	tb.answerCallback(query, true)

	stored, err := shops.GetOrder(order.Id)
	if err != nil || stored.Status != model.ShopStatusRejected {
		t.Fatalf("rejected order = %+v, %v", stored, err)
	}
	got := calls()
	if countMethod(got, "answerCallbackQuery") == 0 {
		t.Fatalf("rejection was not acknowledged: %v", methods(got))
	}
	notified := false
	for _, call := range got {
		if call.Method != "sendMessage" && call.Method != "sendPhoto" {
			continue
		}
		if fmt.Sprint(call.Payload["chat_id"]) == "56" {
			notified = true
		}
	}
	if !notified {
		t.Fatalf("buyer was not notified: %v", got)
	}
}
