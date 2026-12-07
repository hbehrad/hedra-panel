package database

import (
	"testing"

	"github.com/mhsanaei/3x-ui/v3/internal/database/model"
)

// Older builds deleted an inbound without deleting its inbound_group_inbounds
// row. Startup must prune those leftovers so a reused id cannot join an old
// group, without touching memberships that still point at a real inbound.
func TestPruneOrphanedInboundGroupInbounds(t *testing.T) {
	initMigrateDB(t)
	db := GetDB()

	group := &model.InboundGroup{Name: "prune-orphans"}
	if err := db.Create(group).Error; err != nil {
		t.Fatalf("create group: %v", err)
	}
	ib := &model.Inbound{
		Tag:      "prune-live-inbound",
		Enable:   false,
		Port:     54210,
		Protocol: model.VLESS,
		Settings: `{"clients": []}`,
	}
	if err := db.Create(ib).Error; err != nil {
		t.Fatalf("create inbound: %v", err)
	}
	if err := db.Create(&model.InboundGroupInbound{
		InboundGroupId: group.Id,
		InboundId:      ib.Id,
	}).Error; err != nil {
		t.Fatalf("link live inbound: %v", err)
	}
	if err := db.Create(&model.InboundGroupInbound{
		InboundGroupId: group.Id,
		InboundId:      ib.Id + 999,
	}).Error; err != nil {
		t.Fatalf("link orphan inbound: %v", err)
	}

	if err := pruneOrphanedInboundGroupInbounds(); err != nil {
		t.Fatalf("prune: %v", err)
	}

	var ids []int
	if err := db.Model(&model.InboundGroupInbound{}).
		Where("inbound_group_id = ?", group.Id).
		Pluck("inbound_id", &ids).Error; err != nil {
		t.Fatalf("load memberships: %v", err)
	}
	if len(ids) != 1 || ids[0] != ib.Id {
		t.Fatalf("memberships after prune = %v, want only live inbound %d", ids, ib.Id)
	}
}
