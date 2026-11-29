package service

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/mhsanaei/3x-ui/v3/internal/database"
	"github.com/mhsanaei/3x-ui/v3/internal/database/dbtest"
	"github.com/mhsanaei/3x-ui/v3/internal/database/model"
	"github.com/mhsanaei/3x-ui/v3/internal/testpg"
)

// initResellerScopeTestDB opens a throwaway panel database, on SQLite by
// default and on PostgreSQL when the test environment asks for it.
func initResellerScopeTestDB(t *testing.T) {
	t.Helper()
	cleanup, err := testpg.IsolatePackage("reseller_scope")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(cleanup)
	dbDir := t.TempDir()
	t.Setenv("XUI_DB_FOLDER", dbDir)
	dbtest.InitDB(t, filepath.Join(dbDir, "x-ui.db"))
}

// The reseller's client-name groups live in a JSON array in a text column, so
// the scope check has to read it with the dialect's own JSON support. On
// PostgreSQL the SQLite-only json_each() does not exist and the query fails
// outright, which locks every reseller out of its own clients.
func TestAllowedClientEmailsFindsTheClientGroupOnEveryDialect(t *testing.T) {
	initResellerScopeTestDB(t)

	rec := &model.ClientRecord{
		Email:    "dialect@example.com",
		SubID:    "sub-dialect",
		UUID:     "99999999-8888-7777-6666-555555555555",
		Password: "pw",
		Auth:     "auth",
		Enable:   true,
		Group:    "vip",
	}
	if err := database.GetDB().Create(rec).Error; err != nil {
		t.Fatalf("create client: %v", err)
	}
	reseller := &model.Reseller{
		Username:     "dialect-reseller",
		Password:     "hash",
		Enable:       true,
		ClientGroups: `["vip"]`,
	}
	if err := database.GetDB().Create(reseller).Error; err != nil {
		t.Fatalf("create reseller: %v", err)
	}

	svc := &ResellerService{}
	emails, err := svc.AllowedClientEmails(reseller.Id)
	if err != nil {
		t.Fatalf("allowed client emails: %v", err)
	}
	found := false
	for _, email := range emails {
		if email == "dialect@example.com" {
			found = true
			break
		}
	}
	if !found {
		t.Fatalf("client tagged with the reseller's group is not in scope; got %v", emails)
	}

	inScope, err := svc.ClientInScope(reseller.Id, "dialect@example.com")
	if err != nil {
		t.Fatalf("client in scope: %v", err)
	}
	if !inScope {
		t.Fatal("client tagged with the reseller's group is not in scope")
	}
}

// A client outside the reseller's groups stays out of scope.
func TestAllowedClientEmailsExcludesForeignGroups(t *testing.T) {
	initResellerScopeTestDB(t)

	rec := &model.ClientRecord{
		Email:    "foreign@example.com",
		SubID:    "sub-foreign",
		UUID:     "aaaaaaaa-bbbb-cccc-dddd-eeeeeeeeeeee",
		Password: "pw",
		Auth:     "auth",
		Enable:   true,
		Group:    "other",
	}
	if err := database.GetDB().Create(rec).Error; err != nil {
		t.Fatalf("create client: %v", err)
	}
	reseller := &model.Reseller{
		Username:     "foreign-reseller",
		Password:     "hash",
		Enable:       true,
		ClientGroups: `["vip"]`,
	}
	if err := database.GetDB().Create(reseller).Error; err != nil {
		t.Fatalf("create reseller: %v", err)
	}

	svc := &ResellerService{}
	inScope, err := svc.ClientInScope(reseller.Id, "foreign@example.com")
	if err != nil {
		t.Fatalf("client in scope: %v", err)
	}
	if inScope {
		t.Fatal("a client in another group is in scope")
	}
}

// The same scope check has to hold on PostgreSQL, where the JSON array is
// read with jsonb instead of json_each.
func TestAllowedClientEmailsPostgres(t *testing.T) {
	if os.Getenv("XUI_DB_TYPE") != "postgres" || os.Getenv("XUI_DB_DSN") == "" {
		t.Skip("set XUI_DB_TYPE=postgres and XUI_DB_DSN")
	}
	TestAllowedClientEmailsFindsTheClientGroupOnEveryDialect(t)
	TestAllowedClientEmailsExcludesForeignGroups(t)
}
