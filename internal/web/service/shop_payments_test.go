package service

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/mhsanaei/3x-ui/v3/internal/database"
	"github.com/mhsanaei/3x-ui/v3/internal/database/model"
)

func resetShopRateCache() {
	shopRateMu.Lock()
	shopRateCache = map[string]shopRateCacheEntry{}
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

func TestShopGramForTomanRoundsUp(t *testing.T) {
	// 100,000 Toman = 1,000,000 Rial; at 2,126,990 Rial/GRAM that is 0.470149
	// GRAM, which must round UP to 0.4702 and never down.
	amount, err := ShopGramForToman(100_000, 2_126_990)
	if err != nil {
		t.Fatal(err)
	}
	if amount != "0.4702" {
		t.Fatalf("gram = %s, want 0.4702", amount)
	}
	amount, err = ShopGramForToman(1, 2_126_990)
	if err != nil || amount != "0.01" {
		t.Fatalf("tiny order = %s, %v; want the 0.01 GRAM minimum", amount, err)
	}
	if _, err := ShopGramForToman(0, 2_126_990); err == nil {
		t.Fatal("a zero Toman amount must be refused")
	}
	if _, err := ShopGramForToman(100, 0); err == nil {
		t.Fatal("a zero rate must be refused")
	}
}

func TestGramToNanoIsExact(t *testing.T) {
	for _, tc := range []struct {
		in      string
		want    int64
		wantErr bool
	}{
		{"0.4702", 470_200_000, false},
		{"1", 1_000_000_000, false},
		{"0.000000001", 1, false},
		{"0.01", 10_000_000, false},
		{"", 0, true},
		{"-1", 0, true},
		{"0.0000000001", 0, true},
		{"abc", 0, true},
	} {
		got, err := gramToNano(tc.in)
		if (err != nil) != tc.wantErr || got != tc.want {
			t.Errorf("gramToNano(%q) = %d, %v; want %d, err %v", tc.in, got, err, tc.want, tc.wantErr)
		}
	}
	if got := formatGramNano(470_200_000); got != "0.4702" {
		t.Fatalf("formatGramNano = %s", got)
	}
	if got := formatGramNano(1_000_000_000); got != "1" {
		t.Fatalf("formatGramNano whole = %s", got)
	}
}

func TestLiveRatesUseNobitexAndCachePerMarket(t *testing.T) {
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
		_, _ = w.Write([]byte(`{"status":"ok","stats":{"usdt-rls":{"latest":"2904900"},"gram-rls":{"latest":"2126990"}}}`))
	}))
	defer srv.Close()
	nobitexStatsURL = srv.URL + "/market/stats?dstCurrency=rls"

	usdt, err := LiveUSDTRIALRate(context.Background())
	if err != nil || usdt != 2_904_900 {
		t.Fatalf("usdt rate = %v, %v", usdt, err)
	}
	gram, err := LiveGRAMRIALRate(context.Background())
	if err != nil || gram != 2_126_990 {
		t.Fatalf("gram rate = %v, %v", gram, err)
	}
	if _, err := LiveUSDTRIALRate(context.Background()); err != nil {
		t.Fatal(err)
	}
	if _, err := LiveGRAMRIALRate(context.Background()); err != nil {
		t.Fatal(err)
	}
	// One fetch fills both caches: the second round trip is served locally.
	if got := atomic.LoadInt32(&hits); got != 2 {
		t.Fatalf("Nobitex hits = %d, want 2 (one per market, then cached)", got)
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
	if _, _, err := shops.ConfirmExternalPayment(order.Id, ShopPaymentProviderGram, "wrong-provider", "XTR", "10"); err == nil {
		t.Fatal("a GRAM charge must not confirm a Stars order")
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
	if _, err := shops.ValidateStarsPreCheckout(order.Id, 89, "XTR", 10); err == nil {
		t.Fatalf("a foreign buyer was accepted")
	}
	if _, err := shops.ValidateStarsPreCheckout(order.Id, 88, "USD", 10); err == nil {
		t.Fatal("a non-XTR currency was accepted")
	}
	if _, err := shops.ValidateStarsPreCheckout(order.Id, 88, "XTR", 9); err == nil {
		t.Fatal("a mismatched Star count was accepted")
	}
}

func newGramOrder(t *testing.T, shops *ShopService, buyerID int64, price int64, rate float64) *model.ShopOrder {
	t.Helper()
	plan := seedShopPlan(t, price)
	order, err := shops.CreateOrder(ShopOrderRequest{
		BuyerTelegramID: buyerID, BuyerFirstName: "Buyer", PlanId: plan.Id,
		Type: model.ShopOrderTypePurchase, PaymentMethod: model.ShopPaymentGram,
	})
	if err != nil {
		t.Fatal(err)
	}
	prepared, err := shops.PrepareGramInvoice(order.Id, rate)
	if err != nil {
		t.Fatal(err)
	}
	if prepared.PaymentMemo == "" || prepared.PaymentAmount == "" {
		t.Fatalf("prepared order has no memo/amount: %+v", prepared)
	}
	return prepared
}

func TestGramWalletMatchingDeliversExactlyOnce(t *testing.T) {
	setupBulkDB(t)
	shops := &ShopService{FulfillFunc: func(order *model.ShopOrder) (bool, error) { return false, nil }}
	const wallet = "UQD7eXMmYO4SHKolyP0PLdtb_dGEGJQWLUjB_TL-ay0m7FDG"
	order := newGramOrder(t, shops, 99, 100_000, 2_126_990)
	if order.PaymentCurrency != "GRAM" || order.PaymentAmount != "0.4702" || len(order.PaymentMemo) != gramMemoLength {
		t.Fatalf("prepared order = %+v", order)
	}

	origBase, origClient := gramAPIBase, shopHTTPClient
	t.Cleanup(func() { gramAPIBase, shopHTTPClient = origBase, origClient })
	var phase int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("account") != wallet {
			t.Errorf("account = %s", r.URL.Query().Get("account"))
		}
		if r.Header.Get("X-API-Key") != "ton-key" {
			t.Errorf("missing toncenter API key")
		}
		w.Header().Set("Content-Type", "application/json")
		// A notification comment and the buyer's memo; only the latter counts.
		// The first read sees one short transfer, the second sees it plus a top-up.
		txs := `{"hash":"unrelated","now":1797000000,"in_msg":{"value":"999999999","decoded_opcode":"text_comment","message_content":{"decoded":{"@type":"text_comment","comment":"HELLO"}}}},
			{"hash":"deposit-1","now":1797000001,"in_msg":{"value":"400000000","decoded_opcode":"text_comment","message_content":{"decoded":{"@type":"text_comment","comment":"` + order.PaymentMemo + `"}}}}`
		if atomic.LoadInt32(&phase) > 0 {
			txs += `,{"hash":"deposit-2","now":1797000002,"in_msg":{"value":"70200000","decoded_opcode":"text_comment","message_content":{"decoded":{"@type":"text_comment","comment":"` + order.PaymentMemo + `"}}}}`
		}
		_, _ = w.Write([]byte(`{"transactions":[` + txs + `]}`))
	}))
	defer srv.Close()
	gramAPIBase = srv.URL

	ctx := context.Background()
	// A short transfer with the right memo must not deliver the order.
	result, confirmed, err := shops.CheckGramOrderPayment(ctx, wallet, "ton-key", order.Id)
	if err != nil || confirmed || result != nil {
		t.Fatalf("short transfer = %+v, %v, %v", result, confirmed, err)
	}

	// The remaining amount arrives with the same memo; the sum now covers it.
	atomic.StoreInt32(&phase, 1)
	result, confirmed, err = shops.CheckGramOrderPayment(ctx, wallet, "ton-key", order.Id)
	if err != nil || !confirmed || result == nil || !result.Delivered {
		t.Fatalf("full transfer = %+v, %v, %v", result, confirmed, err)
	}
	if result.Order.PaidAsset != "GRAM" || result.Order.PaidAmount != "0.4702" {
		t.Fatalf("paid snapshot = %+v", result.Order)
	}
	var claims int64
	if err := database.GetDB().Model(&model.ShopPaymentClaim{}).Where("order_id = ?", order.Id).Count(&claims).Error; err != nil {
		t.Fatal(err)
	}
	if claims != 1 {
		t.Fatalf("claims = %d, want 1", claims)
	}

	// The same chain read must never deliver or claim a second time.
	replay, confirmed, err := shops.CheckGramOrderPayment(ctx, wallet, "ton-key", order.Id)
	if err != nil || confirmed || replay == nil || replay.Delivered {
		t.Fatalf("replay = %+v, %v, %v", replay, confirmed, err)
	}
}

func TestListGramTransactionsFiltersNonTextAndEmptyComments(t *testing.T) {
	origBase, origClient := gramAPIBase, shopHTTPClient
	t.Cleanup(func() { gramAPIBase, shopHTTPClient = origBase, origClient })
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"transactions":[
			{"hash":"a","now":1,"in_msg":{"value":"100","decoded_opcode":"text_comment","message_content":{"decoded":{"@type":"text_comment","comment":"  "}}}},
			{"hash":"b","now":2,"in_msg":{"value":"100","decoded_opcode":"0x00000000","message_content":{"decoded":{"@type":"text_comment","comment":"PAY"}}}},
			{"hash":"c","now":3,"in_msg":null},
			{"hash":"d","now":4,"in_msg":{"value":"100","decoded_opcode":"text_comment","message_content":{"decoded":{"@type":"text_comment","comment":"OK"}}}}
		]}`))
	}))
	defer srv.Close()
	gramAPIBase = srv.URL
	rows, err := ListGramTransactions(context.Background(), "UQD7eXMmYO4SHKolyP0PLdtb_dGEGJQWLUjB_TL-ay0m7FDG", "", 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 1 || rows[0].Comment != "OK" {
		t.Fatalf("rows = %+v", rows)
	}
}

// TestLiveGramWalletRead is opt-in: it reads a real mainnet wallet and only
// checks that toncenter's shape still parses.
func TestLiveGramWalletRead(t *testing.T) {
	if os.Getenv("SHOP_GRAM_LIVE") != "1" {
		t.Skip("set SHOP_GRAM_LIVE=1 to read the public TON API")
	}
	rows, err := ListGramTransactions(context.Background(),
		"UQD7eXMmYO4SHKolyP0PLdtb_dGEGJQWLUjB_TL-ay0m7FDG", "", 20)
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) == 0 {
		t.Fatal("no text-comment transfers parsed from a live wallet")
	}
	for _, row := range rows {
		if strings.TrimSpace(row.Comment) == "" || row.ValueNano <= 0 || row.Hash == "" {
			t.Fatalf("incomplete live row: %+v", row)
		}
	}
}

func TestShopStarsSwitchDefaultsTrueAndRoundTrips(t *testing.T) {
	setupBulkDB(t)
	shops := &ShopService{}
	config, err := shops.GetConfig()
	if err != nil {
		t.Fatal(err)
	}
	if !config.StarsEnabled {
		t.Fatal("Stars must default to enabled on a fresh shop")
	}
	if err := shops.SaveConfig(ShopConfig{
		ShopName: "HEDRA", Currency: "Toman", PerGBPriceToman: 5000, MinCustomGB: 1,
		StarUSD: 0.013, StarsEnabled: false,
	}); err != nil {
		t.Fatal(err)
	}
	config, err = shops.GetConfig()
	if err != nil || config.StarsEnabled {
		t.Fatalf("saved disabled Stars read back = %+v, %v", config, err)
	}
	if err := shops.SaveConfig(ShopConfig{
		ShopName: "HEDRA", Currency: "Toman", PerGBPriceToman: 5000, MinCustomGB: 1,
		StarUSD: 0.013, StarsEnabled: true,
	}); err != nil {
		t.Fatal(err)
	}
	config, err = shops.GetConfig()
	if err != nil || !config.StarsEnabled {
		t.Fatalf("saved enabled Stars read back = %+v, %v", config, err)
	}
}
