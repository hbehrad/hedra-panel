package service

import (
	"testing"
)

func TestWalletTopupCreditsExactlyOnceAfterReceiptApproval(t *testing.T) {
	setupBulkDB(t)
	shops := &ShopService{}
	order, err := shops.CreateTopupOrder(119712966, "buyer", "Buyer", 50000)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := shops.AttachReceipt(order.Id, order.BuyerTelegramID, "receipt-photo", order.BuyerTelegramID, 123); err != nil {
		t.Fatal(err)
	}
	result, err := shops.ApproveReceipt(order.Id)
	if err != nil || result == nil || !result.Delivered {
		t.Fatalf("top-up approval failed: %+v, %v", result, err)
	}
	user, err := shops.GetUser(order.BuyerTelegramID)
	if err != nil || user.BalanceToman != 50000 {
		t.Fatalf("wallet balance = %d, want 50000 (err=%v)", user.BalanceToman, err)
	}
	again, err := shops.ApproveReceipt(order.Id)
	if err != nil || again == nil || again.Delivered {
		t.Fatalf("repeated approval was not idempotent: %+v, %v", again, err)
	}
	user, _ = shops.GetUser(order.BuyerTelegramID)
	if user.BalanceToman != 50000 {
		t.Fatalf("second approval changed balance to %d", user.BalanceToman)
	}
}

func TestRejectedTopupDoesNotCreditWallet(t *testing.T) {
	setupBulkDB(t)
	shops := &ShopService{}
	if _, err := shops.CreateTopupOrder(42, "", "", 0); err == nil {
		t.Fatal("zero top-up was accepted")
	}
	order, err := shops.CreateTopupOrder(42, "", "", 25000)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := shops.AttachReceipt(order.Id, 42, "receipt", 42, 123); err != nil {
		t.Fatal(err)
	}
	if _, changed, err := shops.RejectReceipt(order.Id); err != nil || !changed {
		t.Fatalf("reject failed: changed=%v err=%v", changed, err)
	}
	user, _ := shops.GetUser(42)
	if user.BalanceToman != 0 {
		t.Fatalf("rejected top-up credited wallet: %d", user.BalanceToman)
	}
	result, err := shops.ApproveReceipt(order.Id)
	if err != nil || result == nil || result.Delivered {
		t.Fatalf("rejected receipt was approved: %+v, %v", result, err)
	}
}
