package middleware

import (
	"encoding/json"
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"

	"github.com/mhsanaei/3x-ui/v3/internal/database"
	"github.com/mhsanaei/3x-ui/v3/internal/database/model"
	"github.com/mhsanaei/3x-ui/v3/internal/logger"
	"github.com/mhsanaei/3x-ui/v3/internal/web/session"
)

// Context keys used by reseller-scoped handlers.
const (
	ResellerIDKey         = "RESELLER_ID"
	ResellerInboundIDsKey = "RESELLER_INBOUND_IDS"
	ResellerGroupIDsKey   = "RESELLER_GROUP_IDS"
	ResellerKey           = "RESELLER"
	// ResellerScopeKey holds the resolved *ResellerScope.
	ResellerScopeKey = "RESELLER_SCOPE"
)

// ResellerScope is the resolved permission set of a reseller request.
//
// The inbound group is the unit of permission: a reseller owns a set of
// groups, those groups own a set of inbounds, and a client belongs to the
// reseller as soon as it is attached to one of those inbounds. Everything the
// reseller may read or write is derived from that chain, so a guard never has
// to re-implement the "may this reseller touch this row?" question.
type ResellerScope struct {
	// ResellerID is the id of the logged-in reseller.
	ResellerID int
	// GroupIDs are the inbound groups the super-admin assigned to the reseller.
	GroupIDs []int
	// InboundIDs are the inbounds reachable through those groups.
	InboundIDs []int
	// ClientGroups are the client-name group tags (e.g. "hxhd") the reseller
	// may see and assign. Clients tagged with one of these also belong to
	// the reseller even if they are not on the reseller's inbounds.
	ClientGroups []string
}

// HasGroup reports whether the reseller owns the given inbound group.
func (s *ResellerScope) HasGroup(id int) bool {
	if s == nil {
		return false
	}
	for _, g := range s.GroupIDs {
		if g == id {
			return true
		}
	}
	return false
}

// HasInbound reports whether the reseller may touch the given inbound.
func (s *ResellerScope) HasInbound(id int) bool {
	if s == nil {
		return false
	}
	for _, ib := range s.InboundIDs {
		if ib == id {
			return true
		}
	}
	return false
}

// HasAllInbounds reports whether every id in the list is inside the scope.
func (s *ResellerScope) HasAllInbounds(ids []int) bool {
	for _, id := range ids {
		if !s.HasInbound(id) {
			return false
		}
	}
	return true
}

// GroupSet returns the owned group ids as a lookup set.
func (s *ResellerScope) GroupSet() map[int]struct{} {
	out := make(map[int]struct{}, len(s.GroupIDs))
	if s == nil {
		return out
	}
	for _, g := range s.GroupIDs {
		out[g] = struct{}{}
	}
	return out
}

// InboundSet returns the reachable inbound ids as a lookup set.
func (s *ResellerScope) InboundSet() map[int]struct{} {
	out := make(map[int]struct{}, len(s.InboundIDs))
	if s == nil {
		return out
	}
	for _, ib := range s.InboundIDs {
		out[ib] = struct{}{}
	}
	return out
}

// HasClientGroup reports whether the reseller may use the given client-name group tag.
func (s *ResellerScope) HasClientGroup(name string) bool {
	if s == nil {
		return false
	}
	for _, g := range s.ClientGroups {
		if g == name {
			return true
		}
	}
	return false
}

func parseResellerClientGroups(raw string) []string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return []string{}
	}
	var out []string
	if err := json.Unmarshal([]byte(raw), &out); err != nil || out == nil {
		return []string{}
	}
	return out
}

func resolveResellerScope(resellerID int, clientGroupsRaw string) (*ResellerScope, error) {
	db := database.GetDB()
	groups := []int{}
	if err := db.Raw(
		`SELECT inbound_group_id FROM reseller_groups WHERE reseller_id = ? ORDER BY inbound_group_id`,
		resellerID,
	).Pluck("inbound_group_id", &groups).Error; err != nil {
		return nil, err
	}
	inbounds := []int{}
	if err := db.Raw(
		`SELECT DISTINCT igi.inbound_id
		   FROM inbound_group_inbounds igi
		   JOIN reseller_groups rg ON rg.inbound_group_id = igi.inbound_group_id
		  WHERE rg.reseller_id = ?`,
		resellerID,
	).Pluck("inbound_id", &inbounds).Error; err != nil {
		return nil, err
	}
	return &ResellerScope{
		ResellerID:   resellerID,
		GroupIDs:     groups,
		InboundIDs:   inbounds,
		ClientGroups: parseResellerClientGroups(clientGroupsRaw),
	}, nil
}

// ResellerContext resolves the reseller session once per request and stashes
// the reseller plus its scope (groups -> inbounds) on the context. Handlers
// that need to scope their result read Scope(); handlers that must not serve
// resellers (panel settings, xray configs, reseller management itself) use
// RequireAdmin.
func ResellerContext() gin.HandlerFunc {
	return func(c *gin.Context) {
		if !session.IsResellerLogin(c) {
			c.Next()
			return
		}
		id := session.GetResellerUser(c)
		var r model.Reseller
		if err := database.GetDB().First(&r, id).Error; err != nil || !r.Enable {
			_ = session.LogoutReseller(c)
			c.AbortWithStatus(http.StatusForbidden)
			return
		}
		scope, err := resolveResellerScope(id, r.ClientGroups)
		if err != nil {
			logger.Errorf("reseller scope lookup failed: id=%d err=%v", id, err)
			c.AbortWithStatus(http.StatusInternalServerError)
			return
		}
		c.Set(ResellerIDKey, id)
		c.Set(ResellerKey, &r)
		c.Set(ResellerGroupIDsKey, scope.GroupIDs)
		c.Set(ResellerInboundIDsKey, scope.InboundIDs)
		c.Set(ResellerScopeKey, scope)
		c.Next()
	}
}

// IsResellerRequest reports whether the current request belongs to a reseller.
func IsResellerRequest(c *gin.Context) bool {
	return session.IsResellerLogin(c)
}

// ResellerID returns the reseller id for the request, or 0 for the admin.
func ResellerID(c *gin.Context) int {
	v, ok := c.Get(ResellerIDKey)
	if !ok {
		return 0
	}
	if id, ok := v.(int); ok {
		return id
	}
	return 0
}

// ResellerInboundIDs returns the inbound ids the reseller may manage. For
// admin requests it returns nil, meaning "no scoping".
func ResellerInboundIDs(c *gin.Context) []int {
	v, ok := c.Get(ResellerInboundIDsKey)
	if !ok {
		return nil
	}
	if ids, ok := v.([]int); ok {
		return ids
	}
	return nil
}

// ResellerGroupIDs returns the inbound-group ids the reseller owns. For admin
// requests it returns nil, meaning "no scoping".
func ResellerGroupIDs(c *gin.Context) []int {
	v, ok := c.Get(ResellerGroupIDsKey)
	if !ok {
		return nil
	}
	if ids, ok := v.([]int); ok {
		return ids
	}
	return nil
}

// Scope returns the resolved scope of the current request. Admin requests get
// a nil scope, which every guard helper treats as "unrestricted".
func Scope(c *gin.Context) *ResellerScope {
	v, ok := c.Get(ResellerScopeKey)
	if !ok {
		return nil
	}
	if s, ok := v.(*ResellerScope); ok {
		return s
	}
	return nil
}

// IsAdmin reports whether the request is NOT a reseller — i.e. the panel
// super-admin or an API-token caller. Reseller sessions are the only thing
// this package scopes.
func IsAdmin(c *gin.Context) bool {
	return !IsResellerRequest(c)
}

// RequireAdmin aborts the request with 403 when the caller is a reseller.
// Admin-only surfaces (reseller management, activity log, panel settings,
// xray configuration) mount it so a reseller session cannot reach them even by
// calling the endpoint directly.
func RequireAdmin() gin.HandlerFunc {
	return func(c *gin.Context) {
		if IsResellerRequest(c) {
			AbortForbidden(c, "this action is restricted to the panel administrator")
			return
		}
		c.Next()
	}
}

// AbortForbidden aborts the request with a 403 and a JSON body the panel
// frontend can render as a toast.
func AbortForbidden(c *gin.Context, msg string) {
	c.AbortWithStatusJSON(http.StatusForbidden, gin.H{
		"success": false,
		"msg":     msg,
	})
}

// AbortBadRequest aborts the request with a 400 and a JSON body the panel
// frontend can render as a toast.
func AbortBadRequest(c *gin.Context, err error) {
	c.AbortWithStatusJSON(http.StatusBadRequest, gin.H{
		"success": false,
		"msg":     err.Error(),
	})
}
