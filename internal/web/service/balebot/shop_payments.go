package balebot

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

// startBaleWalletOrder prices a purchase or renewal with the Bale wallet
// (کیف پول بله) and sends its Rial invoice. The service is delivered only by the
// successful_payment update.
func (t *Balebot) startBaleWalletOrder(chatID int64, request service.ShopOrderRequest) {
	shops := baleShops()
	config, err := baleShopConfig()
	if err != nil {
		t.sendNotice(chatID, "خطا در دریافت تنظیمات فروشگاه.")
		return
	}
	if !baleWalletReady(config) {
		t.sendNotice(chatID, "پرداخت با کیف پول بله توسط مدیر غیرفعال شده است.")
		return
	}
	request.PaymentMethod = model.ShopPaymentBaleWallet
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
	t.sendBaleWalletInvoice(chatID, order, config, title, description, order.PlanName)
}

// baleWalletReady reports whether the Bale wallet rail can charge: the admin
// enabled it and stored the provider token from @botfather.
func baleWalletReady(config service.ShopConfig) bool {
	return config.BaleWalletEnabled && strings.TrimSpace(config.BaleWalletToken) != ""
}

// startShopGramOrder prices a purchase or renewal in GRAM from the live
// GRAM/RIAL rate and shows the shop wallet with a unique memo.
func (t *Balebot) startShopGramOrder(chatID int64, request service.ShopOrderRequest) {
	shops := baleShops()
	config, err := baleShopConfig()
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
func (t *Balebot) startShopTopupMethod(chatID int64, buyer telego.User, amount int64, method string) {
	shops := baleShops()
	config, err := baleShopConfig()
	if err != nil {
		t.sendNotice(chatID, "خطا در دریافت تنظیمات فروشگاه.")
		return
	}
	if method == model.ShopPaymentCard && strings.TrimSpace(config.CardNumber) == "" {
		t.sendNotice(chatID, "پرداخت کارت به کارت هنوز توسط مدیر تنظیم نشده است.")
		return
	}
	if method == model.ShopPaymentBaleWallet && !baleWalletReady(config) {
		t.sendNotice(chatID, "پرداخت با کیف پول بله توسط مدیر غیرفعال شده است.")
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
		body := shopCardPaymentText(fmt.Sprintf("🧾 <b>سفارش شارژ کیف پول #%d</b>", order.Id),
			order.AmountToman, config.CardNumber, config.CardHolder,
			"پس از واریز، <b>عکس یا فایل رسید</b> را در همین گفتگو ارسال کنید. پس از تأیید مدیر، کیف پول شما شارژ می‌شود.")
		t.cleanupShopMessages(chatID)
		t.renderScreen(chatID, t.newScreen("shop", body, t.backRow()))
	case model.ShopPaymentBaleWallet:
		title := fmt.Sprintf("%s — شارژ کیف پول", config.ShopName)
		description := fmt.Sprintf("شارژ کیف پول به مبلغ %d تومان", amount)
		t.sendBaleWalletInvoice(chatID, order, config, title, description, "شارژ کیف پول")
	case model.ShopPaymentGram:
		t.sendGramInvoice(chatID, order, config)
	}
}

// sendBaleWalletInvoice records the exact Rial (IRR) amount and hands the
// invoice to Bale, which charges the buyer's Bale wallet through the bot's
// provider token. Nothing is delivered here; the successful_payment update does.
func (t *Balebot) sendBaleWalletInvoice(chatID int64, order *model.ShopOrder, config service.ShopConfig, title, description, priceLabel string) {
	shops := baleShops()
	if !baleWalletReady(config) {
		_ = shops.CancelExternalOrder(order.Id, "Bale wallet payments are disabled")
		t.sendNotice(chatID, "پرداخت با کیف پول بله توسط مدیر غیرفعال شده است.")
		return
	}
	// Bale prices every invoice in Rial; the shop prices in Toman (1 Toman = 10 Rial).
	rial := service.BaleWalletRialAmount(order.AmountToman)
	if err := shops.SetExternalPayment(order.Id, "IRR", strconv.FormatInt(rial, 10), "", "", ""); err != nil {
		_ = shops.CancelExternalOrder(order.Id, "saving the bale wallet quote failed: "+err.Error())
		t.sendNotice(chatID, "ثبت فاکتور کیف پول بله ناموفق بود. لطفاً دوباره تلاش کنید.")
		return
	}
	bot := liveBot()
	if bot == nil {
		_ = shops.CancelExternalOrder(order.Id, "bot is not connected")
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	// A new invoice replaces any abandoned one; leaving the old one visible would
	// let the buyer pay the wrong order.
	t.cleanupShopMessages(chatID)
	invoiceMsg, err := bot.SendInvoice(ctx, &telego.SendInvoiceParams{
		ChatID:        telego.ChatID{ID: chatID},
		Title:         truncateRunes(title, 32),
		Description:   truncateRunes(description, 255),
		Payload:       fmt.Sprintf("shop:%d", order.Id),
		ProviderToken: config.BaleWalletToken,
		Currency:      "IRR",
		Prices:        []telego.LabeledPrice{{Label: truncateRunes(priceLabel, 32), Amount: int(rial)}},
	})
	if err != nil {
		logger.Warning("balebot: sending a Bale wallet invoice failed:", err)
		_ = shops.CancelExternalOrder(order.Id, "sendInvoice failed: "+err.Error())
		t.sendNotice(chatID, "ارسال فاکتور کیف پول بله ناموفق بود. لطفاً دوباره تلاش کنید.")
		return
	}
	// Bale invoice messages cannot be edited into a screen, so remember the sent
	// message and remove it when the buyer goes Back or picks another rail.
	if invoiceMsg != nil {
		t.screens().addTransient(chatID, invoiceMsg.MessageID)
	}
	body := fmt.Sprintf("💰 <b>فاکتور کیف پول بله سفارش #%d</b>\nمبلغ: <b>%d ریال</b>\nمعادل: %d تومان\n\nفاکتور در پیام بالا ارسال شد. پس از پرداخت با کیف پول بله، سرویس به‌صورت خودکار تحویل داده می‌شود.",
		order.Id, rial, order.AmountToman)
	t.renderScreen(chatID, t.newScreen("shop", body, t.backRow()))
}

// sendGramInvoice quotes the order in GRAM, stores a unique memo, and shows the
// shop wallet. Delivery happens only when the chain shows the transfer.
func (t *Balebot) sendGramInvoice(chatID int64, order *model.ShopOrder, config service.ShopConfig) {
	shops := baleShops()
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

// handleBaleWalletPreCheckout answers every Bale pre-checkout query within the
// ten-second window Bale allows. A refusal explains itself; an accepted query
// still does not deliver anything.
func (t *Balebot) handleBaleWalletPreCheckout(query *telego.PreCheckoutQuery) {
	if query == nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	answer := ""
	orderID, ok := shopOrderIDFromPayload(query.InvoicePayload)
	if !ok {
		answer = "سفارش نامعتبر است."
	} else if _, err := (baleShops()).ValidateBaleWalletPreCheckout(orderID, query.From.ID, query.Currency, query.TotalAmount); err != nil {
		logger.Warning("balebot: refusing a Bale wallet pre-checkout query:", err)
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
		logger.Warning("balebot: answering a pre-checkout query failed:", err)
	}
}

// handleBaleWalletSuccessfulPayment confirms a Bale wallet charge exactly once
// and delivers the order only after Bale reports the payment as successful.
func (t *Balebot) handleBaleWalletSuccessfulPayment(message *telego.Message) {
	if message == nil || message.SuccessfulPayment == nil || message.From == nil {
		return
	}
	payment := message.SuccessfulPayment
	orderID, ok := shopOrderIDFromPayload(payment.InvoicePayload)
	if !ok {
		logger.Warning("balebot: Bale wallet payment with an unknown payload:", payment.InvoicePayload)
		return
	}
	// A Bale wallet charge carries its tracking number in provider_payment_charge_id;
	// fall back to the Telegram-shaped charge id so the ledger always has one.
	chargeID := strings.TrimSpace(payment.ProviderPaymentChargeID)
	if chargeID == "" {
		chargeID = strings.TrimSpace(payment.TelegramPaymentChargeID)
	}
	shops := baleShops()
	if _, err := shops.ValidateBaleWalletPreCheckout(orderID, message.From.ID, payment.Currency, payment.TotalAmount); err != nil {
		// A replayed update for an already delivered order is expected and silent.
		if !errors.Is(err, service.ErrShopOrderNotPending) {
			logger.Warning("balebot: refusing an unexpected Bale wallet payment:", err)
			t.sendNotice(message.Chat.ID, "پرداخت دریافت شد اما با سفارش ثبت‌شده مطابقت ندارد. لطفاً با مدیر تماس بگیرید.")
			t.SendMsgToBaleAdmins(fmt.Sprintf("⚠️ پرداخت کیف پول بله بدون سفارش معتبر: user %d، charge %s، مبلغ %d، خطا: %s",
				message.From.ID, chargeID, payment.TotalAmount, err))
		}
		return
	}
	result, _, err := shops.ConfirmExternalPayment(orderID, service.ShopPaymentProviderBale, chargeID, payment.Currency, strconv.Itoa(payment.TotalAmount))
	if result != nil && result.NeedRestart {
		t.xrayService.SetToNeedRestart()
	}
	if err != nil {
		logger.Warning("balebot: delivering a paid Bale wallet order failed:", err)
		t.sendNotice(message.Chat.ID, "پرداخت شما دریافت شد اما تحویل خودکار ناموفق بود. سفارش برای بررسی به مدیر ارسال شد.")
		t.SendMsgToBaleAdmins(fmt.Sprintf("⚠️ سفارش کیف پول بله #%d پرداخت شد (charge %s) اما تحویل ناموفق بود: %s",
			orderID, chargeID, err))
		return
	}
	if result != nil && result.Delivered {
		t.screenShopSuccess(message.Chat.ID, result.Order, screenSendNew)
	}
}

// handleShopGramCheck reads the TON wallet on demand and delivers a paid order,
// so a buyer never has to wait for the polling job.
func (t *Balebot) handleShopGramCheck(chatID, userID int64, orderID int) {
	shops := baleShops()
	order, err := shops.GetOrder(orderID)
	if err != nil || order.BuyerTelegramID != userID || order.PaymentMethod != model.ShopPaymentGram {
		t.sendNotice(chatID, "سفارش نامعتبر است.")
		return
	}
	config, err := baleShopConfig()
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
			t.SendMsgToBaleAdmins(fmt.Sprintf("⚠️ سفارش GRAM #%d پرداخت شد اما تحویل ناموفق بود: %s", orderID, err))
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
	tb := &Balebot{}
	tb.screenShopSuccess(order.BuyerTelegramID, order, screenSendNew)
}

// NotifyShopPaymentFailed alerts the admins when a provider-confirmed payment
// could not be delivered outside a Telegram update.
func NotifyShopPaymentFailed(order *model.ShopOrder) {
	if order == nil || liveBot() == nil {
		return
	}
	tb := &Balebot{}
	tb.SendMsgToBaleAdmins(fmt.Sprintf("⚠️ سفارش #%d پس از پرداخت ناموفق شد: %s", order.Id, html.EscapeString(order.Error)))
}
