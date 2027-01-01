package service

import (
	"errors"
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"

	"github.com/mhsanaei/3x-ui/v3/internal/database"
	"github.com/mhsanaei/3x-ui/v3/internal/database/model"
	"github.com/mhsanaei/3x-ui/v3/internal/logger"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

var (
	ErrShopInsufficientBalance = errors.New("insufficient wallet balance")
	ErrShopOrderNotPending     = errors.New("order is not awaiting this action")
	ErrShopOrderInFlight       = errors.New("order cannot be deleted while it is being processed")
	ErrShopNotOwner            = errors.New("client is not bound to this Telegram user")
	ErrShopInvalidRenewal      = errors.New("client cannot be renewed by a ready plan")
)

// ShopConfig is stored in the existing settings table under shopCardNumber,
// shopCardHolder and shopCurrency. The existing tgBotToken/tgBotChatId settings
// remain the only Telegram bot credentials and administrator list.
type ShopConfig struct {
	ShopName        string  `json:"shopName"`
	CardNumber      string  `json:"cardNumber"`
	CardHolder      string  `json:"cardHolder"`
	Currency        string  `json:"currency"`
	PerGBPriceToman int64   `json:"perGBPriceToman"`
	MinCustomGB     int     `json:"minCustomGB"`
	StarUSD         float64 `json:"starUSD"`
	StarsEnabled    bool    `json:"starsEnabled"`
	GramWallet      string  `json:"gramWallet"`
	GramApiKey      string  `json:"gramApiKey"`
	// Bale wallet payment (کیف پول بله): the bot's wallet provider token from
	// @botfather (ble.ir/botfather). Only the Bale shop offers this rail; the
	// invoice is priced in Rial (IRR).
	BaleWalletEnabled bool   `json:"baleWalletEnabled"`
	BaleWalletToken   string `json:"baleWalletToken"`
	// Bank SMS confirmation: the owner's Android phone forwards each deposit
	// SMS to the panel, which matches the amount to one pending card order.
	SmsEnabled         bool   `json:"smsEnabled"`
	SmsToken           string `json:"smsToken"`
	SmsAutoDeliver     bool   `json:"smsAutoDeliver"`
	SmsAmountUnit      string `json:"smsAmountUnit"`
	SmsWindowHours     int    `json:"smsWindowHours"`
	SmsReminderEnabled bool   `json:"smsReminderEnabled"`
	SmsReminderMinutes int    `json:"smsReminderMinutes"`
}

type ShopQuote struct {
	Plan            model.ShopPlan
	DiscountPercent int
	AmountToman     int64
	ResellerId      int
}

type ShopOrderRequest struct {
	Platform        string
	BuyerTelegramID int64
	BuyerUsername   string
	BuyerFirstName  string
	PlanId          int
	Type            string
	PaymentMethod   string
	ClientId        int
}

type ShopFulfillmentResult struct {
	Order       *model.ShopOrder
	NeedRestart bool
	Delivered   bool
}

// ShopService contains all shop state transitions. FulfillFunc is an optional
// test seam; production uses the real client creation/renewal implementation.
// Platform isolates Telegram and Bale commerce: an empty Platform is Telegram,
// so every existing caller keeps its current behavior.
type ShopService struct {
	Platform    string
	FulfillFunc func(order *model.ShopOrder) (needRestart bool, err error)
}

// platform returns the normalized commerce platform of this service instance.
func (s *ShopService) platform() string { return model.NormalizeShopPlatform(s.Platform) }

// isBale reports whether this instance serves the Bale shop.
func (s *ShopService) isBale() bool { return s.platform() == model.ShopPlatformBale }

func (s *ShopService) db() *gorm.DB { return database.GetDB() }

// buyerIDForRecord reads the ownership id of a client record for this shop's
// platform: Telegram orders bind tg_id, Bale orders bind bale_id.
func (s *ShopService) buyerIDForRecord(record *model.ClientRecord) int64 {
	if record == nil {
		return 0
	}
	if s.isBale() {
		return record.BaleID
	}
	return record.TgID
}

func (s *ShopService) GetConfig() (ShopConfig, error) {
	settings := &SettingService{}
	shopName, err := settings.getString("shopName")
	if err != nil {
		return ShopConfig{}, err
	}
	shopName = strings.TrimSpace(shopName)
	if shopName == "" {
		shopName = "HEDRA Shop"
	}
	cardNumber, err := settings.getString("shopCardNumber")
	if err != nil {
		return ShopConfig{}, err
	}
	cardHolder, err := settings.getString("shopCardHolder")
	if err != nil {
		return ShopConfig{}, err
	}
	currency, err := settings.getString("shopCurrency")
	if err != nil {
		return ShopConfig{}, err
	}
	currency = strings.TrimSpace(currency)
	if currency == "" {
		currency = "Toman"
	}
	perGBText, err := settings.getString("shopPerGBPriceToman")
	if err != nil {
		return ShopConfig{}, err
	}
	perGBPrice, err := strconv.ParseInt(strings.TrimSpace(perGBText), 10, 64)
	if err != nil || perGBPrice <= 0 {
		perGBPrice = 5000
	}
	minCustomGB, err := strconv.Atoi(strings.TrimSpace(func() string {
		value, _ := settings.getString("shopMinCustomGB")
		return value
	}()))
	if err != nil || minCustomGB <= 0 {
		minCustomGB = 1
	}
	starUSD, err := strconv.ParseFloat(strings.TrimSpace(func() string {
		value, _ := settings.getString("shopStarUSD")
		return value
	}()), 64)
	if err != nil || starUSD <= 0 || math.IsNaN(starUSD) || math.IsInf(starUSD, 0) {
		starUSD = 0.013
	}
	// Stars stay available for shops that never stored the switch (older
	// installs and fresh configs); only an explicit "false" turns them off.
	starsEnabled := true
	if raw, rawErr := settings.getString("shopStarsEnabled"); rawErr == nil && strings.TrimSpace(raw) != "" {
		if parsed, parseErr := strconv.ParseBool(strings.TrimSpace(raw)); parseErr == nil {
			starsEnabled = parsed
		}
	}
	gramWallet, err := settings.getString("shopGramWallet")
	if err != nil {
		return ShopConfig{}, err
	}
	gramApiKey, err := settings.getString("shopGramApiKey")
	if err != nil {
		return ShopConfig{}, err
	}
	// Bale wallet payment is off until the owner stores a provider token: an
	// empty token can never produce a chargeable Bale invoice.
	baleWalletEnabled := false
	if raw, rawErr := settings.getString("shopBaleWalletEnabled"); rawErr == nil && strings.TrimSpace(raw) != "" {
		if parsed, parseErr := strconv.ParseBool(strings.TrimSpace(raw)); parseErr == nil {
			baleWalletEnabled = parsed
		}
	}
	baleWalletToken, err := settings.getString("shopBaleWalletToken")
	if err != nil {
		return ShopConfig{}, err
	}
	// Bank SMS confirmation is off until the owner stores a token: an empty
	// token must never turn the public webhook into an open endpoint.
	smsEnabled := false
	if raw, rawErr := settings.getString("shopSmsEnabled"); rawErr == nil && strings.TrimSpace(raw) != "" {
		if parsed, parseErr := strconv.ParseBool(strings.TrimSpace(raw)); parseErr == nil {
			smsEnabled = parsed
		}
	}
	smsToken, err := settings.getString("shopSmsToken")
	if err != nil {
		return ShopConfig{}, err
	}
	smsAutoDeliver := true
	if raw, rawErr := settings.getString("shopSmsAutoDeliver"); rawErr == nil && strings.TrimSpace(raw) != "" {
		if parsed, parseErr := strconv.ParseBool(strings.TrimSpace(raw)); parseErr == nil {
			smsAutoDeliver = parsed
		}
	}
	smsAmountUnit := strings.ToLower(strings.TrimSpace(func() string {
		value, _ := settings.getString("shopSmsAmountUnit")
		return value
	}()))
	if smsAmountUnit != "toman" {
		smsAmountUnit = "rial"
	}
	smsWindowHours := 24
	if raw, rawErr := settings.getString("shopSmsWindowHours"); rawErr == nil {
		if parsed, parseErr := strconv.Atoi(strings.TrimSpace(raw)); parseErr == nil && parsed > 0 {
			smsWindowHours = parsed
		}
	}
	if smsWindowHours > 720 {
		smsWindowHours = 720
	}
	// Pending card-order reminders are on by default for stores that enable
	// bank SMS confirmation; the interval is configurable from the panel.
	smsReminderEnabled := true
	if raw, rawErr := settings.getString("shopSmsReminderEnabled"); rawErr == nil && strings.TrimSpace(raw) != "" {
		if parsed, parseErr := strconv.ParseBool(strings.TrimSpace(raw)); parseErr == nil {
			smsReminderEnabled = parsed
		}
	}
	smsReminderMinutes := 15
	if raw, rawErr := settings.getString("shopSmsReminderMinutes"); rawErr == nil {
		if parsed, parseErr := strconv.Atoi(strings.TrimSpace(raw)); parseErr == nil && parsed > 0 {
			smsReminderMinutes = parsed
		}
	}
	if smsReminderMinutes > 1440 {
		smsReminderMinutes = 1440
	}
	return ShopConfig{
		ShopName: shopName, CardNumber: cardNumber, CardHolder: cardHolder, Currency: currency,
		PerGBPriceToman: perGBPrice, MinCustomGB: minCustomGB,
		StarUSD: starUSD, StarsEnabled: starsEnabled, GramWallet: strings.TrimSpace(gramWallet), GramApiKey: strings.TrimSpace(gramApiKey),
		BaleWalletEnabled: baleWalletEnabled, BaleWalletToken: strings.TrimSpace(baleWalletToken),
		SmsEnabled: smsEnabled, SmsToken: strings.TrimSpace(smsToken), SmsAutoDeliver: smsAutoDeliver,
		SmsAmountUnit: smsAmountUnit, SmsWindowHours: smsWindowHours,
		SmsReminderEnabled: smsReminderEnabled, SmsReminderMinutes: smsReminderMinutes,
	}, nil
}

func (s *ShopService) SaveConfig(config ShopConfig) error {
	if config.PerGBPriceToman == 0 {
		config.PerGBPriceToman = 5000
	}
	if config.MinCustomGB == 0 {
		config.MinCustomGB = 1
	}
	if config.StarUSD == 0 {
		config.StarUSD = 0.013
	}
	if len(config.ShopName) > 128 || len(config.CardNumber) > 128 || len(config.CardHolder) > 256 || len(config.Currency) > 32 || config.PerGBPriceToman < 0 || config.MinCustomGB < 0 {
		return errors.New("invalid shop configuration or per-GB price")
	}
	if config.StarUSD <= 0 || config.StarUSD > 1000 || math.IsNaN(config.StarUSD) || math.IsInf(config.StarUSD, 0) {
		return errors.New("Star USD value must be greater than zero and at most 1000")
	}
	if wallet := strings.TrimSpace(config.GramWallet); wallet != "" && !validGramWallet(wallet) {
		return errors.New("GRAM wallet address is invalid")
	}
	if len(config.GramApiKey) > 256 {
		return errors.New("GRAM API key is too long")
	}
	config.BaleWalletToken = strings.TrimSpace(config.BaleWalletToken)
	if len(config.BaleWalletToken) > 256 {
		return errors.New("Bale wallet token is too long")
	}
	if config.BaleWalletEnabled && config.BaleWalletToken == "" {
		return errors.New("Bale wallet payment requires the provider token from @botfather")
	}
	config.SmsToken = strings.TrimSpace(config.SmsToken)
	if len(config.SmsToken) > 256 {
		return errors.New("SMS webhook token is too long")
	}
	if config.SmsEnabled && len(config.SmsToken) < 16 {
		return errors.New("SMS webhook token must be at least 16 characters")
	}
	config.SmsAmountUnit = strings.ToLower(strings.TrimSpace(config.SmsAmountUnit))
	if config.SmsAmountUnit == "" {
		config.SmsAmountUnit = "rial"
	}
	if config.SmsAmountUnit != "rial" && config.SmsAmountUnit != "toman" {
		return errors.New("SMS amount unit must be rial or toman")
	}
	if config.SmsWindowHours <= 0 {
		config.SmsWindowHours = 24
	}
	if config.SmsWindowHours > 720 {
		config.SmsWindowHours = 720
	}
	if config.SmsReminderMinutes <= 0 {
		config.SmsReminderMinutes = 15
	}
	if config.SmsReminderMinutes > 1440 {
		config.SmsReminderMinutes = 1440
	}
	return s.db().Transaction(func(tx *gorm.DB) error {
		for key, value := range map[string]string{
			"shopName":               strings.TrimSpace(config.ShopName),
			"shopCardNumber":         strings.TrimSpace(config.CardNumber),
			"shopCardHolder":         strings.TrimSpace(config.CardHolder),
			"shopCurrency":           strings.TrimSpace(config.Currency),
			"shopPerGBPriceToman":    strconv.FormatInt(config.PerGBPriceToman, 10),
			"shopMinCustomGB":        strconv.Itoa(config.MinCustomGB),
			"shopStarUSD":            strconv.FormatFloat(config.StarUSD, 'f', -1, 64),
			"shopStarsEnabled":       strconv.FormatBool(config.StarsEnabled),
			"shopGramWallet":         strings.TrimSpace(config.GramWallet),
			"shopGramApiKey":         strings.TrimSpace(config.GramApiKey),
			"shopBaleWalletEnabled":  strconv.FormatBool(config.BaleWalletEnabled),
			"shopBaleWalletToken":    config.BaleWalletToken,
			"shopSmsEnabled":         strconv.FormatBool(config.SmsEnabled),
			"shopSmsToken":           config.SmsToken,
			"shopSmsAutoDeliver":     strconv.FormatBool(config.SmsAutoDeliver),
			"shopSmsAmountUnit":      config.SmsAmountUnit,
			"shopSmsWindowHours":     strconv.Itoa(config.SmsWindowHours),
			"shopSmsReminderEnabled": strconv.FormatBool(config.SmsReminderEnabled),
			"shopSmsReminderMinutes": strconv.Itoa(config.SmsReminderMinutes),
		} {
			if key == "shopCurrency" && value == "" {
				value = "Toman"
			}
			if key == "shopName" && value == "" {
				value = "HEDRA Shop"
			}
			var row model.Setting
			err := tx.Where("key = ?", key).First(&row).Error
			if errors.Is(err, gorm.ErrRecordNotFound) {
				if err := tx.Create(&model.Setting{Key: key, Value: value}).Error; err != nil {
					return err
				}
				continue
			}
			if err != nil {
				return err
			}
			if err := tx.Model(&model.Setting{}).Where("id = ?", row.Id).Update("value", value).Error; err != nil {
				return err
			}
		}
		return nil
	})
}

func ValidateShopPlan(plan *model.ShopPlan) error {
	if plan == nil {
		return errors.New("plan is required")
	}
	if strings.TrimSpace(plan.Name) == "" {
		return errors.New("plan name is required")
	}
	if len(plan.Name) > 256 || len(plan.Description) > 4096 || len(plan.ClientGroup) > 256 {
		return errors.New("plan text is too long")
	}
	if plan.TrafficBytes <= 0 {
		return errors.New("trafficBytes must be positive")
	}
	if plan.DurationDays <= 0 || int64(plan.DurationDays) > math.MaxInt64/86400000 {
		return errors.New("durationDays must be a positive, safe number of days")
	}
	if plan.PriceToman < 0 {
		return errors.New("priceToman cannot be negative")
	}
	if plan.GroupId <= 0 {
		return errors.New("groupId is required")
	}
	if plan.LimitIP < 0 || plan.LimitIP > 10000 || plan.LimitHwid < 0 || plan.LimitHwid > 10000 {
		return errors.New("limitIp and limitHwid must be between 0 and 10000")
	}
	if plan.SortOrder < 0 || len(plan.PremiumEmoji) > 64 {
		return errors.New("invalid sort order or premium emoji")
	}
	return nil
}

func (s *ShopService) ListPlans() ([]model.ShopPlan, error) {
	rows := make([]model.ShopPlan, 0)
	err := s.db().Where("platform = ?", s.platform()).Order("sort_order asc, id asc").Find(&rows).Error
	return rows, err
}

func (s *ShopService) EnabledPlans() ([]model.ShopPlan, error) {
	rows := make([]model.ShopPlan, 0)
	err := s.db().Where("platform = ? AND enable = ? AND is_trial = ?", s.platform(), true, false).Order("sort_order asc, id asc").Find(&rows).Error
	return rows, err
}

func (s *ShopService) EnabledTrialPlans() ([]model.ShopPlan, error) {
	rows := make([]model.ShopPlan, 0)
	err := s.db().Where("platform = ? AND enable = ? AND is_trial = ?", s.platform(), true, true).Order("id asc").Find(&rows).Error
	return rows, err
}

func (s *ShopService) HasEnabledPlans() bool {
	var count int64
	return s.db().Model(&model.ShopPlan{}).Where("platform = ? AND enable = ?", s.platform(), true).Limit(1).Count(&count).Error == nil && count > 0
}

func (s *ShopService) SavePlan(plan *model.ShopPlan) (*model.ShopPlan, error) {
	if err := ValidateShopPlan(plan); err != nil {
		return nil, err
	}
	if plan.Platform == "" {
		plan.Platform = s.platform()
	} else {
		plan.Platform = model.NormalizeShopPlatform(plan.Platform)
	}
	plan.Name = strings.TrimSpace(plan.Name)
	plan.ClientGroup = strings.TrimSpace(plan.ClientGroup)
	inbounds := &InboundService{}
	if _, err := inbounds.GetInboundGroup(plan.GroupId); err != nil {
		return nil, fmt.Errorf("invalid inbound group: %w", err)
	}
	if plan.Enable {
		inboundIDs, err := inbounds.GroupInboundIDs(plan.GroupId)
		if err != nil {
			return nil, err
		}
		if len(inboundIDs) == 0 {
			return nil, errors.New("an enabled plan's inbound group must contain at least one inbound")
		}
	}
	if plan.Id > 0 {
		var existing model.ShopPlan
		if err := s.db().First(&existing, plan.Id).Error; err != nil {
			return nil, err
		}
		plan.CreatedAt = existing.CreatedAt
		if err := s.db().Save(plan).Error; err != nil {
			return nil, err
		}
	} else if err := s.db().Create(plan).Error; err != nil {
		return nil, err
	}
	return plan, nil
}

func (s *ShopService) DeletePlan(id int) error {
	if id <= 0 {
		return errors.New("valid plan id is required")
	}
	result := s.db().Delete(&model.ShopPlan{}, id)
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected == 0 {
		return gorm.ErrRecordNotFound
	}
	return nil
}

func (s *ShopService) EnsureUser(telegramID int64, username, firstName string) (*model.ShopUser, error) {
	if telegramID <= 0 {
		return nil, errors.New("a positive Telegram user ID is required")
	}
	now := time.Now().UnixMilli()
	platform := s.platform()
	row := model.ShopUser{Platform: platform, TelegramID: telegramID, Username: username, FirstName: firstName}
	if err := s.db().Clauses(clause.OnConflict{
		Columns: []clause.Column{{Name: "platform"}, {Name: "telegram_id"}},
		DoUpdates: clause.Assignments(map[string]any{
			"username": username, "first_name": firstName, "updated_at": now,
		}),
	}).Create(&row).Error; err != nil {
		return nil, err
	}
	var stored model.ShopUser
	if err := s.db().Where("platform = ? AND telegram_id = ?", platform, telegramID).First(&stored).Error; err != nil {
		return nil, err
	}
	return &stored, nil
}

func (s *ShopService) ListUsers() ([]model.ShopUser, error) {
	rows := make([]model.ShopUser, 0)
	err := s.db().Where("platform = ?", s.platform()).Order("id asc").Find(&rows).Error
	return rows, err
}

func (s *ShopService) GetUser(telegramID int64) (*model.ShopUser, error) {
	var row model.ShopUser
	if err := s.db().Where("platform = ? AND telegram_id = ?", s.platform(), telegramID).First(&row).Error; err != nil {
		return nil, err
	}
	return &row, nil
}

// AdjustWallet applies a signed, non-zero delta without ever allowing a
// negative resulting balance. The compare-and-swap also protects SQLite, where
// SELECT FOR UPDATE is not available.
func (s *ShopService) AdjustWallet(telegramID int64, delta int64) (*model.ShopUser, error) {
	if telegramID <= 0 {
		return nil, errors.New("a positive Telegram user ID is required")
	}
	if delta == 0 || delta == math.MinInt64 {
		return nil, errors.New("amountToman must be a safe, non-zero signed delta")
	}
	var result *model.ShopUser
	err := s.db().Transaction(func(tx *gorm.DB) error {
		var row model.ShopUser
		err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("platform = ? AND telegram_id = ?", s.platform(), telegramID).First(&row).Error
		if errors.Is(err, gorm.ErrRecordNotFound) {
			if delta < 0 {
				return ErrShopInsufficientBalance
			}
			row = model.ShopUser{Platform: s.platform(), TelegramID: telegramID}
			if err := tx.Create(&row).Error; err != nil {
				return err
			}
		} else if err != nil {
			return err
		}
		if (delta > 0 && row.BalanceToman > math.MaxInt64-delta) || (delta < 0 && row.BalanceToman < -delta) {
			if delta < 0 {
				return ErrShopInsufficientBalance
			}
			return errors.New("wallet balance overflow")
		}
		oldBalance := row.BalanceToman
		newBalance := oldBalance + delta
		if newBalance < 0 {
			return ErrShopInsufficientBalance
		}
		res := tx.Model(&model.ShopUser{}).
			Where("id = ? AND balance_toman = ?", row.Id, oldBalance).
			Updates(map[string]any{"balance_toman": newBalance, "updated_at": time.Now().UnixMilli()})
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected != 1 {
			return errors.New("wallet changed concurrently; retry the adjustment")
		}
		row.BalanceToman = newBalance
		result = &row
		return nil
	})
	if err != nil {
		return nil, err
	}
	return result, nil
}

// ShopPrice performs integer-only discount arithmetic without base*percent
// overflowing. The final payable amount is rounded down to a whole Toman.
func ShopPrice(basePrice int64, discountPercent int) (int64, error) {
	if basePrice < 0 {
		return 0, errors.New("base price cannot be negative")
	}
	if discountPercent < 0 || discountPercent > 100 {
		return 0, errors.New("discount percent must be between 0 and 100")
	}
	remainingPercent := int64(100 - discountPercent)
	return (basePrice/100)*remainingPercent + ((basePrice%100)*remainingPercent)/100, nil
}

func (s *ShopService) Quote(buyerTelegramID int64, planID int) (*ShopQuote, error) {
	if buyerTelegramID <= 0 {
		return nil, errors.New("a positive buyer Telegram ID is required")
	}
	var plan model.ShopPlan
	if err := s.db().Where("id = ? AND platform = ? AND enable = ?", planID, s.platform(), true).First(&plan).Error; err != nil {
		return nil, err
	}
	if err := ValidateShopPlan(&plan); err != nil {
		return nil, err
	}
	if plan.IsTrial {
		return nil, errors.New("trial plans cannot be purchased")
	}
	// Deliberately keyed only by the buyer's own Telegram ID. Client/inbound
	// scope is not consulted and can never confer a reseller discount.
	// Reseller identities are Telegram-only: Bale has no reseller table row.
	resellers := make([]model.Reseller, 0, 1)
	if !s.isBale() {
		if err := s.db().Where("telegram_id = ? AND enable = ?", buyerTelegramID, true).
			Order("id asc").Limit(2).Find(&resellers).Error; err != nil {
			return nil, err
		}
	}
	quote := &ShopQuote{Plan: plan, AmountToman: plan.PriceToman}
	// Ambiguous duplicate legacy rows fail closed at the base price.
	if len(resellers) == 1 {
		amount, err := ShopPrice(plan.PriceToman, resellers[0].DiscountPercent)
		if err != nil {
			return nil, err
		}
		quote.AmountToman = amount
		quote.DiscountPercent = resellers[0].DiscountPercent
		quote.ResellerId = resellers[0].Id
	}
	return quote, nil
}

func (s *ShopService) ListOrders() ([]model.ShopOrder, error) {
	rows := make([]model.ShopOrder, 0)
	err := s.db().Where("platform = ?", s.platform()).Order("created_at desc, id desc").Find(&rows).Error
	return rows, err
}

// ListAllOrders returns orders of every platform for administrator views.
func (s *ShopService) ListAllOrders() ([]model.ShopOrder, error) {
	rows := make([]model.ShopOrder, 0)
	err := s.db().Order("created_at desc, id desc").Find(&rows).Error
	return rows, err
}

// ListAllUsers returns wallet users of every platform for administrator views.
func (s *ShopService) ListAllUsers() ([]model.ShopUser, error) {
	rows := make([]model.ShopUser, 0)
	err := s.db().Order("id asc").Find(&rows).Error
	return rows, err
}

// ListAllPlans returns plans of every platform for administrator views.
func (s *ShopService) ListAllPlans() ([]model.ShopPlan, error) {
	rows := make([]model.ShopPlan, 0)
	err := s.db().Order("sort_order asc, id asc").Find(&rows).Error
	return rows, err
}

func (s *ShopService) GetOrder(id int) (*model.ShopOrder, error) {
	var row model.ShopOrder
	if err := s.db().First(&row, id).Error; err != nil {
		return nil, err
	}
	return &row, nil
}

func validShopPaymentMethod(method string) bool {
	switch method {
	case model.ShopPaymentWallet, model.ShopPaymentCard, model.ShopPaymentStars, model.ShopPaymentGram, model.ShopPaymentBaleWallet:
		return true
	default:
		return false
	}
}

func externalShopPayment(method string) bool {
	return method == model.ShopPaymentStars || method == model.ShopPaymentGram || method == model.ShopPaymentBaleWallet
}

// deleteAwaitingCardDuplicates removes older duplicate card orders that are
// still waiting for a receipt/SMS. Those rows have no proof attached, so a
// buyer who starts the same order again must not leave two candidates for the
// bank-SMS matcher. Callers run it inside the order-creation transaction or
// after a sibling order completed.
func deleteAwaitingCardDuplicates(tx *gorm.DB, order *model.ShopOrder, beforeID int) (int64, error) {
	if order == nil || order.PaymentMethod != model.ShopPaymentCard {
		return 0, nil
	}
	q := tx.Model(&model.ShopOrder{}).
		Where("platform = ? AND buyer_telegram_id = ? AND payment_method = ? AND status = ? AND paid_at = 0 AND sms_receipt_id = 0 AND COALESCE(receipt_file_id, '') = ''",
			model.NormalizeShopPlatform(order.Platform), order.BuyerTelegramID, model.ShopPaymentCard, model.ShopStatusAwaitingReceipt)
	if order.Type == model.ShopOrderTypeTopup {
		requested := order.BasePriceToman
		if requested <= 0 {
			requested = order.AmountToman
		}
		q = q.Where("type = ? AND (base_price_toman = ? OR (base_price_toman = 0 AND amount_toman = ?))",
			order.Type, requested, requested)
	} else {
		q = q.Where("type = ? AND plan_id = ? AND client_id = ?", order.Type, order.PlanId, order.ClientId)
	}
	if beforeID > 0 {
		q = q.Where("id < ?", beforeID)
	}
	res := q.Delete(&model.ShopOrder{})
	return res.RowsAffected, res.Error
}

// CleanupSupersededCardOrders deletes old awaiting-receipt card orders when a
// later order for the same buyer, plan/client (or same top-up amount) already
// exists. It cleans duplicate rows left by earlier releases and is safe to
// call repeatedly from the background job and the SMS matcher.
func (s *ShopService) CleanupSupersededCardOrders() (int64, error) {
	pending := make([]model.ShopOrder, 0)
	if err := s.db().
		Where("platform = ? AND payment_method = ? AND status = ? AND paid_at = 0 AND sms_receipt_id = 0 AND COALESCE(receipt_file_id, '') = ''",
			s.platform(), model.ShopPaymentCard, model.ShopStatusAwaitingReceipt).
		Order("id asc").Find(&pending).Error; err != nil {
		return 0, err
	}
	var deleted int64
	for _, old := range pending {
		q := s.db().Model(&model.ShopOrder{}).
			Where("id > ? AND platform = ? AND buyer_telegram_id = ? AND type = ?", old.Id, model.NormalizeShopPlatform(old.Platform), old.BuyerTelegramID, old.Type)
		if old.Type == model.ShopOrderTypeTopup {
			requested := old.BasePriceToman
			if requested <= 0 {
				requested = old.AmountToman
			}
			q = q.Where("(base_price_toman = ? OR (base_price_toman = 0 AND amount_toman = ?))", requested, requested)
		} else {
			q = q.Where("plan_id = ? AND client_id = ?", old.PlanId, old.ClientId)
		}
		var newer int64
		if err := q.Count(&newer).Error; err != nil {
			return deleted, err
		}
		if newer == 0 {
			continue
		}
		res := s.db().Where("id = ? AND status = ? AND paid_at = 0 AND sms_receipt_id = 0 AND COALESCE(receipt_file_id, '') = ''",
			old.Id, model.ShopStatusAwaitingReceipt).Delete(&model.ShopOrder{})
		if res.Error != nil {
			return deleted, res.Error
		}
		deleted += res.RowsAffected
	}
	return deleted, nil
}

func (s *ShopService) CreateOrder(request ShopOrderRequest) (*model.ShopOrder, error) {
	if request.BuyerTelegramID <= 0 {
		return nil, errors.New("a positive buyer Telegram ID is required")
	}
	if request.Type != model.ShopOrderTypePurchase && request.Type != model.ShopOrderTypeRenew {
		return nil, errors.New("order type must be purchase or renew")
	}
	if !validShopPaymentMethod(request.PaymentMethod) {
		return nil, errors.New("payment method is not supported")
	}
	platform := s.platform()
	if request.Platform != "" {
		platform = model.NormalizeShopPlatform(request.Platform)
	}
	if platform == model.ShopPlatformBale && request.PaymentMethod == model.ShopPaymentStars {
		return nil, errors.New("telegram stars are not available on bale")
	}
	if platform == model.ShopPlatformTelegram && request.PaymentMethod == model.ShopPaymentBaleWallet {
		return nil, errors.New("bale wallet is not available on telegram")
	}
	quote, err := s.Quote(request.BuyerTelegramID, request.PlanId)
	if err != nil {
		return nil, err
	}
	var renewalClient *model.ClientRecord
	if request.Type == model.ShopOrderTypeRenew {
		clients := &ClientService{}
		renewalClient, err = clients.GetRecordByID(request.ClientId)
		if err != nil {
			return nil, err
		}
		if s.buyerIDForRecord(renewalClient) != request.BuyerTelegramID {
			return nil, ErrShopNotOwner
		}
		// Reject unsupported expiry/quota before taking wallet funds.
		if _, err := s.renewalCalculation(renewalClient, time.Now().UnixMilli(), quote.Plan.TrafficBytes, quote.Plan.DurationDays); err != nil {
			return nil, err
		}
	}
	plan := quote.Plan
	now := time.Now().UnixMilli()
	order := &model.ShopOrder{
		Platform:        platform,
		BuyerTelegramID: request.BuyerTelegramID,
		BuyerUsername:   request.BuyerUsername,
		BuyerFirstName:  request.BuyerFirstName,
		PlanId:          plan.Id, PlanName: plan.Name, PlanDescription: plan.Description,
		TrafficBytes: plan.TrafficBytes, DurationDays: plan.DurationDays,
		GroupId: plan.GroupId, ClientGroup: plan.ClientGroup,
		LimitIP: plan.LimitIP, LimitHwid: plan.LimitHwid,
		SortOrder: plan.SortOrder, PremiumEmoji: plan.PremiumEmoji,
		BasePriceToman: plan.PriceToman, DiscountPercent: quote.DiscountPercent,
		AmountToman: quote.AmountToman, ResellerId: quote.ResellerId,
		Type: request.Type, PaymentMethod: request.PaymentMethod,
		Status: model.ShopStatusAwaitingReceipt,
	}
	if renewalClient != nil {
		order.ClientId = renewalClient.Id
		order.ClientEmail = renewalClient.Email
	}
	if request.PaymentMethod == model.ShopPaymentWallet {
		order.Status = model.ShopStatusProcessing
		order.PaidAt = now
	} else if externalShopPayment(request.PaymentMethod) {
		order.Status = model.ShopStatusAwaitingPayment
	}
	err = s.db().Transaction(func(tx *gorm.DB) error {
		user := model.ShopUser{Platform: platform, TelegramID: request.BuyerTelegramID, Username: request.BuyerUsername, FirstName: request.BuyerFirstName}
		if err := tx.Clauses(clause.OnConflict{
			Columns: []clause.Column{{Name: "platform"}, {Name: "telegram_id"}},
			DoUpdates: clause.Assignments(map[string]any{
				"username": request.BuyerUsername, "first_name": request.BuyerFirstName, "updated_at": now,
			}),
		}).Create(&user).Error; err != nil {
			return err
		}
		if err := tx.Where("platform = ? AND telegram_id = ?", platform, request.BuyerTelegramID).First(&user).Error; err != nil {
			return err
		}
		order.ShopUserId = user.Id
		if request.PaymentMethod == model.ShopPaymentCard {
			if _, err := deleteAwaitingCardDuplicates(tx, order, 0); err != nil {
				return err
			}
			cardAmount, err := chooseCardPayableAmount(tx, quote.AmountToman)
			if err != nil {
				return err
			}
			order.AmountToman = cardAmount
		}
		if request.PaymentMethod == model.ShopPaymentWallet && order.AmountToman > 0 {
			res := tx.Model(&model.ShopUser{}).
				Where("id = ? AND balance_toman >= ?", user.Id, order.AmountToman).
				Updates(map[string]any{
					"balance_toman": gorm.Expr("balance_toman - ?", order.AmountToman),
					"updated_at":    now,
				})
			if res.Error != nil {
				return res.Error
			}
			if res.RowsAffected != 1 {
				return ErrShopInsufficientBalance
			}
		}
		return tx.Create(order).Error
	})
	if err != nil {
		return nil, err
	}
	return order, nil
}

// AttachReceipt records the latest receipt on the buyer's own card order. An
// awaiting order moves into review; an order already in review (for example one
// an SMS confirmed before the buyer sent the photo) keeps its status but still
// stores and reports the new receipt. A closed order returns ErrShopOrderNotPending
// with the order filled in so the caller can still show the receipt to an admin.
func (s *ShopService) AttachReceipt(orderID int, buyerTelegramID int64, fileID string, chatID int64, messageID int) (*model.ShopOrder, bool, error) {
	if strings.TrimSpace(fileID) == "" || messageID <= 0 {
		return nil, false, errors.New("a receipt photo or document is required")
	}
	var order model.ShopOrder
	changed := false
	err := s.db().Transaction(func(tx *gorm.DB) error {
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).
			Where("id = ? AND platform = ? AND buyer_telegram_id = ?", orderID, s.platform(), buyerTelegramID).First(&order).Error; err != nil {
			return err
		}
		if order.PaymentMethod != model.ShopPaymentCard {
			return errors.New("only card orders accept receipts")
		}
		if order.Status != model.ShopStatusAwaitingReceipt && order.Status != model.ShopStatusPendingReview {
			return ErrShopOrderNotPending
		}
		if order.Status == model.ShopStatusPendingReview &&
			order.ReceiptFileID == fileID && order.ReceiptChatID == chatID && order.ReceiptMessageID == messageID {
			return nil
		}
		updates := map[string]any{
			"receipt_file_id": fileID, "receipt_chat_id": chatID,
			"receipt_message_id": messageID, "updated_at": time.Now().UnixMilli(),
		}
		query := tx.Model(&model.ShopOrder{}).Where("id = ?", order.Id)
		if order.Status == model.ShopStatusAwaitingReceipt {
			updates["status"] = model.ShopStatusPendingReview
			query = query.Where("status = ?", model.ShopStatusAwaitingReceipt)
		}
		res := query.Updates(updates)
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected != 1 {
			return ErrShopOrderNotPending
		}
		changed = true
		if order.Status == model.ShopStatusAwaitingReceipt {
			order.Status = model.ShopStatusPendingReview
		}
		order.ReceiptFileID = fileID
		order.ReceiptChatID = chatID
		order.ReceiptMessageID = messageID
		return nil
	})
	return &order, changed, err
}

// LatestCardOrderForReceipt finds the card order a receipt most likely belongs
// to when the bot lost its in-memory conversation state (for example after a
// restart or a long delay). Open card orders win; otherwise the buyer's latest
// card order in the last 72 hours is returned so an admin still sees a receipt
// for an order that SMS already confirmed or that was closed recently.
func (s *ShopService) LatestCardOrderForReceipt(buyerTelegramID int64, now int64) (*model.ShopOrder, error) {
	db := s.db()
	var order model.ShopOrder
	err := db.Where("platform = ? AND buyer_telegram_id = ? AND payment_method = ? AND status IN ?",
		s.platform(), buyerTelegramID, model.ShopPaymentCard,
		[]string{model.ShopStatusAwaitingReceipt, model.ShopStatusPendingReview}).
		Order("id DESC").First(&order).Error
	if err == nil {
		return &order, nil
	}
	if !errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, err
	}
	since := now - int64((72 * time.Hour).Milliseconds())
	err = db.Where("platform = ? AND buyer_telegram_id = ? AND payment_method = ? AND (created_at >= ? OR paid_at >= ?)",
		s.platform(), buyerTelegramID, model.ShopPaymentCard, since, since).
		Order("id DESC").First(&order).Error
	if err != nil {
		return nil, err
	}
	return &order, nil
}

// FulfillOrder claims a paid wallet order exactly once before calling external
// client code. A second worker sees the already-claimed state and cannot deliver
// or refund the same order again.
func (s *ShopService) FulfillOrder(orderID int) (*ShopFulfillmentResult, error) {
	var order model.ShopOrder
	claimed := false
	err := s.db().Transaction(func(tx *gorm.DB) error {
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&order, orderID).Error; err != nil {
			return err
		}
		if order.PaymentMethod != model.ShopPaymentWallet {
			return errors.New("wallet fulfillment claimed for a non-wallet order")
		}
		res := tx.Model(&model.ShopOrder{}).
			Where("id = ? AND status = ?", orderID, model.ShopStatusProcessing).
			Updates(map[string]any{"status": model.ShopStatusFulfilling, "updated_at": time.Now().UnixMilli()})
		if res.Error != nil {
			return res.Error
		}
		claimed = res.RowsAffected == 1
		return nil
	})
	if err != nil {
		return nil, err
	}
	if !claimed {
		current, err := s.GetOrder(orderID)
		return &ShopFulfillmentResult{Order: current, Delivered: false}, err
	}
	order.Status = model.ShopStatusFulfilling
	return s.runClaimedFulfillment(&order)
}

// ApproveReceipt atomically claims a pending card receipt. It is safe for two
// admins (or two taps) to race: only the claim winner reaches fulfillment.
func (s *ShopService) ApproveReceipt(orderID int) (*ShopFulfillmentResult, error) {
	var order model.ShopOrder
	claimed := false
	now := time.Now().UnixMilli()
	err := s.db().Transaction(func(tx *gorm.DB) error {
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&order, orderID).Error; err != nil {
			return err
		}
		// A receipt photo is the usual proof, but a matching bank SMS is an
		// equally valid confirmation: such an order has SmsReceiptId instead.
		if order.PaymentMethod != model.ShopPaymentCard || (order.ReceiptFileID == "" && order.SmsReceiptId == 0) {
			return ErrShopOrderNotPending
		}
		res := tx.Model(&model.ShopOrder{}).
			Where("id = ? AND status = ?", orderID, model.ShopStatusPendingReview).
			Updates(map[string]any{
				"status": model.ShopStatusFulfilling, "paid_at": now,
				"approved_at": now, "updated_at": now,
			})
		if res.Error != nil {
			return res.Error
		}
		claimed = res.RowsAffected == 1
		return nil
	})
	if err != nil {
		return nil, err
	}
	if !claimed {
		current, err := s.GetOrder(orderID)
		return &ShopFulfillmentResult{Order: current, Delivered: false}, err
	}
	order.Status = model.ShopStatusFulfilling
	order.PaidAt, order.ApprovedAt = now, now
	result, fulfillErr := s.runClaimedFulfillment(&order)
	if order.SmsReceiptId > 0 {
		status := model.ShopSMSStatusFailed
		note := ""
		if fulfillErr == nil && result != nil && result.Delivered {
			status = model.ShopSMSStatusDelivered
		} else if fulfillErr != nil {
			note = fulfillErr.Error()
		}
		s.setSMSReceiptStatus(order.SmsReceiptId, status, note, order.Id)
	}
	return result, fulfillErr
}

// ApproveOrderManually lets an administrator confirm a card order after
// checking the payment outside the panel, even when the buyer never uploaded a
// receipt or a bank SMS did not arrive. The status/paid_at guard keeps the
// fulfillment claim exactly-once against SMS matching and repeated taps.
func (s *ShopService) ApproveOrderManually(orderID int) (*ShopFulfillmentResult, error) {
	var order model.ShopOrder
	claimed := false
	now := time.Now().UnixMilli()
	err := s.db().Transaction(func(tx *gorm.DB) error {
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&order, orderID).Error; err != nil {
			return err
		}
		if order.PaymentMethod != model.ShopPaymentCard {
			return ErrShopOrderNotPending
		}
		res := tx.Model(&model.ShopOrder{}).
			Where("id = ? AND paid_at = 0 AND status IN ?", orderID,
				[]string{model.ShopStatusAwaitingReceipt, model.ShopStatusPendingReview}).
			Updates(map[string]any{
				"status": model.ShopStatusFulfilling, "paid_at": now,
				"approved_at": now, "updated_at": now,
			})
		if res.Error != nil {
			return res.Error
		}
		claimed = res.RowsAffected == 1
		return nil
	})
	if err != nil {
		return nil, err
	}
	if !claimed {
		current, err := s.GetOrder(orderID)
		return &ShopFulfillmentResult{Order: current, Delivered: false}, err
	}
	order.Status = model.ShopStatusFulfilling
	order.PaidAt, order.ApprovedAt = now, now
	result, fulfillErr := s.runClaimedFulfillment(&order)
	if order.SmsReceiptId > 0 {
		status := model.ShopSMSStatusFailed
		note := ""
		if fulfillErr == nil && result != nil && result.Delivered {
			status = model.ShopSMSStatusDelivered
		} else if fulfillErr != nil {
			note = fulfillErr.Error()
		}
		s.setSMSReceiptStatus(order.SmsReceiptId, status, note, order.Id)
	}
	return result, fulfillErr
}

func (s *ShopService) RejectReceipt(orderID int) (*model.ShopOrder, bool, error) {
	var order model.ShopOrder
	changed := false
	now := time.Now().UnixMilli()
	err := s.db().Transaction(func(tx *gorm.DB) error {
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&order, orderID).Error; err != nil {
			return err
		}
		res := tx.Model(&model.ShopOrder{}).
			Where("id = ? AND status IN ?", orderID, []string{model.ShopStatusAwaitingReceipt, model.ShopStatusPendingReview}).
			Updates(map[string]any{"status": model.ShopStatusRejected, "rejected_at": now, "updated_at": now})
		if res.Error != nil {
			return res.Error
		}
		changed = res.RowsAffected == 1
		if changed {
			order.Status = model.ShopStatusRejected
			order.RejectedAt = now
		}
		return nil
	})
	if err == nil && changed {
		// A bank-SMS deposit waiting for review follows the order's rejection.
		_ = s.db().Model(&model.ShopSMSReceipt{}).
			Where("order_id = ? AND status = ?", orderID, model.ShopSMSStatusPendingAdmin).
			Update("status", model.ShopSMSStatusRejected).Error
	}
	return &order, changed, err
}

// DeleteOrder permanently removes one order on an administrator's explicit
// request. Processing/fulfilling rows are in flight and refused so a concurrent
// delivery can never finish against a deleted order. A pending bank-SMS
// receipt linked to the order is closed as rejected in the same transaction.
func (s *ShopService) DeleteOrder(orderID int) (*model.ShopOrder, error) {
	if orderID <= 0 {
		return nil, errors.New("valid order id is required")
	}
	var order model.ShopOrder
	err := s.db().Transaction(func(tx *gorm.DB) error {
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&order, orderID).Error; err != nil {
			return err
		}
		if order.Status == model.ShopStatusProcessing || order.Status == model.ShopStatusFulfilling || order.Status == "delivering" {
			return ErrShopOrderInFlight
		}
		if err := tx.Model(&model.ShopSMSReceipt{}).
			Where("order_id = ? AND status = ?", orderID, model.ShopSMSStatusPendingAdmin).
			Update("status", model.ShopSMSStatusRejected).Error; err != nil {
			return err
		}
		res := tx.Delete(&model.ShopOrder{}, orderID)
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected != 1 {
			return gorm.ErrRecordNotFound
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return &order, nil
}

func invokeShopFulfillment(fulfill func(*model.ShopOrder) (bool, error), order *model.ShopOrder) (needRestart bool, err error) {
	defer func() {
		if recovered := recover(); recovered != nil {
			err = fmt.Errorf("fulfillment panic: %v", recovered)
		}
	}()
	return fulfill(order)
}

func (s *ShopService) runClaimedFulfillment(order *model.ShopOrder) (*ShopFulfillmentResult, error) {
	fulfill := s.FulfillFunc
	if fulfill == nil {
		fulfill = s.fulfillClientOrder
	}
	needRestart, fulfillErr := invokeShopFulfillment(fulfill, order)
	if fulfillErr != nil {
		result, err := s.failClaimedFulfillment(order, needRestart, fulfillErr)
		if err != nil {
			return result, errors.Join(fulfillErr, err)
		}
		return result, fulfillErr
	}
	now := time.Now().UnixMilli()
	res := s.db().Model(&model.ShopOrder{}).
		Where("id = ? AND status = ?", order.Id, model.ShopStatusFulfilling).
		Updates(map[string]any{
			"status": model.ShopStatusCompleted, "completed_at": now,
			"client_id": order.ClientId, "client_email": order.ClientEmail,
			"error": "", "updated_at": now,
		})
	if res.Error != nil {
		return &ShopFulfillmentResult{Order: order, NeedRestart: needRestart}, res.Error
	}
	if res.RowsAffected != 1 {
		return &ShopFulfillmentResult{Order: order, NeedRestart: needRestart}, ErrShopOrderNotPending
	}
	order.Status = model.ShopStatusCompleted
	order.CompletedAt = now
	// The claim already contains the unique order/user identity; client metadata
	// is informational only and must not turn a delivered trial into an error.
	_ = s.recordTrialClaim(order)
	if order.PaymentMethod == model.ShopPaymentCard {
		if _, err := deleteAwaitingCardDuplicates(s.db(), order, order.Id); err != nil {
			logger.Warning("shop: failed to remove superseded duplicate card orders:", err)
		}
	}
	return &ShopFulfillmentResult{Order: order, NeedRestart: needRestart, Delivered: true}, nil
}

func (s *ShopService) failClaimedFulfillment(order *model.ShopOrder, needRestart bool, fulfillmentErr error) (*ShopFulfillmentResult, error) {
	now := time.Now().UnixMilli()
	err := s.db().Transaction(func(tx *gorm.DB) error {
		updates := map[string]any{
			"status": model.ShopStatusFailed, "error": fulfillmentErr.Error(),
			"client_id": order.ClientId, "client_email": order.ClientEmail,
			"updated_at": now,
		}
		if order.PaymentMethod == model.ShopPaymentWallet {
			updates["refunded_at"] = now
			updates["refund_amount_toman"] = order.AmountToman
		}
		res := tx.Model(&model.ShopOrder{}).
			Where("id = ? AND status = ? AND refunded_at = 0", order.Id, model.ShopStatusFulfilling).
			Updates(updates)
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected != 1 {
			return ErrShopOrderNotPending
		}
		if order.PaymentMethod == model.ShopPaymentWallet && order.AmountToman > 0 {
			credit := tx.Model(&model.ShopUser{}).
				Where("id = ? AND balance_toman >= 0 AND balance_toman <= ?", order.ShopUserId, math.MaxInt64-order.AmountToman).
				Updates(map[string]any{
					"balance_toman": gorm.Expr("balance_toman + ?", order.AmountToman),
					"updated_at":    now,
				})
			if credit.Error != nil {
				return credit.Error
			}
			if credit.RowsAffected != 1 {
				return errors.New("failed to refund wallet")
			}
		}
		return nil
	})
	if err == nil {
		order.Status = model.ShopStatusFailed
		order.Error = fulfillmentErr.Error()
		if order.PaymentMethod == model.ShopPaymentWallet {
			order.RefundedAt = now
			order.RefundAmount = order.AmountToman
		}
	}
	return &ShopFulfillmentResult{Order: order, NeedRestart: needRestart, Delivered: false}, err
}
