package service

import (
	"math/rand/v2"

	"github.com/mhsanaei/3x-ui/v3/internal/database/model"
	"gorm.io/gorm"
)

// Card-to-card orders use a small random discount below the quoted price so
// every pending payment has a distinctive Toman amount. The exact amount is
// stored on the order and used by the bank-SMS matcher, so a deposit can be
// identified without guessing between same-priced orders.
const (
	shopCardMaxOffsetToman = int64(1000)
	shopCardMinOffsetToman = int64(1)
	shopCardRandomTries    = 64
)

// randomCardPayableAmount returns a positive amount strictly below base (when
// base > 1), avoiding any amount already used by another pending card order.
// nextInt64 must return a value in [0, n). Tests pass a deterministic source;
// production uses math/rand/v2.
func randomCardPayableAmount(base int64, used map[int64]bool, nextInt64 func(int64) int64) int64 {
	if base <= 1 {
		return base
	}
	maxOffset := base / 20 // keep the discount at or below 5%
	if maxOffset > shopCardMaxOffsetToman {
		maxOffset = shopCardMaxOffsetToman
	}
	if maxOffset < shopCardMinOffsetToman {
		maxOffset = shopCardMinOffsetToman
	}
	if maxOffset >= base {
		maxOffset = base - 1
	}
	for range shopCardRandomTries {
		offset := nextInt64(maxOffset) + 1
		if offset < shopCardMinOffsetToman || offset > maxOffset {
			continue
		}
		candidate := base - offset
		if candidate > 0 && !used[candidate] {
			return candidate
		}
	}
	// Every random draw collided (or the source misbehaved); scan downward
	// deterministically but never exceed the capped discount, so a collision
	// can never turn into a larger discount than the owner allowed.
	for offset := int64(1); offset <= maxOffset; offset++ {
		candidate := base - offset
		if candidate > 0 && !used[candidate] {
			return candidate
		}
	}
	return base - maxOffset
}

// chooseCardPayableAmount generates a downward-adjusted amount and checks it
// against all pending card orders in the same transaction as order creation.
func chooseCardPayableAmount(tx *gorm.DB, base int64) (int64, error) {
	if base <= 1 {
		return base, nil
	}
	amounts := make([]int64, 0)
	if err := tx.Model(&model.ShopOrder{}).
		Where("payment_method = ? AND paid_at = 0 AND status IN ?", model.ShopPaymentCard,
			[]string{model.ShopStatusAwaitingReceipt, model.ShopStatusPendingReview}).
		Pluck("amount_toman", &amounts).Error; err != nil {
		return 0, err
	}
	used := make(map[int64]bool, len(amounts))
	for _, amount := range amounts {
		used[amount] = true
	}
	return randomCardPayableAmount(base, used, rand.Int64N), nil
}
