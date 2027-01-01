// Package shopnotify routes shop commerce notifications to the bot that owns
// the order's platform. Telegram and Bale orders live in the same tables but
// are served by different bots with different admin chats, so every caller
// that used to call tgbot.Notify* directly goes through here instead.
package shopnotify

import (
	"github.com/mhsanaei/3x-ui/v3/internal/database/model"
	"github.com/mhsanaei/3x-ui/v3/internal/web/service"
	"github.com/mhsanaei/3x-ui/v3/internal/web/service/balebot"
	"github.com/mhsanaei/3x-ui/v3/internal/web/service/tgbot"
)

// isBale reports whether an order belongs to the Bale shop. Legacy rows with an
// empty platform are Telegram.
func isBale(order *model.ShopOrder) bool {
	return order != nil && model.NormalizeShopPlatform(order.Platform) == model.ShopPlatformBale
}

// NotifyBankSMS reports a forwarded bank SMS to the admins of the platform that
// owns the matched order. When no order matched, the candidates decide: an
// all-Bale list goes to Bale, an all-Telegram list to Telegram, and a mixed list
// (bank SMS matching stays cross-platform on purpose) to both bots.
func NotifyBankSMS(result *service.SMSDepositResult) {
	if result == nil {
		return
	}
	if result.Order != nil {
		if isBale(result.Order) {
			balebot.NotifyBankSMS(result)
			return
		}
		tgbot.NotifyBankSMS(result)
		return
	}
	hasBale, hasTelegram := false, false
	for i := range result.Candidates {
		if isBale(&result.Candidates[i]) {
			hasBale = true
		} else {
			hasTelegram = true
		}
	}
	switch {
	case hasBale && hasTelegram:
		balebot.NotifyBankSMS(result)
		tgbot.NotifyBankSMS(result)
	case hasBale:
		balebot.NotifyBankSMS(result)
	default:
		tgbot.NotifyBankSMS(result)
	}
}

// NotifyShopOrderApproved announces a delivered order on its own platform.
func NotifyShopOrderApproved(order *model.ShopOrder) {
	if isBale(order) {
		balebot.NotifyShopOrderApproved(order)
		return
	}
	tgbot.NotifyShopOrderApproved(order)
}

// NotifyShopOrderApprovalFailed reports a delivery failure on the order's platform.
func NotifyShopOrderApprovalFailed(order *model.ShopOrder, err error) {
	if isBale(order) {
		balebot.NotifyShopOrderApprovalFailed(order, err)
		return
	}
	tgbot.NotifyShopOrderApprovalFailed(order, err)
}

// NotifyShopOrderRejected announces a rejected order on its own platform.
func NotifyShopOrderRejected(order *model.ShopOrder) {
	if isBale(order) {
		balebot.NotifyShopOrderRejected(order)
		return
	}
	tgbot.NotifyShopOrderRejected(order)
}

// NotifyShopOrderDeleted announces a deleted order on its own platform.
func NotifyShopOrderDeleted(order *model.ShopOrder) {
	if isBale(order) {
		balebot.NotifyShopOrderDeleted(order)
		return
	}
	tgbot.NotifyShopOrderDeleted(order)
}

// NotifyShopOrderReminder repeats a pending card order to its platform's admins.
func NotifyShopOrderReminder(order *model.ShopOrder) {
	if isBale(order) {
		balebot.NotifyShopOrderReminder(order)
		return
	}
	tgbot.NotifyShopOrderReminder(order)
}

// NotifyShopPaid announces a delivered external (GRAM) payment.
func NotifyShopPaid(order *model.ShopOrder) {
	if isBale(order) {
		balebot.NotifyShopPaid(order)
		return
	}
	tgbot.NotifyShopPaid(order)
}

// NotifyShopPaymentFailed reports a failed external payment.
func NotifyShopPaymentFailed(order *model.ShopOrder) {
	if isBale(order) {
		balebot.NotifyShopPaymentFailed(order)
		return
	}
	tgbot.NotifyShopPaymentFailed(order)
}

// CleanupShopOrderMessages removes the tracked admin messages of one order from
// the bot that owns its platform.
func CleanupShopOrderMessages(order *model.ShopOrder) {
	if order == nil {
		return
	}
	if isBale(order) {
		balebot.CleanupShopOrderMessages(order.Id)
		return
	}
	tgbot.CleanupShopOrderMessages(order.Id)
}

// CleanupOrphanShopOrderMessages retries message cleanup on both bots: each one
// only sees the orphan rows of its own platform.
func CleanupOrphanShopOrderMessages(limit int) {
	tgbot.CleanupOrphanShopOrderMessages(limit)
	balebot.CleanupOrphanShopOrderMessages(limit)
}
