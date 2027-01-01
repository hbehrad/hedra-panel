package service

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/mhsanaei/3x-ui/v3/internal/database/model"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

const (
	// ShopPaymentProviderTelegram is the exactly-once ledger name for a Telegram
	// Stars charge; ShopPaymentProviderGram is a direct TON wallet transfer;
	// ShopPaymentProviderBale is a Bale wallet (کیف پول بله) charge.
	ShopPaymentProviderTelegram = "telegram"
	ShopPaymentProviderGram     = "gram"
	ShopPaymentProviderBale     = "bale"

	// BaleTomanToRial is the Iranian subunit factor: 1 Toman = 10 Rial. Bale
	// wallet invoices are priced in Rial (IRR), the shop in Toman.
	BaleTomanToRial = int64(10)

	shopPaymentHTTPTimeout = 20 * time.Second
	// Nobitex allows 20 requests per minute per IP. One minute of caching keeps a
	// busy shop far below that while still giving every buyer a live rate.
	nobitexRateTTL = 60 * time.Second

	// A GRAM transfer is quoted to four decimals, the precision buyers see in
	// Telegram Wallet. The 0.01 GRAM floor keeps a transfer above network dust.
	gramQuoteDecimals = 4
	gramMinUnits      = 100
	gramMemoLength    = 10
	gramMemoAlphabet  = "ABCDEFGHJKLMNPQRSTUVWXYZ23456789"
)

var (
	// Overridable in tests only; production always talks to the real endpoints.
	nobitexStatsURL = "https://apiv2.nobitex.ir/market/stats?dstCurrency=rls"
	gramAPIBase     = "https://toncenter.com/api/v3"

	shopHTTPClient = &http.Client{Timeout: shopPaymentHTTPTimeout}

	shopRateMu    sync.Mutex
	shopRateCache = map[string]shopRateCacheEntry{}

	gramRawAddress = regexp.MustCompile(`^-?[0-9]+:[0-9a-fA-F]{64}$`)

	errGramMemoInUse = errors.New("GRAM memo is already used by another order")
)

type shopRateCacheEntry struct {
	value   float64
	fetched time.Time
}

// GramTransaction is one incoming TON transaction carrying a text comment.
type GramTransaction struct {
	Hash      string
	Comment   string
	ValueNano int64
	Timestamp int64
}

// liveNobitexRate returns the latest price of one Nobitex Rial market, cached
// briefly so a burst of buyers cannot trip the public API's rate limit. A stale
// value is never used: an outage fails the quote instead of mispricing it.
func liveNobitexRate(ctx context.Context, market string, min, max float64) (float64, error) {
	shopRateMu.Lock()
	if entry, ok := shopRateCache[market]; ok && entry.value > 0 && time.Since(entry.fetched) < nobitexRateTTL {
		shopRateMu.Unlock()
		return entry.value, nil
	}
	shopRateMu.Unlock()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, nobitexStatsURL, nil)
	if err != nil {
		return 0, err
	}
	req.Header.Set("Accept", "application/json")
	resp, err := shopHTTPClient.Do(req)
	if err != nil {
		return 0, fmt.Errorf("fetch live %s rate: %w", market, err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return 0, err
	}
	if resp.StatusCode != http.StatusOK {
		return 0, fmt.Errorf("live %s rate: unexpected status %d", market, resp.StatusCode)
	}
	var payload struct {
		Status string `json:"status"`
		Stats  map[string]struct {
			Latest string `json:"latest"`
		} `json:"stats"`
	}
	if err := json.Unmarshal(body, &payload); err != nil {
		return 0, fmt.Errorf("live %s rate: %w", market, err)
	}
	entry, ok := payload.Stats[market]
	if !ok {
		return 0, fmt.Errorf("live %s rate: market is missing", market)
	}
	rate, err := strconv.ParseFloat(strings.TrimSpace(entry.Latest), 64)
	if err != nil || math.IsNaN(rate) || math.IsInf(rate, 0) || rate <= 0 {
		return 0, fmt.Errorf("live %s rate: invalid latest price", market)
	}
	// A wrong market or a corrupt payload must never become an invoice price.
	if rate < min || rate > max {
		return 0, fmt.Errorf("live %s rate is implausible", market)
	}

	shopRateMu.Lock()
	shopRateCache[market] = shopRateCacheEntry{value: rate, fetched: time.Now()}
	shopRateMu.Unlock()
	return rate, nil
}

// LiveUSDTRIALRate returns the latest Nobitex USDT/RLS price.
func LiveUSDTRIALRate(ctx context.Context) (float64, error) {
	return liveNobitexRate(ctx, "usdt-rls", 1000, 100_000_000)
}

// LiveGRAMRIALRate returns the latest Nobitex GRAM/RLS price. GRAM is the native
// TON token, renamed from Toncoin in June 2026.
func LiveGRAMRIALRate(ctx context.Context) (float64, error) {
	return liveNobitexRate(ctx, "gram-rls", 1000, 100_000_000)
}

// TomanToUSD converts an integer Toman amount with the live Rial/USDT rate.
// One Toman is ten Rials, so the division is by ten times the rate.
func TomanToUSD(amountToman int64, rialRate float64) (float64, error) {
	if amountToman <= 0 {
		return 0, errors.New("amount must be positive")
	}
	if rialRate <= 0 || math.IsNaN(rialRate) || math.IsInf(rialRate, 0) {
		return 0, errors.New("invalid Rial rate")
	}
	usd := float64(amountToman) * 10 / rialRate
	if usd <= 0 || math.IsNaN(usd) || math.IsInf(usd, 0) {
		return 0, errors.New("invalid converted amount")
	}
	return usd, nil
}

// ShopStarsForToman rounds the converted price UP: an invoice must never cost
// the shop money because the buyer paid a fraction fewer Stars.
func ShopStarsForToman(amountToman int64, starUSD, rialRate float64) (int, error) {
	usd, err := TomanToUSD(amountToman, rialRate)
	if err != nil {
		return 0, err
	}
	if starUSD <= 0 || math.IsNaN(starUSD) || math.IsInf(starUSD, 0) {
		return 0, errors.New("invalid Star USD value")
	}
	stars := math.Ceil(usd / starUSD)
	if stars < 1 {
		stars = 1
	}
	if stars > math.MaxInt32 {
		return 0, errors.New("Star amount is too large")
	}
	return int(stars), nil
}

// ShopGramForToman quotes a direct GRAM transfer from the live GRAM/RIAL rate.
// The amount is rounded UP to four decimals and floored at 0.01 GRAM so a
// transfer always covers the order and still clears network dust.
func ShopGramForToman(amountToman int64, rialRate float64) (string, error) {
	if amountToman <= 0 {
		return "", errors.New("amount must be positive")
	}
	if rialRate <= 0 || math.IsNaN(rialRate) || math.IsInf(rialRate, 0) {
		return "", errors.New("invalid Rial rate")
	}
	scale := math.Pow10(gramQuoteDecimals)
	units := math.Ceil(float64(amountToman)*10/rialRate*scale - 1e-9)
	if units < gramMinUnits {
		units = gramMinUnits
	}
	if units > 1e12 {
		return "", errors.New("GRAM amount is too large")
	}
	return strconv.FormatFloat(units/scale, 'f', -1, 64), nil
}

// gramToNano converts a decimal GRAM string to nanotons exactly, so an amount
// check never depends on floating-point rounding.
func gramToNano(value string) (int64, error) {
	value = strings.TrimSpace(value)
	if value == "" || strings.HasPrefix(value, "-") {
		return 0, errors.New("invalid GRAM amount")
	}
	wholePart, fracPart := value, ""
	if i := strings.IndexByte(value, '.'); i >= 0 {
		wholePart, fracPart = value[:i], value[i+1:]
	}
	if wholePart == "" {
		wholePart = "0"
	}
	if len(fracPart) > 9 {
		return 0, errors.New("GRAM amount has too many decimals")
	}
	whole, err := strconv.ParseInt(wholePart, 10, 64)
	if err != nil || whole < 0 {
		return 0, errors.New("invalid GRAM amount")
	}
	if whole > math.MaxInt64/1_000_000_000 {
		return 0, errors.New("GRAM amount is too large")
	}
	fracNano, err := strconv.ParseInt(fracPart+strings.Repeat("0", 9-len(fracPart)), 10, 64)
	if err != nil {
		return 0, errors.New("invalid GRAM amount")
	}
	return whole*1_000_000_000 + fracNano, nil
}

// formatGramNano renders nanotons as the shortest decimal GRAM string.
func formatGramNano(nano int64) string {
	if nano <= 0 {
		return "0"
	}
	whole := nano / 1_000_000_000
	frac := nano % 1_000_000_000
	if frac == 0 {
		return strconv.FormatInt(whole, 10)
	}
	fracText := strings.TrimRight(fmt.Sprintf("%09d", frac), "0")
	return fmt.Sprintf("%d.%s", whole, fracText)
}

// validGramWallet accepts both TON user-friendly addresses (48 base64url
// characters) and raw workchain:hex addresses.
func validGramWallet(wallet string) bool {
	wallet = strings.TrimSpace(wallet)
	if wallet == "" {
		return false
	}
	if gramRawAddress.MatchString(wallet) {
		return true
	}
	if len(wallet) != 48 {
		return false
	}
	for _, r := range wallet {
		if (r >= 'A' && r <= 'Z') || (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r == '-' || r == '_' {
			continue
		}
		return false
	}
	return true
}

// newGramMemo returns a random comment that ties one transfer to one order.
func newGramMemo() (string, error) {
	buf := make([]byte, gramMemoLength)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	out := make([]byte, gramMemoLength)
	for i, b := range buf {
		out[i] = gramMemoAlphabet[int(b)%len(gramMemoAlphabet)]
	}
	return string(out), nil
}

func externalProviderFor(method string) string {
	switch method {
	case model.ShopPaymentStars:
		return ShopPaymentProviderTelegram
	case model.ShopPaymentGram:
		return ShopPaymentProviderGram
	case model.ShopPaymentBaleWallet:
		return ShopPaymentProviderBale
	default:
		return ""
	}
}

// SetExternalPayment snapshots a provider invoice on an order that is still
// waiting for money. A later status change wins, so a stale invoice can never
// overwrite a paid order.
func (s *ShopService) SetExternalPayment(orderID int, currency, amount, rateRls, invoiceID, paymentURL string) error {
	if orderID <= 0 {
		return errors.New("valid order id is required")
	}
	if strings.TrimSpace(currency) == "" || strings.TrimSpace(amount) == "" {
		return errors.New("payment currency and amount are required")
	}
	res := s.db().Model(&model.ShopOrder{}).
		Where("id = ? AND status = ? AND payment_method IN ?",
			orderID, model.ShopStatusAwaitingPayment, []string{model.ShopPaymentStars, model.ShopPaymentGram, model.ShopPaymentBaleWallet}).
		Updates(map[string]any{
			"payment_currency":   strings.ToUpper(strings.TrimSpace(currency)),
			"payment_amount":     strings.TrimSpace(amount),
			"payment_rate_rls":   strings.TrimSpace(rateRls),
			"payment_invoice_id": strings.TrimSpace(invoiceID),
			"payment_url":        strings.TrimSpace(paymentURL),
			"updated_at":         time.Now().UnixMilli(),
		})
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected != 1 {
		return ErrShopOrderNotPending
	}
	return nil
}

// SetGramInvoice stores the quoted GRAM amount and the unique transfer memo.
func (s *ShopService) SetGramInvoice(orderID int, amount, rateRls, memo string) error {
	amount = strings.TrimSpace(amount)
	memo = strings.TrimSpace(memo)
	if orderID <= 0 {
		return errors.New("valid order id is required")
	}
	if nano, err := gramToNano(amount); err != nil || nano <= 0 {
		return errors.New("invalid GRAM amount")
	}
	if memo == "" || len(memo) > 64 {
		return errors.New("invalid GRAM memo")
	}
	err := s.db().Transaction(func(tx *gorm.DB) error {
		var existing int64
		if err := tx.Model(&model.ShopOrder{}).
			Where("payment_memo = ? AND id <> ? AND status = ?", memo, orderID, model.ShopStatusAwaitingPayment).
			Count(&existing).Error; err != nil {
			return err
		}
		if existing > 0 {
			return errGramMemoInUse
		}
		res := tx.Model(&model.ShopOrder{}).
			Where("id = ? AND status = ? AND payment_method = ?", orderID, model.ShopStatusAwaitingPayment, model.ShopPaymentGram).
			Updates(map[string]any{
				"payment_currency":   "GRAM",
				"payment_amount":     amount,
				"payment_rate_rls":   strings.TrimSpace(rateRls),
				"payment_memo":       memo,
				"payment_invoice_id": "",
				"payment_url":        "",
				"updated_at":         time.Now().UnixMilli(),
			})
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected != 1 {
			return ErrShopOrderNotPending
		}
		return nil
	})
	return err
}

// PrepareGramInvoice quotes an existing GRAM order at the live rate and gives
// it a fresh memo. The order row keeps both values, so a later rate movement
// cannot change what the buyer was asked to send.
func (s *ShopService) PrepareGramInvoice(orderID int, rialRate float64) (*model.ShopOrder, error) {
	order, err := s.GetOrder(orderID)
	if err != nil {
		return nil, err
	}
	if order.PaymentMethod != model.ShopPaymentGram {
		return nil, errors.New("order is not a GRAM order")
	}
	if order.Status != model.ShopStatusAwaitingPayment {
		return nil, ErrShopOrderNotPending
	}
	amount, err := ShopGramForToman(order.AmountToman, rialRate)
	if err != nil {
		return nil, err
	}
	for attempt := 0; attempt < 3; attempt++ {
		memo, err := newGramMemo()
		if err != nil {
			return nil, err
		}
		err = s.SetGramInvoice(orderID, amount, strconv.FormatFloat(rialRate, 'f', -1, 64), memo)
		if err == nil {
			return s.GetOrder(orderID)
		}
		if !errors.Is(err, errGramMemoInUse) {
			return nil, err
		}
	}
	return nil, errors.New("could not allocate a unique GRAM memo")
}

// ValidateStarsPreCheckout is the last gate before Telegram charges the buyer:
// the order, its owner, the currency, and the exact Star count must all agree.
func (s *ShopService) ValidateStarsPreCheckout(orderID int, buyerID int64, currency string, totalAmount int) (*model.ShopOrder, error) {
	if orderID <= 0 || buyerID <= 0 {
		return nil, errors.New("invalid invoice reference")
	}
	if !strings.EqualFold(strings.TrimSpace(currency), "XTR") {
		return nil, errors.New("invoice currency is not Telegram Stars")
	}
	var order model.ShopOrder
	if err := s.db().First(&order, orderID).Error; err != nil {
		return nil, err
	}
	if order.PaymentMethod != model.ShopPaymentStars {
		return nil, errors.New("order is not a Stars order")
	}
	if order.BuyerTelegramID != buyerID {
		return nil, ErrShopNotOwner
	}
	if order.Status != model.ShopStatusAwaitingPayment {
		return nil, ErrShopOrderNotPending
	}
	expected, err := strconv.Atoi(strings.TrimSpace(order.PaymentAmount))
	if err != nil || expected != totalAmount {
		return nil, errors.New("Stars amount does not match the order")
	}
	return &order, nil
}

// BaleWalletRialAmount converts a Toman price to the Rial (IRR) amount a Bale
// wallet invoice must charge. Bale prices every invoice in Rial, the shop in
// Toman, and 1 Toman = 10 Rial.
func BaleWalletRialAmount(amountToman int64) int64 {
	return amountToman * BaleTomanToRial
}

// ValidateBaleWalletPreCheckout is the last gate before Bale charges the buyer:
// the order, its owner, the Rial currency, and the exact Rial amount must all
// agree. It mirrors ValidateStarsPreCheckout for the Bale wallet rail.
func (s *ShopService) ValidateBaleWalletPreCheckout(orderID int, buyerID int64, currency string, totalAmount int) (*model.ShopOrder, error) {
	if orderID <= 0 || buyerID <= 0 {
		return nil, errors.New("invalid invoice reference")
	}
	if !strings.EqualFold(strings.TrimSpace(currency), "IRR") {
		return nil, errors.New("invoice currency is not Bale wallet Rial")
	}
	var order model.ShopOrder
	if err := s.db().First(&order, orderID).Error; err != nil {
		return nil, err
	}
	if order.PaymentMethod != model.ShopPaymentBaleWallet {
		return nil, errors.New("order is not a Bale wallet order")
	}
	if order.BuyerTelegramID != buyerID {
		return nil, ErrShopNotOwner
	}
	if order.Status != model.ShopStatusAwaitingPayment {
		return nil, ErrShopOrderNotPending
	}
	expected, err := strconv.Atoi(strings.TrimSpace(order.PaymentAmount))
	if err != nil || expected != totalAmount {
		return nil, errors.New("Bale wallet amount does not match the order")
	}
	return &order, nil
}

// ConfirmExternalPayment is the exactly-once entry point for a provider-confirmed
// charge. The unique claim rows stop a replayed update and a charge shared by two
// orders; only the claim winner delivers the service.
func (s *ShopService) ConfirmExternalPayment(orderID int, provider, chargeID, paidAsset, paidAmount string) (*ShopFulfillmentResult, bool, error) {
	if orderID <= 0 {
		return nil, false, errors.New("valid order id is required")
	}
	provider = strings.TrimSpace(provider)
	chargeID = strings.TrimSpace(chargeID)
	if provider == "" || chargeID == "" {
		return nil, false, errors.New("provider and charge id are required")
	}
	var order model.ShopOrder
	claimed := false
	now := time.Now().UnixMilli()
	err := s.db().Transaction(func(tx *gorm.DB) error {
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&order, orderID).Error; err != nil {
			return err
		}
		if !externalShopPayment(order.PaymentMethod) || externalProviderFor(order.PaymentMethod) != provider {
			return errors.New("payment provider does not match the order")
		}
		switch order.PaymentMethod {
		case model.ShopPaymentStars:
			expected := strings.TrimSpace(order.PaymentAmount)
			if expected == "" || strings.TrimSpace(paidAmount) != expected {
				return errors.New("paid Star amount does not match the order")
			}
		case model.ShopPaymentGram:
			expected, expectedErr := gramToNano(order.PaymentAmount)
			paid, paidErr := gramToNano(paidAmount)
			if expectedErr != nil || paidErr != nil || paid < expected {
				return errors.New("paid GRAM amount does not match the order")
			}
		case model.ShopPaymentBaleWallet:
			// Bale wallet charges the exact Rial invoice amount; PaymentAmount
			// holds the quoted Rial total written by SetExternalPayment.
			expected := strings.TrimSpace(order.PaymentAmount)
			if expected == "" || strings.TrimSpace(paidAmount) != expected {
				return errors.New("paid Bale wallet amount does not match the order")
			}
		}
		var existing int64
		if err := tx.Model(&model.ShopPaymentClaim{}).
			Where("order_id = ? OR provider_charge_id = ?", orderID, chargeID).
			Count(&existing).Error; err != nil {
			return err
		}
		if existing > 0 || order.Status != model.ShopStatusAwaitingPayment {
			return nil
		}
		res := tx.Model(&model.ShopOrder{}).
			Where("id = ? AND status = ?", orderID, model.ShopStatusAwaitingPayment).
			Updates(map[string]any{
				"status":            model.ShopStatusFulfilling,
				"paid_at":           now,
				"payment_charge_id": chargeID,
				"paid_asset":        strings.TrimSpace(paidAsset),
				"paid_amount":       strings.TrimSpace(paidAmount),
				"updated_at":        now,
			})
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected != 1 {
			return nil
		}
		claim := model.ShopPaymentClaim{OrderId: orderID, Provider: provider, ProviderChargeID: chargeID}
		if err := tx.Create(&claim).Error; err != nil {
			return err
		}
		claimed = true
		order.Status = model.ShopStatusFulfilling
		order.PaidAt = now
		order.PaymentChargeID = chargeID
		order.PaidAsset = strings.TrimSpace(paidAsset)
		order.PaidAmount = strings.TrimSpace(paidAmount)
		return nil
	})
	if err != nil {
		return nil, false, err
	}
	if !claimed {
		current, getErr := s.GetOrder(orderID)
		return &ShopFulfillmentResult{Order: current, Delivered: false}, false, getErr
	}
	result, fulfillErr := s.runClaimedFulfillment(&order)
	return result, true, fulfillErr
}

type gramTransactionsPayload struct {
	Transactions []struct {
		Hash  string `json:"hash"`
		Now   int64  `json:"now"`
		InMsg *struct {
			Value          string `json:"value"`
			DecodedOpcode  string `json:"decoded_opcode"`
			MessageContent *struct {
				Decoded *struct {
					Type    string `json:"@type"`
					Comment string `json:"comment"`
				} `json:"decoded"`
			} `json:"message_content"`
		} `json:"in_msg"`
	} `json:"transactions"`
}

// ListGramTransactions reads recent incoming transactions of the shop wallet.
// toncenter needs no API key at low rates; an optional key lifts the limit when
// many buyers press "I paid" at once.
func ListGramTransactions(ctx context.Context, wallet, apiKey string, limit int) ([]GramTransaction, error) {
	wallet = strings.TrimSpace(wallet)
	if !validGramWallet(wallet) {
		return nil, errors.New("invalid GRAM wallet address")
	}
	if limit <= 0 || limit > 200 {
		limit = 100
	}
	endpoint := strings.TrimRight(gramAPIBase, "/") + "/transactions?account=" + url.QueryEscape(wallet) +
		"&limit=" + strconv.Itoa(limit) + "&sort=desc"
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/json")
	if apiKey = strings.TrimSpace(apiKey); apiKey != "" {
		req.Header.Set("X-API-Key", apiKey)
	}
	resp, err := shopHTTPClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("fetch GRAM transactions: %w", err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("fetch GRAM transactions: unexpected status %d", resp.StatusCode)
	}
	var payload gramTransactionsPayload
	if err := json.Unmarshal(body, &payload); err != nil {
		return nil, fmt.Errorf("fetch GRAM transactions: %w", err)
	}
	out := make([]GramTransaction, 0, len(payload.Transactions))
	for _, tx := range payload.Transactions {
		if tx.InMsg == nil || tx.InMsg.MessageContent == nil || tx.InMsg.MessageContent.Decoded == nil {
			continue
		}
		comment := strings.TrimSpace(tx.InMsg.MessageContent.Decoded.Comment)
		if comment == "" {
			continue
		}
		if tx.InMsg.DecodedOpcode != "" && tx.InMsg.DecodedOpcode != "text_comment" {
			continue
		}
		value, err := strconv.ParseInt(strings.TrimSpace(tx.InMsg.Value), 10, 64)
		if err != nil || value <= 0 {
			continue
		}
		out = append(out, GramTransaction{
			Hash: tx.Hash, Comment: comment, ValueNano: value, Timestamp: tx.Now,
		})
	}
	return out, nil
}

// MatchGramPayment finds transfers carrying the order's memo. Summing all of
// them lets a buyer fix a shortfall with a second transfer; the exactly-once
// claim still delivers the order only once.
func (s *ShopService) MatchGramPayment(order *model.ShopOrder, transactions []GramTransaction) (*ShopFulfillmentResult, bool, error) {
	if order == nil {
		return nil, false, errors.New("order is required")
	}
	if order.PaymentMethod != model.ShopPaymentGram {
		return nil, false, errors.New("order is not a GRAM order")
	}
	if order.Status != model.ShopStatusAwaitingPayment {
		return &ShopFulfillmentResult{Order: order, Delivered: false}, false, nil
	}
	memo := strings.TrimSpace(order.PaymentMemo)
	if memo == "" {
		return nil, false, errors.New("GRAM order has no memo")
	}
	expected, err := gramToNano(order.PaymentAmount)
	if err != nil || expected <= 0 {
		return nil, false, errors.New("GRAM order has no valid amount")
	}
	total := int64(0)
	chargeID := ""
	for _, tx := range transactions {
		if tx.Comment != memo || tx.ValueNano <= 0 {
			continue
		}
		if chargeID == "" {
			chargeID = "gram:" + tx.Hash
		}
		if tx.ValueNano > math.MaxInt64-total {
			total = math.MaxInt64
			break
		}
		total += tx.ValueNano
	}
	if chargeID == "" || total < expected {
		return nil, false, nil
	}
	return s.ConfirmExternalPayment(order.Id, ShopPaymentProviderGram, chargeID, "GRAM", formatGramNano(total))
}

// CheckGramOrderPayment reads the chain and delivers a paid order on demand, so
// a buyer never has to wait for the polling job.
func (s *ShopService) CheckGramOrderPayment(ctx context.Context, wallet, apiKey string, orderID int) (*ShopFulfillmentResult, bool, error) {
	order, err := s.GetOrder(orderID)
	if err != nil {
		return nil, false, err
	}
	if order.PaymentMethod != model.ShopPaymentGram {
		return nil, false, errors.New("order is not a GRAM order")
	}
	if order.Status != model.ShopStatusAwaitingPayment {
		return &ShopFulfillmentResult{Order: order, Delivered: false}, false, nil
	}
	transactions, err := ListGramTransactions(ctx, wallet, apiKey, 100)
	if err != nil {
		return nil, false, err
	}
	return s.MatchGramPayment(order, transactions)
}

// CancelExternalOrder fails an unpaid external order after the shop could not
// produce a valid invoice (rate outage, missing wallet). Nothing was charged,
// so no wallet refund is involved.
func (s *ShopService) CancelExternalOrder(orderID int, reason string) error {
	if orderID <= 0 {
		return errors.New("valid order id is required")
	}
	res := s.db().Model(&model.ShopOrder{}).
		Where("id = ? AND status = ? AND payment_method IN ?",
			orderID, model.ShopStatusAwaitingPayment, []string{model.ShopPaymentStars, model.ShopPaymentGram, model.ShopPaymentBaleWallet}).
		Updates(map[string]any{
			"status": model.ShopStatusFailed, "error": strings.TrimSpace(reason),
			"updated_at": time.Now().UnixMilli(),
		})
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected != 1 {
		return ErrShopOrderNotPending
	}
	return nil
}

// PendingGramOrders bounds the polling job to recent, still-unpaid orders.
func (s *ShopService) PendingGramOrders(limit int) ([]model.ShopOrder, error) {
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	rows := make([]model.ShopOrder, 0, limit)
	err := s.db().
		Where("payment_method = ? AND status = ? AND created_at >= ?",
			model.ShopPaymentGram, model.ShopStatusAwaitingPayment, time.Now().Add(-48*time.Hour).UnixMilli()).
		Order("id asc").Limit(limit).Find(&rows).Error
	return rows, err
}
