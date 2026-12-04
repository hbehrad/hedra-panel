package service

import (
	"testing"

	"github.com/mhsanaei/3x-ui/v3/internal/database"
	"github.com/mhsanaei/3x-ui/v3/internal/database/model"
)

func TestEnabledPlansUseDisplayOrder(t *testing.T) {
	setupBulkDB(t)
	group := model.InboundGroup{Name: "ordered"}
	if err := database.GetDB().Create(&group).Error; err != nil {
		t.Fatal(err)
	}
	inbound := seedShopInbound(t, "ordered-in", 48201, nil)
	if err := database.GetDB().Create(&model.InboundGroupInbound{InboundGroupId: group.Id, InboundId: inbound.Id}).Error; err != nil {
		t.Fatal(err)
	}
	shops := &ShopService{}
	for _, plan := range []model.ShopPlan{
		{Name: "second", TrafficBytes: 1, DurationDays: 1, GroupId: group.Id, SortOrder: 20, Enable: true},
		{Name: "first", TrafficBytes: 1, DurationDays: 1, GroupId: group.Id, SortOrder: 10, Enable: true},
	} {
		if _, err := shops.SavePlan(&plan); err != nil {
			t.Fatal(err)
		}
	}
	plans, err := shops.EnabledPlans()
	if err != nil || len(plans) != 2 || plans[0].Name != "first" || plans[1].Name != "second" {
		t.Fatalf("plan order = %+v, %v", plans, err)
	}
}
