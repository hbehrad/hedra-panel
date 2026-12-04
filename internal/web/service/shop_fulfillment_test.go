package service

import (
	"testing"
	"time"

	"github.com/mhsanaei/3x-ui/v3/internal/database"
	"github.com/mhsanaei/3x-ui/v3/internal/database/model"
	"github.com/mhsanaei/3x-ui/v3/internal/xray"
)

func seedShopInbound(t *testing.T, tag string, port int, clients []model.Client) *model.Inbound {
	t.Helper()
	inbound := &model.Inbound{
		Remark: tag, Tag: tag, Port: port, Protocol: model.VLESS, Enable: true,
		Settings: clientsSettings(t, clients), StreamSettings: `{"network":"tcp"}`, Sniffing: `{"enabled":false}`,
	}
	if err := database.GetDB().Create(inbound).Error; err != nil {
		t.Fatalf("create inbound: %v", err)
	}
	return inbound
}

func TestShopPurchaseCreatesBoundClientOnEveryGroupInbound(t *testing.T) {
	setupBulkDB(t)
	group := model.InboundGroup{Name: "ready-group"}
	if err := database.GetDB().Create(&group).Error; err != nil {
		t.Fatal(err)
	}
	for i, inbound := range []*model.Inbound{
		seedShopInbound(t, "shop-one", 48101, nil),
		seedShopInbound(t, "shop-two", 48102, nil),
	} {
		if err := database.GetDB().Create(&model.InboundGroupInbound{InboundGroupId: group.Id, InboundId: inbound.Id}).Error; err != nil {
			t.Fatalf("link inbound %d: %v", i, err)
		}
	}
	shops := &ShopService{}
	plan, err := shops.SavePlan(&model.ShopPlan{
		Name: "Ready", TrafficBytes: 12345, DurationDays: 30,
		PriceToman: 1000, GroupId: group.Id, ClientGroup: "buyers", LimitIP: 2, LimitHwid: 3, Enable: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := shops.AdjustWallet(55, 1000); err != nil {
		t.Fatal(err)
	}
	order, err := shops.CreateOrder(ShopOrderRequest{
		BuyerTelegramID: 55, PlanId: plan.Id, Type: model.ShopOrderTypePurchase, PaymentMethod: model.ShopPaymentWallet,
	})
	if err != nil {
		t.Fatal(err)
	}
	result, err := shops.FulfillOrder(order.Id)
	if err != nil {
		t.Fatalf("fulfill purchase: %v", err)
	}
	if !result.Delivered || result.Order.ClientId == 0 {
		t.Fatalf("purchase not delivered: %+v", result)
	}
	record, err := (&ClientService{}).GetRecordByID(result.Order.ClientId)
	if err != nil {
		t.Fatal(err)
	}
	if record.TgID != 55 || record.TotalGB != 12345 || record.ExpiryTime <= time.Now().UnixMilli() || record.Group != "buyers" || record.LimitIP != 2 || record.LimitHwid != 3 {
		t.Fatalf("created client = %+v", record)
	}
	ids, err := (&ClientService{}).GetInboundIdsForRecord(record.Id)
	if err != nil || len(ids) != 2 {
		t.Fatalf("created client inbound ids = %v, %v", ids, err)
	}
	for _, id := range ids {
		inbound, err := (&InboundService{}).GetInbound(id)
		if err != nil {
			t.Fatal(err)
		}
		clients, err := (&InboundService{}).GetClients(inbound)
		if err != nil || len(clients) != 1 || clients[0].Email != record.Email || clients[0].TgID != 55 {
			t.Fatalf("inbound %d clients = %+v, %v", id, clients, err)
		}
	}
}

func TestShopFulfillmentRenewalPreservesOrResetsUsage(t *testing.T) {
	setupBulkDB(t)
	now := time.Now().UnixMilli()
	oldExpiry := now + 10*86400000
	client := model.Client{
		Email: "renew@shop", Enable: true, TgID: 55, TotalGB: 100,
		ExpiryTime: oldExpiry, SubID: "renew-sub",
	}
	inbound := seedShopInbound(t, "renew-in", 48103, []model.Client{client})
	record := client.ToRecord()
	if err := database.GetDB().Create(record).Error; err != nil {
		t.Fatal(err)
	}
	if err := database.GetDB().Create(&model.ClientInbound{ClientId: record.Id, InboundId: inbound.Id}).Error; err != nil {
		t.Fatal(err)
	}
	traffic := xray.ClientTraffic{
		InboundId: inbound.Id, Email: record.Email, Enable: true,
		Total: 100, ExpiryTime: oldExpiry, Up: 20, Down: 10,
	}
	if err := database.GetDB().Create(&traffic).Error; err != nil {
		t.Fatal(err)
	}
	plan := seedShopPlan(t, 1000)
	plan.TrafficBytes = 50
	if err := database.GetDB().Save(&plan).Error; err != nil {
		t.Fatal(err)
	}
	shops := &ShopService{}
	if _, err := shops.AdjustWallet(55, 2000); err != nil {
		t.Fatal(err)
	}
	order, err := shops.CreateOrder(ShopOrderRequest{
		BuyerTelegramID: 55, PlanId: plan.Id, Type: model.ShopOrderTypeRenew,
		PaymentMethod: model.ShopPaymentWallet, ClientId: record.Id,
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := shops.FulfillOrder(order.Id); err != nil {
		t.Fatalf("active renewal: %v", err)
	}
	if err := database.GetDB().First(record, record.Id).Error; err != nil {
		t.Fatal(err)
	}
	if err := database.GetDB().Where("email = ?", record.Email).First(&traffic).Error; err != nil {
		t.Fatal(err)
	}
	if record.TotalGB != 150 || record.ExpiryTime != oldExpiry+30*86400000 || traffic.Up != 20 || traffic.Down != 10 || traffic.Total != 150 {
		t.Fatalf("active renewal reset usage or used wrong limits: record=%+v traffic=%+v", record, traffic)
	}

	// Expire and deplete the same service. The next renewal starts a clean quota
	// window and may restore the lifecycle-disabled client.
	expired := time.Now().Add(-time.Hour).UnixMilli()
	client.Enable = false
	client.TotalGB = record.TotalGB
	client.ExpiryTime = expired
	inbound.Settings = clientsSettings(t, []model.Client{client})
	if err := database.GetDB().Save(inbound).Error; err != nil {
		t.Fatal(err)
	}
	if err := database.GetDB().Model(&model.ClientRecord{}).Where("id = ?", record.Id).
		Updates(map[string]any{"enable": false, "expiry_time": expired}).Error; err != nil {
		t.Fatal(err)
	}
	if err := database.GetDB().Model(&xray.ClientTraffic{}).Where("email = ?", record.Email).
		Updates(map[string]any{"enable": false, "expiry_time": expired, "up": 140, "down": 20}).Error; err != nil {
		t.Fatal(err)
	}
	second, err := shops.CreateOrder(ShopOrderRequest{
		BuyerTelegramID: 55, PlanId: plan.Id, Type: model.ShopOrderTypeRenew,
		PaymentMethod: model.ShopPaymentWallet, ClientId: record.Id,
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := shops.FulfillOrder(second.Id); err != nil {
		t.Fatalf("fresh renewal: %v", err)
	}
	if err := database.GetDB().First(record, record.Id).Error; err != nil {
		t.Fatal(err)
	}
	if err := database.GetDB().Where("email = ?", record.Email).First(&traffic).Error; err != nil {
		t.Fatal(err)
	}
	if record.TotalGB != 50 || !record.Enable || !traffic.Enable || traffic.Up != 0 || traffic.Down != 0 || traffic.Total != 50 ||
		record.ExpiryTime < time.Now().Add(29*24*time.Hour).UnixMilli() {
		t.Fatalf("fresh renewal did not reset/enable correctly: record=%+v traffic=%+v", record, traffic)
	}
}
