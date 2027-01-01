package service

import (
	"errors"
	"math"
	"time"

	"github.com/mhsanaei/3x-ui/v3/internal/database/model"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

const maxShopTopupToman = int64(1_000_000_000)

// CreateTopupOrder starts a card-to-card wallet recharge. No plan or client is
// involved: approving its receipt credits the wallet exactly once.
func (s *ShopService) CreateTopupOrder(buyerTelegramID int64, username, firstName string, amountToman int64) (*model.ShopOrder, error) {
	return s.CreateTopupOrderWithMethod(buyerTelegramID, username, firstName, amountToman, model.ShopPaymentCard)
}

// CreateTopupOrderWithMethod starts a wallet recharge using any enabled rail.
// External rails stay unpaid until their provider confirms the charge.
func (s *ShopService) CreateTopupOrderWithMethod(buyerTelegramID int64, username, firstName string, amountToman int64, paymentMethod string) (*model.ShopOrder, error) {
	if buyerTelegramID <= 0 {
		return nil, errors.New("a positive buyer Telegram ID is required")
	}
	if amountToman <= 0 || amountToman > maxShopTopupToman {
		return nil, errors.New("top-up amount must be between 1 and 1000000000 Toman")
	}
	if !validShopPaymentMethod(paymentMethod) || paymentMethod == model.ShopPaymentWallet {
		return nil, errors.New("top-up payment method must be card, stars, gram or bale wallet")
	}
	if s.isBale() && paymentMethod == model.ShopPaymentStars {
		return nil, errors.New("telegram stars are not available on bale")
	}
	if !s.isBale() && paymentMethod == model.ShopPaymentBaleWallet {
		return nil, errors.New("bale wallet is not available on telegram")
	}
	now := time.Now().UnixMilli()
	order := &model.ShopOrder{
		Platform:        s.platform(),
		BuyerTelegramID: buyerTelegramID,
		BuyerUsername:   username,
		BuyerFirstName:  firstName,
		PlanName:        "Wallet top-up",
		BasePriceToman:  amountToman,
		AmountToman:     amountToman,
		Type:            model.ShopOrderTypeTopup,
		PaymentMethod:   paymentMethod,
		Status:          model.ShopStatusAwaitingReceipt,
	}
	if externalShopPayment(paymentMethod) {
		order.Status = model.ShopStatusAwaitingPayment
	}
	err := s.db().Transaction(func(tx *gorm.DB) error {
		user := model.ShopUser{Platform: s.platform(), TelegramID: buyerTelegramID, Username: username, FirstName: firstName}
		if err := tx.Clauses(clause.OnConflict{
			Columns: []clause.Column{{Name: "platform"}, {Name: "telegram_id"}},
			DoUpdates: clause.Assignments(map[string]any{
				"username": username, "first_name": firstName, "updated_at": now,
			}),
		}).Create(&user).Error; err != nil {
			return err
		}
		if err := tx.Where("platform = ? AND telegram_id = ?", s.platform(), buyerTelegramID).First(&user).Error; err != nil {
			return err
		}
		order.ShopUserId = user.Id
		if paymentMethod == model.ShopPaymentCard {
			if _, err := deleteAwaitingCardDuplicates(tx, order, 0); err != nil {
				return err
			}
			cardAmount, err := chooseCardPayableAmount(tx, amountToman)
			if err != nil {
				return err
			}
			order.AmountToman = cardAmount
		}
		return tx.Create(order).Error
	})
	if err != nil {
		return nil, err
	}
	return order, nil
}

// fulfillShopWalletTopup credits the amount once after the receipt claim was
// already won. Approving the same receipt again cannot add money twice.
func (s *ShopService) fulfillShopWalletTopup(order *model.ShopOrder) (bool, error) {
	if order.Type != model.ShopOrderTypeTopup || order.AmountToman <= 0 {
		return false, errors.New("invalid wallet top-up snapshot")
	}
	return false, s.db().Transaction(func(tx *gorm.DB) error {
		res := tx.Model(&model.ShopUser{}).
			Where("id = ? AND balance_toman >= 0 AND balance_toman <= ?", order.ShopUserId, math.MaxInt64-order.AmountToman).
			Updates(map[string]any{
				"balance_toman": gorm.Expr("balance_toman + ?", order.AmountToman),
				"updated_at":    time.Now().UnixMilli(),
			})
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected != 1 {
			return errors.New("failed to credit wallet")
		}
		return nil
	})
}
