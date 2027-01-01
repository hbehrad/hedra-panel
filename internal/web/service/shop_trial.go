package service

import (
	"errors"
	"strings"
	"time"

	"github.com/mhsanaei/3x-ui/v3/internal/database/model"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

var ErrShopTrialAlreadyClaimed = errors.New("this Telegram account has already received its lifetime free trial")

// CreateTrialOrder creates a zero-price order and its unique lifetime claim in
// one transaction. A unique Telegram ID constraint closes races between two
// simultaneous taps, even if the plan is later edited or deleted.
func (s *ShopService) CreateTrialOrder(buyerTelegramID int64, username, firstName string, planID int) (*model.ShopOrder, error) {
	if buyerTelegramID <= 0 {
		return nil, errors.New("a positive buyer Telegram ID is required")
	}
	var plan model.ShopPlan
	if err := s.db().Where("id = ? AND platform = ? AND enable = ? AND is_trial = ?", planID, s.platform(), true, true).First(&plan).Error; err != nil {
		return nil, err
	}
	if err := ValidateShopPlan(&plan); err != nil {
		return nil, err
	}
	now := time.Now().UnixMilli()
	order := &model.ShopOrder{
		Platform:        s.platform(),
		BuyerTelegramID: buyerTelegramID,
		BuyerUsername:   username,
		BuyerFirstName:  firstName,
		PlanId:          plan.Id,
		PlanName:        plan.Name,
		PlanDescription: plan.Description,
		TrafficBytes:    plan.TrafficBytes,
		DurationDays:    plan.DurationDays,
		GroupId:         plan.GroupId,
		ClientGroup:     plan.ClientGroup,
		LimitIP:         plan.LimitIP,
		LimitHwid:       plan.LimitHwid,
		SortOrder:       plan.SortOrder,
		PremiumEmoji:    plan.PremiumEmoji,
		BasePriceToman:  0,
		AmountToman:     0,
		Type:            model.ShopOrderTypeTrial,
		PaymentMethod:   model.ShopPaymentWallet,
		Status:          model.ShopStatusProcessing,
		PaidAt:          now,
	}
	err := s.db().Transaction(func(tx *gorm.DB) error {
		var existing model.ShopTrialClaim
		if err := tx.Where("platform = ? AND telegram_id = ?", s.platform(), buyerTelegramID).First(&existing).Error; err == nil {
			return ErrShopTrialAlreadyClaimed
		} else if !errors.Is(err, gorm.ErrRecordNotFound) {
			return err
		}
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
		if err := tx.Create(order).Error; err != nil {
			return err
		}
		claim := model.ShopTrialClaim{Platform: s.platform(), TelegramID: buyerTelegramID, OrderId: order.Id, CreatedAt: now}
		if err := tx.Create(&claim).Error; err != nil {
			return ErrShopTrialAlreadyClaimed
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return order, nil
}

// ReleaseTrialClaim permits a retry only when delivery failed. A completed
// trial keeps its lifetime marker forever.
func (s *ShopService) ReleaseTrialClaim(orderID int) error {
	var order model.ShopOrder
	if err := s.db().First(&order, orderID).Error; err != nil {
		return err
	}
	if order.Type != model.ShopOrderTypeTrial || order.Status != model.ShopStatusFailed {
		return nil
	}
	return s.db().Where("platform = ? AND telegram_id = ? AND order_id = ?", model.NormalizeShopPlatform(order.Platform), order.BuyerTelegramID, order.Id).Delete(&model.ShopTrialClaim{}).Error
}

func (s *ShopService) recordTrialClaim(order *model.ShopOrder) error {
	if order == nil || order.Type != model.ShopOrderTypeTrial {
		return nil
	}
	return s.db().Model(&model.ShopTrialClaim{}).
		Where("platform = ? AND telegram_id = ? AND order_id = ?", model.NormalizeShopPlatform(order.Platform), order.BuyerTelegramID, order.Id).
		Updates(map[string]any{"client_id": order.ClientId, "client_email": strings.TrimSpace(order.ClientEmail)}).Error
}
