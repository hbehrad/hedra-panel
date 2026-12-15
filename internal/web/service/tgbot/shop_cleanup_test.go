package tgbot

import (
	"testing"

	"github.com/mhsanaei/3x-ui/v3/internal/database/model"
	"github.com/mymmrac/telego"
)

func TestShopNoticesTrackOnlyWhileOnShopScreenAndPersistentOnesStay(t *testing.T) {
	newScreenTgbot(t, false)
	tb := initReportDB(t)
	tb.screens().reset()
	t.Cleanup(func() { tb.screens().reset() })

	const chatID = int64(900)
	tb.renderScreen(chatID, tb.newScreen("shop", "invoice", tb.backRow()))

	noticeID := tb.sendNoticeReturningID(chatID, "پرداخت هنوز تأیید نشده است.")
	if noticeID == 0 {
		t.Fatal("notice was not sent")
	}
	ids := tb.screens().takeTransient(chatID)
	if len(ids) != 1 || ids[0] != noticeID {
		t.Fatalf("transient = %v, want [%d]", ids, noticeID)
	}

	tb.sendPersistentNotice(chatID, "رسید رد شد")
	if ids := tb.screens().takeTransient(chatID); len(ids) != 0 {
		t.Fatalf("persistent notice was tracked: %v", ids)
	}

	// A notice on a non-shop screen (admin menu) must not be tracked either.
	tb.renderScreen(chatID, tb.newScreen("main", "admin", tb.homeRows()...))
	tb.sendNoticeReturningID(chatID, "admin notice")
	if ids := tb.screens().takeTransient(chatID); len(ids) != 0 {
		t.Fatalf("non-shop notice was tracked: %v", ids)
	}
}

func TestBackFromShopDeletesInvoiceAndNotices(t *testing.T) {
	_, calls := newScreenTgbot(t, false)
	tb := initReportDB(t)
	setTestAdmins(t, 1)
	seedClientForTgUser(t, 1, "admin@e")
	tb.resolveScreenArt()
	tb.screens().reset()
	t.Cleanup(func() { tb.screens().reset() })

	const chatID = int64(900)
	tb.renderScreen(chatID, tb.newScreen("shop", "GRAM invoice", tb.backRow()))
	sc, ok := tb.screens().get(chatID)
	if !ok {
		t.Fatal("shop screen was not tracked")
	}
	// A Stars invoice plus a "not confirmed" notice waiting in the chat.
	tb.screens().addTransient(chatID, 777)
	noticeID := tb.sendNoticeReturningID(chatID, "پرداخت هنوز تأیید نشده است.")

	before := len(calls())
	tb.answerCallback(&telego.CallbackQuery{
		ID: "back", From: telego.User{ID: 1, FirstName: "Admin"}, Data: "home",
		Message: &telego.Message{MessageID: sc.msgID, Chat: telego.Chat{ID: chatID, Type: telego.ChatTypePrivate}},
	}, true)
	got := calls()[before:]

	deleted := map[int]bool{}
	homeRenderedAt, firstDeleteAt := -1, -1
	for i, call := range got {
		switch call.Method {
		case "deleteMessage":
			if firstDeleteAt < 0 {
				firstDeleteAt = i
			}
			if id, ok := call.Payload["message_id"].(float64); ok {
				deleted[int(id)] = true
			}
		case "editMessageText", "editMessageMedia", "editMessageCaption", "sendPhoto", "sendMessage":
			if homeRenderedAt < 0 {
				homeRenderedAt = i
			}
		}
	}
	if !deleted[777] || (noticeID != 0 && !deleted[noticeID]) {
		t.Fatalf("Back did not delete invoice/notice: deleted=%v notice=%d calls=%v", deleted, noticeID, methods(got))
	}
	if ids := tb.screens().takeTransient(chatID); len(ids) != 0 {
		t.Fatalf("transient messages survived Back: %v", ids)
	}
	// Cleanup must happen after the destination screen is rendered so the chat
	// never looks empty mid-transition.
	if firstDeleteAt < 0 || homeRenderedAt < 0 || firstDeleteAt < homeRenderedAt {
		t.Fatalf("cleanup ran before the home screen was rendered: render=%d delete=%d calls=%v", homeRenderedAt, firstDeleteAt, methods(got))
	}
}

func TestCleanupHidesUndeletableTransientMessage(t *testing.T) {
	replies := map[string]any{
		"deleteMessage": map[string]any{"ok": false, "error_code": 400, "description": "Bad Request: message can't be deleted"},
	}
	server, calls := recordingServer(t, false, replies)
	swapTestBot(t, server.URL)
	t.Cleanup(server.Close)
	tb := initReportDB(t)
	tb.screens().reset()
	t.Cleanup(func() { tb.screens().reset() })

	const chatID = int64(900)
	tb.screens().addTransient(chatID, 888)
	tb.cleanupShopMessages(chatID)
	got := calls()
	if countMethod(got, "deleteMessage") != 1 {
		t.Fatalf("deleteMessage = %v", methods(got))
	}
	if countMethod(got, "editMessageText") != 1 {
		t.Fatalf("undeletable invoice content was not hidden: %v", methods(got))
	}
	if countMethod(got, "editMessageReplyMarkup") != 1 {
		t.Fatalf("undeletable invoice keyboard was not cleared: %v", methods(got))
	}
}

func TestShopSuccessCleansLeftoverPaymentMessages(t *testing.T) {
	_, calls := newScreenTgbot(t, false)
	tb := initReportDB(t)
	tb.screens().reset()
	t.Cleanup(func() { tb.screens().reset() })

	const chatID = int64(900)
	tb.renderScreen(chatID, tb.newScreen("shop", "GRAM invoice", tb.backRow()))
	tb.screens().addTransient(chatID, 799)
	before := len(calls())
	tb.screenShopSuccess(chatID, &model.ShopOrder{
		Id: 5, BuyerTelegramID: chatID, PlanName: "Plan", TrafficBytes: 1024, DurationDays: 30,
	})
	got := calls()[before:]
	found := false
	for _, call := range got {
		if call.Method == "deleteMessage" && call.Payload["message_id"] == float64(799) {
			found = true
		}
	}
	if !found {
		t.Fatalf("success screen left the invoice behind: %v", methods(got))
	}
}
