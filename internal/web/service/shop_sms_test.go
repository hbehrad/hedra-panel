package service

import (
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/mhsanaei/3x-ui/v3/internal/database"
	"github.com/mhsanaei/3x-ui/v3/internal/database/model"
	"gorm.io/gorm"
)

const vipadDepositSMS = "777.888.12192401.1+1,000,000\n09/27_08:11\nمانده: 55,578,065"

// vipadSMSForToman builds a Vipad deposit SMS (amounts are in Rial) for an
// exact Toman amount, matching the randomized card-order payable amount.
func vipadSMSForToman(amountToman int64) string {
	return fmt.Sprintf("777.888.12192401.1+%d\n09/27_08:11\nمانده: 55,578,065", amountToman*10)
}

func newSMSShop(t *testing.T, autoDeliver bool, unit string) (*ShopService, model.ShopPlan) {
	t.Helper()
	setupBulkDB(t)
	shops := &ShopService{FulfillFunc: func(*model.ShopOrder) (bool, error) { return false, nil }}
	if err := shops.SaveConfig(ShopConfig{
		ShopName: "HEDRA", CardNumber: "5022291507506135", CardHolder: "Shop", Currency: "Toman",
		PerGBPriceToman: 5000, MinCustomGB: 1, StarUSD: 0.013, StarsEnabled: true,
		SmsEnabled: true, SmsToken: "0123456789abcdef0123", SmsAutoDeliver: autoDeliver,
		SmsAmountUnit: unit, SmsWindowHours: 24,
	}); err != nil {
		t.Fatal(err)
	}
	plan := model.ShopPlan{
		Name: "1GB", TrafficBytes: 1024, DurationDays: 30,
		PriceToman: 100_000, GroupId: 1, Enable: true,
	}
	if err := database.GetDB().Create(&plan).Error; err != nil {
		t.Fatal(err)
	}
	return shops, plan
}

func createCardOrderForSMS(t *testing.T, shops *ShopService, planID int, telegramID int64) model.ShopOrder {
	t.Helper()
	order, err := shops.CreateOrder(ShopOrderRequest{
		BuyerTelegramID: telegramID, BuyerFirstName: "Buyer",
		PlanId: planID, Type: model.ShopOrderTypePurchase, PaymentMethod: model.ShopPaymentCard,
	})
	if err != nil {
		t.Fatal(err)
	}
	return *order
}

func TestParseBankSMSVipadSample(t *testing.T) {
	sms, err := parseBankSMS(normalizeBankSMS(vipadDepositSMS))
	if err != nil {
		t.Fatal(err)
	}
	if sms.Reference != "777.888.12192401.1" || sms.Amount != 1_000_000 || sms.Date != "09/27_08:11" || sms.Balance != 55_578_065 {
		t.Fatalf("parsed = %+v", sms)
	}

	persian := "۷۷۷.۸۸۸.۱۲۱۹۲۴۰۱.۱+۱,۰۰۰,۰۰۰\n۰۹/۲۷_۰۸:۱۱\nمانده: ۵۵,۵۷۸,۰۶۵"
	fromPersian, err := parseBankSMS(normalizeBankSMS(persian))
	if err != nil {
		t.Fatal(err)
	}
	if fromPersian.Reference != sms.Reference || fromPersian.Amount != sms.Amount || fromPersian.Date != sms.Date || fromPersian.Balance != sms.Balance {
		t.Fatalf("Persian digits parsed = %+v, want %+v", fromPersian, sms)
	}

	split := "777.888.12192401.1\n+1,000,000\n09/28_08:53\nمانده: 110,844,065"
	fromSplit, err := parseBankSMS(normalizeBankSMS(split))
	if err != nil {
		t.Fatal(err)
	}
	if fromSplit.Reference != "777.888.12192401.1" || fromSplit.Amount != 1_000_000 || fromSplit.Date != "09/28_08:53" || fromSplit.Balance != 110_844_065 {
		t.Fatalf("split-line SMS parsed = %+v", fromSplit)
	}

	subsidy := "واريز يارانه:‎+8,000,000‎حساب:710148079233\nمانده:42,462,938\n0925-13:47"
	fromSubsidy, err := parseBankSMS(normalizeBankSMS(subsidy))
	if err != nil {
		t.Fatal(err)
	}
	if fromSubsidy.Reference != "710148079233" || fromSubsidy.Amount != 8_000_000 || fromSubsidy.Date != "09/25_13:47" || fromSubsidy.Balance != 42_462_938 {
		t.Fatalf("subsidy SMS parsed = %+v", fromSubsidy)
	}

	for _, invalid := range []string{
		"سلام، این پیامک بانک نیست",
		"+989121234567\n09/27_08:11",
		"From : +989121234567(bank)\nسلام\nمانده: 10,000",
		"777.888.12192401.1-1,000,000\n09/27_08:11\nمانده: 55,578,065",
		"777.888.12192401.1+1,000,000",
	} {
		if parsed, err := parseBankSMS(normalizeBankSMS(invalid)); err == nil {
			t.Fatalf("invalid SMS %q parsed as %+v", invalid, parsed)
		}
	}
}

func TestSMSAmountToToman(t *testing.T) {
	if rial, toman, err := smsAmountToToman(1_000_000, "rial"); err != nil || rial != 1_000_000 || toman != 100_000 {
		t.Fatalf("rial conversion = %d %d %v", rial, toman, err)
	}
	if rial, toman, err := smsAmountToToman(100_000, "toman"); err != nil || rial != 1_000_000 || toman != 100_000 {
		t.Fatalf("toman conversion = %d %d %v", rial, toman, err)
	}
	if _, _, err := smsAmountToToman(1_000_005, "rial"); err == nil {
		t.Fatal("a non-whole-Toman Rial amount must be rejected")
	}
}

func TestHandleBankSMSDeliversUniqueOrderOnce(t *testing.T) {
	shops, plan := newSMSShop(t, true, "rial")
	order := createCardOrderForSMS(t, shops, plan.Id, 501)
	if order.AmountToman <= 0 || order.AmountToman >= 100_000 {
		t.Fatalf("card order amount = %d, want a positive amount below 100000", order.AmountToman)
	}
	sms := vipadSMSForToman(order.AmountToman)

	result, err := shops.HandleBankSMS(sms, "Vipad")
	if err != nil {
		t.Fatal(err)
	}
	if result.Outcome != SMSOutcomeDelivered || result.Order == nil || result.Order.Id != order.Id {
		t.Fatalf("result = %+v", result)
	}
	reloaded, err := shops.GetOrder(order.Id)
	if err != nil {
		t.Fatal(err)
	}
	if reloaded.Status != model.ShopStatusCompleted || reloaded.PaidAt == 0 || reloaded.ApprovedAt == 0 || reloaded.SmsReceiptId != result.Receipt.Id {
		t.Fatalf("order after SMS = %+v", reloaded)
	}
	var receipt model.ShopSMSReceipt
	if err := database.GetDB().First(&receipt, result.Receipt.Id).Error; err != nil {
		t.Fatal(err)
	}
	if receipt.Status != model.ShopSMSStatusDelivered || receipt.OrderId != order.Id || receipt.AmountToman != order.AmountToman || receipt.AmountRial != order.AmountToman*10 || receipt.BalanceRial != 55_578_065 {
		t.Fatalf("receipt = %+v", receipt)
	}

	dup, err := shops.HandleBankSMS(sms, "Vipad")
	if err != nil {
		t.Fatal(err)
	}
	if dup.Outcome != SMSOutcomeDuplicate || dup.Receipt.Id != receipt.Id {
		t.Fatalf("duplicate result = %+v", dup)
	}
	var receipts int64
	if err := database.GetDB().Model(&model.ShopSMSReceipt{}).Count(&receipts).Error; err != nil {
		t.Fatal(err)
	}
	if receipts != 1 {
		t.Fatalf("one SMS produced %d receipt rows", receipts)
	}
}

func TestHandleBankSMSAmbiguousNeedsAdminChoice(t *testing.T) {
	shops, plan := newSMSShop(t, true, "rial")
	first := createCardOrderForSMS(t, shops, plan.Id, 601)
	second := createCardOrderForSMS(t, shops, plan.Id, 602)
	// Force two pending orders to share one exact amount to exercise the
	// ambiguous path; normal creation keeps them distinct.
	if err := database.GetDB().Model(&model.ShopOrder{}).Where("id = ?", second.Id).
		UpdateColumn("amount_toman", first.AmountToman).Error; err != nil {
		t.Fatal(err)
	}

	result, err := shops.HandleBankSMS(vipadSMSForToman(first.AmountToman), "")
	if err != nil {
		t.Fatal(err)
	}
	if result.Outcome != SMSOutcomeAmbiguous || len(result.Candidates) != 2 {
		t.Fatalf("result = %+v", result)
	}
	for _, id := range []int{first.Id, second.Id} {
		order, err := shops.GetOrder(id)
		if err != nil {
			t.Fatal(err)
		}
		if order.Status != model.ShopStatusAwaitingReceipt || order.PaidAt != 0 {
			t.Fatalf("ambiguous SMS must not touch order %d: %+v", id, order)
		}
	}

	assigned, err := shops.AssignSMSReceipt(result.Receipt.Id, second.Id)
	if err != nil {
		t.Fatal(err)
	}
	if !assigned.Delivered || assigned.Order.Id != second.Id {
		t.Fatalf("assigned = %+v", assigned)
	}
	firstAfter, _ := shops.GetOrder(first.Id)
	if firstAfter.Status != model.ShopStatusAwaitingReceipt || firstAfter.PaidAt != 0 {
		t.Fatalf("unselected order was changed: %+v", firstAfter)
	}
	if _, err := shops.AssignSMSReceipt(result.Receipt.Id, first.Id); err == nil {
		t.Fatal("one SMS must not be assignable twice")
	}
	firstAfter, _ = shops.GetOrder(first.Id)
	if firstAfter.Status != model.ShopStatusAwaitingReceipt {
		t.Fatalf("rejected second assignment touched the order: %+v", firstAfter)
	}
}

func TestHandleBankSMSManualApprovalPath(t *testing.T) {
	shops, plan := newSMSShop(t, false, "rial")
	order := createCardOrderForSMS(t, shops, plan.Id, 701)

	result, err := shops.HandleBankSMS(vipadSMSForToman(order.AmountToman), "")
	if err != nil {
		t.Fatal(err)
	}
	if result.Outcome != SMSOutcomePendingAdmin || result.Order == nil {
		t.Fatalf("result = %+v", result)
	}
	pending, _ := shops.GetOrder(order.Id)
	if pending.Status != model.ShopStatusPendingReview || pending.PaidAt == 0 || pending.ApprovedAt != 0 || pending.SmsReceiptId != result.Receipt.Id || pending.ReceiptFileID != "" {
		t.Fatalf("pending order = %+v", pending)
	}

	approved, err := shops.ApproveReceipt(order.Id)
	if err != nil {
		t.Fatal(err)
	}
	if !approved.Delivered || approved.Order.Status != model.ShopStatusCompleted {
		t.Fatalf("approved = %+v", approved)
	}
	var receipt model.ShopSMSReceipt
	if err := database.GetDB().First(&receipt, result.Receipt.Id).Error; err != nil {
		t.Fatal(err)
	}
	if receipt.Status != model.ShopSMSStatusDelivered {
		t.Fatalf("receipt after approval = %+v", receipt)
	}
}

func TestHandleBankSMSRejectMarksReceiptRejected(t *testing.T) {
	shops, plan := newSMSShop(t, false, "rial")
	order := createCardOrderForSMS(t, shops, plan.Id, 702)
	result, err := shops.HandleBankSMS(vipadSMSForToman(order.AmountToman), "")
	if err != nil {
		t.Fatal(err)
	}
	if result.Outcome != SMSOutcomePendingAdmin {
		t.Fatalf("result = %+v", result)
	}
	if _, changed, err := shops.RejectReceipt(order.Id); err != nil || !changed {
		t.Fatalf("reject = %t err=%v", changed, err)
	}
	var receipt model.ShopSMSReceipt
	if err := database.GetDB().First(&receipt, result.Receipt.Id).Error; err != nil {
		t.Fatal(err)
	}
	if receipt.Status != model.ShopSMSStatusRejected {
		t.Fatalf("receipt after rejection = %+v", receipt)
	}
}

func TestHandleBankSMSIgnoresOrdersOutsideWindow(t *testing.T) {
	shops, plan := newSMSShop(t, true, "rial")
	order := createCardOrderForSMS(t, shops, plan.Id, 801)
	old := time.Now().Add(-48 * time.Hour).UnixMilli()
	if err := database.GetDB().Model(&model.ShopOrder{}).Where("id = ?", order.Id).Update("created_at", old).Error; err != nil {
		t.Fatal(err)
	}
	result, err := shops.HandleBankSMS(vipadSMSForToman(order.AmountToman), "")
	if err != nil {
		t.Fatal(err)
	}
	if result.Outcome != SMSOutcomeUnmatched {
		t.Fatalf("old order matched: %+v", result)
	}
	after, _ := shops.GetOrder(order.Id)
	if after.Status != model.ShopStatusAwaitingReceipt || after.PaidAt != 0 {
		t.Fatalf("old order was touched: %+v", after)
	}
}

func TestHandleBankSMSUsesConfiguredTomanUnit(t *testing.T) {
	shops, plan := newSMSShop(t, true, "toman")
	order := createCardOrderForSMS(t, shops, plan.Id, 901)
	result, err := shops.HandleBankSMS(fmt.Sprintf("777.888.12192401.1+%d\n09/27_08:11", order.AmountToman), "")
	if err != nil {
		t.Fatal(err)
	}
	if result.Outcome != SMSOutcomeDelivered || result.Order.Id != order.Id || result.Receipt.AmountRial != order.AmountToman*10 {
		t.Fatalf("result = %+v", result)
	}
}

func TestHandleBankSMSUniqueRoundedAmountWithinTolerance(t *testing.T) {
	shops, plan := newSMSShop(t, true, "rial")
	order := createCardOrderForSMS(t, shops, plan.Id, 902)
	if err := database.GetDB().Model(&model.ShopOrder{}).Where("id = ?", order.Id).
		UpdateColumn("amount_toman", 99_000).Error; err != nil {
		t.Fatal(err)
	}
	// The buyer rounded the payable amount to 100,000 Toman; the only open
	// order is exactly 1000 Toman away, so it may be auto-confirmed.
	result, err := shops.HandleBankSMS(vipadDepositSMS, "Vipad")
	if err != nil {
		t.Fatal(err)
	}
	if result.Outcome != SMSOutcomeDelivered || result.Order == nil || result.Order.Id != order.Id {
		t.Fatalf("rounded unique order did not match: %+v", result)
	}
	reloaded, err := shops.GetOrder(order.Id)
	if err != nil || reloaded.Status != model.ShopStatusCompleted || reloaded.SmsReceiptId != result.Receipt.Id {
		t.Fatalf("order after rounded SMS = %+v, %v", reloaded, err)
	}
	if result.Receipt.AmountToman != 100_000 || result.Receipt.AmountRial != 1_000_000 {
		t.Fatalf("receipt = %+v", result.Receipt)
	}
	var stored model.ShopSMSReceipt
	if err := database.GetDB().First(&stored, result.Receipt.Id).Error; err != nil {
		t.Fatal(err)
	}
	if stored.Status != model.ShopSMSStatusDelivered || stored.OrderId != order.Id || !strings.Contains(stored.Note, "rounded deposit") {
		t.Fatalf("stored rounded receipt = %+v", stored)
	}
}

func TestHandleBankSMSUniqueRoundedAmountBeyondToleranceStaysUnmatched(t *testing.T) {
	shops, plan := newSMSShop(t, true, "rial")
	order := createCardOrderForSMS(t, shops, plan.Id, 903)
	if err := database.GetDB().Model(&model.ShopOrder{}).Where("id = ?", order.Id).
		UpdateColumn("amount_toman", 98_999).Error; err != nil {
		t.Fatal(err)
	}
	result, err := shops.HandleBankSMS(vipadDepositSMS, "Vipad")
	if err != nil {
		t.Fatal(err)
	}
	if result.Outcome != SMSOutcomeUnmatched {
		t.Fatalf("1001 Toman away must stay unmatched: %+v", result)
	}
	after, err := shops.GetOrder(order.Id)
	if err != nil || after.Status != model.ShopStatusAwaitingReceipt || after.PaidAt != 0 {
		t.Fatalf("out-of-tolerance order was touched: %+v, %v", after, err)
	}
}

func TestHandleBankSMSExactMatchWinsAmongSeveralOpenOrders(t *testing.T) {
	shops, plan := newSMSShop(t, true, "rial")
	near := createCardOrderForSMS(t, shops, plan.Id, 904)
	exact := createCardOrderForSMS(t, shops, plan.Id, 905)
	if err := database.GetDB().Model(&model.ShopOrder{}).Where("id = ?", near.Id).
		UpdateColumn("amount_toman", 99_400).Error; err != nil {
		t.Fatal(err)
	}
	if err := database.GetDB().Model(&model.ShopOrder{}).Where("id = ?", exact.Id).
		UpdateColumn("amount_toman", 99_700).Error; err != nil {
		t.Fatal(err)
	}
	// Payment exactly matches one of the two open orders: that exact order is
	// confirmed even though the other is also within the rounding tolerance.
	result, err := shops.HandleBankSMS(vipadSMSForToman(99_700), "Vipad")
	if err != nil {
		t.Fatal(err)
	}
	if result.Outcome != SMSOutcomeDelivered || result.Order == nil || result.Order.Id != exact.Id {
		t.Fatalf("exact order did not win: %+v", result)
	}
	nearAfter, err := shops.GetOrder(near.Id)
	if err != nil || nearAfter.Status != model.ShopStatusAwaitingReceipt || nearAfter.PaidAt != 0 {
		t.Fatalf("near order was changed instead of exact order: %+v, %v", nearAfter, err)
	}
}

func TestHandleBankSMSAmbiguousRoundedOrdersAreNotAutoConfirmed(t *testing.T) {
	shops, plan := newSMSShop(t, true, "rial")
	first := createCardOrderForSMS(t, shops, plan.Id, 906)
	second := createCardOrderForSMS(t, shops, plan.Id, 907)
	if err := database.GetDB().Model(&model.ShopOrder{}).Where("id = ?", first.Id).
		UpdateColumn("amount_toman", 99_400).Error; err != nil {
		t.Fatal(err)
	}
	if err := database.GetDB().Model(&model.ShopOrder{}).Where("id = ?", second.Id).
		UpdateColumn("amount_toman", 99_700).Error; err != nil {
		t.Fatal(err)
	}
	// Two open orders are within 1000 Toman of the rounded payment and neither
	// matches exactly: the panel must not guess and confirm either order.
	result, err := shops.HandleBankSMS(vipadDepositSMS, "Vipad")
	if err != nil {
		t.Fatal(err)
	}
	if result.Outcome != SMSOutcomeAmbiguous || len(result.Candidates) != 2 {
		t.Fatalf("ambiguous rounded result = %+v", result)
	}
	for _, id := range []int{first.Id, second.Id} {
		order, err := shops.GetOrder(id)
		if err != nil {
			t.Fatal(err)
		}
		if order.Status != model.ShopStatusAwaitingReceipt || order.PaidAt != 0 {
			t.Fatalf("rounded ambiguous SMS must not touch order %d: %+v", id, order)
		}
	}
	// If the admin explicitly picks a nearby candidate, that manual assignment
	// still works within the same 1000 Toman tolerance.
	assigned, err := shops.AssignSMSReceipt(result.Receipt.Id, second.Id)
	if err != nil {
		t.Fatal(err)
	}
	if !assigned.Delivered || assigned.Order.Id != second.Id {
		t.Fatalf("assigned = %+v", assigned)
	}
	firstAfter, _ := shops.GetOrder(first.Id)
	if firstAfter.Status != model.ShopStatusAwaitingReceipt || firstAfter.PaidAt != 0 {
		t.Fatalf("unselected rounded order was changed: %+v", firstAfter)
	}
}

func TestHandleBankSMSDisabledRefuses(t *testing.T) {
	shops, _ := newSMSShop(t, true, "rial")
	config, err := shops.GetConfig()
	if err != nil {
		t.Fatal(err)
	}
	config.SmsEnabled = false
	if err := shops.SaveConfig(config); err != nil {
		t.Fatal(err)
	}
	if _, err := shops.HandleBankSMS(vipadDepositSMS, ""); err != ErrShopSMSDisabled {
		t.Fatalf("disabled error = %v", err)
	}
}

func TestShopSMSConfigDefaultsAndValidation(t *testing.T) {
	setupBulkDB(t)
	shops := &ShopService{}
	config, err := shops.GetConfig()
	if err != nil {
		t.Fatal(err)
	}
	if config.SmsEnabled || !config.SmsAutoDeliver || config.SmsAmountUnit != "rial" || config.SmsWindowHours != 24 ||
		!config.SmsReminderEnabled || config.SmsReminderMinutes != 15 {
		t.Fatalf("default SMS config = %+v", config)
	}
	if err := shops.SaveConfig(ShopConfig{
		SmsEnabled: true, SmsToken: "short", SmsAutoDeliver: true, SmsAmountUnit: "rial", SmsWindowHours: 24,
	}); err == nil {
		t.Fatal("enabling SMS with a short token must fail")
	}
	if err := shops.SaveConfig(ShopConfig{
		SmsEnabled: true, SmsToken: "0123456789abcdef0123", SmsAutoDeliver: false, SmsAmountUnit: "toman", SmsWindowHours: 12,
		SmsReminderEnabled: true, SmsReminderMinutes: 7,
	}); err != nil {
		t.Fatal(err)
	}
	config, err = shops.GetConfig()
	if err != nil {
		t.Fatal(err)
	}
	if !config.SmsEnabled || config.SmsToken != "0123456789abcdef0123" || config.SmsAutoDeliver || config.SmsAmountUnit != "toman" || config.SmsWindowHours != 12 ||
		!config.SmsReminderEnabled || config.SmsReminderMinutes != 7 {
		t.Fatalf("saved SMS config = %+v", config)
	}
}

func TestDueCardOrderRemindersRepeatsUntilDecided(t *testing.T) {
	shops, plan := newSMSShop(t, true, "rial")
	order := createCardOrderForSMS(t, shops, plan.Id, 601)
	const minute = int64(time.Minute / time.Millisecond)
	created := int64(1_000_000)
	if err := database.GetDB().Model(&model.ShopOrder{}).Where("id = ?", order.Id).UpdateColumn("created_at", created).Error; err != nil {
		t.Fatal(err)
	}
	interval := 15 * time.Minute

	if due, err := shops.DueCardOrderReminders(interval, created+10*minute, 50); err != nil || len(due) != 0 {
		t.Fatalf("early reminders = %+v, %v", due, err)
	}
	due, err := shops.DueCardOrderReminders(interval, created+16*minute, 50)
	if err != nil || len(due) != 1 || due[0].Id != order.Id {
		t.Fatalf("first reminder = %+v, %v", due, err)
	}
	remindedAt := created + 16*minute
	if err := shops.MarkCardOrderReminded(order.Id, remindedAt); err != nil {
		t.Fatal(err)
	}
	if due, err := shops.DueCardOrderReminders(interval, remindedAt+10*minute, 50); err != nil || len(due) != 0 {
		t.Fatalf("repeated too early = %+v, %v", due, err)
	}
	if due, err := shops.DueCardOrderReminders(interval, remindedAt+16*minute, 50); err != nil || len(due) != 1 {
		t.Fatalf("repeat reminder = %+v, %v", due, err)
	}

	// A receipt waiting for approval is reminded too, and stops once decided.
	if _, changed, err := shops.AttachReceipt(order.Id, 601, "receipt-file", 601, 900); err != nil || !changed {
		t.Fatalf("attach receipt = %v, %v", changed, err)
	}
	if due, err := shops.DueCardOrderReminders(interval, remindedAt+16*minute, 50); err != nil || len(due) != 1 || due[0].Status != model.ShopStatusPendingReview {
		t.Fatalf("pending review reminder = %+v, %v", due, err)
	}
	if _, _, err := shops.RejectReceipt(order.Id); err != nil {
		t.Fatal(err)
	}
	if due, err := shops.DueCardOrderReminders(interval, remindedAt+30*minute, 50); err != nil || len(due) != 0 {
		t.Fatalf("decided order reminded = %+v, %v", due, err)
	}
}

func TestDuplicateCardOrderReplacesAwaitingUnpaidPrevious(t *testing.T) {
	shops, plan := newSMSShop(t, true, "rial")
	first := createCardOrderForSMS(t, shops, plan.Id, 701)
	second := createCardOrderForSMS(t, shops, plan.Id, 701)
	if _, err := shops.GetOrder(first.Id); !errors.Is(err, gorm.ErrRecordNotFound) {
		t.Fatalf("superseded order still exists: %v", err)
	}
	if _, err := shops.GetOrder(second.Id); err != nil {
		t.Fatalf("new order missing: %v", err)
	}

	// The forwarded SMS now matches the single current order without ambiguity.
	result, err := shops.HandleBankSMS(vipadSMSForToman(second.AmountToman), "Vipad")
	if err != nil {
		t.Fatal(err)
	}
	if result.Outcome != SMSOutcomeDelivered || result.Order == nil || result.Order.Id != second.Id {
		t.Fatalf("SMS after duplicate replacement = %+v", result)
	}
}

func TestDuplicateCardOrderKeepsPreviousWithReceiptAndCleansLegacyStale(t *testing.T) {
	shops, plan := newSMSShop(t, true, "rial")
	withReceipt := createCardOrderForSMS(t, shops, plan.Id, 702)
	if _, changed, err := shops.AttachReceipt(withReceipt.Id, 702, "receipt-file", 702, 55); err != nil || !changed {
		t.Fatalf("attach receipt = %v, %v", changed, err)
	}
	replacement := createCardOrderForSMS(t, shops, plan.Id, 702)
	if _, err := shops.GetOrder(withReceipt.Id); err != nil {
		t.Fatalf("a sent receipt must not be deleted by a duplicate order: %v", err)
	}
	if _, err := shops.GetOrder(replacement.Id); err != nil {
		t.Fatalf("replacement order missing: %v", err)
	}

	// Rows left by an older release: an old awaiting order plus a newer
	// completed order for the same buyer and plan. Cleanup removes only the old.
	legacyBuyer := int64(703)
	oldOrder := model.ShopOrder{
		BuyerTelegramID: legacyBuyer, BuyerFirstName: "Buyer", PlanId: plan.Id, PlanName: plan.Name,
		AmountToman: 100_000, Type: model.ShopOrderTypePurchase,
		PaymentMethod: model.ShopPaymentCard, Status: model.ShopStatusAwaitingReceipt,
		CreatedAt: 1_000,
	}
	if err := database.GetDB().Create(&oldOrder).Error; err != nil {
		t.Fatal(err)
	}
	newOrder := model.ShopOrder{
		BuyerTelegramID: legacyBuyer, BuyerFirstName: "Buyer", PlanId: plan.Id, PlanName: plan.Name,
		AmountToman: 100_000, Type: model.ShopOrderTypePurchase,
		PaymentMethod: model.ShopPaymentCard, Status: model.ShopStatusCompleted,
		CreatedAt: 2_000,
	}
	if err := database.GetDB().Create(&newOrder).Error; err != nil {
		t.Fatal(err)
	}
	deleted, err := shops.CleanupSupersededCardOrders()
	if err != nil || deleted != 1 {
		t.Fatalf("cleanup deleted = %d, %v", deleted, err)
	}
	if _, err := shops.GetOrder(oldOrder.Id); !errors.Is(err, gorm.ErrRecordNotFound) {
		t.Fatalf("legacy stale awaiting order still exists: %v", err)
	}
	if _, err := shops.GetOrder(newOrder.Id); err != nil {
		t.Fatalf("completed order was removed: %v", err)
	}
}

func TestDuplicateTopupOrderReplacesSameAmountPrevious(t *testing.T) {
	setupBulkDB(t)
	shops := &ShopService{}
	first, err := shops.CreateTopupOrder(801, "buyer", "Buyer", 50_000)
	if err != nil {
		t.Fatal(err)
	}
	if first.BasePriceToman != 50_000 || first.AmountToman <= 0 || first.AmountToman >= 50_000 {
		t.Fatalf("first topup = base %d amount %d, want randomized below 50000", first.BasePriceToman, first.AmountToman)
	}
	otherAmount, err := shops.CreateTopupOrder(801, "buyer", "Buyer", 75_000)
	if err != nil {
		t.Fatal(err)
	}
	second, err := shops.CreateTopupOrder(801, "buyer", "Buyer", 50_000)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := shops.GetOrder(first.Id); !errors.Is(err, gorm.ErrRecordNotFound) {
		t.Fatalf("old topup still exists: %v", err)
	}
	if _, err := shops.GetOrder(otherAmount.Id); err != nil {
		t.Fatalf("a different topup amount must stay: %v", err)
	}
	if _, err := shops.GetOrder(second.Id); err != nil {
		t.Fatalf("new topup missing: %v", err)
	}
	if second.BasePriceToman != 50_000 || second.AmountToman <= 0 || second.AmountToman >= 50_000 {
		t.Fatalf("second topup = base %d amount %d, want randomized below 50000", second.BasePriceToman, second.AmountToman)
	}
}
