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
