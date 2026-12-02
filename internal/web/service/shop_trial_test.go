package service

import (
	"errors"
	"testing"

	"github.com/mhsanaei/3x-ui/v3/internal/database"
	"github.com/mhsanaei/3x-ui/v3/internal/database/model"
)

func seedTrialPlanForTest(t *testing.T) model.ShopPlan {
	t.Helper()
	setupBulkDB(t)
	group := model.InboundGroup{Name: "trial-group"}
	if err := database.GetDB().Create(&group).Error; err != nil {
		t.Fatal(err)
	}
	inbound := seedShopInbound(t, "trial-inbound", 48111, nil)
	if err := database.GetDB().Create(&model.InboundGroupInbound{InboundGroupId: group.Id, InboundId: inbound.Id}).Error; err != nil {
		t.Fatal(err)
	}
	plan := model.ShopPlan{
		Name: "Free 1GB", TrafficBytes: 1024, DurationDays: 1,
		PriceToman: 0, GroupId: group.Id, Enable: true, IsTrial: true,
	}
	if _, err := (&ShopService{}).SavePlan(&plan); err != nil {
		t.Fatal(err)
	}
	return plan
}

func TestTrialPlanCanBeClaimedOnlyOncePerLifetime(t *testing.T) {
	t.Setenv("XUI_DB_FOLDER", t.TempDir())
	shops := &ShopService{}
	plan := seedTrialPlanForTest(t)
	paid, err := shops.EnabledPlans()
	if err != nil || len(paid) != 0 {
		t.Fatalf("trial leaked into paid plans: %+v, %v", paid, err)
	}
	if _, err := shops.Quote(42, plan.Id); err == nil {
		t.Fatal("trial plan must not be purchasable through a forged plan callback")
	}

	shops.FulfillFunc = func(order *model.ShopOrder) (bool, error) {
		order.ClientId = 99
		order.ClientEmail = "trial-user"
		return false, nil
	}
	order, err := shops.CreateTrialOrder(42, "buyer", "Buyer", plan.Id)
	if err != nil {
		t.Fatal(err)
	}
	result, err := shops.FulfillOrder(order.Id)
	if err != nil || result == nil || !result.Delivered {
		t.Fatalf("trial delivery failed: %+v, %v", result, err)
	}
	if _, err := shops.CreateTrialOrder(42, "buyer", "Buyer", plan.Id); !errors.Is(err, ErrShopTrialAlreadyClaimed) {
		t.Fatalf("second lifetime claim was allowed: %v", err)
	}
}

func TestFailedTrialCanBeRetriedWithoutLosingLifetimeClaim(t *testing.T) {
	t.Setenv("XUI_DB_FOLDER", t.TempDir())
	shops := &ShopService{}
	plan := seedTrialPlanForTest(t)
	shops.FulfillFunc = func(*model.ShopOrder) (bool, error) { return false, errors.New("xray unavailable") }
	order, err := shops.CreateTrialOrder(77, "", "", plan.Id)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := shops.FulfillOrder(order.Id); err == nil {
		t.Fatal("expected fulfillment error")
	}
	if err := shops.ReleaseTrialClaim(order.Id); err != nil {
		t.Fatal(err)
	}
	shops.FulfillFunc = func(order *model.ShopOrder) (bool, error) {
		order.ClientEmail = "retry-success"
		return false, nil
	}
	retry, err := shops.CreateTrialOrder(77, "", "", plan.Id)
	if err != nil {
		t.Fatalf("failed trial could not be retried: %v", err)
	}
	if result, err := shops.FulfillOrder(retry.Id); err != nil || !result.Delivered {
		t.Fatalf("retry failed: %+v, %v", result, err)
	}
	if _, err := shops.CreateTrialOrder(77, "", "", plan.Id); !errors.Is(err, ErrShopTrialAlreadyClaimed) {
		t.Fatalf("successful retry did not preserve the lifetime claim: %v", err)
	}
}
