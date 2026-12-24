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

func newCardReceiptOrder(t *testing.T, buyerID int64, buyerName string) (*service.ShopService, *model.ShopOrder) {
	t.Helper()
	plan := model.ShopPlan{
		Name: "Ready 30GB", TrafficBytes: 1024, DurationDays: 30,
		PriceToman: 50_000, GroupId: 1, Enable: true,
	}
	if err := database.GetDB().Create(&plan).Error; err != nil {
		t.Fatal(err)
	}
	shops := &service.ShopService{}
	order, err := shops.CreateOrder(service.ShopOrderRequest{
		BuyerTelegramID: buyerID, BuyerFirstName: buyerName, PlanId: plan.Id,
		Type: model.ShopOrderTypePurchase, PaymentMethod: model.ShopPaymentCard,
	})
	if err != nil {
		t.Fatal(err)
	}
	return shops, order
}

func receiptPhotoMessage(buyerID int64, messageID int, fileID string) *telego.Message {
	return &telego.Message{
		MessageID: messageID,
		Chat:      telego.Chat{ID: buyerID, Type: telego.ChatTypePrivate},
		From:      &telego.User{ID: buyerID, FirstName: "Buyer"},
		Photo:     []telego.PhotoSize{{FileID: fileID}},
	}
}

func TestShopReceiptPhotoReachesEveryAdminAndTopic(t *testing.T) {
	tb, calls := newScreenTgbot(t, false)
	initReportDB(t)
	setTestAdmins(t, 31337, 4242)
	origTopics := adminTopics
	tgBotMutex.Lock()
	adminTopics = map[int64]int{4242: 77}
	tgBotMutex.Unlock()
	t.Cleanup(func() {
		tgBotMutex.Lock()
		adminTopics = origTopics
		tgBotMutex.Unlock()
	})

	shops, order := newCardReceiptOrder(t, 88, "Ali & Sons")
	message := receiptPhotoMessage(88, 500, "receipt-photo-1")
	tb.handleShopReceipt(message, chatUser{chatID: 88, userID: 88}, shopReceiptState+fmt.Sprint(order.Id))

	rels := map[string]bool{}
	marked := 0
	for _, call := range calls() {
		if call.Method != "sendPhoto" {
			continue
		}
		chatID := fmt.Sprint(call.Payload["chat_id"])
		if chatID != "31337" && chatID != "4242" {
			continue
		}
		rels[chatID] = true
		if chatID == "4242" && fmt.Sprint(call.Payload["message_thread_id"]) != "77" {
			t.Fatalf("topic admin message used thread %v, want 77", call.Payload["message_thread_id"])
		}
		if fmt.Sprint(call.Payload["photo"]) != "receipt-photo-1" {
			t.Fatalf("receipt photo missing: %+v", call.Payload)
		}
		raw := fmt.Sprint(call.Payload)
		if !strings.Contains(raw, fmt.Sprintf("shop_approve:%d", order.Id)) ||
			!strings.Contains(raw, fmt.Sprintf("shop_reject:%d", order.Id)) {
			t.Fatalf("admin receipt lacks approve/reject buttons: %s", raw)
		}
		if !strings.Contains(raw, fmt.Sprintf("رسید سفارش #%d", order.Id)) ||
			!strings.Contains(raw, "Ali &amp; Sons") ||
			!strings.Contains(raw, fmt.Sprintf("%d تومان", order.AmountToman)) {
			t.Fatalf("admin receipt caption is incomplete: %s", raw)
		}
		marked++
	}
	if marked != 2 || !rels["31337"] || !rels["4242"] {
		t.Fatalf("photo reached chats %v with %d messages, want both admins", rels, marked)
	}
	rows, err := shops.ListOrderMessages(order.Id)
	if err != nil || len(rows) != 2 {
		t.Fatalf("tracked receipt messages = %+v, %v, want 2", rows, err)
	}
	for _, row := range rows {
		if row.Kind != "receipt_review" || (row.ChatId != 31337 && row.ChatId != 4242) {
			t.Fatalf("unexpected tracked receipt row: %+v", row)
		}
	}
}

func TestShopReceiptDocumentReachesAdmin(t *testing.T) {
	tb, calls := newScreenTgbot(t, false)
	initReportDB(t)
	setTestAdmins(t, 31337)
	shops, order := newCardReceiptOrder(t, 89, "Doc Buyer")
	message := &telego.Message{
		MessageID: 501,
		Chat:      telego.Chat{ID: 89, Type: telego.ChatTypePrivate},
		From:      &telego.User{ID: 89, FirstName: "Doc Buyer"},
		Document:  &telego.Document{FileID: "receipt-document-1", FileName: "receipt.pdf"},
	}
	tb.handleShopReceipt(message, chatUser{chatID: 89, userID: 89}, shopReceiptState+fmt.Sprint(order.Id))

	stored, err := shops.GetOrder(order.Id)
	if err != nil || stored.Status != model.ShopStatusPendingReview || stored.ReceiptFileID != "receipt-document-1" {
		t.Fatalf("document receipt was not stored: %+v, %v", stored, err)
	}
	found := false
	for _, call := range calls() {
		if call.Method != "sendDocument" || fmt.Sprint(call.Payload["chat_id"]) != "31337" {
			continue
		}
		found = true
		if fmt.Sprint(call.Payload["document"]) != "receipt-document-1" {
			t.Fatalf("admin document message has wrong file: %+v", call.Payload)
		}
		raw := fmt.Sprint(call.Payload)
		if !strings.Contains(raw, fmt.Sprintf("shop_approve:%d", order.Id)) ||
			!strings.Contains(raw, fmt.Sprintf("shop_reject:%d", order.Id)) {
			t.Fatalf("document receipt lacks review buttons: %s", raw)
		}
	}
	if !found {
		t.Fatalf("document receipt never reached the admin: %+v", calls())
	}
}

func TestShopReceiptFallbackCopiesWhenFileSendFails(t *testing.T) {
	server, calls := recordingServer(t, false, map[string]any{
		"sendPhoto": map[string]any{"ok": false, "error_code": 400, "description": "Bad Request: wrong file identifier"},
	})
	swapTestBot(t, server.URL)
	t.Cleanup(server.Close)
	tb := initReportDB(t)
	setTestAdmins(t, 31337)
	shops, order := newCardReceiptOrder(t, 90, "Fallback Buyer")
	message := receiptPhotoMessage(90, 502, "receipt-photo-2")
	tb.handleShopReceipt(message, chatUser{chatID: 90, userID: 90}, shopReceiptState+fmt.Sprint(order.Id))

	got := calls()
	if countMethod(got, "sendPhoto") != 1 {
		t.Fatalf("sendPhoto calls = %v, want one failed attempt", methods(got))
	}
	if countMethod(got, "copyMessage") != 1 {
		t.Fatalf("copyMessage fallback was not used: %v", methods(got))
	}
	for _, call := range got {
		if call.Method != "copyMessage" {
			continue
		}
		if fmt.Sprint(call.Payload["chat_id"]) != "31337" ||
			fmt.Sprint(call.Payload["from_chat_id"]) != "90" ||
			fmt.Sprint(call.Payload["message_id"]) != "502" {
			t.Fatalf("copy fallback used the wrong source/target: %+v", call.Payload)
		}
		raw := fmt.Sprint(call.Payload)
		if !strings.Contains(raw, fmt.Sprintf("shop_approve:%d", order.Id)) ||
			!strings.Contains(raw, fmt.Sprintf("shop_reject:%d", order.Id)) {
			t.Fatalf("copy fallback lacks review buttons: %s", raw)
		}
	}
	rows, err := shops.ListOrderMessages(order.Id)
	if err != nil || len(rows) != 1 || rows[0].Kind != "receipt_review" {
		t.Fatalf("fallback receipt message was not tracked: %+v, %v", rows, err)
	}
}

func TestShopReceiptWithoutMatchingOrderStillReachesAdmin(t *testing.T) {
	tb, calls := newScreenTgbot(t, false)
	initReportDB(t)
	setTestAdmins(t, 31337)
	message := receiptPhotoMessage(95, 507, "orphan-receipt")
	// No order exists for this buyer at all: the admin still has to see it.
	tb.handleShopReceipt(message, chatUser{chatID: 95, userID: 95}, "")

	found := false
	for _, call := range calls() {
		if call.Method != "sendPhoto" || fmt.Sprint(call.Payload["chat_id"]) != "31337" {
			continue
		}
		found = true
		if fmt.Sprint(call.Payload["photo"]) != "orphan-receipt" {
			t.Fatalf("orphan receipt photo missing: %+v", call.Payload)
		}
		raw := fmt.Sprint(call.Payload)
		if !strings.Contains(raw, "رسید بدون سفارش مرتبط") || !strings.Contains(raw, "95") {
			t.Fatalf("orphan receipt caption lacks buyer info: %s", raw)
		}
		if strings.Contains(raw, "shop_approve:") || strings.Contains(raw, "shop_reject:") {
			t.Fatalf("orphan receipt must not offer order review buttons: %s", raw)
		}
	}
	if !found {
		t.Fatalf("orphan receipt never reached the admin: %+v", calls())
	}
}

func TestShopReceiptFallsBackToSettingAdminChats(t *testing.T) {
	tb, calls := newScreenTgbot(t, false)
	initReportDB(t)
	setTestAdmins(t)
	tgBotMutex.Lock()
	origTopicMap := adminTopics
	adminTopics = nil
	tgBotMutex.Unlock()
	t.Cleanup(func() {
		tgBotMutex.Lock()
		adminTopics = origTopicMap
		tgBotMutex.Unlock()
	})
	if err := (&service.SettingService{}).SetTgBotChatId("31337:77"); err != nil {
		t.Fatal(err)
	}
	shops, order := newCardReceiptOrder(t, 96, "Fallback Admin")
	message := receiptPhotoMessage(96, 508, "receipt-from-setting")
	tb.handleShopReceipt(message, chatUser{chatID: 96, userID: 96}, shopReceiptState+fmt.Sprint(order.Id))

	sent := false
	for _, call := range calls() {
		if call.Method != "sendPhoto" || fmt.Sprint(call.Payload["chat_id"]) != "31337" {
			continue
		}
		sent = true
		if fmt.Sprint(call.Payload["message_thread_id"]) != "77" {
			t.Fatalf("setting fallback lost the admin topic: %+v", call.Payload)
		}
		if fmt.Sprint(call.Payload["photo"]) != "receipt-from-setting" {
			t.Fatalf("setting fallback sent wrong photo: %+v", call.Payload)
		}
	}
	if !sent {
		t.Fatalf("receipt was not sent using tgBotChatId fallback: %+v", calls())
	}
	if rows, err := shops.ListOrderMessages(order.Id); err != nil || len(rows) != 1 || rows[0].ChatId != 31337 {
		t.Fatalf("fallback receipt was not tracked: %+v, %v", rows, err)
	}
	if stored, err := shops.GetOrder(order.Id); err != nil || stored.Status != model.ShopStatusPendingReview {
		t.Fatalf("fallback receipt did not attach to order: %+v, %v", stored, err)
	}
}

func TestShopReceiptFallsBackToTextAlertWhenAllMediaFails(t *testing.T) {
	fail := map[string]any{"ok": false, "error_code": 400, "description": "Bad Request: media unavailable"}
	server, calls := recordingServer(t, false, map[string]any{
		"sendPhoto":   fail,
		"copyMessage": fail,
	})
	swapTestBot(t, server.URL)
	t.Cleanup(server.Close)
	tb := initReportDB(t)
	setTestAdmins(t, 31337)
	shops, order := newCardReceiptOrder(t, 91, "Text Fallback")
	message := receiptPhotoMessage(91, 503, "receipt-photo-3")
	tb.handleShopReceipt(message, chatUser{chatID: 91, userID: 91}, shopReceiptState+fmt.Sprint(order.Id))

	got := calls()
	if countMethod(got, "sendPhoto") != 1 || countMethod(got, "copyMessage") != 1 {
		t.Fatalf("expected both media paths to be attempted: %v", methods(got))
	}
	alert := false
	for _, call := range got {
		if call.Method != "sendMessage" || fmt.Sprint(call.Payload["chat_id"]) != "31337" {
			continue
		}
		raw := fmt.Sprint(call.Payload)
		if !strings.Contains(raw, fmt.Sprintf("رسید سفارش #%d", order.Id)) ||
			!strings.Contains(raw, "ارسال عکس یا فایل رسید") ||
			!strings.Contains(raw, fmt.Sprintf("shop_approve:%d", order.Id)) ||
			!strings.Contains(raw, fmt.Sprintf("shop_reject:%d", order.Id)) {
			continue
		}
		alert = true
	}
	if !alert {
		t.Fatalf("no actionable text alert reached the admin: %+v", got)
	}
	rows, err := shops.ListOrderMessages(order.Id)
	if err != nil || len(rows) != 1 || rows[0].Kind != "receipt_review" {
		t.Fatalf("text fallback was not tracked: %+v, %v", rows, err)
	}
}

func TestShopReceiptWithoutStateUsesLatestCardOrder(t *testing.T) {
	tb, calls := newScreenTgbot(t, false)
	initReportDB(t)
	setTestAdmins(t, 31337)
	shops, order := newCardReceiptOrder(t, 92, "Restart Buyer")
	message := receiptPhotoMessage(92, 504, "receipt-after-restart")
	// Empty state models a bot restart or an expired conversation: the photo
	// must still be matched to the buyer's latest card order.
	tb.handleShopReceipt(message, chatUser{chatID: 92, userID: 92}, "")

	stored, err := shops.GetOrder(order.Id)
	if err != nil || stored.Status != model.ShopStatusPendingReview || stored.ReceiptFileID != "receipt-after-restart" {
		t.Fatalf("receipt without state was not attached: %+v, %v", stored, err)
	}
	found := false
	for _, call := range calls() {
		if call.Method == "sendPhoto" && fmt.Sprint(call.Payload["chat_id"]) == "31337" &&
			fmt.Sprint(call.Payload["photo"]) == "receipt-after-restart" {
			found = true
			if !strings.Contains(fmt.Sprint(call.Payload), fmt.Sprintf("shop_approve:%d", order.Id)) {
				t.Fatalf("fallback receipt lacks review buttons: %+v", call.Payload)
			}
		}
	}
	if !found {
		t.Fatalf("receipt matched without state did not reach admin: %+v", calls())
	}
}

func TestShopReceiptAfterSMSPendingStillReachesAdmin(t *testing.T) {
	tb, calls := newScreenTgbot(t, false)
	initReportDB(t)
	setTestAdmins(t, 31337)
	shops, order := newCardReceiptOrder(t, 93, "SMS Buyer")
	if err := database.GetDB().Model(&model.ShopOrder{}).Where("id = ?", order.Id).Updates(map[string]any{
		"status": model.ShopStatusPendingReview, "sms_receipt_id": 7, "paid_at": 1234,
	}).Error; err != nil {
		t.Fatal(err)
	}
	message := receiptPhotoMessage(93, 505, "receipt-after-sms")
	tb.handleShopReceipt(message, chatUser{chatID: 93, userID: 93}, "")

	stored, err := shops.GetOrder(order.Id)
	if err != nil || stored.Status != model.ShopStatusPendingReview || stored.ReceiptFileID != "receipt-after-sms" {
		t.Fatalf("receipt on SMS-pending order was not stored: %+v, %v", stored, err)
	}
	found := false
	for _, call := range calls() {
		if call.Method == "sendPhoto" && fmt.Sprint(call.Payload["chat_id"]) == "31337" &&
			fmt.Sprint(call.Payload["photo"]) == "receipt-after-sms" {
			found = true
			raw := fmt.Sprint(call.Payload)
			if !strings.Contains(raw, fmt.Sprintf("shop_approve:%d", order.Id)) ||
				!strings.Contains(raw, "پیامک بانکی") {
				t.Fatalf("SMS-pending receipt caption/buttons incomplete: %s", raw)
			}
		}
	}
	if !found {
		t.Fatalf("receipt on SMS-pending order did not reach admin: %+v", calls())
	}
}

func TestShopReceiptForClosedOrderStillReachesAdminWithoutButtons(t *testing.T) {
	tb, calls := newScreenTgbot(t, false)
	initReportDB(t)
	setTestAdmins(t, 31337)
	shops, order := newCardReceiptOrder(t, 94, "Closed Buyer")
	if err := database.GetDB().Model(&model.ShopOrder{}).Where("id = ?", order.Id).Updates(map[string]any{
		"status": model.ShopStatusCompleted, "paid_at": 1234, "approved_at": 1234,
	}).Error; err != nil {
		t.Fatal(err)
	}
	message := receiptPhotoMessage(94, 506, "receipt-for-closed")
	tb.handleShopReceipt(message, chatUser{chatID: 94, userID: 94}, "")

	stored, err := shops.GetOrder(order.Id)
	if err != nil || stored.Status != model.ShopStatusCompleted {
		t.Fatalf("closed order status changed: %+v, %v", stored, err)
	}
	found := false
	for _, call := range calls() {
		if call.Method == "sendPhoto" && fmt.Sprint(call.Payload["chat_id"]) == "31337" &&
			fmt.Sprint(call.Payload["photo"]) == "receipt-for-closed" {
			found = true
			raw := fmt.Sprint(call.Payload)
			if !strings.Contains(raw, fmt.Sprintf("رسید سفارش #%d", order.Id)) ||
				!strings.Contains(raw, "تکمیل‌شده") ||
				!strings.Contains(raw, "دیگر در انتظار رسید نیست") {
				t.Fatalf("closed order receipt caption incomplete: %s", raw)
			}
			if strings.Contains(raw, "shop_approve:") || strings.Contains(raw, "shop_reject:") {
				t.Fatalf("closed order receipt must not offer review buttons: %s", raw)
			}
		}
	}
	if !found {
		t.Fatalf("closed order receipt did not reach admin: %+v", calls())
	}
}
