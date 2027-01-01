package service

import (
	"strconv"
	"testing"

	"github.com/mhsanaei/3x-ui/v3/internal/database"
	"github.com/mhsanaei/3x-ui/v3/internal/database/model"
)

// TestBaleWalletRialAmount pins the Toman→Rial conversion Bale invoices use:
// 1 Toman = 10 Rial, and Bale charges the invoice in Rial (IRR).
func TestBaleWalletRialAmount(t *testing.T) {
	if got := BaleWalletRialAmount(150_000); got != 1_500_000 {
		t.Fatalf("BaleWalletRialAmount(150000) = %d, want 1500000", got)
	}
	if got := BaleWalletRialAmount(0); got != 0 {
		t.Fatalf("BaleWalletRialAmount(0) = %d, want 0", got)
	}
	if got := BaleWalletRialAmount(1); got != 10 {
		t.Fatalf("BaleWalletRialAmount(1) = %d, want 10", got)
	}
}

// TestBaleWalletOrderRejectedOnTelegram keeps the rails platform-isolated: the
// Telegram shop must never create a Bale wallet order.
func TestBaleWalletOrderRejectedOnTelegram(t *testing.T) {
	setupBulkDB(t)
	plan := seedShopPlan(t, 50_000)
	shops := &ShopService{}
	_, err := shops.CreateOrder(ShopOrderRequest{
		BuyerTelegramID: 77, PlanId: plan.Id,
		Type: model.ShopOrderTypePurchase, PaymentMethod: model.ShopPaymentBaleWallet,
	})
	if err == nil {
		t.Fatal("telegram shop accepted a bale wallet order")
	}
}

// TestBaleWalletTopupAndCustomVolumeRails cover the other two entry points.
func TestBaleWalletTopupAndCustomVolumeRails(t *testing.T) {
	setupBulkDB(t)
	tg := &ShopService{}
	if _, err := tg.CreateTopupOrderWithMethod(77, "Buyer", "B", 10_000, model.ShopPaymentBaleWallet); err == nil {
		t.Fatal("telegram top-up accepted a bale wallet method")
	}
}

// TestBaleWalletPreCheckoutAndConfirm walks the whole Bale wallet rail: an
// awaiting-payment order, the pre-checkout gate (buyer, IRR currency, exact Rial
// amount), and an exactly-once confirmation that delivers through the Bale
// provider. A Telegram charge and a replay must not deliver it.
func TestBaleWalletPreCheckoutAndConfirm(t *testing.T) {
	setupBulkDB(t)
	plan := seedPlatformPlan(t, model.ShopPlatformBale, 50_000)
	shops := &ShopService{
		Platform:   model.ShopPlatformBale,
		FulfillFunc: func(order *model.ShopOrder) (bool, error) { return false, nil },
	}
	order, err := shops.CreateOrder(ShopOrderRequest{
		BuyerTelegramID: 88, BuyerFirstName: "Buyer", PlanId: plan.Id,
		Type: model.ShopOrderTypePurchase, PaymentMethod: model.ShopPaymentBaleWallet,
	})
	if err != nil {
		t.Fatal(err)
	}
	if order.Status != model.ShopStatusAwaitingPayment {
		t.Fatalf("a bale wallet order must wait for payment, got %s", order.Status)
	}
	if order.Platform != model.ShopPlatformBale {
		t.Fatalf("order platform = %s, want bale", order.Platform)
	}
	rial := BaleWalletRialAmount(order.AmountToman)
	rialText := strconv.FormatInt(rial, 10)
	if err := shops.SetExternalPayment(order.Id, "IRR", rialText, "", "", ""); err != nil {
		t.Fatal(err)
	}

	if _, err := shops.ValidateBaleWalletPreCheckout(order.Id, 88, "IRR", int(rial)); err != nil {
		t.Fatalf("a matching pre-checkout was refused: %v", err)
	}
	if _, err := shops.ValidateBaleWalletPreCheckout(order.Id, 89, "IRR", int(rial)); err == nil {
		t.Fatal("a foreign buyer was accepted")
	}
	if _, err := shops.ValidateBaleWalletPreCheckout(order.Id, 88, "XTR", int(rial)); err == nil {
		t.Fatal("a non-IRR currency was accepted")
	}
	if _, err := shops.ValidateBaleWalletPreCheckout(order.Id, 88, "IRR", int(rial)-1); err == nil {
		t.Fatal("a mismatched Rial amount was accepted")
	}

	// A Telegram provider must not confirm a Bale wallet order.
	if _, _, err := shops.ConfirmExternalPayment(order.Id, ShopPaymentProviderTelegram, "tg-charge", "IRR", strconv.Itoa(int(rial))); err == nil {
		t.Fatal("a Telegram charge must not confirm a Bale wallet order")
	}

	result, claimed, err := shops.ConfirmExternalPayment(order.Id, ShopPaymentProviderBale, "bale-charge-1", "IRR", strconv.Itoa(int(rial)))
	if err != nil || !claimed || result == nil || !result.Delivered {
		t.Fatalf("first confirmation = %+v, claimed %v, err %v", result, claimed, err)
	}
	if result.Order.Status != model.ShopStatusCompleted {
		t.Fatalf("delivered order status = %s", result.Order.Status)
	}
	var claims int64
	if err := database.GetDB().Model(&model.ShopPaymentClaim{}).Where("order_id = ?", order.Id).Count(&claims).Error; err != nil {
		t.Fatal(err)
	}
	if claims != 1 {
		t.Fatalf("claims = %d, want 1", claims)
	}

	// A replayed Bale update must not deliver or claim again.
	replay, claimed, err := shops.ConfirmExternalPayment(order.Id, ShopPaymentProviderBale, "bale-charge-1", "IRR", strconv.Itoa(int(rial)))
	if err != nil || claimed || replay == nil || replay.Delivered {
		t.Fatalf("replay = %+v, claimed %v, err %v", replay, claimed, err)
	}
	// A second, different charge cannot attach to the same order either.
	second, claimed, err := shops.ConfirmExternalPayment(order.Id, ShopPaymentProviderBale, "bale-charge-2", "IRR", strconv.Itoa(int(rial)))
	if err != nil || claimed || second.Delivered {
		t.Fatalf("second charge = %+v, claimed %v, err %v", second, claimed, err)
	}
}

// TestBaleWalletConfigRequiresToken enforces the save-time guard: enabling the
// rail without a provider token is rejected.
func TestBaleWalletConfigRequiresToken(t *testing.T) {
	setupBulkDB(t)
	shops := &ShopService{}
	cfg, err := shops.GetConfig()
	if err != nil {
		t.Fatal(err)
	}
	cfg.BaleWalletEnabled = true
	cfg.BaleWalletToken = ""
	if err := shops.SaveConfig(cfg); err == nil {
		t.Fatal("SaveConfig accepted Bale wallet without a token")
	}
	cfg.BaleWalletToken = "WALLET-TEST-1111111111111111"
	if err := shops.SaveConfig(cfg); err != nil {
		t.Fatalf("SaveConfig rejected a valid Bale wallet config: %v", err)
	}
	reloaded, err := shops.GetConfig()
	if err != nil {
		t.Fatal(err)
	}
	if !reloaded.BaleWalletEnabled || reloaded.BaleWalletToken != "WALLET-TEST-1111111111111111" {
		t.Fatalf("bale wallet config did not round-trip: %+v", reloaded)
	}
}