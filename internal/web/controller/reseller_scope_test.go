package controller

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strconv"
	"testing"

	"github.com/gin-contrib/sessions"
	"github.com/gin-contrib/sessions/cookie"
	"github.com/gin-gonic/gin"
	"github.com/op/go-logging"

	"github.com/mhsanaei/3x-ui/v3/internal/database"
	"github.com/mhsanaei/3x-ui/v3/internal/database/dbtest"
	"github.com/mhsanaei/3x-ui/v3/internal/database/model"
	"github.com/mhsanaei/3x-ui/v3/internal/logger"
	"github.com/mhsanaei/3x-ui/v3/internal/testpg"
	"github.com/mhsanaei/3x-ui/v3/internal/web/entity"
	"github.com/mhsanaei/3x-ui/v3/internal/web/locale"
	"github.com/mhsanaei/3x-ui/v3/internal/web/middleware"
	"github.com/mhsanaei/3x-ui/v3/internal/xray"
)

// Two resellers, one group each, one inbound and one client per group. The
// point of the whole model is that neither reseller can reach the other's
// group, so the fixture is deliberately symmetric.
type scopeFixture struct {
	router       *gin.Engine
	milad        model.Reseller
	sara         model.Reseller
	miladGroup   model.InboundGroup
	saraGroup    model.InboundGroup
	miladClient  model.ClientRecord
	saraClient   model.ClientRecord
	miladInbound model.Inbound
	saraInbound  model.Inbound
}

func seedScopeFixture(t *testing.T) scopeFixture {
	t.Helper()
	logger.InitLogger(logging.ERROR)
	gin.SetMode(gin.TestMode)

	// The scope rules are SQL, so they have to hold on PostgreSQL too. An
	// isolated schema keeps the fixture's rows from colliding with the
	// shared public schema.
	cleanup, err := testpg.IsolatePackage("reseller_scope")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(cleanup)

	dir := t.TempDir()
	t.Setenv("XUI_DB_FOLDER", dir)
	dbtest.InitDB(t, filepath.Join(dir, "x-ui.db"))
	db := database.GetDB()

	mk := func(name, tag string) (model.InboundGroup, model.ClientRecord, model.Inbound) {
		group := model.InboundGroup{Name: name, Description: name + " group"}
		if err := db.Create(&group).Error; err != nil {
			t.Fatalf("create group %s: %v", name, err)
		}
		rec := model.ClientRecord{Email: name + "@x", UUID: "11111111-2222-3333-4444-5555555555" + tag, SubID: name + "-sub", Enable: true}
		if err := db.Create(&rec).Error; err != nil {
			t.Fatalf("create client %s: %v", name, err)
		}
		ib := model.Inbound{Tag: tag, Port: 443, Protocol: model.VLESS, Settings: "{}", StreamSettings: "{}"}
		if err := db.Create(&ib).Error; err != nil {
			t.Fatalf("create inbound %s: %v", name, err)
		}
		if err := db.Create(&model.ClientInbound{ClientId: rec.Id, InboundId: ib.Id}).Error; err != nil {
			t.Fatalf("attach client %s: %v", name, err)
		}
		if err := db.Create(&model.InboundGroupInbound{InboundGroupId: group.Id, InboundId: ib.Id}).Error; err != nil {
			t.Fatalf("attach group %s: %v", name, err)
		}
		if err := db.Create(&model.InboundGroupClient{InboundGroupId: group.Id, ClientId: rec.Id}).Error; err != nil {
			t.Fatalf("link client %s to group: %v", name, err)
		}
		// last_online is read straight off the traffic row, so the aggregate
		// filters only have something to filter when one exists.
		if err := db.Create(&xray.ClientTraffic{Email: name + "@x", InboundId: ib.Id, Enable: true, LastOnline: 1700000000000}).Error; err != nil {
			t.Fatalf("create traffic %s: %v", name, err)
		}
		return group, rec, ib
	}

	miladGroup, miladClient, miladInbound := mk("milad", "milad-tag")
	saraGroup, saraClient, saraInbound := mk("sara", "sara-tag")

	milad := model.Reseller{Username: "milad", Password: "x", Enable: true}
	sara := model.Reseller{Username: "sara", Password: "x", Enable: true}
	for _, r := range []*model.Reseller{&milad, &sara} {
		if err := db.Create(r).Error; err != nil {
			t.Fatalf("create reseller: %v", err)
		}
	}
	if err := db.Create(&model.ResellerGroup{ResellerId: milad.Id, InboundGroupId: miladGroup.Id}).Error; err != nil {
		t.Fatalf("grant milad its group: %v", err)
	}
	if err := db.Create(&model.ResellerGroup{ResellerId: sara.Id, InboundGroupId: saraGroup.Id}).Error; err != nil {
		t.Fatalf("grant sara its group: %v", err)
	}

	return scopeFixture{
		router:       gin.New(),
		milad:        milad,
		sara:         sara,
		miladGroup:   miladGroup,
		saraGroup:    saraGroup,
		miladClient:  miladClient,
		saraClient:   saraClient,
		miladInbound: miladInbound,
		saraInbound:  saraInbound,
	}
}

// asReseller mounts the real session middleware plus the real
// ResellerContext, then logs the given reseller in. The guards under test are
// only meaningful if the request carries a genuine reseller session, so the
// test never stubs the identity itself.
func (f scopeFixture) asReseller(t *testing.T, resellerId int) {
	t.Helper()
	store := cookie.NewStore([]byte("0123456789abcdef0123456789abcdef"))
	f.router.Use(sessions.Sessions("3x-ui", store))
	f.router.Use(func(c *gin.Context) {
		s := sessions.Default(c)
		s.Set("LOGIN_RESELLER", resellerId)
		_ = s.Save()
		c.Next()
	})
	f.router.Use(middleware.ResellerContext())
	f.router.Use(func(c *gin.Context) {
		c.Set("I18n", func(_ locale.I18nType, key string, _ ...string) string { return key })
		c.Next()
	})
	NewClientController(f.router.Group("/panel/api/clients"))
	NewInboundController(f.router.Group("/panel/api/inbounds"))
	NewGroupController(f.router.Group("/panel/api/clients"))
}

func (f scopeFixture) do(t *testing.T, method, path string, body any) *httptest.ResponseRecorder {
	t.Helper()
	var rdr *bytes.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
		rdr = bytes.NewReader(b)
	} else {
		rdr = bytes.NewReader(nil)
	}
	req := httptest.NewRequest(method, path, rdr)
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	f.router.ServeHTTP(w, req)
	return w
}

func (f scopeFixture) decode(t *testing.T, w *httptest.ResponseRecorder) entity.Msg {
	t.Helper()
	var msg entity.Msg
	if err := json.Unmarshal(w.Body.Bytes(), &msg); err != nil {
		t.Fatalf("decode status %d: %v body=%s", w.Code, err, w.Body.String())
	}
	return msg
}

// remarshal round-trips entity.Msg.Obj (declared as any) into the target type.
func remarshal(obj any, target any) error {
	b, err := json.Marshal(obj)
	if err != nil {
		return err
	}
	return json.Unmarshal(b, target)
}

// The groups list is the entry point of the model, so the scope has to be
// applied there and not in the frontend.
func TestResellerSeesOnlyItsOwnGroups(t *testing.T) {
	f := seedScopeFixture(t)
	f.asReseller(t, f.milad.Id)

	w := f.do(t, http.MethodGet, "/panel/api/inbounds/groups", nil)
	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", w.Code)
	}
	msg := f.decode(t, w)
	var groups []model.InboundGroup
	if err := remarshal(msg.Obj, &groups); err != nil {
		t.Fatalf("decode groups: %v", err)
	}
	if len(groups) != 1 || groups[0].Id != f.miladGroup.Id {
		t.Fatalf("groups = %+v, want only milad's group %d", groups, f.miladGroup.Id)
	}
	if groups[0].InboundCount != 1 {
		t.Fatalf("inboundCount = %d, want 1 — the count must survive the group projection", groups[0].InboundCount)
	}
}

// Reading a group by id is the other side of the same door.
func TestResellerCannotReadAnotherResellersGroup(t *testing.T) {
	f := seedScopeFixture(t)
	f.asReseller(t, f.milad.Id)

	for _, tc := range []struct {
		what, path string
	}{
		{"the group row", "/panel/api/inbounds/groups/" + strconv.Itoa(f.saraGroup.Id)},
		{"its inbounds", "/panel/api/inbounds/groups/" + strconv.Itoa(f.saraGroup.Id) + "/inbounds"},
		{"its clients", "/panel/api/inbounds/groups/" + strconv.Itoa(f.saraGroup.Id) + "/clients"},
	} {
		w := f.do(t, http.MethodGet, tc.path, nil)
		if w.Code != http.StatusForbidden {
			t.Fatalf("%s: status = %d, want 403", tc.what, w.Code)
		}
		if !bytes.Contains(w.Body.Bytes(), []byte("not allowed to manage this resource")) {
			t.Fatalf("%s: body = %s, want the scope refusal", tc.what, w.Body.String())
		}
	}

	// The same three reads on its own group must still work, or the guard would
	// just be a blanket denial.
	if w := f.do(t, http.MethodGet, "/panel/api/inbounds/groups/"+strconv.Itoa(f.miladGroup.Id), nil); w.Code != http.StatusOK {
		t.Fatalf("own group row: status = %d, want 200", w.Code)
	}
	if w := f.do(t, http.MethodGet, "/panel/api/inbounds/groups/"+strconv.Itoa(f.miladGroup.Id)+"/inbounds", nil); w.Code != http.StatusOK {
		t.Fatalf("own group inbounds: status = %d, want 200", w.Code)
	}
	if w := f.do(t, http.MethodGet, "/panel/api/inbounds/groups/"+strconv.Itoa(f.miladGroup.Id)+"/clients", nil); w.Code != http.StatusOK {
		t.Fatalf("own group clients: status = %d, want 200", w.Code)
	}
}

// A client belongs to a reseller as soon as it sits on an inbound of one of
// its groups, and to nobody else.
func TestResellerCannotTouchAnotherResellersClient(t *testing.T) {
	f := seedScopeFixture(t)
	f.asReseller(t, f.milad.Id)

	for _, tc := range []struct {
		what, method, path string
	}{
		{"read", http.MethodGet, "/panel/api/clients/get/" + f.saraClient.Email},
		{"reset traffic", http.MethodPost, "/panel/api/clients/resetTraffic/" + f.saraClient.Email},
		{"delete", http.MethodPost, "/panel/api/clients/del/" + f.saraClient.Email},
		{"attach", http.MethodPost, "/panel/api/clients/" + f.saraClient.Email + "/attach"},
		{"traffic", http.MethodGet, "/panel/api/clients/traffic/" + f.saraClient.Email},
	} {
		var body any
		if tc.what == "attach" {
			body = map[string]any{"inboundIds": []int{f.saraInbound.Id}}
		}
		w := f.do(t, tc.method, tc.path, body)
		if w.Code != http.StatusForbidden {
			t.Fatalf("%s sara's client: status = %d, want 403", tc.what, w.Code)
		}
	}

	// Its own client still works.
	if w := f.do(t, http.MethodGet, "/panel/api/clients/get/"+f.miladClient.Email, nil); w.Code != http.StatusOK {
		t.Fatalf("own client: status = %d, want 200", w.Code)
	}
}

// Creating a client on somebody else's inbound is the classic privilege
// escalation: it would put the reseller's traffic on an inbound it does not own.
func TestResellerCannotCreateClientOnForeignInbound(t *testing.T) {
	f := seedScopeFixture(t)
	f.asReseller(t, f.milad.Id)

	own := f.do(t, http.MethodPost, "/panel/api/clients/add", map[string]any{
		"inboundIds": []int{f.miladInbound.Id},
		"client":     map[string]any{"email": "new@x", "enable": true},
	})
	if own.Code != http.StatusOK && !bytes.Contains(own.Body.Bytes(), []byte("success\":true")) {
		// Xray is not running in the test, so a create on its own inbound may
		// fail for reasons that have nothing to do with scope; what matters is
		// that it is not refused as out of scope.
		if bytes.Contains(own.Body.Bytes(), []byte("not allowed to manage this resource")) {
			t.Fatalf("own inbound create was refused as out of scope: %s", own.Body.String())
		}
	}

	foreign := f.do(t, http.MethodPost, "/panel/api/clients/add", map[string]any{
		"inboundIds": []int{f.saraInbound.Id},
		"client":     map[string]any{"email": "sneaky@x", "enable": true},
	})
	if foreign.Code != http.StatusForbidden {
		t.Fatalf("create on sara's inbound: status = %d, want 403 body=%s", foreign.Code, foreign.Body.String())
	}

	// A mixed list must not slip through by piggybacking on the allowed id.
	mixed := f.do(t, http.MethodPost, "/panel/api/clients/add", map[string]any{
		"inboundIds": []int{f.miladInbound.Id, f.saraInbound.Id},
		"client":     map[string]any{"email": "mixed@x", "enable": true},
	})
	if mixed.Code != http.StatusForbidden {
		t.Fatalf("create on a mixed inbound list: status = %d, want 403", mixed.Code)
	}
}

// Group shape is the grant itself, so a reseller must not be able to widen it.
func TestResellerCannotChangeGroupShape(t *testing.T) {
	f := seedScopeFixture(t)
	f.asReseller(t, f.milad.Id)

	milad := "/panel/api/inbounds/groups/" + strconv.Itoa(f.miladGroup.Id)
	for _, tc := range []struct {
		what, method, path string
		body               any
	}{
		{"rename its own group", http.MethodPost, milad, map[string]any{"name": "stolen"}},
		{"delete its own group", http.MethodPost, milad + "/delete", nil},
		{"add an inbound to its own group", http.MethodPost, milad + "/inbounds/add", map[string]any{"inboundId": f.saraInbound.Id}},
		{"remove an inbound from its own group", http.MethodPost, milad + "/inbounds/remove", map[string]any{"inboundId": f.miladInbound.Id}},
		{"link a client to its own group", http.MethodPost, milad + "/clients/link", map[string]any{"clientId": f.saraClient.Id}},
	} {
		w := f.do(t, tc.method, tc.path, tc.body)
		if w.Code != http.StatusForbidden {
			t.Fatalf("%s: status = %d, want 403", tc.what, w.Code)
		}
	}

	// The group survived every attempt above.
	db := database.GetDB()
	var group model.InboundGroup
	if err := db.First(&group, f.miladGroup.Id).Error; err != nil {
		t.Fatalf("reload group: %v", err)
	}
	if group.Name != "milad" {
		t.Fatalf("group name = %q, want milad — the rename must not have applied", group.Name)
	}
	var members int64
	if err := db.Model(&model.InboundGroupInbound{}).Where("inbound_group_id = ?", f.miladGroup.Id).Count(&members).Error; err != nil {
		t.Fatalf("count members: %v", err)
	}
	if members != 1 {
		t.Fatalf("group has %d inbounds, want 1 — membership must be unchanged", members)
	}
}

// Endpoints that act on every client at once are admin work: a reseller
// resetting all traffic would wipe other resellers' counters.
func TestResellerCannotRunGlobalClientOperations(t *testing.T) {
	f := seedScopeFixture(t)
	f.asReseller(t, f.milad.Id)

	for _, tc := range []struct {
		what, method, path string
	}{
		{"reset all traffic", http.MethodPost, "/panel/api/clients/resetAllTraffics"},
		{"del depleted", http.MethodPost, "/panel/api/clients/delDepleted"},
		{"del orphans", http.MethodPost, "/panel/api/clients/delOrphans"},
		{"import", http.MethodPost, "/panel/api/clients/import"},
	} {
		w := f.do(t, tc.method, tc.path, map[string]any{})
		if w.Code != http.StatusForbidden {
			t.Fatalf("%s: status = %d, want 403", tc.what, w.Code)
		}
	}
}

// The live-status and IP maps the clients page polls describe every client on
// the panel, so a reseller needs its own slice rather than a 403.
func TestResellerPanelWideAggregatesAreScoped(t *testing.T) {
	f := seedScopeFixture(t)
	f.asReseller(t, f.milad.Id)

	w := f.do(t, http.MethodPost, "/panel/api/clients/lastOnline", nil)
	if w.Code != http.StatusOK {
		t.Fatalf("lastOnline status = %d, want 200", w.Code)
	}
	msg := f.decode(t, w)
	var last map[string]int64
	if err := remarshal(msg.Obj, &last); err != nil {
		t.Fatalf("decode lastOnline: %v", err)
	}
	if _, ok := last[f.saraClient.Email]; ok {
		t.Fatalf("lastOnline leaked sara's client %q: %v", f.saraClient.Email, last)
	}
	if _, ok := last[f.miladClient.Email]; !ok {
		t.Fatalf("lastOnline dropped its own client %q: %v", f.miladClient.Email, last)
	}
}
