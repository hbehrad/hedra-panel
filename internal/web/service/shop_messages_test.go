package service

import (
	"testing"

	"github.com/mhsanaei/3x-ui/v3/internal/database/model"
)

func newTrackedOrder(t *testing.T, shops *ShopService, telegramID int64) *model.ShopOrder {
	t.Helper()
	order, err := shops.CreateTopupOrder(telegramID, "buyer", "Buyer", 10_000)
	if err != nil {
		t.Fatalf("create order: %v", err)
	}
	return order
}

func TestTrackOrderMessageUpsertsAndLists(t *testing.T) {
	setupBulkDB(t)
	shops := &ShopService{}
	order := newTrackedOrder(t, shops, 9101)

	if err := shops.TrackOrderMessage(order.Id, 31337, 700, "reminder"); err != nil {
		t.Fatalf("track reminder: %v", err)
	}
	if err := shops.TrackOrderMessage(order.Id, 31337, 701, "delete_confirm"); err != nil {
		t.Fatalf("track confirmation: %v", err)
	}
	// Editing a message in place keeps the same target, so tracking it again
	// must update the kind instead of creating a second row.
	if err := shops.TrackOrderMessage(order.Id, 31337, 700, "delete_confirm"); err != nil {
		t.Fatalf("retrack edited message: %v", err)
	}

	rows, err := shops.ListOrderMessages(order.Id)
	if err != nil {
		t.Fatalf("list tracked messages: %v", err)
	}
	if len(rows) != 2 {
		t.Fatalf("tracked rows = %+v, want 2", rows)
	}
	if rows[0].MessageId != 700 || rows[0].Kind != "delete_confirm" {
		t.Fatalf("edited target = %+v, want message 700 as delete_confirm", rows[0])
	}
	if rows[1].MessageId != 701 || rows[1].ChatId != 31337 {
		t.Fatalf("second target = %+v", rows[1])
	}

	if err := shops.UntrackOrderMessageTarget(order.Id, 31337, 701); err != nil {
		t.Fatalf("untrack target: %v", err)
	}
	rows, err = shops.ListOrderMessages(order.Id)
	if err != nil || len(rows) != 1 || rows[0].MessageId != 700 {
		t.Fatalf("rows after untrack = %+v, %v", rows, err)
	}

	// Invalid ids are harmless no-ops, so callers need no extra guards.
	if err := shops.TrackOrderMessage(0, 0, 0, "reminder"); err != nil {
		t.Fatalf("invalid track returned %v", err)
	}
	if err := shops.UntrackOrderMessage(0); err != nil {
		t.Fatalf("invalid untrack returned %v", err)
	}
}

func TestOrphanShopOrderMessagesOnlyListsDeletedOrders(t *testing.T) {
	setupBulkDB(t)
	shops := &ShopService{}
	deleted := newTrackedOrder(t, shops, 9102)
	kept := newTrackedOrder(t, shops, 9103)

	for _, target := range []struct {
		orderID int
		message int
	}{
		{deleted.Id, 800},
		{deleted.Id, 801},
		{kept.Id, 900},
	} {
		if err := shops.TrackOrderMessage(target.orderID, 31337, target.message, "reminder"); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := shops.DeleteOrder(deleted.Id); err != nil {
		t.Fatalf("delete order: %v", err)
	}

	// The rows stay after the order is gone so Telegram cleanup can retry.
	rows, err := shops.ListOrderMessages(deleted.Id)
	if err != nil || len(rows) != 2 {
		t.Fatalf("deleted order messages = %+v, %v; want 2 pending cleanup rows", rows, err)
	}

	orphans, err := shops.OrphanShopOrderMessages(50)
	if err != nil {
		t.Fatalf("list orphans: %v", err)
	}
	if len(orphans) != 2 {
		t.Fatalf("orphans = %+v, want only the deleted order's messages", orphans)
	}
	for _, row := range orphans {
		if row.OrderId != deleted.Id {
			t.Fatalf("kept order's message was listed as orphan: %+v", row)
		}
	}
}
