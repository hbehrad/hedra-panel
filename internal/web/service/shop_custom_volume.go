package service

import (
	"errors"
	"fmt"
	"time"

	"github.com/mhsanaei/3x-ui/v3/internal/database/model"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// CustomVolumeQuote returns the exact amount a buyer would pay for an active
// old client's volume-only renewal, including a direct reseller discount.
func (s *ShopService) CustomVolumeQuote(buyerTelegramID, clientID int64, gigabytes int) (int64, int64, int, error) {
	if buyerTelegramID <= 0 || clientID <= 0 || gigabytes <= 0 || gigabytes > 1024 {
		return 0, 0, 0, errors.New("volume must be between 1 and 1024 GB")
	}
	clients := &ClientService{}
	record, err := clients.GetRecordByID(int(clientID))
	if err != nil {
		return 0, 0, 0, err
	}
	if s.buyerIDForRecord(record) != buyerTelegramID {
		return 0, 0, 0, ErrShopNotOwner
	}
	addBytes := int64(gigabytes) * 1024 * 1024 * 1024
	if _, err := s.renewalCalculation(record, time.Now().UnixMilli(), addBytes, 0); err != nil {
		return 0, 0, 0, err
	}
	config, err := s.GetConfig()
	if err != nil {
		return 0, 0, 0, err
	}
	if gigabytes < config.MinCustomGB {
		return 0, 0, 0, fmt.Errorf("minimum custom volume is %d GB", config.MinCustomGB)
	}
	basePrice := int64(gigabytes) * config.PerGBPriceToman
	amount := basePrice
	discount := 0
	resellers := make([]model.Reseller, 0, 1)
	if !s.isBale() {
		if err := s.db().Where("telegram_id = ? AND enable = ?", buyerTelegramID, true).Order("id asc").Limit(2).Find(&resellers).Error; err != nil {
			return 0, 0, 0, err
		}
	}
	if len(resellers) == 1 {
		amount, err = ShopPrice(basePrice, resellers[0].DiscountPercent)
		if err != nil {
			return 0, 0, 0, err
		}
		discount = resellers[0].DiscountPercent
	}
	return basePrice, amount, discount, nil
}

// CreateCustomVolumeOrder prices a volume-only renewal for an old client. The
// expiry stays unchanged; active limited clients keep their current usage.
func (s *ShopService) CreateCustomVolumeOrder(buyerTelegramID int64, username, firstName string, clientID, gigabytes int, paymentMethod string) (*model.ShopOrder, error) {
	if buyerTelegramID <= 0 || clientID <= 0 || gigabytes <= 0 || gigabytes > 1024 {
		return nil, errors.New("volume must be between 1 and 1024 GB")
	}
	if !validShopPaymentMethod(paymentMethod) {
		return nil, errors.New("payment method is not supported")
	}
	if s.isBale() && paymentMethod == model.ShopPaymentStars {
		return nil, errors.New("telegram stars are not available on bale")
	}
	if !s.isBale() && paymentMethod == model.ShopPaymentBaleWallet {
		return nil, errors.New("bale wallet is not available on telegram")
	}
	clients := &ClientService{}
	record, err := clients.GetRecordByID(clientID)
	if err != nil {
		return nil, err
	}
	if s.buyerIDForRecord(record) != buyerTelegramID {
		return nil, ErrShopNotOwner
	}
	addBytes := int64(gigabytes) * 1024 * 1024 * 1024
	if _, err := s.renewalCalculation(record, time.Now().UnixMilli(), addBytes, 0); err != nil {
		return nil, err
	}
	config, err := s.GetConfig()
	if err != nil {
		return nil, err
	}
	if gigabytes < config.MinCustomGB {
		return nil, fmt.Errorf("minimum custom volume is %d GB", config.MinCustomGB)
	}
	basePrice := int64(gigabytes) * config.PerGBPriceToman
	amount := basePrice
	discount := 0
	resellerID := 0
	resellers := make([]model.Reseller, 0, 1)
	if !s.isBale() {
		if err := s.db().Where("telegram_id = ? AND enable = ?", buyerTelegramID, true).Order("id asc").Limit(2).Find(&resellers).Error; err != nil {
			return nil, err
		}
	}
	if len(resellers) == 1 {
		amount, err = ShopPrice(basePrice, resellers[0].DiscountPercent)
		if err != nil {
			return nil, err
		}
		discount = resellers[0].DiscountPercent
		resellerID = resellers[0].Id
	}
	now := time.Now().UnixMilli()
	status := model.ShopStatusAwaitingReceipt
	if paymentMethod == model.ShopPaymentWallet {
		status = model.ShopStatusProcessing
	} else if externalShopPayment(paymentMethod) {
		status = model.ShopStatusAwaitingPayment
	}
	order := &model.ShopOrder{
		Platform:        s.platform(),
		BuyerTelegramID: buyerTelegramID,
		BuyerUsername:   username,
		BuyerFirstName:  firstName,
		PlanName:        fmt.Sprintf("Custom volume %d GB", gigabytes),
		TrafficBytes:    addBytes,
		DurationDays:    0,
		GroupId:         0,
		ClientGroup:     record.Group,
		BasePriceToman:  basePrice,
		DiscountPercent: discount,
		AmountToman:     amount,
		ResellerId:      resellerID,
		Type:            model.ShopOrderTypeRenew,
		PaymentMethod:   paymentMethod,
		ClientId:        record.Id,
		ClientEmail:     record.Email,
		Status:          status,
	}
	if paymentMethod == model.ShopPaymentWallet {
		order.PaidAt = now
	}
	err = s.db().Transaction(func(tx *gorm.DB) error {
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
			cardAmount, err := chooseCardPayableAmount(tx, amount)
			if err != nil {
				return err
			}
			order.AmountToman = cardAmount
		}
		if paymentMethod == model.ShopPaymentWallet && amount > 0 {
			res := tx.Model(&model.ShopUser{}).
				Where("id = ? AND balance_toman >= ?", user.Id, amount).
				Updates(map[string]any{
					"balance_toman": gorm.Expr("balance_toman - ?", amount),
					"updated_at":    now,
				})
			if res.Error != nil {
				return res.Error
			}
			if res.RowsAffected != 1 {
				return ErrShopInsufficientBalance
			}
		}
		return tx.Create(order).Error
	})
	if err != nil {
		return nil, err
	}
	return order, nil
}
