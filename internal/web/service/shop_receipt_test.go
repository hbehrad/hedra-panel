package service

import (
	"errors"
	"testing"
	"time"

	"github.com/mhsanaei/3x-ui/v3/internal/database"
	"github.com/mhsanaei/3x-ui/v3/internal/database/model"
	"gorm.io/gorm"
)

func TestAttachReceiptStoresPhotoOnSMSPendingOrder(t *testing.T) {
	setupBulkDB(t)
	plan := seedShopPlan(t, 50_000)
	shops := &ShopService{}
	order, err := shops.CreateOrder(ShopOrderRequest{
		BuyerTelegramID: 1201, BuyerFirstName: "SMS Buyer", PlanId: plan.Id,
		Type: model.ShopOrderTypePurchase, PaymentMethod: model.ShopPaymentCard,
	})
	if err != nil {
		t.Fatal(err)
	}
	// SMS confirmation moved the order into review before the buyer sent the
	// receipt; attaching it must keep pending_review and report the new photo.
	if err := database.GetDB().Model(&model.ShopOrder{}).Where("id = ?", order.Id).Updates(map[string]any{
		"status": model.ShopStatusPendingReview, "sms_receipt_id": 44, "paid_at": 999,
	}).Error; err != nil {
		t.Fatal(err)
	}
	got, changed, err := shops.AttachReceipt(order.Id, 1201, "sms-photo", 1201, 700)
	if err != nil || !changed || got.Status != model.ShopStatusPendingReview || got.ReceiptFileID != "sms-photo" {
		t.Fatalf("attach on SMS-pending order = %+v, changed=%v, err=%v", got, changed, err)
	}
	if got, changed, err := shops.AttachReceipt(order.Id, 1201, "sms-photo", 1201, 700); err != nil || changed {
		t.Fatalf("duplicate receipt resend = %+v, changed=%v, err=%v", got, changed, err)
	}
	got, changed, err = shops.AttachReceipt(order.Id, 1201, "updated-photo", 1201, 701)
	if err != nil || !changed || got.ReceiptFileID != "updated-photo" || got.ReceiptMessageID != 701 {
		t.Fatalf("updated receipt on pending order = %+v, changed=%v, err=%v", got, changed, err)
	}
	stored, err := shops.GetOrder(order.Id)
	if err != nil || stored.Status != model.ShopStatusPendingReview || stored.ReceiptFileID != "updated-photo" ||
		stored.ReceiptChatID != 1201 || stored.ReceiptMessageID != 701 {
		t.Fatalf("stored pending order = %+v, %v", stored, err)
	}
}

func TestAttachReceiptKeepsClosedOrderAndReturnsIt(t *testing.T) {
	setupBulkDB(t)
	plan := seedShopPlan(t, 50_000)
	shops := &ShopService{}
	order, err := shops.CreateOrder(ShopOrderRequest{
		BuyerTelegramID: 1202, BuyerFirstName: "Closed Buyer", PlanId: plan.Id,
		Type: model.ShopOrderTypePurchase, PaymentMethod: model.ShopPaymentCard,
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := database.GetDB().Model(&model.ShopOrder{}).Where("id = ?", order.Id).
		Update("status", model.ShopStatusCompleted).Error; err != nil {
		t.Fatal(err)
	}
	got, changed, err := shops.AttachReceipt(order.Id, 1202, "late-photo", 1202, 800)
	if !errors.Is(err, ErrShopOrderNotPending) || changed || got == nil || got.Id != order.Id ||
		got.Status != model.ShopStatusCompleted {
		t.Fatalf("attach on closed order = %+v, changed=%v, err=%v", got, changed, err)
	}
}

func TestLatestCardOrderForReceiptPrefersOpenThenRecentClosed(t *testing.T) {
	setupBulkDB(t)
	plan := seedShopPlan(t, 50_000)
	shops := &ShopService{}
	order, err := shops.CreateOrder(ShopOrderRequest{
		BuyerTelegramID: 1203, BuyerFirstName: "Lookup Buyer", PlanId: plan.Id,
		Type: model.ShopOrderTypePurchase, PaymentMethod: model.ShopPaymentCard,
	})
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().UnixMilli()
	found, err := shops.LatestCardOrderForReceipt(1203, now)
	if err != nil || found == nil || found.Id != order.Id {
		t.Fatalf("open order lookup = %+v, %v", found, err)
	}
	if err := database.GetDB().Model(&model.ShopOrder{}).Where("id = ?", order.Id).
		Updates(map[string]any{"status": model.ShopStatusCompleted, "paid_at": now}).Error; err != nil {
		t.Fatal(err)
	}
	found, err = shops.LatestCardOrderForReceipt(1203, now+time.Hour.Milliseconds())
	if err != nil || found == nil || found.Id != order.Id {
		t.Fatalf("recent closed order lookup = %+v, %v", found, err)
	}
	_, err = shops.LatestCardOrderForReceipt(1203, now+(73*time.Hour).Milliseconds())
	if !errors.Is(err, gorm.ErrRecordNotFound) {
		t.Fatalf("expired order lookup err = %v, want record not found", err)
	}
}
