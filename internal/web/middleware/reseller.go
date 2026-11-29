package middleware

import (
	"net/http"

	"github.com/gin-gonic/gin"

	"github.com/mhsanaei/3x-ui/v3/internal/logger"
	"github.com/mhsanaei/3x-ui/v3/internal/web/service"
	"github.com/mhsanaei/3x-ui/v3/internal/web/session"
)

// Context keys used by reseller-scoped handlers.
const (
	ResellerIDKey         = "RESELLER_ID"
	ResellerInboundIDsKey = "RESELLER_INBOUND_IDS"
	ResellerGroupIDsKey   = "RESELLER_GROUP_IDS"
	ResellerKey           = "RESELLER"
	// ResellerScopeKey holds the resolved *service.ResellerScope.
	ResellerScopeKey = "RESELLER_SCOPE"
)

// ResellerScope is the resolved permission set of a reseller request.
//
// The inbound group is the unit of permission: a reseller owns a set of
// groups, those groups own a set of inbounds, and a client belongs to the
// reseller as soon as it is attached to one of those inbounds. Everything the
// reseller may read or write is derived from that chain, so a guard never has
// to re-implement the "may this reseller touch this row?" question.
//
// The type lives in the service package so both layers can share it without
// an import cycle; this alias keeps `middleware.ResellerScope` working.
type ResellerScope = service.ResellerScope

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
		svc := service.ResellerService{}
		r, err := svc.GetReseller(id)
		if err != nil || r == nil || !r.Enable {
			_ = session.LogoutReseller(c)
			c.AbortWithStatus(http.StatusForbidden)
			return
		}
		scope, err := svc.Scope(id)
		if err != nil {
			logger.Errorf("reseller scope lookup failed: id=%d err=%v", id, err)
			c.AbortWithStatus(http.StatusInternalServerError)
			return
		}
		c.Set(ResellerIDKey, id)
		c.Set(ResellerKey, r)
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
