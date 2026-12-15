package tgbot

import (
	"context"
	"errors"
	"fmt"
	"html"
	"math"
	"strconv"
	"strings"
	"time"

	"github.com/mhsanaei/3x-ui/v3/internal/database/model"
	"github.com/mhsanaei/3x-ui/v3/internal/logger"
	"github.com/mhsanaei/3x-ui/v3/internal/util/common"
	"github.com/mhsanaei/3x-ui/v3/internal/web/service"
	"github.com/mymmrac/telego"
	tu "github.com/mymmrac/telego/telegoutil"
)

// shopOrderIDFromPayload parses the bot-defined payload of an external invoice.
// The payload only carries the order id: every price and ownership check is read
// back from the database, never trusted from the update.
func shopOrderIDFromPayload(payload string) (int, bool) {
	payload = strings.TrimSpace(payload)
	if !strings.HasPrefix(payload, "shop:") {
		return 0, false
	}
	id, err := strconv.Atoi(strings.TrimPrefix(payload, "shop:"))
	return id, err == nil && id > 0
}

// truncateRunes keeps Telegram's character (not byte) limits intact for Persian
// titles and descriptions.
func truncateRunes(value string, max int) string {
	runes := []rune(strings.TrimSpace(value))
	if len(runes) <= max {
		return string(runes)
	}
	return strings.TrimSpace(string(runes[:max]))
}

func formatTomanRate(rialRate float64) string {
	return strconv.FormatInt(int64(math.Round(rialRate/10)), 10)
}

// startShopStarsOrder prices a purchase or renewal in Telegram Stars and sends
// its invoice. The service is delivered only by the successful_payment update.
func (t *Tgbot) startShopStarsOrder(chatID int64, request service.ShopOrderRequest) {
	shops := &service.ShopService{}
	config, err := shops.GetConfig()
	if err != nil {
		t.sendNotice(chatID, "خطا در دریافت تنظیمات فروشگاه.")
		return
	}
	if !config.StarsEnabled {
		t.sendNotice(chatID, "پرداخت Stars توسط مدیر غیرفعال شده است.")
		return
	}
	request.PaymentMethod = model.ShopPaymentStars
	order, err := shops.CreateOrder(request)
	if err != nil {
		t.sendNotice(chatID, "ایجاد سفارش ناموفق بود: "+html.EscapeString(err.Error()))
		return
	}
	title := fmt.Sprintf("%s #%d", config.ShopName, order.Id)
	description := fmt.Sprintf("%s — %s — %d روز", order.PlanName, common.FormatTraffic(order.TrafficBytes), order.DurationDays)
	if order.Type == model.ShopOrderTypeRenew {
		description = "تمدید " + description
	}
	t.sendStarsInvoice(chatID, order, config, title, description, order.PlanName)
}

// startShopGramOrder prices a purchase or renewal in GRAM from the live
// GRAM/RIAL rate and shows the shop wallet with a unique memo.
func (t *Tgbot) startShopGramOrder(chatID int64, request service.ShopOrderRequest) {
	shops := &service.ShopService{}
	config, err := shops.GetConfig()
	if err != nil {
		t.sendNotice(chatID, "خطا در دریافت تنظیمات فروشگاه.")
		return
	}
	if strings.TrimSpace(config.GramWallet) == "" {
		t.sendNotice(chatID, "پرداخت GRAM هنوز توسط مدیر تنظیم نشده است.")
		return
	}
	request.PaymentMethod = model.ShopPaymentGram
	order, err := shops.CreateOrder(request)
	if err != nil {
		t.sendNotice(chatID, "ایجاد سفارش ناموفق بود: "+html.EscapeString(err.Error()))
		return
	}
	t.sendGramInvoice(chatID, order, config)
}

// startShopTopupMethod creates a wallet top-up on the selected rail.
func (t *Tgbot) startShopTopupMethod(chatID int64, buyer telego.User, amount int64, method string) {
	shops := &service.ShopService{}
	config, err := shops.GetConfig()
	if err != nil {
		t.sendNotice(chatID, "خطا در دریافت تنظیمات فروشگاه.")
		return
	}
	if method == model.ShopPaymentCard && strings.TrimSpace(config.CardNumber) == "" {
		t.sendNotice(chatID, "پرداخت کارت به کارت هنوز توسط مدیر تنظیم نشده است.")
		return
	}
	if method == model.ShopPaymentStars && !config.StarsEnabled {
		t.sendNotice(chatID, "پرداخت Stars توسط مدیر غیرفعال شده است.")
		return
	}
	if method == model.ShopPaymentGram && strings.TrimSpace(config.GramWallet) == "" {
		t.sendNotice(chatID, "پرداخت GRAM هنوز توسط مدیر تنظیم نشده است.")
		return
	}
	order, err := shops.CreateTopupOrderWithMethod(buyer.ID, buyer.Username, buyer.FirstName, amount, method)
	if err != nil {
		t.sendNotice(chatID, "ایجاد سفارش شارژ ناموفق بود: "+html.EscapeString(err.Error()))
		return
	}
	switch method {
	case model.ShopPaymentCard:
		actor := chatUser{chatID: chatID, userID: buyer.ID}
		userStateMgr.set(actor, shopReceiptState+strconv.Itoa(order.Id))
		body := fmt.Sprintf("🧾 <b>سفارش شارژ کیف پول #%d</b>\nمبلغ: <b>%d تومان</b>\n\nشماره کارت:\n<code>%s</code>\nبه نام: %s\n\nپس از واریز، <b>عکس یا فایل رسید</b> را در همین گفتگو ارسال کنید. پس از تأیید مدیر، کیف پول شما شارژ می‌شود.",
			order.Id, order.AmountToman, html.EscapeString(config.CardNumber), html.EscapeString(config.CardHolder))
		t.cleanupShopMessages(chatID)
		t.renderScreen(chatID, t.newScreen("shop", body, t.backRow()))
	case model.ShopPaymentStars:
		title := fmt.Sprintf("%s — شارژ کیف پول", config.ShopName)
		description := fmt.Sprintf("شارژ کیف پول تلگرام به مبلغ %d تومان", amount)
		t.sendStarsInvoice(chatID, order, config, title, description, "شارژ کیف پول")
	case model.ShopPaymentGram:
		t.sendGramInvoice(chatID, order, config)
	}
}

// sendStarsInvoice quotes the order at the live rate, records the exact Star
// count, and hands the invoice to Telegram. Nothing is delivered here.
func (t *Tgbot) sendStarsInvoice(chatID int64, order *model.ShopOrder, config service.ShopConfig, title, description, priceLabel string) {
	shops := &service.ShopService{}
	if !config.StarsEnabled {
		_ = shops.CancelExternalOrder(order.Id, "Stars payments are disabled")
		t.sendNotice(chatID, "پرداخت Stars توسط مدیر غیرفعال شده است.")
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	rate, err := service.LiveUSDTRIALRate(ctx)
	if err != nil {
		logger.Warning("tgbot: live USDT/RLS rate unavailable:", err)
		_ = shops.CancelExternalOrder(order.Id, "live rate unavailable: "+err.Error())
		t.sendNotice(chatID, "دریافت نرخ لحظه‌ای تتر ناموفق بود. لطفاً چند لحظه بعد دوباره تلاش کنید یا با کارت پرداخت کنید.")
		return
	}
	stars, err := service.ShopStarsForToman(order.AmountToman, config.StarUSD, rate)
	if err != nil {
		_ = shops.CancelExternalOrder(order.Id, "star quote failed: "+err.Error())
		t.sendNotice(chatID, "محاسبه مبلغ Stars ناموفق بود. لطفاً دوباره تلاش کنید.")
		return
	}
	if err := shops.SetExternalPayment(order.Id, "XTR", strconv.Itoa(stars), strconv.FormatFloat(rate, 'f', -1, 64), "", ""); err != nil {
		_ = shops.CancelExternalOrder(order.Id, "saving the star quote failed: "+err.Error())
		t.sendNotice(chatID, "ثبت فاکتور Stars ناموفق بود. لطفاً دوباره تلاش کنید.")
		return
	}
	bot := liveBot()
	if bot == nil {
		_ = shops.CancelExternalOrder(order.Id, "bot is not connected")
		return
	}
	// A new invoice replaces any abandoned one; leaving the old one visible would
	// let the buyer pay the wrong order.
	t.cleanupShopMessages(chatID)
	invoiceMsg, err := bot.SendInvoice(ctx, &telego.SendInvoiceParams{
		ChatID:      telego.ChatID{ID: chatID},
		Title:       truncateRunes(title, 32),
		Description: truncateRunes(description, 255),
		Payload:     fmt.Sprintf("shop:%d", order.Id),
		Currency:    "XTR",
		Prices:      []telego.LabeledPrice{{Label: truncateRunes(priceLabel, 32), Amount: stars}},
	})
	if err != nil {
		logger.Warning("tgbot: sending a Stars invoice failed:", err)
		_ = shops.CancelExternalOrder(order.Id, "sendInvoice failed: "+err.Error())
		t.sendNotice(chatID, "ارسال فاکتور Stars ناموفق بود. لطفاً دوباره تلاش کنید.")
		return
	}
	// Telegram invoice messages cannot be edited into a screen, so remember the
	// sent message and remove it when the buyer goes Back or picks another rail.
	if invoiceMsg != nil {
		t.screens().addTransient(chatID, invoiceMsg.MessageID)
	}
	body := fmt.Sprintf("⭐ <b>فاکتور Stars سفارش #%d</b>\nمبلغ: <b>%d Stars</b>\nمعادل: %d تومان\nنرخ لحظه‌ای تتر: <b>%s تومان</b>\n\nفاکتور در پیام بالا ارسال شد. پس از پرداخت، سرویس به‌صورت خودکار تحویل داده می‌شود.",
		order.Id, stars, order.AmountToman, formatTomanRate(rate))
	t.renderScreen(chatID, t.newScreen("shop", body, t.backRow()))
}

// sendGramInvoice quotes the order in GRAM, stores a unique memo, and shows the
// shop wallet. Delivery happens only when the chain shows the transfer.
func (t *Tgbot) sendGramInvoice(chatID int64, order *model.ShopOrder, config service.ShopConfig) {
	shops := &service.ShopService{}
	if strings.TrimSpace(config.GramWallet) == "" {
		t.sendNotice(chatID, "پرداخت GRAM هنوز توسط مدیر تنظیم نشده است.")
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	rate, err := service.LiveGRAMRIALRate(ctx)
	if err != nil {
		logger.Warning("tgbot: live GRAM/RLS rate unavailable:", err)
		_ = shops.CancelExternalOrder(order.Id, "live rate unavailable: "+err.Error())
		t.sendNotice(chatID, "دریافت نرخ لحظه‌ای GRAM ناموفق بود. لطفاً چند لحظه بعد دوباره تلاش کنید یا با کارت پرداخت کنید.")
		return
	}
	orderID := order.Id
	order, err = shops.PrepareGramInvoice(orderID, rate)
	if err != nil {
		_ = shops.CancelExternalOrder(orderID, "gram quote failed: "+err.Error())
		t.sendNotice(chatID, "محاسبه مبلغ GRAM ناموفق بود. لطفاً دوباره تلاش کنید.")
		return
	}
	planLine := fmt.Sprintf("%s — %s — %d روز", order.PlanName, common.FormatTraffic(order.TrafficBytes), order.DurationDays)
	switch order.Type {
	case model.ShopOrderTypeTopup:
		planLine = "شارژ کیف پول"
	case model.ShopOrderTypeRenew:
		planLine = "تمدید " + planLine
	}
	body := fmt.Sprintf("💎 <b>پرداخت با GRAM — %s</b>\nسفارش: #%d\nمبلغ: <b>%s GRAM</b>\nمعادل: %d تومان\nنرخ لحظه‌ای GRAM: <b>%s تومان</b>\n\nآدرس کیف:\n<code>%s</code>\n\nممو (کامنت) — حتماً دقیق همین را بزنید:\n<code>%s</code>\n\n⚠️ بدون ممو پرداخت قابل شناسایی نیست. بعد از واریز، دکمه «پرداخت کردم» را بزن؛ تأیید خودکار هم هر دقیقه چک می‌شود و اشتراکت فعال می‌شود.",
		html.EscapeString(planLine), order.Id, order.PaymentAmount, order.AmountToman, formatTomanRate(rate),
		html.EscapeString(config.GramWallet), html.EscapeString(order.PaymentMemo))
	rows := [][]telego.InlineKeyboardButton{
		tu.InlineKeyboardRow(tu.InlineKeyboardButton("✅ پرداخت کردم").WithCallbackData(fmt.Sprintf("shop_gc:%d", order.Id))),
		t.backRow(),
	}
	t.cleanupShopMessages(chatID)
	t.renderScreen(chatID, t.newScreen("shop", body, rows...))
}

// handleShopPreCheckout answers every pre-checkout query within Telegram's
// ten-second window. A refusal explains itself; an accepted query still does not
// deliver anything.
func (t *Tgbot) handleShopPreCheckout(query *telego.PreCheckoutQuery) {
	if query == nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	answer := ""
	orderID, ok := shopOrderIDFromPayload(query.InvoicePayload)
	if !ok {
		answer = "سفارش نامعتبر است."
	} else if _, err := (&service.ShopService{}).ValidateStarsPreCheckout(orderID, query.From.ID, query.Currency, query.TotalAmount); err != nil {
		logger.Warning("tgbot: refusing a Stars pre-checkout query:", err)
		answer = "این سفارش قابل پرداخت نیست. لطفاً از منوی فروشگاه دوباره تلاش کنید."
	}
	bot := liveBot()
	if bot == nil {
		return
	}
	params := &telego.AnswerPreCheckoutQueryParams{PreCheckoutQueryID: query.ID, Ok: answer == ""}
	if answer != "" {
		params.ErrorMessage = answer
	}
	if err := bot.AnswerPreCheckoutQuery(ctx, params); err != nil {
		logger.Warning("tgbot: answering a pre-checkout query failed:", err)
	}
}

// handleShopSuccessfulPayment confirms a Stars charge exactly once and delivers
// the order only after Telegram reports the payment as successful.
func (t *Tgbot) handleShopSuccessfulPayment(message *telego.Message) {
	if message == nil || message.SuccessfulPayment == nil || message.From == nil {
		return
	}
	payment := message.SuccessfulPayment
	orderID, ok := shopOrderIDFromPayload(payment.InvoicePayload)
	if !ok {
		logger.Warning("tgbot: Stars payment with an unknown payload:", payment.InvoicePayload)
		return
	}
	shops := &service.ShopService{}
	if _, err := shops.ValidateStarsPreCheckout(orderID, message.From.ID, payment.Currency, payment.TotalAmount); err != nil {
		// A replayed update for an already delivered order is expected and silent.
		if !errors.Is(err, service.ErrShopOrderNotPending) {
			logger.Warning("tgbot: refusing an unexpected Stars payment:", err)
			t.sendNotice(message.Chat.ID, "پرداخت دریافت شد اما با سفارش ثبت‌شده مطابقت ندارد. لطفاً با مدیر تماس بگیرید.")
			t.SendMsgToTgbotAdmins(fmt.Sprintf("⚠️ پرداخت Stars بدون سفارش معتبر: user %d، charge %s، مبلغ %d، خطا: %s",
				message.From.ID, payment.TelegramPaymentChargeID, payment.TotalAmount, err))
		}
		return
	}
	result, _, err := shops.ConfirmExternalPayment(orderID, service.ShopPaymentProviderTelegram, payment.TelegramPaymentChargeID, payment.Currency, strconv.Itoa(payment.TotalAmount))
	if result != nil && result.NeedRestart {
		t.xrayService.SetToNeedRestart()
	}
	if err != nil {
		logger.Warning("tgbot: delivering a paid Stars order failed:", err)
		t.sendNotice(message.Chat.ID, "پرداخت شما دریافت شد اما تحویل خودکار ناموفق بود. سفارش برای بررسی به مدیر ارسال شد.")
		t.SendMsgToTgbotAdmins(fmt.Sprintf("⚠️ سفارش Stars #%d پرداخت شد (charge %s) اما تحویل ناموفق بود: %s",
			orderID, payment.TelegramPaymentChargeID, err))
		return
	}
	if result != nil && result.Delivered {
		t.screenShopSuccess(message.Chat.ID, result.Order, screenSendNew)
	}
}

// handleShopGramCheck reads the TON wallet on demand and delivers a paid order,
// so a buyer never has to wait for the polling job.
func (t *Tgbot) handleShopGramCheck(chatID, userID int64, orderID int) {
	shops := &service.ShopService{}
	order, err := shops.GetOrder(orderID)
	if err != nil || order.BuyerTelegramID != userID || order.PaymentMethod != model.ShopPaymentGram {
		t.sendNotice(chatID, "سفارش نامعتبر است.")
		return
	}
	config, err := shops.GetConfig()
	if err != nil || strings.TrimSpace(config.GramWallet) == "" {
		t.sendNotice(chatID, "پرداخت GRAM هنوز توسط مدیر تنظیم نشده است.")
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	result, paid, err := shops.CheckGramOrderPayment(ctx, config.GramWallet, config.GramApiKey, orderID)
	if result != nil && result.NeedRestart {
		t.xrayService.SetToNeedRestart()
	}
	if err != nil {
		logger.Warning("tgbot: checking a GRAM payment failed:", err)
		if result != nil && result.Order != nil && result.Order.Status == model.ShopStatusFailed {
			t.SendMsgToTgbotAdmins(fmt.Sprintf("⚠️ سفارش GRAM #%d پرداخت شد اما تحویل ناموفق بود: %s", orderID, err))
		}
		t.sendNotice(chatID, "بررسی پرداخت ناموفق بود. لطفاً چند لحظه بعد دوباره تلاش کنید.")
		return
	}
	if !paid {
		t.sendNotice(chatID, "پرداخت هنوز تأیید نشده است. اگر ممو را دقیق وارد کرده‌اید، چند لحظه بعد دوباره بررسی کنید.")
		return
	}
	if result != nil && result.Delivered {
		t.screenShopSuccess(chatID, result.Order, screenSendNew)
		return
	}
	t.sendNotice(chatID, "این سفارش قبلاً پردازش شده است.")
}

// NotifyShopPaid pushes a crypto order that the background job confirmed. Stars
// orders are delivered by their own update, so they never need this.
func NotifyShopPaid(order *model.ShopOrder) {
	if order == nil || order.BuyerTelegramID <= 0 || liveBot() == nil {
		return
	}
	tb := &Tgbot{}
	tb.screenShopSuccess(order.BuyerTelegramID, order, screenSendNew)
}

// NotifyShopPaymentFailed alerts the admins when a provider-confirmed payment
// could not be delivered outside a Telegram update.
func NotifyShopPaymentFailed(order *model.ShopOrder) {
	if order == nil || liveBot() == nil {
		return
	}
	tb := &Tgbot{}
	tb.SendMsgToTgbotAdmins(fmt.Sprintf("⚠️ سفارش #%d پس از پرداخت ناموفق شد: %s", order.Id, html.EscapeString(order.Error)))
}
