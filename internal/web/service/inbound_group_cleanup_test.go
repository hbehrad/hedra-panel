package service

import (
	"testing"

	"github.com/mhsanaei/3x-ui/v3/internal/database"
	"github.com/mhsanaei/3x-ui/v3/internal/database/model"
)

// Deleting an inbound must drop its group membership in the same transaction.
// Leaving the row behind inflates the group's inbound count and, because SQLite
// reuses the freed id once the table is empty, silently puts the next inbound
// into the old group so that group's clients get attached to it.
func TestDelInboundDropsItsInboundGroupMembership(t *testing.T) {
	setupBulkDB(t)
	db := database.GetDB()

	group := &model.InboundGroup{Name: "delete-cleanup"}
	if err := db.Create(group).Error; err != nil {
		t.Fatalf("create group: %v", err)
	}
	ib := &model.Inbound{
		Tag:      "delete-cleanup-inbound",
		Enable:   false,
		Port:     54201,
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
		t.Fatalf("link inbound to group: %v", err)
	}

	svc := &InboundService{}
	if _, err := svc.DelInbound(ib.Id); err != nil {
		t.Fatalf("DelInbound: %v", err)
	}

	var links int64
	if err := db.Model(&model.InboundGroupInbound{}).Where("inbound_id = ?", ib.Id).Count(&links).Error; err != nil {
		t.Fatalf("count group links: %v", err)
	}
	if links != 0 {
		t.Fatalf("inbound %d is still in %d group(s) after deletion", ib.Id, links)
	}
	ids, err := svc.GroupInboundIDs(group.Id)
	if err != nil {
		t.Fatalf("group inbounds: %v", err)
	}
	if len(ids) != 0 {
		t.Fatalf("group %d still reports inbound ids %v", group.Id, ids)
	}
}

// A group whose only inbound is deleted must be empty, not haunted by the
// deleted id. The next inbound created after the table becomes empty gets the
// same id on SQLite, and the old bug attached it to the group invisibly.
func TestDeletedInboundDoesNotCaptureTheNextInboundInItsGroup(t *testing.T) {
	setupBulkDB(t)
	db := database.GetDB()

	group := &model.InboundGroup{Name: "id-reuse"}
	if err := db.Create(group).Error; err != nil {
		t.Fatalf("create group: %v", err)
	}
	first := &model.Inbound{
		Tag:      "id-reuse-first",
		Enable:   false,
		Port:     54202,
		Protocol: model.VLESS,
		Settings: `{"clients": []}`,
	}
	if err := db.Create(first).Error; err != nil {
		t.Fatalf("create first inbound: %v", err)
	}
	if err := db.Create(&model.InboundGroupInbound{
		InboundGroupId: group.Id,
		InboundId:      first.Id,
	}).Error; err != nil {
		t.Fatalf("link first inbound: %v", err)
	}
	svc := &InboundService{}
	if _, err := svc.DelInbound(first.Id); err != nil {
		t.Fatalf("delete first inbound: %v", err)
	}

	second := &model.Inbound{
		Tag:      "id-reuse-second",
		Enable:   false,
		Port:     54203,
		Protocol: model.VLESS,
		Settings: `{"clients": []}`,
	}
	if err := db.Create(second).Error; err != nil {
		t.Fatalf("create second inbound: %v", err)
	}

	var links int64
	if err := db.Model(&model.InboundGroupInbound{}).Where("inbound_id = ?", second.Id).Count(&links).Error; err != nil {
		t.Fatalf("count second inbound links: %v", err)
	}
	if links != 0 {
		t.Fatalf("new inbound %d inherited the deleted inbound's group membership", second.Id)
	}
}
