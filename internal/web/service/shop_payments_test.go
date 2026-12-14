package service

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strconv"
	"sync/atomic"
	"testing"
	"time"

	"github.com/mhsanaei/3x-ui/v3/internal/database"
	"github.com/mhsanaei/3x-ui/v3/internal/database/model"
)

func resetShopRateCache() {
	shopRateMu.Lock()
	shopRateValue, shopRateFetched = 0, time.Time{}
	shopRateMu.Unlock()
}

func TestShopStarsForTomanRoundsUp(t *testing.T) {
	// 100,000 Toman at 2,904,900 Rial/USDT is 0.3442 USD; at 0.013 USD per Star
	// that is 26.48, so the invoice must ask for 27 Stars, never 26.
	stars, err := ShopStarsForToman(100_000, 0.013, 2_904_900)
	if err != nil {
		t.Fatal(err)
	}
	if stars != 27 {
		t.Fatalf("stars = %d, want 27 (round up)", stars)
	}
	stars, err = ShopStarsForToman(1, 0.013, 2_904_900)
	if err != nil || stars != 1 {
		t.Fatalf("a tiny order must still cost one Star: %d, %v", stars, err)
	}
	if _, err := ShopStarsForToman(100_000, 0, 2_904_900); err == nil {
		t.Fatal("a zero Star value must be refused")
	}
}

func TestShopCryptoUSDAmountRoundsUpToCents(t *testing.T) {
	usd, err := ShopCryptoUSDAmount(100_000, 2_904_900)
	if err != nil {
		t.Fatal(err)
	}
	if usd != "0.35" {
		t.Fatalf("usd = %s, want 0.35", usd)
	}
	usd, err = ShopCryptoUSDAmount(1, 2_904_900)
	if err != nil || usd != "0.01" {
		t.Fatalf("tiny order = %s, %v; want the one-cent minimum", usd, err)
	}
	if _, err := ShopCryptoUSDAmount(0, 2_904_900); err == nil {
		t.Fatal("a zero Toman amount must be refused")
	}
	if _, err := TomanToUSD(100, 0); err == nil {
		t.Fatal("a zero rate must be refused")
	}
}

func TestLiveUSDTRIALRateUsesNobitexAndCaches(t *testing.T) {
	origURL, origClient := nobitexStatsURL, shopHTTPClient
	t.Cleanup(func() {
		nobitexStatsURL, shopHTTPClient = origURL, origClient
		resetShopRateCache()
	})
	resetShopRateCache()

	var hits int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(&hits, 1)
		if r.URL.Query().Get("dstCurrency") != "rls" {
			t.Errorf("unexpected query: %s", r.URL.RawQuery)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"status":"ok","stats":{"usdt-rls":{"latest":"2904900"}}}`))
	}))
	defer srv.Close()
	nobitexStatsURL = srv.URL + "/market/stats?dstCurrency=rls"
	rate, err := LiveUSDTRIALRate(context.Background())
	if err != nil || rate != 2_904_900 {
		t.Fatalf("rate = %v, %v", rate, err)
	}
	if _, err := LiveUSDTRIALRate(context.Background()); err != nil {
		t.Fatal(err)
	}
	if got := atomic.LoadInt32(&hits); got != 1 {
		t.Fatalf("Nobitex hits = %d, want 1 (cached)", got)
	}
}

func TestLiveUSDTRIALRateRejectsImplausiblePrice(t *testing.T) {
	origURL := nobitexStatsURL
	t.Cleanup(func() {
		nobitexStatsURL = origURL
		resetShopRateCache()
	})
	resetShopRateCache()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"status":"ok","stats":{"usdt-rls":{"latest":"1"}}}`))
	}))
	defer srv.Close()
	nobitexStatsURL = srv.URL
	if _, err := LiveUSDTRIALRate(context.Background()); err == nil {
		t.Fatal("a one-Rial USDT price must be refused")
	}
}

func TestConfirmExternalPaymentIsExactlyOnce(t *testing.T) {
	setupBulkDB(t)
	plan := seedShopPlan(t, 50_000)
	shops := &ShopService{FulfillFunc: func(order *model.ShopOrder) (bool, error) { return false, nil }}
	order, err := shops.CreateOrder(ShopOrderRequest{
		BuyerTelegramID: 77, BuyerFirstName: "Buyer", PlanId: plan.Id,
		Type: model.ShopOrderTypePurchase, PaymentMethod: model.ShopPaymentStars,
	})
	if err != nil {
		t.Fatal(err)
	}
	if order.Status != model.ShopStatusAwaitingPayment {
		t.Fatalf("a Stars order must wait for payment, got %s", order.Status)
	}
	if err := shops.SetExternalPayment(order.Id, "XTR", "10", "2904900", "", ""); err != nil {
		t.Fatal(err)
	}
	if _, _, err := shops.ConfirmExternalPayment(order.Id, ShopPaymentProviderCryptoBot, "wrong-provider", "XTR", "10"); err == nil {
		t.Fatal("a Crypto Pay charge must not confirm a Stars order")
	}

	result, claimed, err := shops.ConfirmExternalPayment(order.Id, ShopPaymentProviderTelegram, "telegram-charge-1", "XTR", "10")
	if err != nil || !claimed || result == nil || !result.Delivered {
		t.Fatalf("first confirmation = %+v, claimed %v, err %v", result, claimed, err)
	}
	if result.Order.Status != model.ShopStatusCompleted {
		t.Fatalf("delivered order status = %s", result.Order.Status)
	}
	var claims int64
	if err := database.GetDB().Model(&model.ShopPaymentClaim{}).Where("order_id = ?", order.Id).Count(&claims).Error; err != nil {
		t.Fatal(err)
	}
	if claims != 1 {
		t.Fatalf("claims = %d, want 1", claims)
	}

	// A replayed Telegram update must not deliver or claim again.
	replay, claimed, err := shops.ConfirmExternalPayment(order.Id, ShopPaymentProviderTelegram, "telegram-charge-1", "XTR", "10")
	if err != nil || claimed || replay == nil || replay.Delivered {
		t.Fatalf("replay = %+v, claimed %v, err %v", replay, claimed, err)
	}
	// A second, different charge cannot attach to the same order either.
	second, claimed, err := shops.ConfirmExternalPayment(order.Id, ShopPaymentProviderTelegram, "telegram-charge-2", "XTR", "10")
	if err != nil || claimed || second.Delivered {
		t.Fatalf("second charge = %+v, claimed %v, err %v", second, claimed, err)
	}
}

func TestValidateStarsPreCheckout(t *testing.T) {
	setupBulkDB(t)
	plan := seedShopPlan(t, 50_000)
	shops := &ShopService{}
	order, err := shops.CreateOrder(ShopOrderRequest{
		BuyerTelegramID: 88, BuyerFirstName: "Buyer", PlanId: plan.Id,
		Type: model.ShopOrderTypePurchase, PaymentMethod: model.ShopPaymentStars,
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := shops.SetExternalPayment(order.Id, "XTR", "10", "2904900", "", ""); err != nil {
		t.Fatal(err)
	}
	if _, err := shops.ValidateStarsPreCheckout(order.Id, 88, "XTR", 10); err != nil {
		t.Fatalf("a matching pre-checkout was refused: %v", err)
	}
	if _, err := shops.ValidateStarsPreCheckout(order.Id, 89, "XTR", 10); !errors.Is(err, ErrShopNotOwner) {
		t.Fatalf("foreign buyer error = %v", err)
	}
	if _, err := shops.ValidateStarsPreCheckout(order.Id, 88, "USD", 10); err == nil {
		t.Fatal("a non-XTR currency was accepted")
	}
	if _, err := shops.ValidateStarsPreCheckout(order.Id, 88, "XTR", 9); err == nil {
		t.Fatal("a mismatched Star count was accepted")
	}
}

func TestCryptoPayInvoiceCreateAndPaidCheck(t *testing.T) {
	setupBulkDB(t)
	plan := seedShopPlan(t, 100_000)
	shops := &ShopService{FulfillFunc: func(order *model.ShopOrder) (bool, error) { return false, nil }}
	order, err := shops.CreateOrder(ShopOrderRequest{
		BuyerTelegramID: 99, BuyerFirstName: "Buyer", PlanId: plan.Id,
		Type: model.ShopOrderTypePurchase, PaymentMethod: model.ShopPaymentCrypto,
	})
	if err != nil {
		t.Fatal(err)
	}

	origBase, origClient := cryptoPayAPIBase, shopHTTPClient
	t.Cleanup(func() { cryptoPayAPIBase, shopHTTPClient = origBase, origClient })
	var paid atomic.Bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Crypto-Pay-API-Token") != "test-token" {
			t.Errorf("missing Crypto Pay token header")
		}
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.URL.Path == "/api/createInvoice":
			_, _ = w.Write([]byte(`{"ok":true,"result":{"invoice_id":555,"hash":"invoice-hash","status":"active","bot_invoice_url":"https://t.me/CryptoBot?start=IV555","currency_type":"fiat","fiat":"USD","amount":"0.35"}}`))
		case r.URL.Path == "/api/getInvoices":
			status := "active"
			if paid.Load() {
				status = "paid"
			}
			_, _ = fmt.Fprintf(w, `{"ok":true,"result":{"items":[{"invoice_id":555,"hash":"invoice-hash","status":%q,"paid_asset":"USDT","paid_amount":"0.35","bot_invoice_url":"https://t.me/CryptoBot?start=IV555"}]}}`, status)
		default:
			t.Errorf("unexpected Crypto Pay path: %s", r.URL.Path)
			_, _ = w.Write([]byte(`{"ok":false,"error":"unexpected"}`))
		}
	}))
	defer srv.Close()
	cryptoPayAPIBase = srv.URL + "/api"

	ctx := context.Background()
	invoice, err := CreateCryptoPayInvoice(ctx, "test-token", "Order", fmt.Sprintf("shop:%d", order.Id), "0.35")
	if err != nil {
		t.Fatal(err)
	}
	if invoice.InvoiceID != 555 || invoice.BotInvoiceURL == "" {
		t.Fatalf("invoice = %+v", invoice)
	}
	if err := shops.SetExternalPayment(order.Id, "USD", "0.35", "2904900", strconv.FormatInt(invoice.InvoiceID, 10), invoice.BotInvoiceURL); err != nil {
		t.Fatal(err)
	}

	result, confirmed, err := shops.CheckCryptoOrderPayment(ctx, "test-token", order.Id)
	if err != nil || confirmed || result != nil {
		t.Fatalf("unpaid check = %+v, %v, %v", result, confirmed, err)
	}
	paid.Store(true)
	result, confirmed, err = shops.CheckCryptoOrderPayment(ctx, "test-token", order.Id)
	if err != nil || !confirmed || !result.Delivered {
		t.Fatalf("paid check = %+v, %v, %v", result, confirmed, err)
	}
	if result.Order.PaidAsset != "USDT" || result.Order.PaidAmount != "0.35" {
		t.Fatalf("paid snapshot = %+v", result.Order)
	}
}
