package service

import (
	"time"

	"github.com/mhsanaei/3x-ui/v3/internal/database/model"
	"gorm.io/gorm/clause"
)

// TrackOrderMessage records one administrator-chat message tied to an order.
// Upserts keep an edited reminder/confirmation as the same target.
func (s *ShopService) TrackOrderMessage(orderID int, chatID int64, messageID int, kind string) error {
	if orderID <= 0 || chatID == 0 || messageID <= 0 {
		return nil
	}
	row := model.ShopOrderMessage{
		Platform:  s.platform(),
		OrderId:   orderID,
		ChatId:    chatID,
		MessageId: messageID,
		Kind:      kind,
	}
	return s.db().Clauses(clause.OnConflict{
		Columns: []clause.Column{
			{Name: "order_id"},
			{Name: "chat_id"},
			{Name: "message_id"},
		},
		DoUpdates: clause.Assignments(map[string]any{
			"platform":   s.platform(),
			"kind":       kind,
			"updated_at": time.Now().UnixMilli(),
		}),
	}).Create(&row).Error
}

// ListOrderMessages returns every tracked Telegram message for an order.
func (s *ShopService) ListOrderMessages(orderID int) ([]model.ShopOrderMessage, error) {
	rows := make([]model.ShopOrderMessage, 0, 4)
	if orderID <= 0 {
		return rows, nil
	}
	err := s.db().Where("order_id = ?", orderID).Order("id asc").Find(&rows).Error
	return rows, err
}

// UntrackOrderMessage drops one message record after Telegram accepted its
// removal (or hid its content).
func (s *ShopService) UntrackOrderMessage(id int) error {
	if id <= 0 {
		return nil
	}
	return s.db().Delete(&model.ShopOrderMessage{}, id).Error
}

// UntrackOrderMessageTarget drops the record for one chat/message target.
func (s *ShopService) UntrackOrderMessageTarget(orderID int, chatID int64, messageID int) error {
	if orderID <= 0 || chatID == 0 || messageID <= 0 {
		return nil
	}
	return s.db().
		Where("order_id = ? AND chat_id = ? AND message_id = ?", orderID, chatID, messageID).
		Delete(&model.ShopOrderMessage{}).Error
}

// OrphanShopOrderMessages lists tracked order messages of THIS platform whose
// order no longer exists, so the reminder job can retry cleanup after a crash
// or downtime. Each bot only ever retries its own platform's messages.
func (s *ShopService) OrphanShopOrderMessages(limit int) ([]model.ShopOrderMessage, error) {
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	rows := make([]model.ShopOrderMessage, 0, limit)
	err := s.db().Model(&model.ShopOrderMessage{}).
		Where("platform = ?", s.platform()).
		Where("NOT EXISTS (SELECT 1 FROM shop_orders WHERE shop_orders.id = shop_order_messages.order_id)").
		Order("id asc").Limit(limit).Find(&rows).Error
	return rows, err
}
