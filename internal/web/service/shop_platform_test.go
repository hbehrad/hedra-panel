package service

import (
	"fmt"
	"testing"

	"github.com/mhsanaei/3x-ui/v3/internal/database"
	"github.com/mhsanaei/3x-ui/v3/internal/database/model"
)

// seedPlatformPlan creates a ready plan on the given platform.
func seedPlatformPlan(t *testing.T, platform string, price int64) model.ShopPlan {
	t.Helper()
	plan := model.ShopPlan{
		Platform: platform, Name: "Ready " + platform, Description: "30 days", TrafficBytes: 50,
		DurationDays: 30, PriceToman: price, GroupId: 1, Enable: true,
	}
	if err := database.GetDB().Create(&plan).Error; err != nil {
		t.Fatalf("create shop plan: %v", err)
	}
	return plan
}

// TestShopPlatformIsolatesPlans verifies a Bale shop service only sees Bale
// plans and a Telegram service only sees Telegram plans.
func TestShopPlatformIsolatesPlans(t *testing.T) {
	setupBulkDB(t)
	tgPlan := seedPlatformPlan(t, model.ShopPlatformTelegram, 1000)
	balePlan := seedPlatformPlan(t, model.ShopPlatformBale, 2000)

	tg := &ShopService{}
	tgPlans, err := tg.EnabledPlans()
	if err != nil {
		t.Fatal(err)
	}
	if len(tgPlans) != 1 || tgPlans[0].Id != tgPlan.Id {
		t.Fatalf("telegram shop saw %+v, want only the telegram plan", tgPlans)
	}

	bale := &ShopService{Platform: model.ShopPlatformBale}
	balePlans, err := bale.EnabledPlans()
	if err != nil {
		t.Fatal(err)
	}
	if len(balePlans) != 1 || balePlans[0].Id != balePlan.Id {
		t.Fatalf("bale shop saw %+v, want only the bale plan", balePlans)
	}

	// A Bale buyer cannot quote a Telegram plan and vice versa.
	if _, err := bale.Quote(1, tgPlan.Id); err == nil {
		t.Error("bale shop quoted a telegram plan")
	}
	if _, err := tg.Quote(1, balePlan.Id); err == nil {
		t.Error("telegram shop quoted a bale plan")
	}
}

// TestShopPlatformIsolatesWallets verifies the same numeric id has separate
// wallets on the two platforms.
func TestShopPlatformIsolatesWallets(t *testing.T) {
	setupBulkDB(t)
	tg := &ShopService{}
	bale := &ShopService{Platform: model.ShopPlatformBale}

	if _, err := tg.EnsureUser(777, "same", "name"); err != nil {
		t.Fatal(err)
	}
	if _, err := bale.EnsureUser(777, "same", "name"); err != nil {
		t.Fatal(err)
	}
	if _, err := tg.AdjustWallet(777, 5000); err != nil {
		t.Fatal(err)
	}

	tgUser, err := tg.GetUser(777)
	if err != nil {
		t.Fatal(err)
	}
	baleUser, err := bale.GetUser(777)
	if err != nil {
		t.Fatal(err)
	}
	if tgUser.BalanceToman != 5000 {
		t.Errorf("telegram balance = %d, want 5000", tgUser.BalanceToman)
	}
	if baleUser.BalanceToman != 0 {
		t.Errorf("bale balance = %d, want 0 (independent wallet)", baleUser.BalanceToman)
	}
	if tgUser.Id == baleUser.Id {
		t.Error("telegram and bale wallets share a row")
	}
}

// TestShopBaleRejectsStars verifies the Bale shop refuses Telegram Stars.
func TestShopBaleRejectsStars(t *testing.T) {
	setupBulkDB(t)
	balePlan := seedPlatformPlan(t, model.ShopPlatformBale, 1000)
	bale := &ShopService{Platform: model.ShopPlatformBale}

	_, err := bale.CreateOrder(ShopOrderRequest{
		BuyerTelegramID: 42, PlanId: balePlan.Id,
		Type: model.ShopOrderTypePurchase, PaymentMethod: model.ShopPaymentStars,
	})
	if err == nil {
		t.Fatal("bale shop accepted a stars order")
	}

	// A card order on Bale is accepted and stamped with the bale platform.
	order, err := bale.CreateOrder(ShopOrderRequest{
		BuyerTelegramID: 42, PlanId: balePlan.Id,
		Type: model.ShopOrderTypePurchase, PaymentMethod: model.ShopPaymentCard,
	})
	if err != nil {
		t.Fatal(err)
	}
	if order.Platform != model.ShopPlatformBale {
		t.Errorf("order platform = %q, want bale", order.Platform)
	}
}

// TestShopBaleSkipsResellerDiscount verifies reseller discounts (keyed by
// Telegram id only) never apply on the Bale platform.
func TestShopBaleSkipsResellerDiscount(t *testing.T) {
	setupBulkDB(t)
	balePlan := seedPlatformPlan(t, model.ShopPlatformBale, 1000)
	reseller := model.Reseller{Username: "direct", Enable: true, TelegramID: 55, DiscountPercent: 25}
	if err := database.GetDB().Create(&reseller).Error; err != nil {
		t.Fatal(err)
	}

	bale := &ShopService{Platform: model.ShopPlatformBale}
	quote, err := bale.Quote(55, balePlan.Id)
	if err != nil {
		t.Fatal(err)
	}
	if quote.DiscountPercent != 0 || quote.ResellerId != 0 || quote.AmountToman != 1000 {
		t.Errorf("bale quote = %+v, want no reseller discount", quote)
	}
}

// TestShopBankSMSMatchesAcrossPlatforms keeps the financial-safety rule: a
// bank SMS exact-matches an open order regardless of platform, and the matched
// order carries its own platform for notification routing.
func TestShopBankSMSMatchesAcrossPlatforms(t *testing.T) {
	setupBulkDB(t)
	balePlan := seedPlatformPlan(t, model.ShopPlatformBale, 1000)
	bale := &ShopService{Platform: model.ShopPlatformBale}
	order, err := bale.CreateOrder(ShopOrderRequest{
		BuyerTelegramID: 42, PlanId: balePlan.Id,
		Type: model.ShopOrderTypePurchase, PaymentMethod: model.ShopPaymentCard,
	})
	if err != nil {
		t.Fatal(err)
	}

	// Enable bank SMS with auto-deliver off so the order stays reviewable.
	settings := &SettingService{}
	for key, value := range map[string]string{
		"shopSmsEnabled": "true", "shopSmsToken": "0123456789abcdef",
		"shopSmsAutoDeliver": "false",
	} {
		if err := settings.saveSetting(key, value); err != nil {
			t.Fatal(err)
		}
	}

	// The SMS webhook handler is platform-agnostic: it finds the bale order.
	// The payable amount is randomized below the plan price, so build the SMS
	// from the order's own amount (amounts in the SMS are Rial = Toman * 10).
	crossPlatform := &ShopService{}
	sms := fmt.Sprintf("777.888.12192401.1+%d\n09/27_08:11\nمانده: 55,578,065", order.AmountToman*10)
	result, err := crossPlatform.HandleBankSMS(sms, "Vipad")
	if err != nil {
		t.Fatal(err)
	}
	if result.Order == nil || result.Order.Id != order.Id {
		t.Fatalf("sms did not match the bale order: %+v", result)
	}
	if result.Order.Platform != model.ShopPlatformBale {
		t.Errorf("matched order platform = %q, want bale", result.Order.Platform)
	}
}
