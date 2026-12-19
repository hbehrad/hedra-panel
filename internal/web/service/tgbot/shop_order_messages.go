package tgbot

import (
	"context"
	"strings"
	"time"

	"github.com/mhsanaei/3x-ui/v3/internal/logger"
	"github.com/mhsanaei/3x-ui/v3/internal/web/service"
	"github.com/mymmrac/telego"
	tu "github.com/mymmrac/telego/telegoutil"
)

type orderMessageTarget struct {
	chatID    int64
	messageID int
	recordID  int
}

// trackOrderMessage records a Telegram message the bot sent for an order so a
// later delete/decision can remove all copies, including messages the tapped
// callback no longer carries.
func (t *Tgbot) trackOrderMessage(orderID int, chatID int64, messageID int, kind string) {
	if orderID <= 0 || chatID == 0 || messageID <= 0 {
		return
	}
	if err := (&service.ShopService{}).TrackOrderMessage(orderID, chatID, messageID, kind); err != nil {
		logger.Warningf("Failed to track shop order %d Telegram message chat=%d message=%d: %v",
			orderID, chatID, messageID, err)
	}
}

// sendOrderMessageToAdmins sends one order notification to every administrator
// chat and records each delivered message id.
func (t *Tgbot) sendOrderMessageToAdmins(orderID int, kind, msg string, replyMarkup ...telego.ReplyMarkup) {
	for _, adminID := range adminSnapshot() {
		id := t.SendMsgToTgbot(adminID, msg, replyMarkup...)
		if id > 0 {
			t.trackOrderMessage(orderID, adminID, id, kind)
		}
	}
}

// sendOrderMessageToChat sends one order message to a single chat and records
// its id.
func (t *Tgbot) sendOrderMessageToChat(orderID int, chatID int64, kind, msg string, replyMarkup ...telego.ReplyMarkup) int {
	id := t.SendMsgToTgbot(chatID, msg, replyMarkup...)
	if id > 0 {
		t.trackOrderMessage(orderID, chatID, id, kind)
	}
	return id
}

func telegramMessageGone(err error) bool {
	if err == nil {
		return true
	}
	text := strings.ToLower(err.Error())
	return strings.Contains(text, "message to delete not found") ||
		strings.Contains(text, "message to edit not found") ||
		strings.Contains(text, "message not found")
}

// cleanupOrderMessageTarget deletes one order message. Telegram limits
// deleteMessage to 48 hours, so past that window (or when a proxy/API refuses
// the delete) the content is hidden and the keyboard is cleared. It reports
// whether the target no longer needs another attempt.
func (t *Tgbot) cleanupOrderMessageTarget(chatID int64, messageID int) bool {
	if chatID == 0 || messageID <= 0 {
		return true
	}
	bot := liveBot()
	if bot == nil {
		return false
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	err := bot.DeleteMessage(ctx, &telego.DeleteMessageParams{ChatID: tu.ID(chatID), MessageID: messageID})
	cancel()
	if err == nil {
		return true
	}
	if telegramMessageGone(err) {
		logger.Debugf("Telegram order message chat=%d message=%d is already gone", chatID, messageID)
		return true
	}
	logger.Warningf("Failed to delete Telegram order message chat=%d message=%d: %v", chatID, messageID, err)
	if t.hideMessageContent(chatID, messageID) {
		logger.Infof("Hid Telegram order message chat=%d message=%d after delete failure", chatID, messageID)
		return true
	}
	if t.clearMessageKeyboard(chatID, messageID) {
		logger.Warningf("Cleared keyboard of Telegram order message chat=%d message=%d after delete/hide failure", chatID, messageID)
		return true
	}
	logger.Warningf("Could not remove or hide Telegram order message chat=%d message=%d; will retry", chatID, messageID)
	return false
}

// removeShopOrderMessages removes every tracked message for an order plus the
// callback message that carried the tapped button. It works even when Telegram
// omits query.Message, because the message was recorded when it was sent.
func (t *Tgbot) removeShopOrderMessages(orderID int, query *telego.CallbackQuery) {
	if liveBot() == nil {
		return
	}
	shops := &service.ShopService{}
	targets := make([]orderMessageTarget, 0, 4)
	seen := make(map[orderMessageTarget]bool)
	add := func(chatID int64, messageID int, recordID int) {
		if chatID == 0 || messageID <= 0 {
			return
		}
		key := orderMessageTarget{chatID: chatID, messageID: messageID}
		if seen[key] {
			return
		}
		seen[key] = true
		targets = append(targets, orderMessageTarget{chatID: chatID, messageID: messageID, recordID: recordID})
	}

	if orderID > 0 {
		rows, err := shops.ListOrderMessages(orderID)
		if err != nil {
			logger.Warningf("Failed to list Telegram messages for shop order %d: %v", orderID, err)
		}
		for _, row := range rows {
			add(row.ChatId, row.MessageId, row.Id)
		}
	}
	tapped := false
	if query != nil && query.Message != nil {
		chatID := query.Message.GetChat().ID
		messageID := query.Message.GetMessageID()
		if chatID != 0 && messageID > 0 {
			add(chatID, messageID, 0)
			tapped = true
		}
	}

	for _, target := range targets {
		if !t.cleanupOrderMessageTarget(target.chatID, target.messageID) {
			continue
		}
		if target.recordID > 0 {
			if err := shops.UntrackOrderMessage(target.recordID); err != nil {
				logger.Warningf("Failed to untrack shop order message %d: %v", target.recordID, err)
			}
			continue
		}
		if orderID > 0 {
			if err := shops.UntrackOrderMessageTarget(orderID, target.chatID, target.messageID); err != nil {
				logger.Warningf("Failed to untrack shop order %d message target: %v", orderID, err)
			}
		}
	}

	if query != nil && query.Message == nil {
		if query.InlineMessageID != "" {
			t.clearShopReviewMarkup(query)
		} else if orderID > 0 && !tapped && len(targets) == 0 {
			logger.Warningf("Cannot identify Telegram message for order %d from callback %s (message omitted)", orderID, query.ID)
		}
	}
}

// CleanupShopOrderMessages removes every admin Telegram message tied to an
// order. It is safe to call after the order row has already been deleted; the
// tracked rows stay until Telegram accepts the removal/hide so the reminder job
// can retry later.
func CleanupShopOrderMessages(orderID int) {
	if orderID <= 0 || liveBot() == nil {
		return
	}
	tb := &Tgbot{}
	tb.removeShopOrderMessages(orderID, nil)
}

// CleanupOrphanShopOrderMessages retries cleanup for tracked messages whose
// order no longer exists (crash between the DB delete and Telegram deletion,
// panel delete while the bot was offline, etc.).
func CleanupOrphanShopOrderMessages(limit int) {
	if liveBot() == nil {
		return
	}
	shops := &service.ShopService{}
	rows, err := shops.OrphanShopOrderMessages(limit)
	if err != nil {
		logger.Warning("Failed to list orphan shop order messages:", err)
		return
	}
	tb := &Tgbot{}
	for _, row := range rows {
		if !tb.cleanupOrderMessageTarget(row.ChatId, row.MessageId) {
			continue
		}
		if err := shops.UntrackOrderMessage(row.Id); err != nil {
			logger.Warningf("Failed to untrack orphan shop order message %d: %v", row.Id, err)
		}
	}
}
