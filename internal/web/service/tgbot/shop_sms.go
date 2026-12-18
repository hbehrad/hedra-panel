package tgbot

import (
	"fmt"
	"html"
	"strings"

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
	tb := &Tgbot{}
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
		tb.SendMsgToTgbotAdmins(fmt.Sprintf(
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
		tb.SendMsgToTgbotAdmins(fmt.Sprintf(
			"🏦 واریز پیامکی شناسایی شد\nمبلغ: <b>%d تومان</b>\nسفارش: <b>#%d</b> — %s\nخریدار: %s (%d)\nپیگیری بانکی: <code>%s</code>\n\nتحویل خودکار خاموش است؛ برای تحویل تأیید کنید.",
			amount, result.Order.Id, escapeSMSField(result.Order.PlanName),
			escapeSMSField(result.Order.BuyerFirstName), result.Order.BuyerTelegramID, reference), markup)
	case service.SMSOutcomeAmbiguous:
		lines := make([]string, 0, len(result.Candidates))
		buttons := make([][]telego.InlineKeyboardButton, 0, len(result.Candidates))
		for _, candidate := range result.Candidates {
			lines = append(lines, fmt.Sprintf("• #%d — %s — %s",
				candidate.Id, escapeSMSField(candidate.BuyerFirstName), escapeSMSField(candidate.PlanName)))
			buttons = append(buttons, tu.InlineKeyboardRow(
				tu.InlineKeyboardButton(fmt.Sprintf("✅ سفارش #%d", candidate.Id)).
					WithCallbackData(fmt.Sprintf("shop_smsok:%d:%d", receipt.Id, candidate.Id)),
			))
		}
		text := fmt.Sprintf(
			"⚠️ واریز پیامکی بین چند سفارش هم‌مبلغ مشترک است\nمبلغ: <b>%d تومان</b>\nپیگیری بانکی: <code>%s</code>\n\n%s\n\nسفارش درست را انتخاب کنید تا تحویل شود:",
			amount, reference, strings.Join(lines, "\n"))
		tb.SendMsgToTgbotAdmins(text, tu.InlineKeyboard(buttons...))
	case service.SMSOutcomeUnmatched:
		tb.SendMsgToTgbotAdmins(fmt.Sprintf(
			"ℹ️ واریز پیامکی دریافت شد اما سفارش کارت‌به‌کارت بازی پیدا نشد\nمبلغ: <b>%d تومان</b>\nپیگیری بانکی: <code>%s</code>\nمتن پیامک:\n<code>%s</code>",
			amount, reference, escapeSMSField(truncateRunes(receipt.RawText, 500))))
	case service.SMSOutcomeFailed:
		if result.Order == nil {
			return
		}
		tb.SendMsgToTgbotAdmins(fmt.Sprintf(
			"⚠️ واریز پیامکی شناسایی شد اما تحویل سفارش #%d ناموفق بود: %s",
			result.Order.Id, escapeSMSField(result.Receipt.Note)))
		if result.Order.BuyerTelegramID > 0 {
			tb.sendPersistentNotice(result.Order.BuyerTelegramID, fmt.Sprintf(
				"واریز شما تأیید شد اما تحویل سفارش #%d ناموفق بود. مدیر بررسی می‌کند.", result.Order.Id))
		}
	}
}

func escapeSMSField(value string) string {
	return strings.TrimSpace(html.EscapeString(value))
}
