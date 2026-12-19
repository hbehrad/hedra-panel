package service

import (
	"errors"
	"testing"

	"github.com/mhsanaei/3x-ui/v3/internal/database"
	"github.com/mhsanaei/3x-ui/v3/internal/database/model"
	"gorm.io/gorm"
)

func TestDeleteOrderRemovesAwaitingOrderAndClosesPendingSMSReceipt(t *testing.T) {
	setupBulkDB(t)
	shops := &ShopService{}
	order, err := shops.CreateTopupOrder(921, "buyer", "Buyer", 75_000)
	if err != nil {
		t.Fatal(err)
	}
	receipt := model.ShopSMSReceipt{
		Hash: "delete-order-receipt-1", Status: model.ShopSMSStatusPendingAdmin,
		OrderId: order.Id, AmountToman: order.AmountToman,
	}
	if err := database.GetDB().Create(&receipt).Error; err != nil {
		t.Fatal(err)
	}

	deleted, err := shops.DeleteOrder(order.Id)
	if err != nil {
		t.Fatal(err)
	}
	if deleted.Id != order.Id || deleted.Status != model.ShopStatusAwaitingReceipt {
		t.Fatalf("deleted snapshot = %+v", deleted)
	}
	if _, err := shops.GetOrder(order.Id); !errors.Is(err, gorm.ErrRecordNotFound) {
		t.Fatalf("deleted order still exists: %v", err)
	}
	var stored model.ShopSMSReceipt
	if err := database.GetDB().First(&stored, receipt.Id).Error; err != nil {
		t.Fatal(err)
	}
	if stored.Status != model.ShopSMSStatusRejected {
		t.Fatalf("pending SMS receipt status = %q, want rejected", stored.Status)
	}
	if _, err := shops.DeleteOrder(order.Id); !errors.Is(err, gorm.ErrRecordNotFound) {
		t.Fatalf("second delete error = %v", err)
	}
}

func TestDeleteOrderRefusesInFlightOrders(t *testing.T) {
	setupBulkDB(t)
	shops := &ShopService{}
	for i, status := range []string{model.ShopStatusProcessing, model.ShopStatusFulfilling, "delivering"} {
		order, err := shops.CreateTopupOrder(int64(930+i), "buyer", "Buyer", int64(50_000+i))
		if err != nil {
			t.Fatal(err)
		}
		if err := database.GetDB().Model(&model.ShopOrder{}).Where("id = ?", order.Id).
			UpdateColumn("status", status).Error; err != nil {
			t.Fatal(err)
		}
		if _, err := shops.DeleteOrder(order.Id); !errors.Is(err, ErrShopOrderInFlight) {
			t.Fatalf("delete %s order error = %v", status, err)
		}
		if _, err := shops.GetOrder(order.Id); err != nil {
			t.Fatalf("%s order was removed: %v", status, err)
		}
	}
}

func TestDeleteOrderAllowsCompletedOrder(t *testing.T) {
	setupBulkDB(t)
	shops := &ShopService{}
	order, err := shops.CreateTopupOrder(940, "buyer", "Buyer", 25_000)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := shops.AttachReceipt(order.Id, 940, "receipt", 940, 1); err != nil {
		t.Fatal(err)
	}
	if result, err := shops.ApproveReceipt(order.Id); err != nil || !result.Delivered {
		t.Fatalf("approve = %+v, %v", result, err)
	}
	deleted, err := shops.DeleteOrder(order.Id)
	if err != nil || deleted.Status != model.ShopStatusCompleted {
		t.Fatalf("delete completed = %+v, %v", deleted, err)
	}
}
