package service

import (
	"encoding/json"
	"path/filepath"
	"testing"

	"github.com/mhsanaei/3x-ui/v3/internal/database"
	"github.com/mhsanaei/3x-ui/v3/internal/database/dbtest"
	"github.com/mhsanaei/3x-ui/v3/internal/database/model"
)

// inboundClientEmails returns the emails configured on an inbound. The client
// list lives in the inbound's settings JSON — that is what Xray is handed —
// so a link row on its own proves nothing.
func inboundClientEmails(t *testing.T, inboundID int) map[string]bool {
	t.Helper()
	var inbound model.Inbound
	if err := database.GetDB().First(&inbound, inboundID).Error; err != nil {
		t.Fatalf("read inbound %d: %v", inboundID, err)
	}
	out := map[string]bool{}
	var settings struct {
		Clients []model.Client `json:"clients"`
	}
	if err := json.Unmarshal([]byte(inbound.Settings), &settings); err != nil {
		t.Fatalf("parse inbound %d settings: %v", inboundID, err)
	}
	for _, c := range settings.Clients {
		out[c.Email] = true
	}
	return out
}

func newGroupTestInbound(t *testing.T, tag string, port int) *model.Inbound {
	t.Helper()
	inbound := &model.Inbound{
		UserId:   1,
		Tag:      tag,
		Enable:   true,
		Port:     port,
		Protocol: model.VLESS,
		Settings: `{"clients":[],"decryption":"none","fallbacks":[]}`,
	}
	if err := database.GetDB().Create(inbound).Error; err != nil {
		t.Fatalf("create inbound %s: %v", tag, err)
	}
	return inbound
}

func newGroupTestClient(t *testing.T, email string) *model.ClientRecord {
	t.Helper()
	rec := &model.ClientRecord{
		Email:    email,
		SubID:    "sub-" + email,
		UUID:     "11111111-2222-3333-4444-555555555555",
		Password: "pw",
		Auth:     "auth",
		Enable:   true,
	}
	if err := database.GetDB().Create(rec).Error; err != nil {
		t.Fatalf("create client %s: %v", email, err)
	}
	return rec
}

// A client linked to a group has to be really configured on the group's
// inbounds: the client list in the inbound's settings is what Xray serves.
// Writing only the client_inbounds link rows would leave the client attached
// in the database and invisible to every proxy.
func TestInboundGroupLinkConfiguresTheClientOnTheInbounds(t *testing.T) {
	dbDir := t.TempDir()
	t.Setenv("XUI_DB_FOLDER", dbDir)
	dbtest.InitDB(t, filepath.Join(dbDir, "x-ui.db"))

	inboundSvc := &InboundService{}

	inbound := newGroupTestInbound(t, "grp-vless-1", 21001)
	group := &model.InboundGroup{Name: "grp-a", Description: ""}
	if err := database.GetDB().Create(group).Error; err != nil {
		t.Fatalf("create group: %v", err)
	}
	rec := newGroupTestClient(t, "alice@example.com")

	// The group holds the inbound; the client is linked to the group.
	if _, err := inboundSvc.AddInboundToGroup(group.Id, inbound.Id); err != nil {
		t.Fatalf("add inbound to group: %v", err)
	}
	if _, err := inboundSvc.LinkClientToInboundGroup(rec.Id, group.Id); err != nil {
		t.Fatalf("link client to group: %v", err)
	}

	emails := inboundClientEmails(t, inbound.Id)
	if !emails["alice@example.com"] {
		t.Fatalf("client is not configured on the group's inbound; settings clients = %v", emails)
	}
}

// Adding an inbound to a group reaches the clients already linked to it.
func TestInboundGroupAddInboundReachesLinkedClients(t *testing.T) {
	dbDir := t.TempDir()
	t.Setenv("XUI_DB_FOLDER", dbDir)
	dbtest.InitDB(t, filepath.Join(dbDir, "x-ui.db"))

	inboundSvc := &InboundService{}
	first := newGroupTestInbound(t, "grp-vless-1", 21011)
	second := newGroupTestInbound(t, "grp-vless-2", 21012)

	group := &model.InboundGroup{Name: "grp-b"}
	if err := database.GetDB().Create(group).Error; err != nil {
		t.Fatalf("create group: %v", err)
	}
	rec := newGroupTestClient(t, "bob@example.com")

	if _, err := inboundSvc.AddInboundToGroup(group.Id, first.Id); err != nil {
		t.Fatalf("add first inbound: %v", err)
	}
	if _, err := inboundSvc.LinkClientToInboundGroup(rec.Id, group.Id); err != nil {
		t.Fatalf("link client: %v", err)
	}
	if emails := inboundClientEmails(t, first.Id); !emails["bob@example.com"] {
		t.Fatalf("client missing from the first inbound: %v", emails)
	}

	// The strict sync: a new member of the group reaches the linked clients.
	if _, err := inboundSvc.AddInboundToGroup(group.Id, second.Id); err != nil {
		t.Fatalf("add second inbound: %v", err)
	}
	if emails := inboundClientEmails(t, second.Id); !emails["bob@example.com"] {
		t.Fatalf("client did not follow the group's new inbound: %v", emails)
	}
}

// Removing an inbound from a group takes it away from the linked clients.
func TestInboundGroupRemoveInboundDetachesLinkedClients(t *testing.T) {
	dbDir := t.TempDir()
	t.Setenv("XUI_DB_FOLDER", dbDir)
	dbtest.InitDB(t, filepath.Join(dbDir, "x-ui.db"))

	inboundSvc := &InboundService{}
	inbound := newGroupTestInbound(t, "grp-vless-1", 21021)

	group := &model.InboundGroup{Name: "grp-c"}
	if err := database.GetDB().Create(group).Error; err != nil {
		t.Fatalf("create group: %v", err)
	}
	rec := newGroupTestClient(t, "carol@example.com")

	if _, err := inboundSvc.AddInboundToGroup(group.Id, inbound.Id); err != nil {
		t.Fatalf("add inbound to group: %v", err)
	}
	if _, err := inboundSvc.LinkClientToInboundGroup(rec.Id, group.Id); err != nil {
		t.Fatalf("link client: %v", err)
	}
	if emails := inboundClientEmails(t, inbound.Id); !emails["carol@example.com"] {
		t.Fatalf("client missing before the removal: %v", emails)
	}

	if _, err := inboundSvc.RemoveInboundFromGroup(group.Id, inbound.Id); err != nil {
		t.Fatalf("remove inbound from group: %v", err)
	}
	if emails := inboundClientEmails(t, inbound.Id); emails["carol@example.com"] {
		t.Fatalf("client still configured after the removal: %v", emails)
	}
}

// Unlinking a client from a group takes the group's inbounds away from it.
func TestInboundGroupUnlinkDetachesTheClient(t *testing.T) {
	dbDir := t.TempDir()
	t.Setenv("XUI_DB_FOLDER", dbDir)
	dbtest.InitDB(t, filepath.Join(dbDir, "x-ui.db"))

	inboundSvc := &InboundService{}
	inbound := newGroupTestInbound(t, "grp-vless-1", 21031)

	group := &model.InboundGroup{Name: "grp-d"}
	if err := database.GetDB().Create(group).Error; err != nil {
		t.Fatalf("create group: %v", err)
	}
	rec := newGroupTestClient(t, "dave@example.com")

	if _, err := inboundSvc.AddInboundToGroup(group.Id, inbound.Id); err != nil {
		t.Fatalf("add inbound to group: %v", err)
	}
	if _, err := inboundSvc.LinkClientToInboundGroup(rec.Id, group.Id); err != nil {
		t.Fatalf("link client: %v", err)
	}
	if _, err := inboundSvc.UnlinkClientFromInboundGroup(rec.Id, group.Id); err != nil {
		t.Fatalf("unlink client: %v", err)
	}
	if emails := inboundClientEmails(t, inbound.Id); emails["dave@example.com"] {
		t.Fatalf("client still configured after the unlink: %v", emails)
	}
}

// A client created with a group is linked to it, so the group manages it from
// then on.
func TestCreateClientWithGroupLinksTheClient(t *testing.T) {
	dbDir := t.TempDir()
	t.Setenv("XUI_DB_FOLDER", dbDir)
	dbtest.InitDB(t, filepath.Join(dbDir, "x-ui.db"))

	inboundSvc := &InboundService{}
	clientSvc := &ClientService{}

	inbound := newGroupTestInbound(t, "grp-vless-1", 21041)
	group := &model.InboundGroup{Name: "grp-e"}
	if err := database.GetDB().Create(group).Error; err != nil {
		t.Fatalf("create group: %v", err)
	}
	if _, err := inboundSvc.AddInboundToGroup(group.Id, inbound.Id); err != nil {
		t.Fatalf("add inbound to group: %v", err)
	}

	payload := &ClientCreatePayload{
		Client: model.Client{
			Email:    "erin@example.com",
			SubID:    "sub-erin",
			ID:       "aaaaaaaa-bbbb-cccc-dddd-eeeeeeeeeeee",
			Password: "pw",
			Auth:     "auth",
			Enable:   true,
		},
		InboundIds: []int{inbound.Id},
		GroupId:    group.Id,
	}
	if _, err := clientSvc.Create(inboundSvc, payload); err != nil {
		t.Fatalf("create client: %v", err)
	}

	rec, err := clientSvc.GetRecordByEmail(nil, "erin@example.com")
	if err != nil {
		t.Fatalf("read client record: %v", err)
	}
	groups, err := inboundSvc.GetClientInboundGroups(rec.Id)
	if err != nil {
		t.Fatalf("read client groups: %v", err)
	}
	if len(groups) != 1 || groups[0].Id != group.Id {
		t.Fatalf("client groups = %v, want the group it was created with", groups)
	}
}
