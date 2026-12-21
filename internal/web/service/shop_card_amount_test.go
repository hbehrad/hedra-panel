package service

import (
	"testing"

	"github.com/mhsanaei/3x-ui/v3/internal/database"
	"github.com/mhsanaei/3x-ui/v3/internal/database/model"
)

func TestRandomCardPayableAmountStaysBelowBase(t *testing.T) {
	// 100,000 with a 46 Toman offset is the requested example: 99,954.
	if got := randomCardPayableAmount(100_000, nil, func(int64) int64 { return 45 }); got != 99_954 {
		t.Fatalf("example amount = %d, want 99954", got)
	}
	if got := randomCardPayableAmount(100_000, nil, func(int64) int64 { return 0 }); got != 99_999 {
		t.Fatalf("minimum offset amount = %d, want 99999", got)
	}
	if got := randomCardPayableAmount(100_000, nil, func(int64) int64 { return 998 }); got != 99_001 {
		t.Fatalf("maximum offset amount = %d, want 99001", got)
	}
	if got := randomCardPayableAmount(100_000, nil, func(int64) int64 { return 999 }); got != 99_000 {
		t.Fatalf("1000 Toman offset amount = %d, want 99000", got)
	}
	if got := randomCardPayableAmount(100_000, map[int64]bool{99_999: true, 99_000: true}, func(int64) int64 { return 0 }); got < 99_000 || got >= 100_000 {
		t.Fatalf("collision fallback exceeded the 1000 Toman cap: %d", got)
	}

	calls := 0
	used := map[int64]bool{99_954: true}
	got := randomCardPayableAmount(100_000, used, func(int64) int64 {
		calls++
		if calls == 1 {
			return 45 // collides with the existing pending order
		}
		return 46
	})
	if got != 99_953 {
		t.Fatalf("collision retry amount = %d, want 99953", got)
	}

	for _, base := range []int64{0, 1, 2, 10, 100, 1000, 100_000} {
		for _, draw := range []int64{0, 1, 49, 998} {
			amount := randomCardPayableAmount(base, nil, func(int64) int64 { return draw })
			if amount < 0 || amount > base {
				t.Fatalf("base %d draw %d produced %d", base, draw, amount)
			}
			if base > 1 && amount >= base {
				t.Fatalf("base %d draw %d was not strictly downward: %d", base, draw, amount)
			}
			if base > 1 && base-amount > 1000 {
				t.Fatalf("base %d draw %d discounted %d, more than 1000 Toman", base, draw, base-amount)
			}
		}
	}
}

func TestCardOrdersUseRandomDownwardAmountsWhileOtherRailsStayExact(t *testing.T) {
	setupBulkDB(t)
	plan := seedShopPlan(t, 100_000)
	shops := &ShopService{}

	first, err := shops.CreateOrder(ShopOrderRequest{
		BuyerTelegramID: 1101, BuyerFirstName: "Buyer1", PlanId: plan.Id,
		Type: model.ShopOrderTypePurchase, PaymentMethod: model.ShopPaymentCard,
	})
	if err != nil {
		t.Fatal(err)
	}
	second, err := shops.CreateOrder(ShopOrderRequest{
		BuyerTelegramID: 1102, BuyerFirstName: "Buyer2", PlanId: plan.Id,
		Type: model.ShopOrderTypePurchase, PaymentMethod: model.ShopPaymentCard,
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, order := range []*model.ShopOrder{first, second} {
		if order.AmountToman <= 0 || order.AmountToman >= 100_000 {
			t.Fatalf("card order amount = %d, want positive amount below 100000", order.AmountToman)
		}
		if order.BasePriceToman != 100_000 {
			t.Fatalf("card order base = %d, want 100000", order.BasePriceToman)
		}
	}
	if first.AmountToman == second.AmountToman {
		t.Fatalf("pending card orders share amount %d", first.AmountToman)
	}

	stars, err := shops.CreateOrder(ShopOrderRequest{
		BuyerTelegramID: 1103, BuyerFirstName: "Buyer3", PlanId: plan.Id,
		Type: model.ShopOrderTypePurchase, PaymentMethod: model.ShopPaymentStars,
	})
	if err != nil {
		t.Fatal(err)
	}
	if stars.AmountToman != 100_000 {
		t.Fatalf("stars order amount = %d, want exact 100000", stars.AmountToman)
	}
	gram, err := shops.CreateOrder(ShopOrderRequest{
		BuyerTelegramID: 1104, BuyerFirstName: "Buyer4", PlanId: plan.Id,
		Type: model.ShopOrderTypePurchase, PaymentMethod: model.ShopPaymentGram,
	})
	if err != nil {
		t.Fatal(err)
	}
	if gram.AmountToman != 100_000 {
		t.Fatalf("gram order amount = %d, want exact 100000", gram.AmountToman)
	}

	reseller := model.Reseller{Username: "card-reseller", Enable: true, TelegramID: 1105, DiscountPercent: 25}
	if err := database.GetDB().Create(&reseller).Error; err != nil {
		t.Fatal(err)
	}
	discounted, err := shops.CreateOrder(ShopOrderRequest{
		BuyerTelegramID: 1105, BuyerFirstName: "Reseller", PlanId: plan.Id,
		Type: model.ShopOrderTypePurchase, PaymentMethod: model.ShopPaymentCard,
	})
	if err != nil {
		t.Fatal(err)
	}
	if discounted.AmountToman <= 0 || discounted.AmountToman >= 75_000 {
		t.Fatalf("discounted card amount = %d, want positive amount below 75000", discounted.AmountToman)
	}

	topupOne, err := shops.CreateTopupOrder(1201, "buyer1", "Buyer1", 50_000)
	if err != nil {
		t.Fatal(err)
	}
	topupTwo, err := shops.CreateTopupOrder(1202, "buyer2", "Buyer2", 50_000)
	if err != nil {
		t.Fatal(err)
	}
	for _, order := range []*model.ShopOrder{topupOne, topupTwo} {
		if order.BasePriceToman != 50_000 || order.AmountToman <= 0 || order.AmountToman >= 50_000 {
			t.Fatalf("topup = base %d amount %d, want randomized below 50000", order.BasePriceToman, order.AmountToman)
		}
	}
	if topupOne.AmountToman == topupTwo.AmountToman {
		t.Fatalf("pending topup orders share amount %d", topupOne.AmountToman)
	}
}
