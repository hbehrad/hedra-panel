package tgbot

import (
	"fmt"
	"strings"
	"testing"

	"github.com/mhsanaei/3x-ui/v3/internal/database/model"
	"github.com/mhsanaei/3x-ui/v3/internal/web/service"
	"github.com/mymmrac/telego"
)

func reminderActionQuery(data string) *telego.CallbackQuery {
	return &telego.CallbackQuery{ID: "reminder-action", Data: data, From: telego.User{ID: 31337}}
}

func TestShopDeleteCallbackRequiresConfirmationThenDeletes(t *testing.T) {
	tb, calls := newScreenTgbot(t, false)
	initReportDB(t)
	setTestAdmins(t, 31337)

	order, err := (&service.ShopService{}).CreateTopupOrder(70, "buyer", "Buyer", 80_000)
	if err != nil {
		t.Fatal(err)
	}
	tb.answerCallback(reminderActionQuery(fmt.Sprintf("shop_delete:%d", order.Id)), true)
	promptRaw := fmt.Sprint(calls())
	if !strings.Contains(promptRaw, "بله، حذف شود") || !strings.Contains(promptRaw, fmt.Sprintf("shop_delete_ok:%d", order.Id)) {
		t.Fatalf("delete prompt lacks confirmation: %s", promptRaw)
	}
	if _, err := (&service.ShopService{}).GetOrder(order.Id); err != nil {
		t.Fatalf("order was deleted before confirmation: %v", err)
	}

	tb.answerCallback(reminderActionQuery(fmt.Sprintf("shop_delete_ok:%d", order.Id)), true)
	if _, err := (&service.ShopService{}).GetOrder(order.Id); err == nil {
		t.Fatal("confirmed delete left the order in place")
	}
	buyerNotified := false
	for _, message := range buyerMessages(calls(), "70") {
		if strings.Contains(message, "حذف شد") {
			buyerNotified = true
		}
	}
	if !buyerNotified {
		t.Fatalf("delete confirmation did not notify the buyer: %v", buyerMessages(calls(), "70"))
	}
}

func TestShopManualApproveCallbackRequiresConfirmationThenDelivers(t *testing.T) {
	tb, calls := newScreenTgbot(t, false)
	initReportDB(t)
	setTestAdmins(t, 31337)

	order, err := (&service.ShopService{}).CreateTopupOrder(71, "buyer", "Buyer", 90_000)
	if err != nil {
		t.Fatal(err)
	}
	tb.answerCallback(reminderActionQuery(fmt.Sprintf("shop_approve_manual:%d", order.Id)), true)
	promptRaw := fmt.Sprint(calls())
	if !strings.Contains(promptRaw, "بدون رسید یا پیامک") && !strings.Contains(promptRaw, "رسید یا پیامک واریز ثبت‌شده ندارد") {
		t.Fatalf("manual approve prompt lacks proof warning: %s", promptRaw)
	}
	if !strings.Contains(promptRaw, fmt.Sprintf("shop_approve_manual_ok:%d", order.Id)) {
		t.Fatalf("manual approve prompt lacks confirmation: %s", promptRaw)
	}
	stored, err := (&service.ShopService{}).GetOrder(order.Id)
	if err != nil || stored.Status != model.ShopStatusAwaitingReceipt {
		t.Fatalf("order changed before confirmation: %+v, %v", stored, err)
	}

	tb.answerCallback(reminderActionQuery(fmt.Sprintf("shop_approve_manual_ok:%d", order.Id)), true)
	stored, err = (&service.ShopService{}).GetOrder(order.Id)
	if err != nil || stored.Status != model.ShopStatusCompleted {
		t.Fatalf("manual approval did not complete order: %+v, %v", stored, err)
	}
	user, err := (&service.ShopService{}).GetUser(71)
	if err != nil || user.BalanceToman != 90_000 {
		t.Fatalf("manual approval did not credit buyer: %+v, %v", user, err)
	}
	if len(buyerMessages(calls(), "71")) == 0 {
		t.Fatal("manual approval did not notify the buyer")
	}
}

func TestShopReminderDeleteAndManualApproveRequireAdmin(t *testing.T) {
	tb, calls := newScreenTgbot(t, false)
	initReportDB(t)
	setTestAdmins(t, 31337)

	order, err := (&service.ShopService{}).CreateTopupOrder(72, "buyer", "Buyer", 30_000)
	if err != nil {
		t.Fatal(err)
	}
	nobody := func(data string) *telego.CallbackQuery {
		return &telego.CallbackQuery{ID: "not-admin", Data: data, From: telego.User{ID: 999}}
	}
	tb.answerCallback(nobody(fmt.Sprintf("shop_delete_ok:%d", order.Id)), true)
	tb.answerCallback(nobody(fmt.Sprintf("shop_approve_manual_ok:%d", order.Id)), true)
	if stored, err := (&service.ShopService{}).GetOrder(order.Id); err != nil || stored.Status != model.ShopStatusAwaitingReceipt {
		t.Fatalf("non-admin callback changed order: %+v, %v", stored, err)
	}
	raw := fmt.Sprint(calls())
	if !strings.Contains(raw, "فقط مدیر می‌تواند سفارش را حذف کند") || !strings.Contains(raw, "فقط مدیر می‌تواند سفارش را تأیید کند") {
		t.Fatalf("non-admin callbacks were not rejected: %s", raw)
	}
}

func TestShopDeleteCallbackCancelKeepsOrder(t *testing.T) {
	tb, _ := newScreenTgbot(t, false)
	initReportDB(t)
	setTestAdmins(t, 31337)

	order, err := (&service.ShopService{}).CreateTopupOrder(73, "buyer", "Buyer", 20_000)
	if err != nil {
		t.Fatal(err)
	}
	tb.answerCallback(reminderActionQuery(fmt.Sprintf("shop_delete_no:%d", order.Id)), true)
	if stored, err := (&service.ShopService{}).GetOrder(order.Id); err != nil || stored.Status != model.ShopStatusAwaitingReceipt {
		t.Fatalf("cancelled delete changed order: %+v, %v", stored, err)
	}
}
