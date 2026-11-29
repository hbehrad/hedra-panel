package service

import (
	"path/filepath"
	"testing"

	"github.com/mhsanaei/3x-ui/v3/internal/database"
	"github.com/mhsanaei/3x-ui/v3/internal/database/dbtest"
	"github.com/mhsanaei/3x-ui/v3/internal/database/model"
)

// TestUnlinkClientFromInboundGroupDeletesGroupLinkRow verifies that
// UnlinkClientFromInboundGroup does not leave a stale InboundGroupClient
// row behind. The original implementation deleted the row before detaching
// the client from the group's inbounds. If Detach failed (e.g. a transient
// node error), the row persisted while the client was no longer configured
// on the inbounds — breaking the invariant that group-link rows only exist
// when the client is actually attached to those inbounds.
//
// The fix moves the row deletion to after Detach so both either succeed
// together or the row stays (and the client's attachments stay, too).
func TestUnlinkClientFromInboundGroupDeletesGroupLinkRow(t *testing.T) {
	dbDir := t.TempDir()
	t.Setenv("XUI_DB_FOLDER", dbDir)
	dbtest.InitDB(t, filepath.Join(dbDir, "x-ui.db"))

	inboundSvc := &InboundService{}
	inbound := &model.Inbound{
		UserId:   1,
		Tag:      "unlink-vless-1",
		Enable:   true,
		Port:     23001,
		Protocol: model.VLESS,
		Settings: `{"clients":[],"decryption":"none"}`,
	}
	if err := database.GetDB().Create(inbound).Error; err != nil {
		t.Fatalf("create inbound: %v", err)
	}

	group := &model.InboundGroup{Name: "unlink-test-group"}
	if err := database.GetDB().Create(group).Error; err != nil {
		t.Fatalf("create group: %v", err)
	}

	// Create a client record.
	rec := &model.ClientRecord{
		Email:    "alice@unlink.test",
		SubID:    "sub-alice",
		UUID:     "aaaaaaaa-bbbb-cccc-dddd-eeeeeeeeeeee",
		Password: "pw",
		Auth:     "auth",
		Enable:   true,
	}
	if err := database.GetDB().Create(rec).Error; err != nil {
		t.Fatalf("create client: %v", err)
	}

	// Add inbound to group.
	if _, err := inboundSvc.AddInboundToGroup(group.Id, inbound.Id); err != nil {
		t.Fatalf("add inbound to group: %v", err)
	}

	// Link client to group.
	if _, err := inboundSvc.LinkClientToInboundGroup(rec.Id, group.Id); err != nil {
		t.Fatalf("link client: %v", err)
	}

	// Verify both: client is configured on the inbound AND the link row exists.
	emails := inboundClientEmails(t, inbound.Id)
	if !emails["alice@unlink.test"] {
		t.Fatalf("client not configured on inbound before unlink: %v", emails)
	}
	var linkCount int64
	if err := database.GetDB().Model(&model.InboundGroupClient{}).
		Where("client_id = ? AND inbound_group_id = ?", rec.Id, group.Id).
		Count(&linkCount).Error; err != nil {
		t.Fatalf("count link row: %v", err)
	}
	if linkCount != 1 {
		t.Fatalf("link row count = %d, want 1", linkCount)
	}

	// Perform the unlink.
	if _, err := inboundSvc.UnlinkClientFromInboundGroup(rec.Id, group.Id); err != nil {
		t.Fatalf("unlink client: %v", err)
	}

	// After unlink: client must not be on the inbound.
	emails = inboundClientEmails(t, inbound.Id)
	if emails["alice@unlink.test"] {
		t.Fatalf("client still configured on inbound after unlink: %v", emails)
	}

	// After unlink: the group-link row must be deleted.
	var countAfter int64
	if err := database.GetDB().Model(&model.InboundGroupClient{}).
		Where("client_id = ? AND inbound_group_id = ?", rec.Id, group.Id).
		Count(&countAfter).Error; err != nil {
		t.Fatalf("count link row after unlink: %v", err)
	}
	if countAfter != 0 {
		t.Fatalf("link row count after unlink = %d, want 0 (stale row)", countAfter)
	}

	// The client record itself must still exist.
	var clientCount int64
	if err := database.GetDB().Model(&model.ClientRecord{}).
		Where("id = ?", rec.Id).Count(&clientCount).Error; err != nil {
		t.Fatalf("count client: %v", err)
	}
	if clientCount != 1 {
		t.Fatalf("client row count = %d, want 1", clientCount)
	}
}
