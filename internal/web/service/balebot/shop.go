package balebot

import (
	"context"
	"errors"
	"fmt"
	"html"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/mhsanaei/3x-ui/v3/internal/database/model"
	"github.com/mhsanaei/3x-ui/v3/internal/logger"
	"github.com/mhsanaei/3x-ui/v3/internal/util/common"
	"github.com/mhsanaei/3x-ui/v3/internal/web/service"
	"github.com/mymmrac/telego"
	tu "github.com/mymmrac/telego/telegoutil"
	"gorm.io/gorm"
)

const (
	shopCallbackHome     = "shop_home"
	shopCallbackBuy      = "shop_buy"
	shopCallbackRenew    = "shop_renew"
	shopCallbackWallet   = "shop_wallet"
	shopCallbackServices = "shop_services"
	shopCallbackAddOld   = "shop_add_old"
	shopReceiptState     = "shop_receipt:"
	shopTopupAmountState = "shop_topup_amount"
	shopCustomGBState    = "shop_custom_gb:"
	// shopAddOldState waits for the subscription link a user wants back.
	shopAddOldState = "shop_add_old"
)

func shopMenuRows() [][]telego.InlineKeyboardButton {
	return [][]telego.InlineKeyboardButton{
		tu.InlineKeyboardRow(
			tu.InlineKeyboardButton("🛍 خرید سرویس").WithCallbackData(shopCallbackBuy),
			tu.InlineKeyboardButton("🔁 تمدید").WithCallbackData(shopCallbackRenew),
			tu.InlineKeyboardButton("📦 افزایش حجم").WithCallbackData("shop_custom_volume"),
		),
		tu.InlineKeyboardRow(
			tu.InlineKeyboardButton("💳 کیف پول").WithCallbackData(shopCallbackWallet),
			tu.InlineKeyboardButton("📋 سرویس‌های من").WithCallbackData(shopCallbackServices),
		),
		tu.InlineKeyboardRow(
			tu.InlineKeyboardButton("➕ افزودن سرویس قدیمی").WithCallbackData(shopCallbackAddOld),
		),
	}
}

func (t *Balebot) shopDisplayName() string {
	config, err := baleShopConfig()
	if err != nil || config.ShopName == "" {
		return "HEDRA Shop"
	}
	return config.ShopName
}

func (t *Balebot) screenShopHome(chatID, userID int64, delivery ...screenDelivery) {
	shops := baleShops()
	user, err := shops.GetUser(userID)
	if err != nil {
		user, err = shops.EnsureUser(userID, "", "")
	}
	body := "از گزینه‌های زیر استفاده کنید."
	if err == nil {
		body += fmt.Sprintf("\nموجودی کیف پول: <b>%d تومان</b>", user.BalanceToman)
	}
	rows := shopMenuRows()
	if trials, trialErr := shops.EnabledTrialPlans(); trialErr == nil && len(trials) > 0 {
		trialRows := make([][]telego.InlineKeyboardButton, 0, len(trials))
		for _, plan := range trials {
			trialRows = append(trialRows, tu.InlineKeyboardRow(
				shopPlanButton(plan, fmt.Sprintf("shop_trial:%d", plan.Id), "🎁 تست رایگان: "+plan.Name),
			))
		}
		rows = append(trialRows, rows...)
	}
	t.renderScreen(chatID, t.rootScreen("shop", body, rows...), delivery...)
}

func shopPlanButton(plan model.ShopPlan, callbackData, label string) telego.InlineKeyboardButton {
	btn := tu.InlineKeyboardButton(label).WithCallbackData(callbackData)
	if plan.PremiumEmoji == "" {
		return btn
	}
	if _, err := strconv.ParseInt(plan.PremiumEmoji, 10, 64); err == nil {
		btn.IconCustomEmojiID = plan.PremiumEmoji
	} else {
		btn.Text = plan.PremiumEmoji + " " + label
	}
	return btn
}

func (t *Balebot) screenShopPlans(chatID, userID int64, renewal bool) {
	shops := baleShops()
	plans, err := shops.EnabledPlans()
	if err != nil {
		t.sendNotice(chatID, "خطا در دریافت پلن‌ها: "+html.EscapeString(err.Error()))
		return
	}
	if len(plans) == 0 {
		t.renderScreen(chatID, t.newScreen("shop", "در حال حاضر پلن فعالی وجود ندارد.", t.backRow()))
		return
	}
	rows := make([][]telego.InlineKeyboardButton, 0, len(plans)+1)
	for _, plan := range plans {
		callback := "shop_plan:" + strconv.Itoa(plan.Id)
		if renewal {
			callback = "shop_rpl:" + strconv.Itoa(plan.Id)
		}
		label := fmt.Sprintf("%s — %d تومان", plan.Name, plan.PriceToman)
		rows = append(rows, tu.InlineKeyboardRow(shopPlanButton(plan, callback, label)))
	}
	rows = append(rows, t.backRow())
	title := "پلن مورد نظر برای خرید را انتخاب کنید:"
	if renewal {
		title = "ابتدا پلن تمدید را انتخاب کنید:"
	}
	t.renderScreen(chatID, t.newScreen("shop", title, rows...))
}

func (t *Balebot) screenShopRenewClients(chatID, userID int64, planID int) {
	shops := baleShops()
	if _, err := shops.Quote(userID, planID); err != nil {
		t.sendNotice(chatID, "این پلن دیگر فعال نیست.")
		return
	}
	clients, err := shops.ShopOwnedClients(userID)
	if err != nil || len(clients) == 0 {
		t.renderScreen(chatID, t.newScreen("shop", "سرویس متصل به این حساب تلگرام برای تمدید پیدا نشد.", t.backRow()))
		return
	}
	rows := make([][]telego.InlineKeyboardButton, 0, len(clients)+1)
	for _, client := range clients {
		data := fmt.Sprintf("shop_ri:%d:%d", planID, client.Id)
		rows = append(rows, tu.InlineKeyboardRow(tu.InlineKeyboardButton(client.Email).WithCallbackData(data)))
	}
	rows = append(rows, t.backRow())
	t.renderScreen(chatID, t.newScreen("shop", "سرویس خود را برای تمدید انتخاب کنید. فقط سرویس‌های متصل به حساب شما نمایش داده می‌شوند:", rows...))
}

func shopInvoiceText(quote *service.ShopQuote, renewalClient string) string {
	plan := quote.Plan
	var body strings.Builder
	body.WriteString("<b>پیش‌فاکتور</b>\n")
	fmt.Fprintf(&body, "پلن: <b>%s</b>\n", html.EscapeString(plan.Name))
	if plan.Description != "" {
		fmt.Fprintf(&body, "%s\n", html.EscapeString(plan.Description))
	}
	fmt.Fprintf(&body, "حجم: %s\nمدت: %d روز\n", common.FormatTraffic(plan.TrafficBytes), plan.DurationDays)
	if renewalClient != "" {
		fmt.Fprintf(&body, "سرویس: <code>%s</code>\n", html.EscapeString(renewalClient))
	}
	fmt.Fprintf(&body, "قیمت پایه: %d تومان\n", plan.PriceToman)
	if quote.DiscountPercent > 0 {
		fmt.Fprintf(&body, "تخفیف نماینده: %d%%\n", quote.DiscountPercent)
	}
	fmt.Fprintf(&body, "مبلغ نهایی: <b>%d تومان</b>", quote.AmountToman)
	return body.String()
}

func (t *Balebot) screenShopInvoice(chatID, userID int64, planID, clientID int) {
	shops := baleShops()
	quote, err := shops.Quote(userID, planID)
	if err != nil {
		t.sendNotice(chatID, "پلن انتخاب‌شده معتبر یا فعال نیست.")
		return
	}
	renewalClient := ""
	rows := [][]telego.InlineKeyboardButton{}
	config, _ := baleShopConfig()
	externalRows := func(balewData, gramData string) [][]telego.InlineKeyboardButton {
		out := make([][]telego.InlineKeyboardButton, 0, 2)
		if baleWalletReady(config) {
			out = append(out, tu.InlineKeyboardRow(
				tu.InlineKeyboardButton("💰 پرداخت با کیف پول بله").WithCallbackData(balewData),
			))
		}
		if strings.TrimSpace(config.GramWallet) != "" {
			out = append(out, tu.InlineKeyboardRow(
				tu.InlineKeyboardButton("💎 پرداخت با GRAM").WithCallbackData(gramData),
			))
		}
		return out
	}
	if clientID > 0 {
		clients := &service.ClientService{}
		record, err := clients.GetRecordByID(clientID)
		if err != nil || record.TgID != userID {
			t.sendNotice(chatID, "این سرویس متعلق به حساب تلگرام شما نیست.")
			return
		}
		renewalClient = record.Email
		rows = append(rows, tu.InlineKeyboardRow(
			tu.InlineKeyboardButton("💳 پرداخت از کیف پول").WithCallbackData(fmt.Sprintf("shop_rw:%d:%d", planID, clientID)),
			tu.InlineKeyboardButton("🧾 کارت به کارت").WithCallbackData(fmt.Sprintf("shop_rc:%d:%d", planID, clientID)),
		))
		rows = append(rows, externalRows(
			fmt.Sprintf("shop_renew_balew:%d:%d", planID, clientID),
			fmt.Sprintf("shop_rg:%d:%d", planID, clientID),
		)...)
	} else {
		rows = append(rows, tu.InlineKeyboardRow(
			tu.InlineKeyboardButton("💳 پرداخت از کیف پول").WithCallbackData(fmt.Sprintf("shop_bw:%d", planID)),
			tu.InlineKeyboardButton("🧾 کارت به کارت").WithCallbackData(fmt.Sprintf("shop_bc:%d", planID)),
		))
		rows = append(rows, externalRows(
			fmt.Sprintf("shop_balew:%d", planID),
			fmt.Sprintf("shop_bg:%d", planID),
		)...)
	}
	rows = append(rows, t.backRow())
	t.renderScreen(chatID, t.newScreen("shop", shopInvoiceText(quote, renewalClient), rows...))
}

func (t *Balebot) screenShopWallet(chatID, userID int64, username, firstName string) {
	user, err := (baleShops()).EnsureUser(userID, username, firstName)
	if err != nil {
		t.sendNotice(chatID, "خطا در دریافت کیف پول.")
		return
	}
	body := fmt.Sprintf("💳 <b>کیف پول</b>\nموجودی فعلی: <b>%d تومان</b>\n\nبرای شارژ با کارت‌به‌کارت، روی «افزایش کیف پول» بزنید و مبلغ را وارد کنید.", user.BalanceToman)
	rows := [][]telego.InlineKeyboardButton{
		tu.InlineKeyboardRow(tu.InlineKeyboardButton("➕ افزایش کیف پول").WithCallbackData("shop_topup")),
		t.backRow(),
	}
	t.renderScreen(chatID, t.newScreen("shop", body, rows...))
}

// shopCardPaymentText builds the card-to-card payment screen. The amount and
// card number are wrapped in <code> so tapping either copies it in Telegram;
// the instruction tells the buyer about both copy targets.
func shopCardPaymentText(title string, amount int64, cardNumber, cardHolder, footer string) string {
	body := fmt.Sprintf("%s\nمبلغ قابل پرداخت: <code>%d</code> تومان\n\nشماره کارت:\n<code>%s</code>\nبه نام: %s\n\n💡 با کلیک روی مبلغ، مبلغ کپی می‌شود و با کلیک روی شماره کارت، شماره کارت کپی می‌شود.\n⚠️ مبلغ را دقیقاً تا آخرین رقم واریز کنید؛ در غیر این صورت تأیید پرداخت به‌صورت خودکار انجام نمی‌شود و باید دستی بررسی شود.",
		title, amount, html.EscapeString(cardNumber), html.EscapeString(cardHolder))
	if footer != "" {
		body += "\n\n" + footer
	}
	return body
}

func (t *Balebot) startShopCardOrder(chatID int64, actor chatUser, request service.ShopOrderRequest) {
	shops := baleShops()
	config, err := baleShopConfig()
	if err != nil || strings.TrimSpace(config.CardNumber) == "" {
		t.sendNotice(chatID, "پرداخت کارت به کارت هنوز توسط مدیر تنظیم نشده است.")
		return
	}
	request.PaymentMethod = model.ShopPaymentCard
	order, err := shops.CreateOrder(request)
	if err != nil {
		t.sendNotice(chatID, "ایجاد سفارش ناموفق بود: "+html.EscapeString(err.Error()))
		return
	}
	userStateMgr.set(actor, shopReceiptState+strconv.Itoa(order.Id))
	body := shopCardPaymentText(fmt.Sprintf("🧾 <b>سفارش #%d</b>", order.Id),
		order.AmountToman, config.CardNumber, config.CardHolder,
		"پس از واریز، <b>عکس یا فایل رسید</b> را در همین گفتگو ارسال کنید.")
	t.cleanupShopMessages(chatID)
	t.renderScreen(chatID, t.newScreen("shop", body, t.backRow()))
}

func (t *Balebot) payShopWallet(chatID int64, request service.ShopOrderRequest) {
	shops := baleShops()
	request.PaymentMethod = model.ShopPaymentWallet
	order, err := shops.CreateOrder(request)
	if err != nil {
		message := "پرداخت از کیف پول انجام نشد: "
		if err == service.ErrShopInsufficientBalance {
			message = "موجودی کیف پول کافی نیست. ابتدا توسط مدیر کیف پول خود را شارژ کنید."
		} else {
			message += err.Error()
		}
		t.sendNotice(chatID, html.EscapeString(message))
		return
	}
	result, err := shops.FulfillOrder(order.Id)
	if result != nil && result.NeedRestart {
		t.xrayService.SetToNeedRestart()
	}
	if err != nil {
		message := "تحویل سفارش ناموفق بود."
		if result != nil && result.Order != nil && result.Order.Status == model.ShopStatusFailed {
			message += " مبلغ سفارش به کیف پول شما بازگردانده شد."
		}
		message += "\n" + err.Error()
		t.sendNotice(chatID, html.EscapeString(message))
		return
	}
	if result == nil || !result.Delivered {
		t.sendNotice(chatID, "این سفارش قبلاً پردازش شده است.")
		return
	}
	t.screenShopSuccess(chatID, result.Order, screenSendNew)
}

func (t *Balebot) shopSubscriptionText(email string) string {
	if email == "" {
		return ""
	}
	subURL, _, err := t.buildSubscriptionURLs(email)
	if err != nil || subURL == "" {
		return ""
	}
	return "\nاشتراک: <code>" + html.EscapeString(subURL) + "</code>"
}

func (t *Balebot) screenShopSuccess(chatID int64, order *model.ShopOrder, delivery ...screenDelivery) {
	if order == nil {
		return
	}
	// Delivery closes the payment loop: the paid invoice or pending notices are
	// no longer useful and only clutter the chat.
	defer t.cleanupShopMessages(chatID)
	if order.Type == model.ShopOrderTypeTopup {
		balance := int64(0)
		if user, err := (baleShops()).GetUser(order.BuyerTelegramID); err == nil {
			balance = user.BalanceToman
		}
		body := fmt.Sprintf("✅ <b>کیف پول شما شارژ شد</b>\nمبلغ شارژ: %d تومان\nموجودی جدید: <b>%d تومان</b>", order.AmountToman, balance)
		t.renderScreen(chatID, t.newScreen("shop", body, t.backRow()), delivery...)
		return
	}
	if order.Type == model.ShopOrderTypeRenew && order.DurationDays == 0 {
		body := fmt.Sprintf("✅ <b>حجم سرویس افزایش یافت</b>\nحجم اضافه‌شده: %s\nاعتبار سرویس: ۳۰ روز از زمان خرید", common.FormatTraffic(order.TrafficBytes))
		body += t.shopSubscriptionText(order.ClientEmail)
		rows := [][]telego.InlineKeyboardButton{t.backRow()}
		if order.ClientEmail != "" {
			rows = append([][]telego.InlineKeyboardButton{tu.InlineKeyboardRow(
				tu.InlineKeyboardButton("🔗 لینک‌های سرویس").WithCallbackData(t.encodeQuery("client_sub_links "+order.ClientEmail)),
				tu.InlineKeyboardButton("QR").WithCallbackData(t.encodeQuery("client_qr_links "+order.ClientEmail)),
			)}, rows...)
		}
		t.renderScreen(chatID, t.newScreen("shop", body, rows...), delivery...)
		return
	}
	body := fmt.Sprintf("✅ <b>سفارش #%d با موفقیت تحویل شد</b>\nپلن: %s\nحجم: %s\nمدت: %d روز",
		order.Id, html.EscapeString(order.PlanName), common.FormatTraffic(order.TrafficBytes), order.DurationDays)
	body += t.shopSubscriptionText(order.ClientEmail)
	rows := make([][]telego.InlineKeyboardButton, 0, 2)
	if order.ClientEmail != "" {
		body += "\nسرویس: <code>" + html.EscapeString(order.ClientEmail) + "</code>"
		rows = append(rows, tu.InlineKeyboardRow(
			tu.InlineKeyboardButton("🔗 لینک‌های سرویس").WithCallbackData(t.encodeQuery("client_sub_links "+order.ClientEmail)),
			tu.InlineKeyboardButton("QR").WithCallbackData(t.encodeQuery("client_qr_links "+order.ClientEmail)),
		))
	}
	rows = append(rows, t.backRow())
	t.renderScreen(chatID, t.newScreen("shop", body, rows...), delivery...)
}

// handleShopCallback owns every shop_ callback before the legacy admin/client
// router. Order and ownership checks live in ShopService, not in callback data.
func (t *Balebot) handleShopCallback(query *telego.CallbackQuery) bool {
	data := query.Data
	if !strings.HasPrefix(data, "shop_") {
		return false
	}
	chatID := query.From.ID
	if query.Message != nil {
		chatID = query.Message.GetChat().ID
	}
	parts := strings.Split(data, ":")
	numeric := func(index int) (int, bool) {
		if index >= len(parts) {
			return 0, false
		}
		value, err := strconv.Atoi(parts[index])
		return value, err == nil && value > 0
	}

	if parts[0] == "shop_approve" || parts[0] == "shop_reject" {
		if !checkAdmin(query.From.ID) {
			t.sendCallbackAnswerTgBot(query.ID, "فقط مدیر می‌تواند رسید را بررسی کند.")
			return true
		}
		orderID, ok := numeric(1)
		if !ok {
			t.sendCallbackAnswerTgBot(query.ID, "سفارش نامعتبر است.")
			return true
		}
		t.handleShopReviewCallback(query, orderID, parts[0] == "shop_approve")
		return true
	}
	if parts[0] == "shop_delete" || parts[0] == "shop_delete_ok" || parts[0] == "shop_delete_no" {
		if !checkAdmin(query.From.ID) {
			t.sendCallbackAnswerTgBot(query.ID, "فقط مدیر می‌تواند سفارش را حذف کند.")
			return true
		}
		orderID, ok := numeric(1)
		if !ok {
			t.sendCallbackAnswerTgBot(query.ID, "سفارش نامعتبر است.")
			return true
		}
		switch parts[0] {
		case "shop_delete":
			t.promptShopOrderDelete(query, chatID, orderID)
		case "shop_delete_ok":
			t.handleShopOrderDelete(query, orderID)
		default:
			t.cancelShopOrderDelete(query, chatID, orderID)
		}
		return true
	}
	if parts[0] == "shop_approve_manual" || parts[0] == "shop_approve_manual_ok" || parts[0] == "shop_approve_manual_no" {
		if !checkAdmin(query.From.ID) {
			t.sendCallbackAnswerTgBot(query.ID, "فقط مدیر می‌تواند سفارش را تأیید کند.")
			return true
		}
		orderID, ok := numeric(1)
		if !ok {
			t.sendCallbackAnswerTgBot(query.ID, "سفارش نامعتبر است.")
			return true
		}
		switch parts[0] {
		case "shop_approve_manual":
			t.promptShopOrderManualApprove(query, chatID, orderID)
		case "shop_approve_manual_ok":
			t.handleShopOrderManualApprove(query, orderID)
		default:
			t.clearShopReviewMarkup(query)
			t.sendCallbackAnswerTgBot(query.ID, "تأیید دستی لغو شد.")
		}
		return true
	}
	if parts[0] == "shop_smsok" {
		if !checkAdmin(query.From.ID) {
			t.sendCallbackAnswerTgBot(query.ID, "فقط مدیر می‌تواند واریز را بررسی کند.")
			return true
		}
		receiptID, okReceipt := numeric(1)
		orderID, okOrder := numeric(2)
		if !okReceipt || !okOrder {
			t.sendCallbackAnswerTgBot(query.ID, "درخواست نامعتبر است.")
			return true
		}
		t.handleShopSMSAssign(query, receiptID, orderID)
		return true
	}

	t.answerSilent(query.ID)
	if parts[0] == "shop_joincheck" {
		if t.enforceShopMembership(chatID, query.From.ID) {
			t.screenShopHome(chatID, query.From.ID)
		}
		return true
	}
	if !t.enforceShopMembership(chatID, query.From.ID) {
		return true
	}

	actor := callbackActor(query)
	_, _ = (baleShops()).EnsureUser(query.From.ID, query.From.Username, query.From.FirstName)
	switch parts[0] {
	case shopCallbackHome:
		t.screenShopHome(chatID, query.From.ID)
		t.cleanupShopMessages(chatID)
	case shopCallbackBuy:
		t.screenShopPlans(chatID, query.From.ID, false)
	case shopCallbackRenew:
		t.screenShopPlans(chatID, query.From.ID, true)
	case "shop_custom_volume":
		t.screenShopCustomClients(chatID, query.From.ID)
	case "shop_cvi":
		clientID, ok := numeric(1)
		if ok {
			userStateMgr.set(actor, shopCustomGBState+strconv.Itoa(clientID))
			t.renderScreen(chatID, t.newScreen("shop", "حجم مورد نیاز را به GB وارد کنید؛ مثلاً 50", t.backRow()))
		}
	case "shop_crw", "shop_crc", "shop_crbalew", "shop_crg", "shop_crx":
		clientID, okClient := numeric(1)
		gigabytes, okGB := numeric(2)
		if okClient && okGB {
			paymentMethod := model.ShopPaymentWallet
			switch parts[0] {
			case "shop_crc":
				paymentMethod = model.ShopPaymentCard
			case "shop_crbalew":
				paymentMethod = model.ShopPaymentBaleWallet
			case "shop_crg", "shop_crx":
				paymentMethod = model.ShopPaymentGram
			}
			t.startShopCustomPayment(chatID, query.From, clientID, gigabytes, paymentMethod)
		}
	case shopCallbackWallet:
		t.screenShopWallet(chatID, query.From.ID, query.From.Username, query.From.FirstName)
	case "shop_topup":
		userStateMgr.set(actor, shopTopupAmountState)
		t.renderScreen(chatID, t.newScreen("shop", "مبلغ شارژ کیف پول را به تومان وارد کنید (فقط عدد صحیح):", t.backRow()))
	case shopCallbackServices:
		t.screenClientHome(chatID, query.From.ID)
	case shopCallbackAddOld:
		userStateMgr.set(actor, shopAddOldState)
		t.renderScreen(chatID, t.newScreen("shop",
			"🔗 لینک اشتراک سرویس قدیمی خود را بفرستید.\n\nلینک کامل اشتراک (مثلاً <code>https://…/sub/xxxx</code>) را ارسال کنید تا این سرویس به سرویس‌های شما اضافه شود.",
			t.backRow()))
	case "shop_trial":
		planID, ok := numeric(1)
		if !ok {
			return true
		}
		t.handleShopTrial(chatID, query.From, planID)
	case "shop_plan":
		if id, ok := numeric(1); ok {
			t.screenShopInvoice(chatID, query.From.ID, id, 0)
		}
	case "shop_rpl":
		if id, ok := numeric(1); ok {
			t.screenShopRenewClients(chatID, query.From.ID, id)
		}
	case "shop_ri":
		planID, okPlan := numeric(1)
		clientID, okClient := numeric(2)
		if okPlan && okClient {
			t.screenShopInvoice(chatID, query.From.ID, planID, clientID)
		}
	case "shop_bw", "shop_bc", "shop_bg", "shop_bx", "shop_rw", "shop_rc", "shop_rg", "shop_rx":
		planID, ok := numeric(1)
		if !ok {
			return true
		}
		request := service.ShopOrderRequest{
			BuyerTelegramID: query.From.ID, BuyerUsername: query.From.Username,
			BuyerFirstName: query.From.FirstName, PlanId: planID, Type: model.ShopOrderTypePurchase,
		}
		if strings.HasPrefix(parts[0], "shop_r") {
			clientID, valid := numeric(2)
			if !valid {
				return true
			}
			request.Type = model.ShopOrderTypeRenew
			request.ClientId = clientID
		}
		switch parts[0] {
		case "shop_bw", "shop_rw":
			t.payShopWallet(chatID, request)
		case "shop_bc", "shop_rc":
			t.startShopCardOrder(chatID, actor, request)
		case "shop_bg", "shop_rg", "shop_bx", "shop_rx":
			t.startShopGramOrder(chatID, request)
		}
	case "shop_balew", "shop_renew_balew":
		planID, ok := numeric(1)
		if !ok {
			return true
		}
		request := service.ShopOrderRequest{
			BuyerTelegramID: query.From.ID, BuyerUsername: query.From.Username,
			BuyerFirstName: query.From.FirstName, PlanId: planID, Type: model.ShopOrderTypePurchase,
		}
		if parts[0] == "shop_renew_balew" {
			clientID, valid := numeric(2)
			if !valid {
				return true
			}
			request.Type = model.ShopOrderTypeRenew
			request.ClientId = clientID
		}
		t.startBaleWalletOrder(chatID, request)
	case "shop_tu":
		if len(parts) != 3 {
			return true
		}
		amount, err := strconv.ParseInt(parts[2], 10, 64)
		if err != nil || amount <= 0 {
			t.sendNotice(chatID, "مبلغ نامعتبر است.")
			return true
		}
		method := parts[1]
		switch method {
		case "crypto":
			method = model.ShopPaymentGram
		case "balew":
			method = model.ShopPaymentBaleWallet
		}
		if method != model.ShopPaymentCard && method != model.ShopPaymentBaleWallet && method != model.ShopPaymentGram {
			return true
		}
		t.startShopTopupMethod(chatID, query.From, amount, method)
	case "shop_gc", "shop_cc":
		orderID, ok := numeric(1)
		if ok {
			t.handleShopGramCheck(chatID, query.From.ID, orderID)
		}
	default:
		t.sendCallbackAnswerTgBot(query.ID, "عملیات نامعتبر است.")
	}
	return true
}

func (t *Balebot) screenShopCustomClients(chatID, userID int64) {
	clients, err := (baleShops()).ShopOwnedClients(userID)
	if err != nil || len(clients) == 0 {
		t.renderScreen(chatID, t.newScreen("shop", "سرویس متصل به این حساب تلگرام برای افزایش حجم پیدا نشد.", t.backRow()))
		return
	}
	rows := make([][]telego.InlineKeyboardButton, 0, len(clients)+1)
	for _, client := range clients {
		rows = append(rows, tu.InlineKeyboardRow(
			tu.InlineKeyboardButton(client.Email).WithCallbackData(fmt.Sprintf("shop_cvi:%d", client.Id)),
		))
	}
	rows = append(rows, t.backRow())
	t.renderScreen(chatID, t.newScreen("shop", "سرویس مورد نظر برای افزایش حجم را انتخاب کنید:", rows...))
}

func (t *Balebot) handleShopCustomGB(message *telego.Message, actor chatUser, state string) {
	clientID, err := strconv.Atoi(strings.TrimPrefix(state, shopCustomGBState))
	if err != nil || clientID <= 0 || message.From == nil {
		userStateMgr.clear(actor)
		return
	}
	gigabytes, err := strconv.Atoi(strings.ReplaceAll(strings.TrimSpace(message.Text), ",", ""))
	if err != nil || gigabytes <= 0 {
		t.sendNotice(message.Chat.ID, "حجم را فقط به صورت عدد صحیح بر حسب GB وارد کنید؛ مثلاً 50.")
		return
	}
	basePrice, amount, discount, err := (baleShops()).CustomVolumeQuote(message.From.ID, int64(clientID), gigabytes)
	if err != nil {
		t.sendNotice(message.Chat.ID, html.EscapeString(err.Error()))
		return
	}
	userStateMgr.clear(actor)
	body := fmt.Sprintf("📦 <b>پیش‌فاکتور افزایش حجم</b>\nحجم درخواستی: <b>%d GB</b>\nقیمت هر GB: %d تومان\nقیمت پایه: %d تومان", gigabytes, basePrice/int64(gigabytes), basePrice)
	if discount > 0 {
		body += fmt.Sprintf("\nتخفیف نماینده: %d%%", discount)
	}
	body += fmt.Sprintf("\nمبلغ نهایی: <b>%d تومان</b>", amount)
	rows := [][]telego.InlineKeyboardButton{
		tu.InlineKeyboardRow(
			tu.InlineKeyboardButton("💳 پرداخت از کیف پول").WithCallbackData(fmt.Sprintf("shop_crw:%d:%d", clientID, gigabytes)),
			tu.InlineKeyboardButton("🧾 کارت به کارت").WithCallbackData(fmt.Sprintf("shop_crc:%d:%d", clientID, gigabytes)),
		),
	}
	if config, configErr := baleShopConfig(); configErr == nil {
		if baleWalletReady(config) {
			rows = append(rows, tu.InlineKeyboardRow(
				tu.InlineKeyboardButton("💰 پرداخت با کیف پول بله").WithCallbackData(fmt.Sprintf("shop_crbalew:%d:%d", clientID, gigabytes)),
			))
		}
		if strings.TrimSpace(config.GramWallet) != "" {
			rows = append(rows, tu.InlineKeyboardRow(
				tu.InlineKeyboardButton("💎 پرداخت با GRAM").WithCallbackData(fmt.Sprintf("shop_crg:%d:%d", clientID, gigabytes)),
			))
		}
	}
	rows = append(rows, t.backRow())
	t.renderScreen(message.Chat.ID, t.newScreen("shop", body, rows...))
}

func (t *Balebot) startShopCustomPayment(chatID int64, buyer telego.User, clientID, gigabytes int, paymentMethod string) {
	shops := baleShops()
	if paymentMethod == model.ShopPaymentBaleWallet {
		config, configErr := baleShopConfig()
		if configErr != nil {
			t.sendNotice(chatID, "خطا در دریافت تنظیمات فروشگاه.")
			return
		}
		if !baleWalletReady(config) {
			t.sendNotice(chatID, "پرداخت با کیف پول بله توسط مدیر غیرفعال شده است.")
			return
		}
	}
	order, err := shops.CreateCustomVolumeOrder(buyer.ID, buyer.Username, buyer.FirstName, clientID, gigabytes, paymentMethod)
	if err != nil {
		t.sendNotice(chatID, "ایجاد سفارش افزایش حجم ناموفق بود: "+html.EscapeString(err.Error()))
		return
	}
	if paymentMethod == model.ShopPaymentWallet {
		result, err := shops.FulfillOrder(order.Id)
		if result != nil && result.NeedRestart {
			t.xrayService.SetToNeedRestart()
		}
		if err != nil {
			t.sendNotice(chatID, "تحویل سفارش ناموفق بود: "+html.EscapeString(err.Error()))
			return
		}
		if result == nil || !result.Delivered {
			t.sendNotice(chatID, "این سفارش قبلاً پردازش شده است.")
			return
		}
		t.screenShopSuccess(chatID, result.Order, screenSendNew)
		return
	}

	config, err := baleShopConfig()
	if err != nil {
		t.sendNotice(chatID, "خطا در دریافت تنظیمات فروشگاه.")
		return
	}
	switch paymentMethod {
	case model.ShopPaymentBaleWallet:
		title := fmt.Sprintf("%s — افزایش حجم", config.ShopName)
		description := fmt.Sprintf("افزایش %d GB حجم سرویس %s", gigabytes, order.ClientEmail)
		t.sendBaleWalletInvoice(chatID, order, config, title, description, "افزایش حجم")
		return
	case model.ShopPaymentGram:
		if strings.TrimSpace(config.GramWallet) == "" {
			t.sendNotice(chatID, "پرداخت GRAM هنوز توسط مدیر تنظیم نشده است.")
			return
		}
		t.sendGramInvoice(chatID, order, config)
		return
	}
	if strings.TrimSpace(config.CardNumber) == "" {
		t.sendNotice(chatID, "پرداخت کارت به کارت هنوز توسط مدیر تنظیم نشده است.")
		return
	}
	actor := chatUser{chatID: chatID, userID: buyer.ID}
	userStateMgr.set(actor, shopReceiptState+strconv.Itoa(order.Id))
	body := shopCardPaymentText(fmt.Sprintf("🧾 <b>سفارش افزایش حجم #%d</b>", order.Id),
		order.AmountToman, config.CardNumber, config.CardHolder,
		"پس از واریز، <b>عکس یا فایل رسید</b> را در همین گفتگو ارسال کنید.")
	t.renderScreen(chatID, t.newScreen("shop", body, t.backRow()))
}

func (t *Balebot) handleShopTrial(chatID int64, buyer telego.User, planID int) {
	shops := baleShops()
	order, err := shops.CreateTrialOrder(buyer.ID, buyer.Username, buyer.FirstName, planID)
	if err != nil {
		if err == service.ErrShopTrialAlreadyClaimed {
			t.sendNotice(chatID, "شما قبلاً تست رایگان دریافت کرده‌اید. هر کاربر فقط یک‌بار در تمام عمرش می‌تواند تست رایگان بگیرد.")
		} else {
			t.sendNotice(chatID, "ساخت تست رایگان ناموفق بود: "+html.EscapeString(err.Error()))
		}
		return
	}
	result, err := shops.FulfillOrder(order.Id)
	if result != nil && result.NeedRestart {
		t.xrayService.SetToNeedRestart()
	}
	if err != nil {
		_ = shops.ReleaseTrialClaim(order.Id)
		t.sendNotice(chatID, "تحویل تست رایگان ناموفق بود؛ می‌توانید دوباره تلاش کنید: "+html.EscapeString(err.Error()))
		return
	}
	if result == nil || !result.Delivered {
		t.sendNotice(chatID, "این تست قبلاً پردازش شده است.")
		return
	}
	t.screenShopSuccess(chatID, result.Order, screenSendNew)
}

func (t *Balebot) handleShopTopupAmount(message *telego.Message, actor chatUser) {
	if message.From == nil {
		userStateMgr.clear(actor)
		return
	}
	amount, err := strconv.ParseInt(strings.ReplaceAll(strings.TrimSpace(message.Text), ",", ""), 10, 64)
	if err != nil || amount <= 0 {
		t.sendNotice(message.Chat.ID, "مبلغ نامعتبر است؛ فقط یک عدد صحیح مثبت به تومان وارد کنید.")
		return
	}
	config, err := baleShopConfig()
	if err != nil {
		t.sendNotice(message.Chat.ID, "خطا در دریافت تنظیمات فروشگاه.")
		return
	}
	userStateMgr.clear(actor)
	rows := make([][]telego.InlineKeyboardButton, 0, 4)
	if strings.TrimSpace(config.CardNumber) != "" {
		rows = append(rows, tu.InlineKeyboardRow(
			tu.InlineKeyboardButton("🧾 کارت به کارت").WithCallbackData(fmt.Sprintf("shop_tu:card:%d", amount)),
		))
	}
	if baleWalletReady(config) {
		rows = append(rows, tu.InlineKeyboardRow(
			tu.InlineKeyboardButton("💰 پرداخت با کیف پول بله").WithCallbackData(fmt.Sprintf("shop_tu:balew:%d", amount)),
		))
	}
	if strings.TrimSpace(config.GramWallet) != "" {
		rows = append(rows, tu.InlineKeyboardRow(
			tu.InlineKeyboardButton("💎 پرداخت با GRAM").WithCallbackData(fmt.Sprintf("shop_tu:gram:%d", amount)),
		))
	}
	rows = append(rows, t.backRow())
	body := fmt.Sprintf("💳 <b>شارژ کیف پول</b>\nمبلغ: <b>%d تومان</b>\n\nروش پرداخت را انتخاب کنید:", amount)
	t.renderScreen(message.Chat.ID, t.newScreen("shop", body, rows...))
}

// subscriptionTokenFromInput turns a pasted subscription link into the subId the
// panel stores. Users copy the whole URL, sometimes with a trailing slash or a
// query string; only the last path segment is the token.
func subscriptionTokenFromInput(input string) string {
	text := strings.TrimSpace(input)
	text = strings.Trim(text, "<>\"' \t\r\n")
	if text == "" {
		return ""
	}
	if i := strings.IndexAny(text, "?#"); i >= 0 {
		text = text[:i]
	}
	text = strings.TrimRight(text, "/")
	if strings.Contains(text, "://") {
		if parsed, err := url.Parse(text); err == nil {
			text = strings.TrimRight(parsed.Path, "/")
		}
	}
	if i := strings.LastIndex(text, "/"); i >= 0 {
		text = text[i+1:]
	}
	text = strings.TrimSpace(text)
	// A sentence is not a token: a real SubID never carries whitespace, so this
	// keeps a pasted message from being mistaken for one and burning an attempt.
	if strings.ContainsAny(text, " \t\r\n") {
		return ""
	}
	return text
}

// handleShopAddOld binds an existing subscription to the sender: holding the
// link is the proof of ownership, so the same claim an invite uses applies.
func (t *Balebot) handleShopAddOld(message *telego.Message, actor chatUser) {
	if message.From == nil {
		userStateMgr.clear(actor)
		return
	}
	token := subscriptionTokenFromInput(message.Text)
	if token == "" {
		// Keep the state: an empty or unrelated message is a retry, not a cancel.
		t.sendNotice(message.Chat.ID, "❗ لینک معتبر نیست. لطفاً لینک کامل اشتراک خود را بفرستید؛ مثلاً <code>https://…/sub/xxxx</code>")
		return
	}
	userStateMgr.clear(actor)
	if !t.allowInviteAttempt(message.From) {
		t.sendNotice(message.Chat.ID, t.I18nBot("tgbot.messages.inviteRateLimited"))
		return
	}
	outcome, records, bindErr := t.resolveAndBindInvite(token, message.From.ID)
	switch outcome {
	case inviteBindable:
		if bindErr != nil {
			logger.Warning("tgbot: adding an old service failed:", bindErr)
			t.sendNotice(message.Chat.ID, t.I18nBot("tgbot.answers.errorOperation"))
			return
		}
		t.sendNotice(message.Chat.ID, t.I18nBot("tgbot.messages.inviteBound", "Email=="+recordEmails(records)))
		t.screenClientHome(message.Chat.ID, message.From.ID)
	case inviteAlreadyOwned:
		t.sendNotice(message.Chat.ID, "ℹ️ این سرویس از قبل به حساب تلگرام شما متصل است: <code>"+html.EscapeString(recordEmails(records))+"</code>")
	default:
		// Unknown and already-claimed tokens share one reply, so a prober cannot
		// tell a valid SubID from an invalid one.
		t.sendNotice(message.Chat.ID, t.I18nBot("tgbot.messages.inviteInvalid"))
	}
}

func shopReceiptFile(message *telego.Message) (fileID string, isPhoto bool) {
	if message == nil {
		return "", false
	}
	if len(message.Photo) > 0 {
		return message.Photo[len(message.Photo)-1].FileID, true
	}
	if message.Document != nil {
		return message.Document.FileID, false
	}
	return "", false
}

func shopOrderStatusLabel(status string) string {
	switch status {
	case model.ShopStatusAwaitingPayment:
		return "در انتظار پرداخت"
	case model.ShopStatusAwaitingReceipt:
		return "در انتظار رسید"
	case model.ShopStatusPendingReview:
		return "در انتظار بررسی"
	case model.ShopStatusProcessing:
		return "در حال پردازش"
	case model.ShopStatusFulfilling:
		return "در حال تحویل"
	case model.ShopStatusCompleted:
		return "تکمیل‌شده"
	case model.ShopStatusRejected:
		return "ردشده"
	case model.ShopStatusFailed:
		return "ناموفق"
	default:
		if strings.TrimSpace(status) == "" {
			return "—"
		}
		return html.EscapeString(status)
	}
}

func shopOrderTypeLabel(orderType string) string {
	switch orderType {
	case model.ShopOrderTypePurchase:
		return "خرید"
	case model.ShopOrderTypeRenew:
		return "تمدید / افزایش حجم"
	case model.ShopOrderTypeTopup:
		return "شارژ کیف پول"
	case model.ShopOrderTypeTrial:
		return "تست رایگان"
	default:
		if strings.TrimSpace(orderType) == "" {
			return "—"
		}
		return html.EscapeString(orderType)
	}
}

func (t *Balebot) handleShopReceipt(message *telego.Message, actor chatUser, state string) {
	requestedID, _ := strconv.Atoi(strings.TrimPrefix(state, shopReceiptState))
	if message.From == nil {
		userStateMgr.clear(actor)
		return
	}
	fileID, isPhoto := shopReceiptFile(message)
	if fileID == "" {
		t.sendNotice(message.Chat.ID, "لطفاً رسید را به صورت عکس یا فایل ارسال کنید.")
		return
	}
	shops := baleShops()
	var order *model.ShopOrder
	var attachErr error
	changed := false
	tryOrder := func(id int) bool {
		if id <= 0 {
			return false
		}
		got, didChange, err := shops.AttachReceipt(id, message.From.ID, fileID, message.Chat.ID, message.MessageID)
		switch {
		case err == nil:
			order, changed, attachErr = got, didChange, nil
			return true
		case errors.Is(err, service.ErrShopOrderNotPending):
			// The buyer owns this card order but it is already closed: still
			// hand the photo to the admins so they can review the payment.
			if got != nil && got.Id > 0 {
				order, changed, attachErr = got, false, err
				return true
			}
			return false
		case errors.Is(err, gorm.ErrRecordNotFound):
			return false
		default:
			logger.Warningf("Failed to attach receipt to shop order %d: %v", id, err)
			return false
		}
	}

	found := tryOrder(requestedID)
	if !found {
		// The in-memory conversation state is lost on restart, after an hour,
		// or when the buyer taps another button. Match the buyer's latest card
		// order instead of silently dropping the receipt photo.
		latest, err := shops.LatestCardOrderForReceipt(message.From.ID, time.Now().UnixMilli())
		if err == nil && latest != nil && latest.Id > 0 {
			found = tryOrder(latest.Id)
		} else if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
			logger.Warning("Failed to find a card order for a receipt:", err)
		}
	}
	userStateMgr.clear(actor)

	if !found {
		// Even without a matching order the photo must reach the admins: they
		// can identify the buyer from the caption and review it manually.
		sent := t.forwardShopReceipt(nil, message, fileID, isPhoto, "")
		if sent > 0 {
			t.sendNotice(message.Chat.ID, "رسید دریافت شد و برای مدیر ارسال گردید. سفارش مرتبطی پیدا نشد؛ مدیر به‌صورت دستی بررسی می‌کند.")
		} else {
			logger.Warningf("Shop receipt from buyer %d could not be delivered to any admin", message.From.ID)
			t.sendNotice(message.Chat.ID, "رسید دریافت شد اما ارسال آن به مدیر در این لحظه ناموفق بود. لطفاً کمی بعد دوباره ارسال کنید.")
		}
		return
	}

	if attachErr == nil && !changed {
		t.sendNotice(message.Chat.ID, "رسید این سفارش قبلاً ثبت شده است.")
		return
	}
	if errors.Is(attachErr, service.ErrShopOrderNotPending) &&
		order.ReceiptFileID == fileID && order.ReceiptMessageID == message.MessageID {
		t.sendNotice(message.Chat.ID, fmt.Sprintf("رسید این سفارش قبلاً ثبت شده است. وضعیت فعلی: %s.", shopOrderStatusLabel(order.Status)))
		return
	}

	note := ""
	if errors.Is(attachErr, service.ErrShopOrderNotPending) {
		note = fmt.Sprintf("⚠️ این سفارش دیگر در انتظار رسید نیست (وضعیت: %s)؛ رسید خریدار فقط برای اطلاع مدیر ارسال شد.", shopOrderStatusLabel(order.Status))
	} else if order.SmsReceiptId > 0 {
		note = "ℹ️ این سفارش از طریق پیامک بانکی تأیید شده بود؛ عکس رسید ارسالی خریدار نیز برای بررسی پیوست شد."
	}
	sent := t.forwardShopReceipt(order, message, fileID, isPhoto, note)
	if sent == 0 {
		logger.Errorf("Shop receipt was recorded for order %d but could not be delivered to any admin", order.Id)
		t.sendNotice(message.Chat.ID, fmt.Sprintf("رسید سفارش #%d ثبت شد، اما ارسال آن به مدیر در این لحظه ناموفق بود. سفارش در فهرست بررسی مدیر قرار دارد.", order.Id))
		return
	}
	if errors.Is(attachErr, service.ErrShopOrderNotPending) {
		t.sendNotice(message.Chat.ID, fmt.Sprintf("رسید سفارش #%d برای مدیر ارسال شد. وضعیت فعلی سفارش: %s.", order.Id, shopOrderStatusLabel(order.Status)))
		return
	}
	t.sendNotice(message.Chat.ID, fmt.Sprintf("رسید سفارش #%d ثبت شد و برای مدیر ارسال گردید. نتیجه بررسی اطلاع داده می‌شود.", order.Id))
}

func shopReceiptCaption(order *model.ShopOrder, source *telego.Message, note string) string {
	if order == nil {
		buyer := "خریدار"
		buyerID := int64(0)
		if source != nil && source.From != nil {
			if name := strings.TrimSpace(source.From.FirstName); name != "" {
				buyer = html.EscapeString(name)
			}
			buyerID = source.From.ID
		}
		return fmt.Sprintf("🧾 رسید بدون سفارش مرتبط\nخریدار: %s (%d)\nعکس یا فایل رسید از خریدار دریافت شد.", buyer, buyerID)
	}
	buyer := strings.TrimSpace(html.EscapeString(order.BuyerFirstName))
	if buyer == "" {
		buyer = "—"
	}
	plan := strings.TrimSpace(html.EscapeString(order.PlanName))
	if plan == "" {
		plan = "—"
	}
	caption := fmt.Sprintf("🧾 رسید سفارش #%d\nخریدار: %s (%d)\nپلن: %s\nنوع: %s\nمبلغ: %d تومان\nتخفیف: %d%%\nوضعیت: %s",
		order.Id, buyer, order.BuyerTelegramID, plan, shopOrderTypeLabel(order.Type),
		order.AmountToman, order.DiscountPercent, shopOrderStatusLabel(order.Status))
	if note != "" {
		caption += "\n" + note
	}
	return caption
}

func shopReceiptReplyMarkup(order *model.ShopOrder) telego.ReplyMarkup {
	if order == nil || order.Status != model.ShopStatusPendingReview {
		return nil
	}
	return tu.InlineKeyboard(tu.InlineKeyboardRow(
		tu.InlineKeyboardButton("✅ تأیید و تحویل").WithCallbackData(fmt.Sprintf("shop_approve:%d", order.Id)),
		tu.InlineKeyboardButton("❌ رد رسید").WithCallbackData(fmt.Sprintf("shop_reject:%d", order.Id)),
	))
}

// sendShopReceiptToAdmin delivers the actual receipt to one administrator.
// Sending by file_id is tried first because it does not depend on the buyer's
// message staying in their chat; then CopyMessage, then a text alert so the
// review buttons are never lost silently.
type receiptAdminTarget struct {
	chatID   int64
	threadID int
}

// receiptAdminTargets returns the configured admins for receipt delivery. The
// in-memory list is written when the bot starts; if it is empty (for example a
// settings change that has not restarted this instance yet) read the same
// tgBotChatId setting directly so a receipt is never silently dropped.
func (t *Balebot) receiptAdminTargets() []receiptAdminTarget {
	tgBotMutex.Lock()
	ids := slices.Clone(adminIds)
	topics := make(map[int64]int, len(adminTopics))
	for chatID, topic := range adminTopics {
		topics[chatID] = topic
	}
	tgBotMutex.Unlock()
	if len(ids) == 0 {
		raw, err := t.settingService.GetBaleBotChatId()
		if err != nil || strings.TrimSpace(raw) == "" {
			return nil
		}
		parsed, parsedTopics, err := parseAdminChats(raw)
		if err != nil {
			logger.Warningf("Failed to parse tgBotChatId for receipt delivery: %v", err)
			return nil
		}
		ids = parsed
		if len(topics) == 0 {
			topics = parsedTopics
		}
	}
	targets := make([]receiptAdminTarget, 0, len(ids))
	for _, chatID := range ids {
		targets = append(targets, receiptAdminTarget{chatID: chatID, threadID: topics[chatID]})
	}
	return targets
}

func sendShopReceiptToAdmin(bot *telego.Bot, adminID int64, threadID int, source *telego.Message, fileID string, isPhoto bool, caption string, markup telego.ReplyMarkup) int {
	if isPhoto {
		ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
		sent, err := bot.SendPhoto(ctx, &telego.SendPhotoParams{
			ChatID: tu.ID(adminID), MessageThreadID: threadID,
			Photo: tu.FileFromID(fileID), Caption: caption, ParseMode: "HTML", ReplyMarkup: markup,
		})
		cancel()
		if err == nil && sent != nil {
			return sent.MessageID
		}
		logger.Warningf("Failed to send shop receipt photo to admin %d: %v", adminID, err)
	} else {
		ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
		sent, err := bot.SendDocument(ctx, &telego.SendDocumentParams{
			ChatID: tu.ID(adminID), MessageThreadID: threadID,
			Document: tu.FileFromID(fileID), Caption: caption, ParseMode: "HTML", ReplyMarkup: markup,
		})
		cancel()
		if err == nil && sent != nil {
			return sent.MessageID
		}
		logger.Warningf("Failed to send shop receipt document to admin %d: %v", adminID, err)
	}

	if source != nil && source.Chat.ID != 0 && source.MessageID > 0 {
		ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
		sent, err := bot.CopyMessage(ctx, &telego.CopyMessageParams{
			ChatID: tu.ID(adminID), MessageThreadID: threadID,
			FromChatID: tu.ID(source.Chat.ID), MessageID: source.MessageID,
			Caption: caption, ParseMode: "HTML", ReplyMarkup: markup,
		})
		cancel()
		if err == nil && sent != nil {
			return sent.MessageID
		}
		logger.Warningf("Failed to copy shop receipt to admin %d: %v", adminID, err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	sent, err := bot.SendMessage(ctx, &telego.SendMessageParams{
		ChatID: tu.ID(adminID), MessageThreadID: threadID,
		Text:      caption + "\n\n⚠️ ارسال عکس یا فایل رسید در این لحظه ممکن نشد؛ لطفاً رسید را در چت خریدار بررسی کنید.",
		ParseMode: "HTML", ReplyMarkup: markup,
	})
	cancel()
	if err == nil && sent != nil {
		return sent.MessageID
	}
	logger.Errorf("Failed to deliver shop receipt alert to admin %d: %v", adminID, err)
	return 0
}

func (t *Balebot) forwardShopReceipt(order *model.ShopOrder, source *telego.Message, fileID string, isPhoto bool, note string) int {
	bot := liveBot()
	if bot == nil || source == nil {
		logger.Warning("Cannot forward a shop receipt: Telegram bot is not connected")
		return 0
	}
	admins := t.receiptAdminTargets()
	if len(admins) == 0 {
		orderID := 0
		if order != nil {
			orderID = order.Id
		}
		logger.Warningf("Cannot forward shop receipt for order %d: no admin chat is configured", orderID)
		return 0
	}
	caption := shopReceiptCaption(order, source, note)
	markup := shopReceiptReplyMarkup(order)
	sentCount := 0
	for _, admin := range admins {
		messageID := sendShopReceiptToAdmin(bot, admin.chatID, admin.threadID, source, fileID, isPhoto, caption, markup)
		if messageID <= 0 {
			continue
		}
		if order != nil && order.Id > 0 {
			t.trackOrderMessage(order.Id, admin.chatID, messageID, "receipt_review")
		}
		sentCount++
	}
	if sentCount == 0 {
		logger.Errorf("Failed to forward shop receipt to all %d configured admin chats", len(admins))
	}
	return sentCount
}

// clearShopReviewMarkup removes the approve/reject buttons after a decision.
// Telegram may deliver a callback without a message object (inline_message_id),
// so this must never dereference query.Message unconditionally.
func (t *Balebot) clearShopReviewMarkup(query *telego.CallbackQuery) {
	if query == nil {
		return
	}
	if query.Message != nil {
		t.editMessageCallbackTgBot(query.Message.GetChat().ID, query.Message.GetMessageID(), &telego.InlineKeyboardMarkup{})
		return
	}
	if query.InlineMessageID == "" {
		return
	}
	bot := liveBot()
	if bot == nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	_, err := bot.EditMessageReplyMarkup(ctx, &telego.EditMessageReplyMarkupParams{
		InlineMessageID: query.InlineMessageID,
		ReplyMarkup:     &telego.InlineKeyboardMarkup{},
	})
	if err != nil && !isTelegramNotModifiedError(err) {
		logger.Warning(err)
	}
}

func (t *Balebot) handleShopReviewCallback(query *telego.CallbackQuery, orderID int, approve bool) {
	shops := baleShops()
	if !approve {
		order, changed, err := shops.RejectReceipt(orderID)
		if err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				t.sendCallbackAnswerTgBot(query.ID, "این سفارش پیدا نشد یا قبلاً حذف شده است.")
				t.removeShopOrderMessages(orderID, query)
				return
			}
			t.sendCallbackAnswerTgBot(query.ID, err.Error())
			return
		}
		if changed {
			t.sendCallbackAnswerTgBot(query.ID, "رسید رد شد.")
			t.removeShopOrderMessages(orderID, query)
			t.sendPersistentNotice(order.BuyerTelegramID, fmt.Sprintf("❌ رسید سفارش #%d رد شد. در صورت نیاز با مدیر تماس بگیرید.", order.Id))
		} else {
			t.sendCallbackAnswerTgBot(query.ID, "این سفارش قبلاً بسته شده است: "+order.Status)
			t.removeShopOrderMessages(orderID, query)
		}
		return
	}

	result, err := shops.ApproveReceipt(orderID)
	if result != nil && result.NeedRestart {
		t.xrayService.SetToNeedRestart()
	}
	if err != nil {
		t.sendCallbackAnswerTgBot(query.ID, "تحویل ناموفق: "+err.Error())
		if result != nil && result.Order != nil {
			if result.Order.Status != model.ShopStatusPendingReview && result.Order.Status != model.ShopStatusAwaitingReceipt {
				t.removeShopOrderMessages(orderID, query)
			}
			t.sendPersistentNotice(result.Order.BuyerTelegramID, fmt.Sprintf("تحویل سفارش #%d پس از تأیید رسید ناموفق بود: %s", orderID, html.EscapeString(err.Error())))
		} else if result != nil {
			t.removeShopOrderMessages(orderID, query)
		}
		return
	}
	if result == nil || result.Order == nil {
		t.sendCallbackAnswerTgBot(query.ID, "سفارش پیدا نشد.")
		t.removeShopOrderMessages(orderID, query)
		return
	}
	if !result.Delivered {
		t.sendCallbackAnswerTgBot(query.ID, "سفارش قبلاً پردازش شده است: "+result.Order.Status)
		t.removeShopOrderMessages(orderID, query)
		return
	}
	t.sendCallbackAnswerTgBot(query.ID, "رسید تأیید و سفارش تحویل شد.")
	t.removeShopOrderMessages(orderID, query)
	t.screenShopSuccess(result.Order.BuyerTelegramID, result.Order, screenSendNew)
}

// editShopActionMessage rewrites an order notification in place. It reports
// whether the edit succeeded so the caller can fall back to a fresh message.
func (t *Balebot) editShopActionMessage(chatID int64, messageID int, text string, markup *telego.InlineKeyboardMarkup) bool {
	bot := liveBot()
	if bot == nil || messageID == 0 {
		return false
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	_, err := bot.EditMessageText(ctx, &telego.EditMessageTextParams{
		ChatID:      tu.ID(chatID),
		MessageID:   messageID,
		Text:        text,
		ParseMode:   "HTML",
		ReplyMarkup: markup,
	})
	if err != nil {
		if !isTelegramNotModifiedError(err) {
			logger.Warning("Failed to edit shop order notification: ", err)
		}
		return false
	}
	return true
}

// promptShopOrderDelete turns the reminder itself into a confirmation, so the
// confirmed action removes that one message instead of leaving the reminder
// and a separate prompt behind in the bot chat.
func (t *Balebot) promptShopOrderDelete(query *telego.CallbackQuery, chatID int64, orderID int) {
	order, err := (baleShops()).GetOrder(orderID)
	if err != nil {
		t.removeShopOrderMessages(orderID, query)
		t.sendCallbackAnswerTgBot(query.ID, "سفارش پیدا نشد یا قبلاً حذف شده است.")
		return
	}
	text := fmt.Sprintf(
		"⚠️ حذف سفارش <b>#%d</b>\nخریدار: %s (%d)\nمبلغ: <b>%d تومان</b>\n\nاین عمل قابل بازگشت نیست و خریدار در تلگرام مطلع می‌شود.",
		order.Id, escapeSMSField(order.BuyerFirstName), order.BuyerTelegramID, order.AmountToman)
	markup := tu.InlineKeyboard(
		tu.InlineKeyboardRow(
			tu.InlineKeyboardButton("🗑 بله، حذف شود").WithCallbackData(fmt.Sprintf("shop_delete_ok:%d", order.Id)),
			tu.InlineKeyboardButton("انصراف").WithCallbackData(fmt.Sprintf("shop_delete_no:%d", order.Id)),
		),
	)
	edited := false
	if query.Message != nil {
		msgChatID := query.Message.GetChat().ID
		msgID := query.Message.GetMessageID()
		edited = t.editShopActionMessage(msgChatID, msgID, text, markup)
		if edited {
			t.trackOrderMessage(orderID, msgChatID, msgID, "delete_confirm")
		}
	}
	if !edited && t.sendOrderMessageToChat(orderID, chatID, "delete_confirm", text, markup) == 0 {
		t.sendCallbackAnswerTgBot(query.ID, "ارسال پیام تأیید ناموفق بود.")
		return
	}
	t.sendCallbackAnswerTgBot(query.ID, "برای حذف، تأیید را بزنید.")
}

func (t *Balebot) handleShopOrderDelete(query *telego.CallbackQuery, orderID int) {
	order, err := (baleShops()).DeleteOrder(orderID)
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			t.removeShopOrderMessages(orderID, query)
			t.sendCallbackAnswerTgBot(query.ID, "این سفارش قبلاً حذف شده است.")
			return
		}
		if errors.Is(err, service.ErrShopOrderInFlight) {
			t.sendCallbackAnswerTgBot(query.ID, "سفارش در حال پردازش یا تحویل است و قابل حذف نیست.")
			return
		}
		t.sendCallbackAnswerTgBot(query.ID, "حذف ناموفق: "+err.Error())
		return
	}
	t.sendCallbackAnswerTgBot(query.ID, fmt.Sprintf("🗑 سفارش #%d حذف شد.", order.Id))
	t.removeShopOrderMessages(orderID, query)
	NotifyShopOrderDeleted(order)
}

// cancelShopOrderDelete restores the reminder text and buttons after the
// administrator backs out of the delete confirmation.
func (t *Balebot) cancelShopOrderDelete(query *telego.CallbackQuery, chatID int64, orderID int) {
	order, err := (baleShops()).GetOrder(orderID)
	if err != nil || order.PaymentMethod != model.ShopPaymentCard || order.PaidAt != 0 ||
		(order.Status != model.ShopStatusAwaitingReceipt && order.Status != model.ShopStatusPendingReview) {
		t.removeShopOrderMessages(orderID, query)
		t.sendCallbackAnswerTgBot(query.ID, "این سفارش دیگر در انتظار اقدام نیست.")
		return
	}
	if query.Message != nil {
		msgChatID := query.Message.GetChat().ID
		msgID := query.Message.GetMessageID()
		if t.editShopActionMessage(msgChatID, msgID,
			shopOrderReminderText(order), shopOrderReminderMarkup(order)) {
			t.trackOrderMessage(orderID, msgChatID, msgID, "reminder")
			t.sendCallbackAnswerTgBot(query.ID, "حذف لغو شد.")
			return
		}
	}
	t.removeShopOrderMessages(orderID, query)
	if t.sendOrderMessageToChat(orderID, chatID, "reminder",
		shopOrderReminderText(order), shopOrderReminderMarkup(order)) > 0 {
		t.sendCallbackAnswerTgBot(query.ID, "حذف لغو شد.")
		return
	}
	t.sendCallbackAnswerTgBot(query.ID, "حذف لغو شد.")
}

// promptShopOrderManualApprove asks for explicit confirmation before a card
// order with no receipt/SMS is approved manually. The reminder only offers
// this when the administrator may have checked the payment outside the panel.
func (t *Balebot) promptShopOrderManualApprove(query *telego.CallbackQuery, chatID int64, orderID int) {
	order, err := (baleShops()).GetOrder(orderID)
	if err != nil {
		t.removeShopOrderMessages(orderID, query)
		t.sendCallbackAnswerTgBot(query.ID, "سفارش پیدا نشد.")
		return
	}
	if order.PaymentMethod != model.ShopPaymentCard || order.PaidAt != 0 ||
		(order.Status != model.ShopStatusAwaitingReceipt && order.Status != model.ShopStatusPendingReview) {
		if order.Status != model.ShopStatusAwaitingReceipt && order.Status != model.ShopStatusPendingReview {
			t.removeShopOrderMessages(orderID, query)
		}
		t.sendCallbackAnswerTgBot(query.ID, "این سفارش قابل تأیید دستی نیست؛ وضعیت فعلی: "+order.Status)
		return
	}
	text := fmt.Sprintf(
		"⚠️ تأیید دستی سفارش <b>#%d</b>\nخریدار: %s (%d)\nمبلغ: <b>%d تومان</b>\n\nاین سفارش رسید یا پیامک واریز ثبت‌شده ندارد. فقط اگر پرداخت را خودتان بررسی کرده‌اید تأیید کنید؛ سرویس برای خریدار تحویل و در تلگرام مطلع می‌شود.",
		order.Id, escapeSMSField(order.BuyerFirstName), order.BuyerTelegramID, order.AmountToman)
	markup := tu.InlineKeyboard(
		tu.InlineKeyboardRow(
			tu.InlineKeyboardButton("✅ بله، تأیید و تحویل").WithCallbackData(fmt.Sprintf("shop_approve_manual_ok:%d", order.Id)),
			tu.InlineKeyboardButton("انصراف").WithCallbackData(fmt.Sprintf("shop_approve_manual_no:%d", order.Id)),
		),
	)
	if t.sendOrderMessageToChat(orderID, chatID, "manual_confirm", text, markup) == 0 {
		t.sendCallbackAnswerTgBot(query.ID, "ارسال پیام تأیید ناموفق بود.")
		return
	}
	t.sendCallbackAnswerTgBot(query.ID, "برای تأیید دستی، تأیید را بزنید.")
}

func (t *Balebot) handleShopOrderManualApprove(query *telego.CallbackQuery, orderID int) {
	result, err := (baleShops()).ApproveOrderManually(orderID)
	if result != nil && result.NeedRestart {
		t.xrayService.SetToNeedRestart()
	}
	if err != nil {
		if result != nil && result.Order != nil {
			if result.Order.Status != model.ShopStatusAwaitingReceipt && result.Order.Status != model.ShopStatusPendingReview {
				t.removeShopOrderMessages(orderID, query)
			}
			t.sendCallbackAnswerTgBot(query.ID, "تحویل ناموفق: "+err.Error())
			NotifyShopOrderApprovalFailed(result.Order, err)
			return
		}
		if result != nil {
			t.removeShopOrderMessages(orderID, query)
		}
		t.sendCallbackAnswerTgBot(query.ID, "تحویل ناموفق: "+err.Error())
		return
	}
	if result == nil || result.Order == nil {
		t.sendCallbackAnswerTgBot(query.ID, "سفارش پیدا نشد.")
		t.removeShopOrderMessages(orderID, query)
		return
	}
	if !result.Delivered {
		t.sendCallbackAnswerTgBot(query.ID, "سفارش قبلاً پردازش شده است: "+result.Order.Status)
		t.removeShopOrderMessages(orderID, query)
		return
	}
	t.sendCallbackAnswerTgBot(query.ID, "سفارش به‌صورت دستی تأیید و تحویل شد.")
	t.removeShopOrderMessages(orderID, query)
	NotifyShopOrderApproved(result.Order)
}

// handleShopSMSAssign applies an admin's choice when one forwarded bank SMS
// matched several same-amount orders, then delivers the chosen order.
func (t *Balebot) handleShopSMSAssign(query *telego.CallbackQuery, receiptID, orderID int) {
	shops := baleShops()
	result, err := shops.AssignSMSReceipt(receiptID, orderID)
	if result != nil && result.NeedRestart {
		t.xrayService.SetToNeedRestart()
	}
	if err != nil {
		if result != nil && result.Order != nil {
			if result.Order.Status != model.ShopStatusAwaitingReceipt && result.Order.Status != model.ShopStatusPendingReview {
				t.removeShopOrderMessages(orderID, query)
			}
			t.sendCallbackAnswerTgBot(query.ID, "تحویل ناموفق: "+err.Error())
			if result.Order.Status == model.ShopStatusFailed {
				t.sendPersistentNotice(result.Order.BuyerTelegramID, fmt.Sprintf(
					"واریز شما تأیید شد اما تحویل سفارش #%d ناموفق بود. مدیر بررسی می‌کند.", orderID))
			}
			return
		}
		if result != nil {
			t.removeShopOrderMessages(orderID, query)
		}
		t.sendCallbackAnswerTgBot(query.ID, "تحویل ناموفق: "+err.Error())
		return
	}
	if result == nil || result.Order == nil {
		t.sendCallbackAnswerTgBot(query.ID, "سفارش پیدا نشد.")
		t.removeShopOrderMessages(orderID, query)
		return
	}
	if !result.Delivered {
		t.sendCallbackAnswerTgBot(query.ID, "سفارش قبلاً پردازش شده است: "+result.Order.Status)
		t.removeShopOrderMessages(orderID, query)
		return
	}
	t.sendCallbackAnswerTgBot(query.ID, "واریز تطبیق داده شد و سفارش تحویل شد.")
	t.removeShopOrderMessages(orderID, query)
	t.screenShopSuccess(result.Order.BuyerTelegramID, result.Order, screenSendNew)
}
