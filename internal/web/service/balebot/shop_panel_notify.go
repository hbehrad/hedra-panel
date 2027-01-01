package balebot

import (
	"fmt"
	"html"

	"github.com/mhsanaei/3x-ui/v3/internal/database/model"
)

// NotifyShopOrderApproved sends the regular delivery success screen to the
// buyer after an administrator approves the order from the HEDRA panel instead
// of the Telegram review button.
func NotifyShopOrderApproved(order *model.ShopOrder) {
	if order == nil || liveBot() == nil {
		return
	}
	tb := &Balebot{}
	tb.screenShopSuccess(order.BuyerTelegramID, order, screenSendNew)
}

// NotifyShopOrderApprovalFailed tells the buyer that an approved order could
// not be delivered so the failure is not silently hidden in the panel.
func NotifyShopOrderApprovalFailed(order *model.ShopOrder, err error) {
	if order == nil || err == nil || liveBot() == nil {
		return
	}
	tb := &Balebot{}
	tb.sendPersistentNotice(order.BuyerTelegramID, fmt.Sprintf(
		"تحویل سفارش #%d پس از تأیید رسید ناموفق بود: %s", order.Id, html.EscapeString(err.Error())))
}

// NotifyShopOrderRejected mirrors the Telegram reject button's permanent buyer
// notice when an administrator rejects the order from the panel.
func NotifyShopOrderRejected(order *model.ShopOrder) {
	if order == nil || liveBot() == nil {
		return
	}
	tb := &Balebot{}
	tb.sendPersistentNotice(order.BuyerTelegramID, fmt.Sprintf(
		"❌ رسید سفارش #%d رد شد. در صورت نیاز با مدیر تماس بگیرید.", order.Id))
}

// NotifyShopOrderDeleted tells the buyer when an administrator removes their
// order from the panel.
func NotifyShopOrderDeleted(order *model.ShopOrder) {
	if order == nil || liveBot() == nil {
		return
	}
	tb := &Balebot{}
	tb.sendPersistentNotice(order.BuyerTelegramID, fmt.Sprintf(
		"🗑 سفارش #%d توسط مدیر حذف شد.", order.Id))
}
