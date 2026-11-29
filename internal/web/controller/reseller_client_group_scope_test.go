package controller

import (
	"net/http"
	"testing"

	"github.com/mhsanaei/3x-ui/v3/internal/database"
	"github.com/mhsanaei/3x-ui/v3/internal/database/model"
)

// A reseller's client-name groups are a second way to own a client, next to
// the inbound attachment. Every list that reports clients has to honour both,
// or the same reseller sees a client on one route and not on the other.
func TestResellerClientListHonoursTheClientNameGroups(t *testing.T) {
	f := seedScopeFixture(t)
	// A client that is not attached to any inbound, only tagged with the
	// group the reseller owns.
	tagged := model.ClientRecord{
		Email:  "tagged@x",
		UUID:   "22222222-3333-4444-5555-666666666666",
		SubID:  "tagged-sub",
		Enable: true,
		Group:  "vip",
	}
	if err := database.GetDB().Create(&tagged).Error; err != nil {
		t.Fatalf("create tagged client: %v", err)
	}
	if err := database.GetDB().Model(&model.Reseller{}).
		Where("id = ?", f.milad.Id).
		Update("client_groups", `["vip"]`).Error; err != nil {
		t.Fatalf("grant milad the client group: %v", err)
	}
	f.asReseller(t, f.milad.Id)

	w := f.do(t, http.MethodGet, "/panel/api/clients/list", nil)
	if w.Code != http.StatusOK {
		t.Fatalf("client list status = %d, body=%s", w.Code, w.Body.String())
	}
	msg := f.decode(t, w)
	var rows []struct {
		Email string `json:"email"`
	}
	if err := remarshal(msg.Obj, &rows); err != nil {
		t.Fatalf("decode client list: %v", err)
	}
	found := false
	for _, row := range rows {
		if row.Email == "tagged@x" {
			found = true
			break
		}
	}
	if !found {
		t.Fatalf("client tagged with the reseller's group is missing from the list: %v", rows)
	}
}

// The online-client list is panel-wide, so a reseller may only learn about
// the clients it owns.
func TestResellerOnlineListIsScoped(t *testing.T) {
	f := seedScopeFixture(t)
	f.asReseller(t, f.milad.Id)

	w := f.do(t, http.MethodPost, "/panel/api/clients/onlines", nil)
	if w.Code != http.StatusOK {
		t.Fatalf("onlines status = %d, body=%s", w.Code, w.Body.String())
	}
	msg := f.decode(t, w)
	var emails []string
	if err := remarshal(msg.Obj, &emails); err != nil {
		t.Fatalf("decode online clients: %v", err)
	}
	for _, email := range emails {
		if email == f.saraClient.Email {
			t.Fatalf("reseller sees another reseller's online client %q", email)
		}
	}
}

// A reseller may only take clients out of the groups it owns.
func TestResellerCannotRemoveAClientFromAForeignGroup(t *testing.T) {
	f := seedScopeFixture(t)
	foreign := model.ClientRecord{
		Email:  "foreign-group@x",
		UUID:   "33333333-4444-5555-6666-777777777777",
		SubID:  "foreign-sub",
		Enable: true,
		Group:  "sara-group",
	}
	if err := database.GetDB().Create(&foreign).Error; err != nil {
		t.Fatalf("create foreign client: %v", err)
	}
	if err := database.GetDB().Model(&model.Reseller{}).
		Where("id = ?", f.milad.Id).
		Update("client_groups", `["vip"]`).Error; err != nil {
		t.Fatalf("grant milad the client group: %v", err)
	}
	f.asReseller(t, f.milad.Id)

	w := f.do(t, http.MethodPost, "/panel/api/clients/groups/bulkRemove", map[string]any{
		"emails": []string{foreign.Email},
	})
	if w.Code != http.StatusForbidden {
		t.Fatalf("bulkRemove status = %d, want 403; body=%s", w.Code, w.Body.String())
	}

	var after model.ClientRecord
	if err := database.GetDB().Where("email = ?", foreign.Email).First(&after).Error; err != nil {
		t.Fatalf("read client: %v", err)
	}
	if after.Group != "sara-group" {
		t.Fatalf("client group = %q, want it untouched", after.Group)
	}
}
