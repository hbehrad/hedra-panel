package tgbot

import (
	"fmt"
	"strings"
	"testing"

	"github.com/mhsanaei/3x-ui/v3/internal/database/model"
	"github.com/mhsanaei/3x-ui/v3/internal/web/service"
)

func TestNotifyBankSMSPendingAdminSendsReviewButtons(t *testing.T) {
	_, calls := newScreenTgbot(t, false)
	initReportDB(t)
	setTestAdmins(t, 100)

	NotifyBankSMS(&service.SMSDepositResult{
		Outcome: service.SMSOutcomePendingAdmin,
		Receipt: &model.ShopSMSReceipt{Id: 7, AmountToman: 100_000, Reference: "777.888.12192401.1"},
		Order:   &model.ShopOrder{Id: 5, BuyerTelegramID: 900, BuyerFirstName: "Buyer", PlanName: "Plan"},
	})
	raw := fmt.Sprint(calls())
	if !strings.Contains(raw, "shop_approve:5") || !strings.Contains(raw, "shop_reject:5") {
		t.Fatalf("pending-admin SMS notification lacks review buttons: %s", raw)
	}
	if !strings.Contains(raw, "100000") {
		t.Fatalf("pending-admin SMS notification lacks the amount: %s", raw)
	}
	rows, err := (&service.ShopService{}).ListOrderMessages(5)
	if err != nil || len(rows) != 1 || rows[0].Kind != "sms_review" || rows[0].ChatId != 100 {
		t.Fatalf("pending-admin SMS review message was not tracked: %+v, %v", rows, err)
	}
}

func TestNotifyBankSMSAmbiguousOffersPerOrderChoice(t *testing.T) {
	_, calls := newScreenTgbot(t, false)
	initReportDB(t)
	setTestAdmins(t, 100)

	NotifyBankSMS(&service.SMSDepositResult{
		Outcome: service.SMSOutcomeAmbiguous,
		Receipt: &model.ShopSMSReceipt{Id: 7, AmountToman: 100_000, Reference: "777.888.12192401.1"},
		Candidates: []model.ShopOrder{
			{Id: 5, BuyerTelegramID: 900, BuyerFirstName: "Buyer", PlanName: "Plan"},
			{Id: 6, BuyerTelegramID: 901, BuyerFirstName: "Other", PlanName: "Plan"},
		},
	})
	raw := fmt.Sprint(calls())
	if !strings.Contains(raw, "shop_smsok:7:5") || !strings.Contains(raw, "shop_smsok:7:6") {
		t.Fatalf("ambiguous SMS notification lacks per-order choice buttons: %s", raw)
	}
}

func TestNotifyShopOrderReminderPendingReviewHasButtons(t *testing.T) {
	_, calls := newScreenTgbot(t, false)
	initReportDB(t)
	setTestAdmins(t, 100)

	NotifyShopOrderReminder(&model.ShopOrder{
		Id: 9, BuyerTelegramID: 901, BuyerFirstName: "Buyer", PlanName: "Plan",
		AmountToman: 100_000, Status: model.ShopStatusPendingReview,
	})
	raw := fmt.Sprint(calls())
	if !strings.Contains(raw, "shop_approve:9") || !strings.Contains(raw, "shop_reject:9") || !strings.Contains(raw, "shop_delete:9") {
		t.Fatalf("pending-review reminder lacks review buttons: %s", raw)
	}
	if !strings.Contains(raw, "یادآوری") || !strings.Contains(raw, "100000") {
		t.Fatalf("pending-review reminder lacks text or amount: %s", raw)
	}
}

func TestNotifyShopOrderReminderAwaitingReceiptWarnsAboutForwarder(t *testing.T) {
	_, calls := newScreenTgbot(t, false)
	initReportDB(t)
	setTestAdmins(t, 100)

	NotifyShopOrderReminder(&model.ShopOrder{
		Id: 10, BuyerTelegramID: 902, BuyerFirstName: "Buyer", PlanName: "Plan",
		AmountToman: 250_000, Status: model.ShopStatusAwaitingReceipt,
	})
	raw := fmt.Sprint(calls())
	if !strings.Contains(raw, "یادآوری") || !strings.Contains(raw, "فورواردر") || !strings.Contains(raw, "250000") {
		t.Fatalf("awaiting-receipt reminder text = %s", raw)
	}
	if strings.Contains(raw, "shop_approve:10") {
		t.Fatalf("awaiting-receipt reminder must not offer proof-based approval: %s", raw)
	}
	if !strings.Contains(raw, "shop_approve_manual:10") || !strings.Contains(raw, "shop_delete:10") {
		t.Fatalf("awaiting-receipt reminder lacks manual-approve/delete buttons: %s", raw)
	}
}
