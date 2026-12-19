package tgbot

import (
	"fmt"
	"testing"

	"github.com/mhsanaei/3x-ui/v3/internal/web/service"
	"github.com/mymmrac/telego"
)

func newReminderOrder(t *testing.T, telegramID int64) (*service.ShopService, int) {
	t.Helper()
	shops := &service.ShopService{}
	order, err := shops.CreateTopupOrder(telegramID, "buyer", "Buyer", 40_000)
	if err != nil {
		t.Fatalf("create order: %v", err)
	}
	return shops, order.Id
}

func deletedMessageIDs(calls []apiCall) map[int]bool {
	out := map[int]bool{}
	for _, call := range calls {
		if call.Method != "deleteMessage" {
			continue
		}
		if id, ok := call.Payload["message_id"].(float64); ok {
			out[int(id)] = true
		}
	}
	return out
}

func TestShopOrderReminderTracksEveryAdminMessage(t *testing.T) {
	_, calls := newScreenTgbot(t, false)
	initReportDB(t)
	setTestAdmins(t, 31337, 4242)
	shops, orderID := newReminderOrder(t, 9201)
	order, err := shops.GetOrder(orderID)
	if err != nil {
		t.Fatal(err)
	}

	NotifyShopOrderReminder(order)
	rows, err := shops.ListOrderMessages(orderID)
	if err != nil {
		t.Fatalf("list tracked reminders: %v", err)
	}
	if len(rows) != 2 {
		t.Fatalf("tracked reminders = %+v, want one per admin", rows)
	}
	chats := map[int64]bool{}
	for _, row := range rows {
		if row.Kind != "reminder" {
			t.Fatalf("tracked kind = %q, want reminder", row.Kind)
		}
		chats[row.ChatId] = true
	}
	if !chats[31337] || !chats[4242] {
		t.Fatalf("tracked chats = %v, want both admins", chats)
	}

	CleanupShopOrderMessages(orderID)
	deleted := deletedMessageIDs(calls())
	for _, row := range rows {
		if !deleted[row.MessageId] {
			t.Fatalf("reminder message %d was not deleted: %v", row.MessageId, deleted)
		}
	}
	rows, err = shops.ListOrderMessages(orderID)
	if err != nil || len(rows) != 0 {
		t.Fatalf("tracked reminders after cleanup = %+v, %v", rows, err)
	}
}

// A panel delete has no callback message at all, so the tracked rows are the
// only way to find the admin reminders. They must be removed even when the
// order row is already gone.
func TestCleanupShopOrderMessagesWithoutCallbackMessage(t *testing.T) {
	_, calls := newScreenTgbot(t, false)
	initReportDB(t)
	shops, orderID := newReminderOrder(t, 9202)
	if err := shops.TrackOrderMessage(orderID, 31337, 811, "reminder"); err != nil {
		t.Fatal(err)
	}
	if err := shops.TrackOrderMessage(orderID, 31337, 812, "sms_review"); err != nil {
		t.Fatal(err)
	}
	if _, err := shops.DeleteOrder(orderID); err != nil {
		t.Fatalf("delete order: %v", err)
	}

	CleanupShopOrderMessages(orderID)
	deleted := deletedMessageIDs(calls())
	if !deleted[811] || !deleted[812] {
		t.Fatalf("tracked messages were not deleted: %v", deleted)
	}
	if rows, err := shops.ListOrderMessages(orderID); err != nil || len(rows) != 0 {
		t.Fatalf("tracked rows after cleanup = %+v, %v", rows, err)
	}
}

func TestShopOrderDeleteCallbackRemovesEveryTrackedMessage(t *testing.T) {
	tb, calls := newScreenTgbot(t, false)
	initReportDB(t)
	setTestAdmins(t, 31337)
	shops, orderID := newReminderOrder(t, 9203)
	for _, target := range []struct {
		chatID    int64
		messageID int
		kind      string
	}{
		{31337, 700, "reminder"},
		{31337, 701, "delete_confirm"},
		{4242, 820, "receipt_review"},
	} {
		if err := shops.TrackOrderMessage(orderID, target.chatID, target.messageID, target.kind); err != nil {
			t.Fatal(err)
		}
	}

	tb.answerCallback(reminderActionQuery(fmt.Sprintf("shop_delete_ok:%d", orderID)), true)
	if _, err := shops.GetOrder(orderID); err == nil {
		t.Fatal("confirmed delete left the order in place")
	}
	deleted := deletedMessageIDs(calls())
	for _, id := range []int{700, 701, 820} {
		if !deleted[id] {
			t.Fatalf("message %d was not deleted: %v", id, deleted)
		}
	}
	if rows, err := shops.ListOrderMessages(orderID); err != nil || len(rows) != 0 {
		t.Fatalf("tracked rows after delete = %+v, %v", rows, err)
	}
}

// Telegram can omit the callback message. The tracked rows still identify every
// reminder, so the delete must not depend on query.Message.
func TestShopOrderDeleteCallbackWithoutMessageUsesTrackedRows(t *testing.T) {
	tb, calls := newScreenTgbot(t, false)
	initReportDB(t)
	setTestAdmins(t, 31337)
	shops, orderID := newReminderOrder(t, 9204)
	if err := shops.TrackOrderMessage(orderID, 31337, 830, "reminder"); err != nil {
		t.Fatal(err)
	}

	query := &telego.CallbackQuery{
		ID: "delete-no-message", Data: fmt.Sprintf("shop_delete_ok:%d", orderID),
		From: telego.User{ID: 31337},
	}
	tb.answerCallback(query, true)
	if _, err := shops.GetOrder(orderID); err == nil {
		t.Fatal("confirmed delete left the order in place")
	}
	if !deletedMessageIDs(calls())[830] {
		t.Fatalf("tracked reminder was not deleted without query.Message: %v", calls())
	}
	if rows, err := shops.ListOrderMessages(orderID); err != nil || len(rows) != 0 {
		t.Fatalf("tracked rows after delete = %+v, %v", rows, err)
	}
}

func TestCleanupShopOrderMessagesHidesWhenDeleteRefused(t *testing.T) {
	server, calls := recordingServer(t, false, map[string]any{
		"deleteMessage": map[string]any{"ok": false, "error_code": 400, "description": "Bad Request: message can't be deleted"},
	})
	swapTestBot(t, server.URL)
	t.Cleanup(server.Close)
	initReportDB(t)
	shops, orderID := newReminderOrder(t, 9205)
	if err := shops.TrackOrderMessage(orderID, 31337, 840, "reminder"); err != nil {
		t.Fatal(err)
	}

	CleanupShopOrderMessages(orderID)
	got := calls()
	if countMethod(got, "deleteMessage") != 1 || countMethod(got, "editMessageText") != 1 {
		t.Fatalf("refused delete was not hidden: %v", methods(got))
	}
	if rows, err := shops.ListOrderMessages(orderID); err != nil || len(rows) != 0 {
		t.Fatalf("hidden message stayed tracked = %+v, %v", rows, err)
	}
}

func TestCleanupShopOrderMessagesClearsKeyboardWhenHideFails(t *testing.T) {
	server, calls := recordingServer(t, true, map[string]any{
		"deleteMessage": map[string]any{"ok": false, "error_code": 400, "description": "Bad Request: message can't be deleted"},
	})
	swapTestBot(t, server.URL)
	t.Cleanup(server.Close)
	initReportDB(t)
	shops, orderID := newReminderOrder(t, 9206)
	if err := shops.TrackOrderMessage(orderID, 31337, 850, "reminder"); err != nil {
		t.Fatal(err)
	}

	CleanupShopOrderMessages(orderID)
	got := calls()
	if countMethod(got, "editMessageReplyMarkup") != 1 {
		t.Fatalf("keyboard was not cleared after hide failed: %v", methods(got))
	}
	if rows, err := shops.ListOrderMessages(orderID); err != nil || len(rows) != 0 {
		t.Fatalf("message stayed tracked after keyboard clear = %+v, %v", rows, err)
	}
}

func TestCleanupShopOrderMessagesKeepsRowWhenTelegramRefusesEverything(t *testing.T) {
	fail := map[string]any{"ok": false, "error_code": 400, "description": "Bad Request: message can't be deleted"}
	server, _ := recordingServer(t, false, map[string]any{
		"deleteMessage":          fail,
		"editMessageText":        fail,
		"editMessageCaption":     fail,
		"editMessageReplyMarkup": fail,
	})
	swapTestBot(t, server.URL)
	t.Cleanup(server.Close)
	initReportDB(t)
	shops, orderID := newReminderOrder(t, 9207)
	if err := shops.TrackOrderMessage(orderID, 31337, 860, "reminder"); err != nil {
		t.Fatal(err)
	}

	CleanupShopOrderMessages(orderID)
	if rows, err := shops.ListOrderMessages(orderID); err != nil || len(rows) != 1 {
		t.Fatalf("failed cleanup should keep the row for retry = %+v, %v", rows, err)
	}
}

func TestCleanupOrphanShopOrderMessagesRetriesOnlyDeletedOrders(t *testing.T) {
	_, calls := newScreenTgbot(t, false)
	initReportDB(t)
	shops := &service.ShopService{}
	deletedOrder, err := shops.CreateTopupOrder(9208, "buyer", "Buyer", 10_000)
	if err != nil {
		t.Fatal(err)
	}
	keptOrder, err := shops.CreateTopupOrder(9209, "buyer", "Buyer", 10_000)
	if err != nil {
		t.Fatal(err)
	}
	if err := shops.TrackOrderMessage(deletedOrder.Id, 31337, 870, "reminder"); err != nil {
		t.Fatal(err)
	}
	if err := shops.TrackOrderMessage(keptOrder.Id, 31337, 871, "reminder"); err != nil {
		t.Fatal(err)
	}
	if _, err := shops.DeleteOrder(deletedOrder.Id); err != nil {
		t.Fatal(err)
	}

	CleanupOrphanShopOrderMessages(50)
	deleted := deletedMessageIDs(calls())
	if !deleted[870] {
		t.Fatalf("orphan message was not deleted: %v", deleted)
	}
	if deleted[871] {
		t.Fatalf("live order's reminder was deleted: %v", deleted)
	}
	if rows, err := shops.ListOrderMessages(keptOrder.Id); err != nil || len(rows) != 1 {
		t.Fatalf("live order tracking changed = %+v, %v", rows, err)
	}
}
