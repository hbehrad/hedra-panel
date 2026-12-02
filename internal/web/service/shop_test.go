package service

import (
	"errors"
	"math"
	"sync/atomic"
	"testing"
	"time"

	"github.com/mhsanaei/3x-ui/v3/internal/database"
	"github.com/mhsanaei/3x-ui/v3/internal/database/model"
)

func seedShopPlan(t *testing.T, price int64) model.ShopPlan {
	t.Helper()
	plan := model.ShopPlan{
		Name: "Ready", Description: "30 days", TrafficBytes: 50,
		DurationDays: 30, PriceToman: price, GroupId: 1, Enable: true,
	}
	if err := database.GetDB().Create(&plan).Error; err != nil {
		t.Fatalf("create shop plan: %v", err)
	}
	return plan
}

func TestShopPriceAndDirectResellerEligibility(t *testing.T) {
	setupBulkDB(t)
	plan := seedShopPlan(t, 1000)
	reseller := model.Reseller{Username: "direct", Enable: true, TelegramID: 55, DiscountPercent: 25}
	if err := database.GetDB().Create(&reseller).Error; err != nil {
		t.Fatal(err)
	}
	shops := &ShopService{}
	direct, err := shops.Quote(55, plan.Id)
	if err != nil {
		t.Fatal(err)
	}
	if direct.AmountToman != 750 || direct.DiscountPercent != 25 || direct.ResellerId != reseller.Id {
		t.Fatalf("direct reseller quote = %+v", direct)
	}
	normal, err := shops.Quote(56, plan.Id)
	if err != nil {
		t.Fatal(err)
	}
	if normal.AmountToman != 1000 || normal.DiscountPercent != 0 || normal.ResellerId != 0 {
		t.Fatalf("ordinary buyer received a scope-independent discount: %+v", normal)
	}
	if err := database.GetDB().Model(&model.Reseller{}).Where("id = ?", reseller.Id).Update("enable", false).Error; err != nil {
		t.Fatal(err)
	}
	disabled, err := shops.Quote(55, plan.Id)
	if err != nil {
		t.Fatal(err)
	}
	if disabled.AmountToman != 1000 {
		t.Fatalf("disabled reseller discount applied: %+v", disabled)
	}

	for _, test := range []struct {
		base     int64
		discount int
		want     int64
	}{
		{base: 1, discount: 50, want: 0},
		{base: 199, discount: 50, want: 99},
		{base: 1000, discount: 100, want: 0},
		{base: math.MaxInt64, discount: 100, want: 0},
		{base: math.MaxInt64, discount: 1, want: 9131138316486228048},
	} {
		got, err := ShopPrice(test.base, test.discount)
		if err != nil || got != test.want {
			t.Errorf("ShopPrice(%d, %d) = %d, %v; want %d", test.base, test.discount, got, err, test.want)
		}
	}
}

func TestShopPlanValidation(t *testing.T) {
	valid := model.ShopPlan{Name: "p", TrafficBytes: 1, DurationDays: 1, GroupId: 1}
	if err := ValidateShopPlan(&valid); err != nil {
		t.Fatalf("valid plan rejected: %v", err)
	}
	for name, mutate := range map[string]func(*model.ShopPlan){
		"name":     func(p *model.ShopPlan) { p.Name = " " },
		"traffic":  func(p *model.ShopPlan) { p.TrafficBytes = 0 },
		"duration": func(p *model.ShopPlan) { p.DurationDays = 0 },
		"price":    func(p *model.ShopPlan) { p.PriceToman = -1 },
		"group":    func(p *model.ShopPlan) { p.GroupId = 0 },
	} {
		t.Run(name, func(t *testing.T) {
			plan := valid
			mutate(&plan)
			if err := ValidateShopPlan(&plan); err == nil {
				t.Fatal("invalid plan accepted")
			}
		})
	}
	if err := ValidateShopPlan(nil); err == nil {
		t.Fatal("nil plan accepted")
	}
}

func TestShopWalletTopupInsufficientAndRefundOnce(t *testing.T) {
	setupBulkDB(t)
	plan := seedShopPlan(t, 1000)
	shops := &ShopService{}
	if _, err := shops.AdjustWallet(55, -1); !errors.Is(err, ErrShopInsufficientBalance) {
		t.Fatalf("negative top-up of missing wallet: %v", err)
	}
	if _, err := shops.AdjustWallet(55, 500); err != nil {
		t.Fatal(err)
	}
	request := ShopOrderRequest{BuyerTelegramID: 55, PlanId: plan.Id, Type: model.ShopOrderTypePurchase, PaymentMethod: model.ShopPaymentWallet}
	if _, err := shops.CreateOrder(request); !errors.Is(err, ErrShopInsufficientBalance) {
		t.Fatalf("underfunded wallet order: %v", err)
	}
	user, _ := shops.GetUser(55)
	if user.BalanceToman != 500 {
		t.Fatalf("failed order changed balance to %d", user.BalanceToman)
	}
	if _, err := shops.AdjustWallet(55, 500); err != nil {
		t.Fatal(err)
	}
	order, err := shops.CreateOrder(request)
	if err != nil {
		t.Fatal(err)
	}
	user, _ = shops.GetUser(55)
	if user.BalanceToman != 0 {
		t.Fatalf("paid wallet balance = %d", user.BalanceToman)
	}
	if _, err := shops.AdjustWallet(55, -1); !errors.Is(err, ErrShopInsufficientBalance) {
		t.Fatalf("wallet was allowed to go negative: %v", err)
	}
	if _, err := shops.AdjustWallet(55, 0); err == nil {
		t.Fatal("zero wallet adjustment accepted")
	}

	var fulfillCalls atomic.Int32
	shops.FulfillFunc = func(*model.ShopOrder) (bool, error) {
		fulfillCalls.Add(1)
		return false, errors.New("injected fulfillment failure")
	}
	result, err := shops.FulfillOrder(order.Id)
	if err == nil || result == nil || result.Order.Status != model.ShopStatusFailed {
		t.Fatalf("failed fulfillment result = %+v, %v", result, err)
	}
	user, _ = shops.GetUser(55)
	if user.BalanceToman != 1000 || result.Order.RefundAmount != 1000 || result.Order.RefundedAt == 0 {
		t.Fatalf("refund was not applied exactly once: balance=%d order=%+v", user.BalanceToman, result.Order)
	}
	again, err := shops.FulfillOrder(order.Id)
	if err != nil || again.Delivered {
		t.Fatalf("repeated fulfillment = %+v, %v", again, err)
	}
	user, _ = shops.GetUser(55)
	if user.BalanceToman != 1000 || fulfillCalls.Load() != 1 {
		t.Fatalf("repeat refunded/delivered twice: balance=%d calls=%d", user.BalanceToman, fulfillCalls.Load())
	}

	panickedOrder, err := shops.CreateOrder(request)
	if err != nil {
		t.Fatal(err)
	}
	shops.FulfillFunc = func(*model.ShopOrder) (bool, error) {
		panic("injected panic")
	}
	if _, err := shops.FulfillOrder(panickedOrder.Id); err == nil {
		t.Fatal("fulfillment panic was not converted to an error")
	}
	user, _ = shops.GetUser(55)
	if user.BalanceToman != 1000 {
		t.Fatalf("panic fulfillment was not refunded: balance=%d", user.BalanceToman)
	}
}

func TestShopReceiptApprovalIdempotency(t *testing.T) {
	setupBulkDB(t)
	plan := seedShopPlan(t, 1000)
	shops := &ShopService{}
	order, err := shops.CreateOrder(ShopOrderRequest{
		BuyerTelegramID: 55, PlanId: plan.Id, Type: model.ShopOrderTypePurchase, PaymentMethod: model.ShopPaymentCard,
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := shops.AttachReceipt(order.Id, 56, "file", 56, 10); err == nil {
		t.Fatal("another Telegram user attached a receipt")
	}
	if _, changed, err := shops.AttachReceipt(order.Id, 55, "file", 55, 10); err != nil || !changed {
		t.Fatalf("attach receipt: changed=%v err=%v", changed, err)
	}
	var calls atomic.Int32
	shops.FulfillFunc = func(order *model.ShopOrder) (bool, error) {
		calls.Add(1)
		order.ClientEmail = "delivered@shop"
		return false, nil
	}
	first, err := shops.ApproveReceipt(order.Id)
	if err != nil || !first.Delivered || first.Order.Status != model.ShopStatusCompleted {
		t.Fatalf("first approval = %+v, %v", first, err)
	}
	second, err := shops.ApproveReceipt(order.Id)
	if err != nil || second.Delivered {
		t.Fatalf("second approval = %+v, %v", second, err)
	}
	if calls.Load() != 1 {
		t.Fatalf("receipt fulfilled %d times", calls.Load())
	}
	if _, changed, err := shops.RejectReceipt(order.Id); err != nil || changed {
		t.Fatalf("completed order was rejected: changed=%v err=%v", changed, err)
	}
}

func TestShopOwnershipAndRenewalCalculations(t *testing.T) {
	setupBulkDB(t)
	plan := seedShopPlan(t, 1000)
	record := model.ClientRecord{
		Email: "owned@shop", TgID: 55, Enable: true,
		ExpiryTime: time.Now().Add(time.Hour).UnixMilli(), TotalGB: 100,
	}
	if err := database.GetDB().Create(&record).Error; err != nil {
		t.Fatal(err)
	}
	shops := &ShopService{}
	_, err := shops.CreateOrder(ShopOrderRequest{
		BuyerTelegramID: 56, PlanId: plan.Id, Type: model.ShopOrderTypeRenew,
		PaymentMethod: model.ShopPaymentWallet, ClientId: record.Id,
	})
	if !errors.Is(err, ErrShopNotOwner) {
		t.Fatalf("foreign client renewal: %v", err)
	}

	now := int64(1_700_000_000_000)
	future := now + 10*86400000
	active, err := CalculateShopRenewal(now, future, 100, 20, 10, 50, 30, true)
	if err != nil {
		t.Fatal(err)
	}
	if active.NewExpiryTime != future+30*86400000 || active.NewTotalBytes != 150 || active.FreshWindow || active.Reenable {
		t.Fatalf("active renewal = %+v", active)
	}
	manualOff, err := CalculateShopRenewal(now, future, 100, 20, 10, 50, 30, false)
	if err != nil || manualOff.Reenable {
		t.Fatalf("manually disabled active client was re-enabled: %+v, %v", manualOff, err)
	}
	expired, err := CalculateShopRenewal(now, now-1, 100, 0, 0, 50, 30, false)
	if err != nil {
		t.Fatal(err)
	}
	if expired.NewExpiryTime != now+30*86400000 || expired.NewTotalBytes != 50 || !expired.FreshWindow || !expired.Reenable {
		t.Fatalf("expired renewal = %+v", expired)
	}
	depleted, err := CalculateShopRenewal(now, future, 100, 60, 40, 50, 30, false)
	if err != nil || !depleted.FreshWindow || depleted.NewTotalBytes != 50 || !depleted.Reenable {
		t.Fatalf("depleted renewal = %+v, %v", depleted, err)
	}
	for _, oldExpiry := range []int64{0, -30 * 86400000} {
		if _, err := CalculateShopRenewal(now, oldExpiry, 100, 0, 0, 50, 30, true); !errors.Is(err, ErrShopInvalidRenewal) {
			t.Errorf("expiry %d was not rejected clearly: %v", oldExpiry, err)
		}
	}
}

func TestShopResellerTermsValidationAndList(t *testing.T) {
	setupBulkDB(t)
	resellers := &ResellerService{}
	if _, err := resellers.CreateResellerWithShop("bad", "secret", "", nil, nil, 55, 101); err == nil {
		t.Fatal("discount above 100 accepted")
	}
	if _, err := resellers.CreateResellerWithShop("bad", "secret", "", nil, nil, -1, 10); err == nil {
		t.Fatal("negative Telegram ID accepted")
	}
	record, err := resellers.CreateResellerWithShop("direct", "secret", "", nil, nil, 55, 20)
	if err != nil {
		t.Fatal(err)
	}
	if record.TelegramID != 55 || record.DiscountPercent != 20 {
		t.Fatalf("created reseller terms = %+v", record)
	}
	if err := resellers.UpdateReseller(record.Id, "direct", "", "note", nil, nil, nil); err != nil {
		t.Fatal(err)
	}
	listed, err := resellers.GetResellers()
	if err != nil || len(listed) != 1 || listed[0].TelegramID != 55 || listed[0].DiscountPercent != 20 {
		t.Fatalf("legacy update dropped listed shop terms: %+v, %v", listed, err)
	}
	if _, err := resellers.CreateResellerWithShop("duplicate", "secret", "", nil, nil, 55, 10); err == nil {
		t.Fatal("ambiguous duplicate Telegram reseller accepted")
	}
	if err := resellers.UpdateResellerWithShop(record.Id, "direct", "", "", nil, nil, nil, 55, -1); err == nil {
		t.Fatal("negative discount accepted")
	}
}

func TestShopConcurrentWalletDebitsCannotOverdraw(t *testing.T) {
	setupBulkDB(t)
	plan := seedShopPlan(t, 600)
	shops := &ShopService{}
	if _, err := shops.AdjustWallet(55, 1000); err != nil {
		t.Fatal(err)
	}
	request := ShopOrderRequest{BuyerTelegramID: 55, PlanId: plan.Id, Type: model.ShopOrderTypePurchase, PaymentMethod: model.ShopPaymentWallet}
	start := make(chan struct{})
	type outcome struct {
		order *model.ShopOrder
		err   error
	}
	outcomes := make(chan outcome, 2)
	for range 2 {
		go func() {
			<-start
			order, err := shops.CreateOrder(request)
			outcomes <- outcome{order: order, err: err}
		}()
	}
	close(start)
	succeeded := 0
	for range 2 {
		outcome := <-outcomes
		if outcome.err == nil && outcome.order != nil {
			succeeded++
		}
	}
	user, err := shops.GetUser(55)
	if err != nil {
		t.Fatal(err)
	}
	if succeeded != 1 || user.BalanceToman != 400 {
		t.Fatalf("concurrent debits succeeded=%d balance=%d", succeeded, user.BalanceToman)
	}
}

func TestShopConcurrentReceiptApprovalHasOneClaimWinner(t *testing.T) {
	setupBulkDB(t)
	plan := seedShopPlan(t, 1000)
	shops := &ShopService{}
	order, err := shops.CreateOrder(ShopOrderRequest{
		BuyerTelegramID: 55, PlanId: plan.Id, Type: model.ShopOrderTypePurchase, PaymentMethod: model.ShopPaymentCard,
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := shops.AttachReceipt(order.Id, 55, "file", 55, 10); err != nil {
		t.Fatal(err)
	}
	started := make(chan struct{})
	release := make(chan struct{})
	var calls atomic.Int32
	shops.FulfillFunc = func(order *model.ShopOrder) (bool, error) {
		calls.Add(1)
		close(started)
		<-release
		order.ClientEmail = "one-delivery@shop"
		return false, nil
	}
	first := make(chan *ShopFulfillmentResult, 1)
	firstErr := make(chan error, 1)
	go func() {
		result, err := shops.ApproveReceipt(order.Id)
		first <- result
		firstErr <- err
	}()
	<-started
	second, err := shops.ApproveReceipt(order.Id)
	if err != nil || second.Delivered || second.Order.Status != model.ShopStatusFulfilling {
		close(release)
		t.Fatalf("concurrent second approval = %+v, %v", second, err)
	}
	close(release)
	result := <-first
	if err := <-firstErr; err != nil || !result.Delivered {
		t.Fatalf("claim winner = %+v, %v", result, err)
	}
	if calls.Load() != 1 {
		t.Fatalf("concurrent approvals ran fulfillment %d times", calls.Load())
	}
}
