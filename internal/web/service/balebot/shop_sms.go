package balebot

import (
	"fmt"
	"html"
	"strings"

	"github.com/mhsanaei/3x-ui/v3/internal/database/model"
	"github.com/mhsanaei/3x-ui/v3/internal/web/service"
	"github.com/mymmrac/telego"
	tu "github.com/mymmrac/telego/telegoutil"
)

// NotifyBankSMS reports what a forwarded bank SMS did. Deliveries push the
// normal success screen to the buyer; ambiguous or non-auto cases give admins a
// one-tap decision instead of guessing between same-amount orders.
func NotifyBankSMS(result *service.SMSDepositResult) {
	if result == nil || result.Receipt == nil || liveBot() == nil {
		return
	}
	tb := &Balebot{}
	receipt := result.Receipt
	amount := receipt.AmountToman
	reference := escapeSMSField(receipt.Reference)
	if reference == "" {
		reference = "—"
	}
	switch result.Outcome {
	case service.SMSOutcomeDelivered:
		if result.Order == nil {
			return
		}
		tb.screenShopSuccess(result.Order.BuyerTelegramID, result.Order, screenSendNew)
		tb.SendMsgToBaleAdmins(fmt.Sprintf(
			"✅ واریز پیامکی تأیید و تحویل شد\nمبلغ: <b>%d تومان</b>\nسفارش: #%d\nپیگیری بانکی: <code>%s</code>",
			amount, result.Order.Id, reference))
	case service.SMSOutcomePendingAdmin:
		if result.Order == nil {
			return
		}
		markup := tu.InlineKeyboard(tu.InlineKeyboardRow(
			tu.InlineKeyboardButton("✅ تأیید و تحویل").WithCallbackData(fmt.Sprintf("shop_approve:%d", result.Order.Id)),
			tu.InlineKeyboardButton("❌ رد رسید").WithCallbackData(fmt.Sprintf("shop_reject:%d", result.Order.Id)),
		))
		tb.sendOrderMessageToAdmins(result.Order.Id, "sms_review", fmt.Sprintf(
			"🏦 واریز پیامکی شناسایی شد\nمبلغ: <b>%d تومان</b>\nسفارش: <b>#%d</b> — %s\nخریدار: %s (%d)\nپیگیری بانکی: <code>%s</code>\n\nتحویل خودکار خاموش است؛ برای تحویل تأیید کنید.",
			amount, result.Order.Id, escapeSMSField(result.Order.PlanName),
			escapeSMSField(result.Order.BuyerFirstName), result.Order.BuyerTelegramID, reference), markup)
	case service.SMSOutcomeAmbiguous:
		lines := make([]string, 0, len(result.Candidates))
		buttons := make([][]telego.InlineKeyboardButton, 0, len(result.Candidates))
		for _, candidate := range result.Candidates {
			lines = append(lines, fmt.Sprintf("• #%d — %s — %s — %d تومان",
				candidate.Id, escapeSMSField(candidate.BuyerFirstName),
				escapeSMSField(candidate.PlanName), candidate.AmountToman))
			buttons = append(buttons, tu.InlineKeyboardRow(
				tu.InlineKeyboardButton(fmt.Sprintf("✅ سفارش #%d", candidate.Id)).
					WithCallbackData(fmt.Sprintf("shop_smsok:%d:%d", receipt.Id, candidate.Id)),
			))
		}
		text := fmt.Sprintf(
			"⚠️ واریز پیامکی به چند سفارش باز نزدیک است\nمبلغ: <b>%d تومان</b>\nپیگیری بانکی: <code>%s</code>\n\n%s\n\nسفارش درست را انتخاب کنید تا تحویل شود:",
			amount, reference, strings.Join(lines, "\n"))
		tb.SendMsgToBaleAdmins(text, tu.InlineKeyboard(buttons...))
	case service.SMSOutcomeUnmatched:
		tb.SendMsgToBaleAdmins(fmt.Sprintf(
			"ℹ️ واریز پیامکی دریافت شد اما سفارش کارت‌به‌کارت بازی پیدا نشد\nمبلغ: <b>%d تومان</b>\nپیگیری بانکی: <code>%s</code>\nمتن پیامک:\n<code>%s</code>",
			amount, reference, escapeSMSField(truncateRunes(receipt.RawText, 500))))
	case service.SMSOutcomeFailed:
		if result.Order == nil {
			return
		}
		tb.SendMsgToBaleAdmins(fmt.Sprintf(
			"⚠️ واریز پیامکی شناسایی شد اما تحویل سفارش #%d ناموفق بود: %s",
			result.Order.Id, escapeSMSField(result.Receipt.Note)))
		if result.Order.BuyerTelegramID > 0 {
			tb.sendPersistentNotice(result.Order.BuyerTelegramID, fmt.Sprintf(
				"واریز شما تأیید شد اما تحویل سفارش #%d ناموفق بود. مدیر بررسی می‌کند.", result.Order.Id))
		}
	}
}

// NotifyShopOrderReminder repeats an unresolved card-to-card order to the
// admins. A pending receipt/SMS gets one-tap approve/reject; an order still
// awaiting a receipt offers a manual approval for a payment checked outside the
// panel. Every reminder can also delete the order, so a stale duplicate can be
// cleared without opening the panel.
func NotifyShopOrderReminder(order *model.ShopOrder) {
	if order == nil || liveBot() == nil {
		return
	}
	tb := &Balebot{}
	text := shopOrderReminderText(order)
	tb.sendOrderMessageToAdmins(order.Id, "reminder", text, shopOrderReminderMarkup(order))
}

// shopOrderReminderText builds the reminder body shared by the initial
// reminder and the restore after a cancelled delete confirmation.
func shopOrderReminderText(order *model.ShopOrder) string {
	orderLine := fmt.Sprintf(
		"سفارش: <b>#%d</b> — %s\nمبلغ: <b>%d تومان</b>\nخریدار: %s (%d)",
		order.Id, escapeSMSField(order.PlanName), order.AmountToman,
		escapeSMSField(order.BuyerFirstName), order.BuyerTelegramID)
	if order.Status == model.ShopStatusPendingReview {
		return fmt.Sprintf(
			"⏰ یادآوری: سفارش کارت‌به‌کارت در انتظار تأیید است\n%s\n\nرسید یا پیامک واریز ثبت شده اما هنوز تأیید یا رد نشده است.",
			orderLine)
	}
	return fmt.Sprintf(
		"⏰ یادآوری: سفارش کارت‌به‌کارت هنوز رسید یا پیامک واریز ندارد\n%s\n\nممکن است گوشی فورواردر خاموش باشد، برنامه کرش کرده باشد یا پیامک به پنل نرسیده باشد؛ لطفاً سفارش را بررسی کنید.",
		orderLine)
}

// shopOrderReminderMarkup gives the reminder the same decisions the panel has.
// Approval needs proof for a pending-review order; an awaiting-receipt order
// only gets a clearly-labelled manual approval that asks for confirmation.
func shopOrderReminderMarkup(order *model.ShopOrder) *telego.InlineKeyboardMarkup {
	approve := tu.InlineKeyboardButton("✅ تأیید دستی").WithCallbackData(fmt.Sprintf("shop_approve_manual:%d", order.Id))
	if order.Status == model.ShopStatusPendingReview {
		approve = tu.InlineKeyboardButton("✅ تأیید و تحویل").WithCallbackData(fmt.Sprintf("shop_approve:%d", order.Id))
	}
	return tu.InlineKeyboard(
		tu.InlineKeyboardRow(
			approve,
			tu.InlineKeyboardButton("❌ رد سفارش").WithCallbackData(fmt.Sprintf("shop_reject:%d", order.Id)),
		),
		tu.InlineKeyboardRow(
			tu.InlineKeyboardButton("🗑 حذف سفارش").WithCallbackData(fmt.Sprintf("shop_delete:%d", order.Id)),
		),
	)
}

func escapeSMSField(value string) string {
	return strings.TrimSpace(html.EscapeString(value))
}
