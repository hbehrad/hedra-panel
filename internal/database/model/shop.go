package model

import "gorm.io/gorm"

const (
	ShopPlatformTelegram = "telegram"
	ShopPlatformBale     = "bale"
)

// NormalizeShopPlatform keeps legacy rows/tests (empty platform) on Telegram.
func NormalizeShopPlatform(platform string) string {
	if platform == ShopPlatformBale {
		return ShopPlatformBale
	}
	return ShopPlatformTelegram
}

// ShopPlan is an administrator-defined, ready-to-sell service specification.
// TrafficBytes is stored as bytes (despite the legacy TotalGB field name used by
// clients) and PriceToman is an integer amount in Toman.
type ShopPlan struct {
	Id           int    `json:"id" gorm:"primaryKey;autoIncrement"`
	Platform     string `json:"platform" gorm:"column:platform;default:'telegram';not null;index"`
	Name         string `json:"name" gorm:"not null"`
	Description  string `json:"description" gorm:"default:''"`
	TrafficBytes int64  `json:"trafficBytes" gorm:"not null"`
	DurationDays int    `json:"durationDays" gorm:"not null"`
	PriceToman   int64  `json:"priceToman" gorm:"not null"`
	GroupId      int    `json:"groupId" gorm:"column:group_id;index;not null"`
	ClientGroup  string `json:"clientGroup" gorm:"column:client_group;default:''"`
	LimitIP      int    `json:"limitIp" gorm:"column:limit_ip;default:0"`
	LimitHwid    int    `json:"limitHwid" gorm:"column:limit_hwid;default:0"`
	SortOrder    int    `json:"sortOrder" gorm:"column:sort_order;default:0;index"`
	PremiumEmoji string `json:"premiumEmoji" gorm:"column:premium_emoji;default:''"`
	Enable       bool   `json:"enable" gorm:"default:true;index"`
	IsTrial      bool   `json:"isTrial" gorm:"column:is_trial;default:false;index"`
	CreatedAt    int64  `json:"createdAt" gorm:"autoCreateTime:milli"`
	UpdatedAt    int64  `json:"updatedAt" gorm:"autoUpdateTime:milli"`
}

func (ShopPlan) TableName() string { return "shop_plans" }

func (p *ShopPlan) BeforeCreate(tx *gorm.DB) error {
	p.Platform = NormalizeShopPlatform(p.Platform)
	return nil
}

// ShopUser is a Telegram customer's wallet. TelegramID is the identity used by
// the bot; no panel username/password or second bot identity is involved.
type ShopUser struct {
	Id           int    `json:"id" gorm:"primaryKey;autoIncrement"`
	Platform     string `json:"platform" gorm:"column:platform;default:'telegram';not null;uniqueIndex:idx_shop_users_platform_telegram_id,priority:1"`
	TelegramID   int64  `json:"telegramId" gorm:"column:telegram_id;not null;uniqueIndex:idx_shop_users_platform_telegram_id,priority:2"`
	Username     string `json:"username" gorm:"default:''"`
	FirstName    string `json:"firstName" gorm:"column:first_name;default:''"`
	BalanceToman int64  `json:"balanceToman" gorm:"column:balance_toman;not null;default:0"`
	CreatedAt    int64  `json:"createdAt" gorm:"autoCreateTime:milli"`
	UpdatedAt    int64  `json:"updatedAt" gorm:"autoUpdateTime:milli"`
}

func (ShopUser) TableName() string { return "shop_users" }

func (u *ShopUser) BeforeCreate(tx *gorm.DB) error {
	u.Platform = NormalizeShopPlatform(u.Platform)
	return nil
}

const (
	ShopOrderTypePurchase = "purchase"
	ShopOrderTypeRenew    = "renew"
	ShopOrderTypeTrial    = "trial"
	ShopOrderTypeTopup    = "topup"

	ShopPaymentWallet = "wallet"
	ShopPaymentCard   = "card"
	ShopPaymentStars  = "stars"
	// ShopPaymentGram is a direct transfer to the shop's TON wallet, identified
	// by a unique per-order memo. No payment processor sits in the middle.
	ShopPaymentGram = "gram"
	// ShopPaymentBaleWallet is a Bale wallet (کیف پول بله) charge. It runs the
	// same sendInvoice/pre_checkout_query/successful_payment flow as Telegram
	// Stars but is priced in Rial (IRR) with the bot's Bale wallet provider
	// token, and only exists on the Bale platform.
	ShopPaymentBaleWallet = "bale_wallet"

	ShopStatusAwaitingPayment = "awaiting_payment"
	ShopStatusAwaitingReceipt = "awaiting_receipt"
	ShopStatusPendingReview   = "pending_review"
	ShopStatusProcessing      = "processing"
	ShopStatusFulfilling      = "fulfilling"
	ShopStatusCompleted       = "completed"
	ShopStatusRejected        = "rejected"
	ShopStatusFailed          = "failed"
)

// ShopOrder keeps every commercial and fulfillment value needed to deliver an
// approved order. Plan and price fields are snapshots: callback data and later
// plan edits can never change the amount or service that was sold.
type ShopOrder struct {
	Id               int    `json:"id" gorm:"primaryKey;autoIncrement"`
	Platform         string `json:"platform" gorm:"column:platform;default:'telegram';not null;index"`
	ShopUserId       int    `json:"shopUserId" gorm:"column:shop_user_id;index"`
	BuyerTelegramID  int64  `json:"buyerTelegramId" gorm:"column:buyer_telegram_id;index;not null"`
	BuyerUsername    string `json:"buyerUsername" gorm:"column:buyer_username;default:''"`
	BuyerFirstName   string `json:"buyerFirstName" gorm:"column:buyer_first_name;default:''"`
	PlanId           int    `json:"planId" gorm:"column:plan_id;index"`
	PlanName         string `json:"planName" gorm:"column:plan_name"`
	PlanDescription  string `json:"planDescription" gorm:"column:plan_description"`
	TrafficBytes     int64  `json:"trafficBytes" gorm:"column:traffic_bytes"`
	DurationDays     int    `json:"durationDays" gorm:"column:duration_days"`
	GroupId          int    `json:"groupId" gorm:"column:group_id"`
	ClientGroup      string `json:"clientGroup" gorm:"column:client_group"`
	LimitIP          int    `json:"limitIp" gorm:"column:limit_ip;default:0"`
	LimitHwid        int    `json:"limitHwid" gorm:"column:limit_hwid;default:0"`
	SortOrder        int    `json:"sortOrder" gorm:"column:sort_order;default:0"`
	PremiumEmoji     string `json:"premiumEmoji" gorm:"column:premium_emoji;default:''"`
	BasePriceToman   int64  `json:"basePriceToman" gorm:"column:base_price_toman"`
	DiscountPercent  int    `json:"discountPercent" gorm:"column:discount_percent;default:0"`
	AmountToman      int64  `json:"amountToman" gorm:"column:amount_toman"`
	ResellerId       int    `json:"resellerId" gorm:"column:reseller_id;default:0"`
	Type             string `json:"type" gorm:"index"`
	PaymentMethod    string `json:"paymentMethod" gorm:"column:payment_method"`
	ClientId         int    `json:"clientId" gorm:"column:client_id;index"`
	ClientEmail      string `json:"clientEmail" gorm:"column:client_email"`
	Status           string `json:"status" gorm:"index"`
	ReceiptFileID    string `json:"receiptFileId" gorm:"column:receipt_file_id"`
	ReceiptChatID    int64  `json:"receiptChatId" gorm:"column:receipt_chat_id"`
	ReceiptMessageID int    `json:"receiptMessageId" gorm:"column:receipt_message_id"`
	// External-payment snapshots. Amount and rate stay as decimal strings so a
	// live quote never loses precision to a float or a later market movement.
	PaymentCurrency  string `json:"paymentCurrency" gorm:"column:payment_currency;default:''"`
	PaymentAmount    string `json:"paymentAmount" gorm:"column:payment_amount;default:''"`
	PaymentRateRls   string `json:"paymentRateRls" gorm:"column:payment_rate_rls;default:''"`
	PaymentInvoiceID string `json:"paymentInvoiceId" gorm:"column:payment_invoice_id;index"`
	PaymentMemo      string `json:"paymentMemo" gorm:"column:payment_memo;index"`
	PaymentChargeID  string `json:"paymentChargeId" gorm:"column:payment_charge_id;index"`
	// SmsReceiptId links a card order to the bank SMS that confirmed its deposit.
	// It stays 0 for orders paid with a forwarded receipt or by hand.
	SmsReceiptId int `json:"smsReceiptId" gorm:"column:sms_receipt_id;default:0;index"`
	// SmsReminderAt is the last time the owner got a pending card-order
	// reminder, so an unapproved or unreceived order can be reminded again
	// after the interval configured in the panel.
	SmsReminderAt int64  `json:"smsReminderAt" gorm:"column:sms_reminder_at;default:0"`
	PaymentURL    string `json:"paymentUrl" gorm:"column:payment_url;default:''"`
	PaidAsset     string `json:"paidAsset" gorm:"column:paid_asset;default:''"`
	PaidAmount    string `json:"paidAmount" gorm:"column:paid_amount;default:''"`
	Error         string `json:"error" gorm:"default:''"`
	PaidAt        int64  `json:"paidAt" gorm:"column:paid_at;default:0"`
	ApprovedAt    int64  `json:"approvedAt" gorm:"column:approved_at;default:0"`
	RejectedAt    int64  `json:"rejectedAt" gorm:"column:rejected_at;default:0"`
	CompletedAt   int64  `json:"completedAt" gorm:"column:completed_at;default:0"`
	RefundedAt    int64  `json:"refundedAt" gorm:"column:refunded_at;default:0"`
	RefundAmount  int64  `json:"refundAmountToman" gorm:"column:refund_amount_toman;default:0"`
	CreatedAt     int64  `json:"createdAt" gorm:"autoCreateTime:milli;index"`
	UpdatedAt     int64  `json:"updatedAt" gorm:"autoUpdateTime:milli"`
}

func (ShopOrder) TableName() string { return "shop_orders" }

func (o *ShopOrder) BeforeCreate(tx *gorm.DB) error {
	o.Platform = NormalizeShopPlatform(o.Platform)
	return nil
}

// ShopPaymentClaim is the exactly-once ledger for a provider-confirmed payment.
// The unique order row stops duplicate delivery and the provider charge row
// stops one external charge from ever being attached to two orders.
type ShopPaymentClaim struct {
	Id               int    `json:"id" gorm:"primaryKey;autoIncrement"`
	OrderId          int    `json:"orderId" gorm:"column:order_id;uniqueIndex;not null"`
	Provider         string `json:"provider" gorm:"index;not null"`
	ProviderChargeID string `json:"providerChargeId" gorm:"column:provider_charge_id;uniqueIndex;not null"`
	CreatedAt        int64  `json:"createdAt" gorm:"autoCreateTime:milli"`
}

func (ShopPaymentClaim) TableName() string { return "shop_payment_claims" }

// ShopOrderMessage records an administrator-chat message the bot sent about one
// order (reminder, delete/approval confirmation, receipt review). Keeping the
// chat and message ids lets a panel delete or a Telegram tap remove every
// related message, not only the single tapped one, and lets the reminder job
// retry cleanup after a crash or an unreachable Telegram API.
type ShopOrderMessage struct {
	Id        int    `json:"id" gorm:"primaryKey;autoIncrement"`
	Platform  string `json:"platform" gorm:"column:platform;default:'telegram';not null;index"`
	OrderId   int    `json:"orderId" gorm:"column:order_id;uniqueIndex:idx_shop_order_message_target,priority:1;not null"`
	ChatId    int64  `json:"chatId" gorm:"column:chat_id;uniqueIndex:idx_shop_order_message_target,priority:2;not null"`
	MessageId int    `json:"messageId" gorm:"column:message_id;uniqueIndex:idx_shop_order_message_target,priority:3;not null"`
	Kind      string `json:"kind" gorm:"column:kind;default:''"`
	CreatedAt int64  `json:"createdAt" gorm:"autoCreateTime:milli"`
	UpdatedAt int64  `json:"updatedAt" gorm:"autoUpdateTime:milli"`
}

func (ShopOrderMessage) TableName() string { return "shop_order_messages" }

func (m *ShopOrderMessage) BeforeCreate(tx *gorm.DB) error {
	m.Platform = NormalizeShopPlatform(m.Platform)
	return nil
}

const (
	ShopSMSStatusProcessing   = "processing"
	ShopSMSStatusDelivered    = "delivered"
	ShopSMSStatusPendingAdmin = "pending_admin"
	ShopSMSStatusAmbiguous    = "ambiguous"
	ShopSMSStatusUnmatched    = "unmatched"
	ShopSMSStatusRejected     = "rejected"
	ShopSMSStatusFailed       = "failed"
	ShopSMSStatusInvalid      = "invalid"
)

// ShopSMSReceipt is the audit and replay ledger for a bank SMS forwarded by the
// owner's phone. Hash is the normalized message, so a retry from the phone is
// acknowledged without matching a second order.
type ShopSMSReceipt struct {
	Id          int    `json:"id" gorm:"primaryKey;autoIncrement"`
	Hash        string `json:"hash" gorm:"uniqueIndex;not null"`
	Sender      string `json:"sender" gorm:"default:''"`
	RawText     string `json:"rawText" gorm:"type:text"`
	Reference   string `json:"reference" gorm:"default:''"`
	SMSDate     string `json:"smsDate" gorm:"column:sms_date;default:''"`
	AmountRial  int64  `json:"amountRial" gorm:"column:amount_rial;default:0"`
	AmountToman int64  `json:"amountToman" gorm:"column:amount_toman;default:0"`
	BalanceRial int64  `json:"balanceRial" gorm:"column:balance_rial;default:0"`
	OrderId     int    `json:"orderId" gorm:"column:order_id;index;default:0"`
	Status      string `json:"status" gorm:"index"`
	Note        string `json:"note" gorm:"type:text"`
	CreatedAt   int64  `json:"createdAt" gorm:"autoCreateTime:milli;index"`
}

func (ShopSMSReceipt) TableName() string { return "shop_sms_receipts" }

// ShopTrialClaim is a permanent, unique lifetime marker. Orders may be deleted
// or plans edited, but a Telegram ID can never receive a second free trial.
type ShopTrialClaim struct {
	Id          int    `json:"id" gorm:"primaryKey;autoIncrement"`
	Platform    string `json:"platform" gorm:"column:platform;default:'telegram';not null;uniqueIndex:idx_shop_trial_claims_platform_telegram_id,priority:1"`
	TelegramID  int64  `json:"telegramId" gorm:"column:telegram_id;not null;uniqueIndex:idx_shop_trial_claims_platform_telegram_id,priority:2"`
	OrderId     int    `json:"orderId" gorm:"column:order_id;index"`
	ClientId    int    `json:"clientId" gorm:"column:client_id;index"`
	ClientEmail string `json:"clientEmail" gorm:"column:client_email"`
	CreatedAt   int64  `json:"createdAt" gorm:"autoCreateTime:milli"`
}

func (ShopTrialClaim) TableName() string { return "shop_trial_claims" }

func (c *ShopTrialClaim) BeforeCreate(tx *gorm.DB) error {
	c.Platform = NormalizeShopPlatform(c.Platform)
	return nil
}
