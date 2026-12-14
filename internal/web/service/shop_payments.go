package service

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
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
	// Stars charge; ShopPaymentProviderCryptoBot is the Crypto Pay invoice.
	ShopPaymentProviderTelegram  = "telegram"
	ShopPaymentProviderCryptoBot = "cryptobot"

	shopPaymentHTTPTimeout = 20 * time.Second
	// Nobitex allows 20 requests per minute per IP. One minute of caching keeps a
	// busy shop far below that while still giving every buyer a live rate.
	nobitexRateTTL = 60 * time.Second
)

var (
	// Overridable in tests only; production always talks to the real endpoints.
	nobitexStatsURL  = "https://apiv2.nobitex.ir/market/stats?dstCurrency=rls"
	cryptoPayAPIBase = "https://pay.crypt.bot/api"

	shopHTTPClient = &http.Client{Timeout: shopPaymentHTTPTimeout}

	shopRateMu      sync.Mutex
	shopRateValue   float64
	shopRateFetched time.Time
)

// ShopCryptoInvoice is the subset of a Crypto Pay invoice the shop needs.
type ShopCryptoInvoice struct {
	InvoiceID     int64
	Hash          string
	Status        string
	BotInvoiceURL string
	PaidAsset     string
	PaidAmount    string
}

// LiveUSDTRIALRate returns the latest Nobitex USDT/RLS price, cached briefly so a
// burst of buyers cannot trip the public API's rate limit. A stale value is
// never used: an outage fails the quote instead of silently mispricing it.
func LiveUSDTRIALRate(ctx context.Context) (float64, error) {
	shopRateMu.Lock()
	if shopRateValue > 0 && time.Since(shopRateFetched) < nobitexRateTTL {
		rate := shopRateValue
		shopRateMu.Unlock()
		return rate, nil
	}
	shopRateMu.Unlock()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, nobitexStatsURL, nil)
	if err != nil {
		return 0, err
	}
	req.Header.Set("Accept", "application/json")
	resp, err := shopHTTPClient.Do(req)
	if err != nil {
		return 0, fmt.Errorf("fetch live USDT/RLS rate: %w", err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return 0, err
	}
	if resp.StatusCode != http.StatusOK {
		return 0, fmt.Errorf("live USDT/RLS rate: unexpected status %d", resp.StatusCode)
	}
	var payload struct {
		Status string `json:"status"`
		Stats  map[string]struct {
			Latest string `json:"latest"`
		} `json:"stats"`
	}
	if err := json.Unmarshal(body, &payload); err != nil {
		return 0, fmt.Errorf("live USDT/RLS rate: %w", err)
	}
	entry, ok := payload.Stats["usdt-rls"]
	if !ok {
		return 0, errors.New("live USDT/RLS rate: usdt-rls market is missing")
	}
	rate, err := strconv.ParseFloat(strings.TrimSpace(entry.Latest), 64)
	if err != nil || math.IsNaN(rate) || math.IsInf(rate, 0) || rate <= 0 {
		return 0, errors.New("live USDT/RLS rate: invalid latest price")
	}
	// A wrong market or a corrupt payload must never become an invoice price.
	if rate < 1000 || rate > 100_000_000 {
		return 0, errors.New("live USDT/RLS rate is implausible")
	}

	shopRateMu.Lock()
	shopRateValue, shopRateFetched = rate, time.Now()
	shopRateMu.Unlock()
	return rate, nil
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

// ShopCryptoUSDAmount rounds a converted price up to whole cents, the precision
// Crypto Pay accepts for a fiat invoice.
func ShopCryptoUSDAmount(amountToman int64, rialRate float64) (string, error) {
	usd, err := TomanToUSD(amountToman, rialRate)
	if err != nil {
		return "", err
	}
	cents := math.Ceil(usd*100 - 1e-9)
	if cents < 1 {
		cents = 1
	}
	return strconv.FormatFloat(cents/100, 'f', 2, 64), nil
}

func externalProviderFor(method string) string {
	switch method {
	case model.ShopPaymentStars:
		return ShopPaymentProviderTelegram
	case model.ShopPaymentCrypto:
		return ShopPaymentProviderCryptoBot
	default:
		return ""
	}
}

// SetExternalPayment snapshots the provider invoice on an order that is still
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
			orderID, model.ShopStatusAwaitingPayment, []string{model.ShopPaymentStars, model.ShopPaymentCrypto}).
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
		if order.PaymentMethod == model.ShopPaymentStars {
			expected := strings.TrimSpace(order.PaymentAmount)
			if expected == "" || strings.TrimSpace(paidAmount) != expected {
				return errors.New("paid Star amount does not match the order")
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

type cryptoPayEnvelope struct {
	Ok     bool            `json:"ok"`
	Error  string          `json:"error"`
	Result json.RawMessage `json:"result"`
}

type cryptoPayInvoicePayload struct {
	InvoiceID     int64  `json:"invoice_id"`
	Hash          string `json:"hash"`
	Status        string `json:"status"`
	BotInvoiceURL string `json:"bot_invoice_url"`
	PaidAsset     string `json:"paid_asset"`
	PaidAmount    string `json:"paid_amount"`
}

func cryptoPayCall(ctx context.Context, token, method string, params any, out any) error {
	token = strings.TrimSpace(token)
	if token == "" {
		return errors.New("Crypto Pay token is not configured")
	}
	body, err := json.Marshal(params)
	if err != nil {
		return err
	}
	url := strings.TrimRight(cryptoPayAPIBase, "/") + "/" + method
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Crypto-Pay-API-Token", token)
	resp, err := shopHTTPClient.Do(req)
	if err != nil {
		return fmt.Errorf("Crypto Pay %s: %w", method, err)
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return err
	}
	var envelope cryptoPayEnvelope
	if err := json.Unmarshal(raw, &envelope); err != nil {
		return fmt.Errorf("Crypto Pay %s: %w", method, err)
	}
	if !envelope.Ok {
		message := strings.TrimSpace(envelope.Error)
		if message == "" {
			message = "unknown error"
		}
		return fmt.Errorf("Crypto Pay %s: %s", method, message)
	}
	if out != nil {
		if err := json.Unmarshal(envelope.Result, out); err != nil {
			return fmt.Errorf("Crypto Pay %s: %w", method, err)
		}
	}
	return nil
}

// CreateCryptoPayInvoice opens a fiat (USD) invoice; Crypto Pay converts it to
// whichever coin the buyer pays with, so the shop price never moves after the
// live quote was taken.
func CreateCryptoPayInvoice(ctx context.Context, token, description, payload, usdAmount string) (*ShopCryptoInvoice, error) {
	usdAmount = strings.TrimSpace(usdAmount)
	if usdAmount == "" {
		return nil, errors.New("invoice amount is required")
	}
	params := map[string]any{
		"currency_type": "fiat",
		"fiat":          "USD",
		"amount":        usdAmount,
		"description":   description,
		"payload":       payload,
		"expires_in":    3600,
	}
	var result cryptoPayInvoicePayload
	if err := cryptoPayCall(ctx, token, "createInvoice", params, &result); err != nil {
		return nil, err
	}
	if result.InvoiceID <= 0 || strings.TrimSpace(result.BotInvoiceURL) == "" {
		return nil, errors.New("Crypto Pay returned an incomplete invoice")
	}
	return &ShopCryptoInvoice{
		InvoiceID: result.InvoiceID, Hash: result.Hash, Status: result.Status,
		BotInvoiceURL: result.BotInvoiceURL, PaidAsset: result.PaidAsset, PaidAmount: result.PaidAmount,
	}, nil
}

// GetCryptoPayInvoice reads one invoice back. Polling is the delivery path when
// the panel cannot expose a public webhook.
func GetCryptoPayInvoice(ctx context.Context, token string, invoiceID int64) (*ShopCryptoInvoice, error) {
	if invoiceID <= 0 {
		return nil, errors.New("valid invoice id is required")
	}
	params := map[string]any{"invoice_ids": strconv.FormatInt(invoiceID, 10)}
	var result struct {
		Items []cryptoPayInvoicePayload `json:"items"`
	}
	if err := cryptoPayCall(ctx, token, "getInvoices", params, &result); err != nil {
		return nil, err
	}
	for _, item := range result.Items {
		if item.InvoiceID == invoiceID {
			return &ShopCryptoInvoice{
				InvoiceID: item.InvoiceID, Hash: item.Hash, Status: item.Status,
				BotInvoiceURL: item.BotInvoiceURL, PaidAsset: item.PaidAsset, PaidAmount: item.PaidAmount,
			}, nil
		}
	}
	return nil, errors.New("Crypto Pay invoice was not found")
}

// CheckCryptoOrderPayment verifies a pending crypto order against Crypto Pay and
// delivers it if the invoice is paid. The second return value reports whether
// this call performed the confirmation.
func (s *ShopService) CheckCryptoOrderPayment(ctx context.Context, token string, orderID int) (*ShopFulfillmentResult, bool, error) {
	var order model.ShopOrder
	if err := s.db().First(&order, orderID).Error; err != nil {
		return nil, false, err
	}
	if order.PaymentMethod != model.ShopPaymentCrypto {
		return nil, false, errors.New("order is not a crypto order")
	}
	if order.Status != model.ShopStatusAwaitingPayment {
		return &ShopFulfillmentResult{Order: &order, Delivered: false}, false, nil
	}
	invoiceID, err := strconv.ParseInt(strings.TrimSpace(order.PaymentInvoiceID), 10, 64)
	if err != nil || invoiceID <= 0 {
		return nil, false, errors.New("crypto order has no invoice")
	}
	invoice, err := GetCryptoPayInvoice(ctx, token, invoiceID)
	if err != nil {
		return nil, false, err
	}
	if invoice.Status == "expired" {
		// Crypto Pay will not accept money for an expired invoice, so the unpaid
		// order can fail safely instead of lingering in the admin list.
		if err := s.CancelExternalOrder(orderID, "crypto invoice expired"); err != nil && !errors.Is(err, ErrShopOrderNotPending) {
			return nil, false, err
		}
		current, _ := s.GetOrder(orderID)
		return &ShopFulfillmentResult{Order: current, Delivered: false}, false, nil
	}
	if invoice.Status != "paid" {
		return nil, false, nil
	}
	chargeID := strings.TrimSpace(invoice.Hash)
	if chargeID == "" {
		chargeID = strconv.FormatInt(invoice.InvoiceID, 10)
	}
	return s.ConfirmExternalPayment(orderID, ShopPaymentProviderCryptoBot, chargeID, invoice.PaidAsset, invoice.PaidAmount)
}

// CancelExternalOrder fails an unpaid external order after the shop could not
// produce a valid invoice (rate outage, provider rejection). Nothing was
// charged, so no wallet refund is involved.
func (s *ShopService) CancelExternalOrder(orderID int, reason string) error {
	if orderID <= 0 {
		return errors.New("valid order id is required")
	}
	res := s.db().Model(&model.ShopOrder{}).
		Where("id = ? AND status = ? AND payment_method IN ?",
			orderID, model.ShopStatusAwaitingPayment, []string{model.ShopPaymentStars, model.ShopPaymentCrypto}).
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

// PendingCryptoOrders bounds the polling job to recent, still-unpaid invoices.
func (s *ShopService) PendingCryptoOrders(limit int) ([]model.ShopOrder, error) {
	if limit <= 0 || limit > 200 {
		limit = 25
	}
	rows := make([]model.ShopOrder, 0, limit)
	err := s.db().
		Where("payment_method = ? AND status = ? AND created_at >= ?",
			model.ShopPaymentCrypto, model.ShopStatusAwaitingPayment, time.Now().Add(-48*time.Hour).UnixMilli()).
		Order("id asc").Limit(limit).Find(&rows).Error
	return rows, err
}
