package middleware

import (
	"github.com/mhsanaei/3x-ui/v3/internal/logger"
	"github.com/mhsanaei/3x-ui/v3/internal/web/service"
	"github.com/mhsanaei/3x-ui/v3/internal/web/session"

	"github.com/gin-gonic/gin"
)

// Context keys used by reseller-scoped handlers.
const (
	ResellerIDKey      = "RESELLER_ID"
	ResellerInboundIDsKey  = "RESELLER_INBOUND_IDS"
	ResellerKey   = "RESELLER"
)

// ResellerContext resolves the reseller session once per request and stashes
// the reseller plus its allowed inbound-id set on the context. Handlers that
// need to scope their result read ResellerInboundIDs; handlers that must not
// serve resellers (panel settings, xray configs, reseller management itself)
// check IsResellerRequest and abort with 403.
func ResellerContext() gin.HandlerFunc {
	return func(c *gin.Context) {
		if !session.IsResellerLogin(c) {
			c.Next()
			return
		}
		id := session.GetResellerUser(c)
		logger.Infof("ResellerContext: session id=%d path=%s", id, c.Request.URL.Path)
		svc := service.ResellerService{}
		r, err := svc.GetReseller(id)
		if err != nil || r.Reseller == nil || !r.Enable {
			_ = session.LogoutReseller(c)
			c.AbortWithStatus(403)
			return
		}
		allowed, err := svc.AllowedInboundIds(id)
		if err != nil {
			c.AbortWithStatus(500)
			return
		}
		c.Set(ResellerIDKey, id)
		c.Set(ResellerKey, r)
		c.Set(ResellerInboundIDsKey, allowed)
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

// IsAdmin reports whether the request is NOT a reseller — i.e. the panel
// super-admin or an API-token caller. Reseller sessions are the only thing
// this package scopes.
func IsAdmin(c *gin.Context) bool {
	return !IsResellerRequest(c)
}
