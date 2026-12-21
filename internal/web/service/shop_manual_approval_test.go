package service

import (
	"testing"

	"github.com/mhsanaei/3x-ui/v3/internal/database/model"
)

func TestApproveOrderManuallyDeliversAwaitingReceiptOrder(t *testing.T) {
	setupBulkDB(t)
	shops := &ShopService{}
	order, err := shops.CreateTopupOrder(950, "buyer", "Buyer", 60_000)
	if err != nil {
		t.Fatal(err)
	}
	if order.Status != model.ShopStatusAwaitingReceipt || order.PaidAt != 0 {
		t.Fatalf("new card order = %+v", order)
	}
	if order.BasePriceToman != 60_000 || order.AmountToman <= 0 || order.AmountToman >= 60_000 {
		t.Fatalf("topup = base %d amount %d, want randomized below 60000", order.BasePriceToman, order.AmountToman)
	}
	result, err := shops.ApproveOrderManually(order.Id)
	if err != nil || result == nil || !result.Delivered || result.Order.Status != model.ShopStatusCompleted {
		t.Fatalf("manual approve = %+v, %v", result, err)
	}
	user, err := shops.GetUser(950)
	if err != nil || user.BalanceToman != order.AmountToman {
		t.Fatalf("buyer wallet = %+v, want paid amount %d, err %v", user, order.AmountToman, err)
	}
	again, err := shops.ApproveOrderManually(order.Id)
	if err != nil || again == nil || again.Delivered {
		t.Fatalf("repeated manual approve = %+v, %v", again, err)
	}
	user, err = shops.GetUser(950)
	if err != nil || user.BalanceToman != order.AmountToman {
		t.Fatalf("repeated manual approval credited twice: %+v, %v", user, err)
	}
}

func TestApproveOrderManuallyOnlyAcceptsUnpaidCardOrders(t *testing.T) {
	setupBulkDB(t)
	shops := &ShopService{}
	order, err := shops.CreateTopupOrder(951, "buyer", "Buyer", 40_000)
	if err != nil {
		t.Fatal(err)
	}
	if result, _, err := shops.RejectReceipt(order.Id); err != nil || result.Status != model.ShopStatusRejected {
		t.Fatalf("reject = %+v, %v", result, err)
	}
	result, err := shops.ApproveOrderManually(order.Id)
	if err != nil || result == nil || result.Delivered || result.Order.Status != model.ShopStatusRejected {
		t.Fatalf("manual approve of rejected order = %+v, %v", result, err)
	}
	user, err := shops.GetUser(951)
	if err != nil || user.BalanceToman != 0 {
		t.Fatalf("rejected order was delivered manually: %+v, %v", user, err)
	}
}
