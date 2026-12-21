package service

import (
	"testing"
	"time"

	"github.com/mhsanaei/3x-ui/v3/internal/database"
	"github.com/mhsanaei/3x-ui/v3/internal/database/model"
)

func TestCustomVolumeQuoteAndWalletPurchase(t *testing.T) {
	setupBulkDB(t)
	expiry := time.Now().Add(10 * 24 * time.Hour).UnixMilli()
	record := &model.ClientRecord{Email: "old-user", TgID: 42, Enable: true, TotalGB: 2 * 1024, ExpiryTime: expiry}
	if err := database.GetDB().Create(record).Error; err != nil {
		t.Fatal(err)
	}
	shops := &ShopService{}
	base, amount, discount, err := shops.CustomVolumeQuote(42, int64(record.Id), 3)
	if err != nil || base != 15000 || amount != 15000 || discount != 0 {
		t.Fatalf("quote = base %d amount %d discount %d err %v", base, amount, discount, err)
	}
	if _, err := shops.AdjustWallet(42, 20000); err != nil {
		t.Fatal(err)
	}
	order, err := shops.CreateCustomVolumeOrder(42, "", "", record.Id, 3, model.ShopPaymentWallet)
	if err != nil {
		t.Fatal(err)
	}
	shops.FulfillFunc = func(order *model.ShopOrder) (bool, error) { return false, nil }
	result, err := shops.FulfillOrder(order.Id)
	if err != nil || result == nil || !result.Delivered {
		t.Fatalf("custom volume fulfillment failed: %+v, %v", result, err)
	}
	user, _ := shops.GetUser(42)
	if user.BalanceToman != 5000 {
		t.Fatalf("wallet balance = %d, want 5000", user.BalanceToman)
	}
}

func TestCustomVolumeCardOrderUsesRandomDownwardAmount(t *testing.T) {
	setupBulkDB(t)
	expiry := time.Now().Add(10 * 24 * time.Hour).UnixMilli()
	record := &model.ClientRecord{Email: "card-custom", TgID: 43, Enable: true, TotalGB: 2 * 1024, ExpiryTime: expiry}
	if err := database.GetDB().Create(record).Error; err != nil {
		t.Fatal(err)
	}
	shops := &ShopService{}
	order, err := shops.CreateCustomVolumeOrder(43, "", "", record.Id, 3, model.ShopPaymentCard)
	if err != nil {
		t.Fatal(err)
	}
	if order.BasePriceToman != 15000 || order.AmountToman <= 0 || order.AmountToman >= 15000 {
		t.Fatalf("custom card order = base %d amount %d, want randomized below 15000", order.BasePriceToman, order.AmountToman)
	}
}

func TestCustomVolumeStartsThirtyDayWindowAndRevivesExpiredService(t *testing.T) {
	now := time.Now().UnixMilli()
	oldExpiry := now + 86400000
	calculation, err := CalculateShopRenewal(now, oldExpiry, 2000, 100, 200, 3000, 0, true)
	if err != nil {
		t.Fatal(err)
	}
	if calculation.NewExpiryTime != now+30*86400000 || calculation.NewTotalBytes != 5000 || calculation.FreshWindow || calculation.Reenable {
		t.Fatalf("unexpected active custom volume calculation: %+v", calculation)
	}
	expired, err := CalculateShopRenewal(now, now-1, 2000, 1900, 200, 3000, 0, false)
	if err != nil {
		t.Fatal(err)
	}
	if expired.NewExpiryTime != now+30*86400000 || expired.NewTotalBytes != 3000 || !expired.FreshWindow || !expired.Reenable {
		t.Fatalf("expired custom volume did not start a fresh window: %+v", expired)
	}
}
