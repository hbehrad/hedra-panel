package controller

import (
	"strings"

	"github.com/mhsanaei/3x-ui/v3/internal/util/common"
	"github.com/mhsanaei/3x-ui/v3/internal/web/middleware"
	"github.com/mhsanaei/3x-ui/v3/internal/web/service"

	"github.com/gin-gonic/gin"
)

type GroupController struct {
	clientService service.ClientService
	xrayService   service.XrayService
}

// NewGroupController mounts the client-name group routes. Callers pass the
// guards they want applied to the whole group; the panel API no longer passes
// RequireAdmin — resellers may read their own groups and bulk-add clients to
// them, while mutations (create/rename/delete/reset/hosts) stay admin-only via
// per-route guards inside initRouter.
func NewGroupController(g *gin.RouterGroup, guards ...gin.HandlerFunc) *GroupController {
	a := &GroupController{}
	a.initRouter(g, guards...)
	return a
}

func (a *GroupController) initRouter(g *gin.RouterGroup, guards ...gin.HandlerFunc) {
	if len(guards) > 0 {
		g.Use(guards...)
	}
	g.GET("/groups", a.list)
	g.GET("/groups/:name/emails", a.emails)
	g.POST("/groups/create", middleware.RequireAdmin(), a.create)
	g.POST("/groups/rename", middleware.RequireAdmin(), a.rename)
	g.POST("/groups/delete", middleware.RequireAdmin(), a.delete)
	g.POST("/groups/resetTraffic", middleware.RequireAdmin(), a.resetTraffic)
	g.POST("/groups/:name/hosts", middleware.RequireAdmin(), a.setHosts)
	g.POST("/groups/bulkAdd", a.bulkAdd)
	g.POST("/groups/bulkRemove", a.bulkRemove)
}

// resellerClientGroups returns the reseller's assigned client-name groups, or
// nil for an admin request (meaning "unrestricted").
func resellerClientGroups(c *gin.Context) []string {
	if !middleware.IsResellerRequest(c) {
		return nil
	}
	scope := middleware.Scope(c)
	if scope == nil {
		return []string{}
	}
	return scope.ClientGroups
}

func (a *GroupController) list(c *gin.Context) {
	rows, err := a.clientService.ListGroups()
	if err != nil {
		jsonMsg(c, I18nWeb(c, "somethingWentWrong"), err)
		return
	}
	allowed := resellerClientGroups(c)
	if allowed != nil {
		// Reseller sees only its own assigned groups.
		want := make(map[string]bool, len(allowed))
		for _, g := range allowed {
			want[g] = true
		}
		filtered := make([]service.GroupSummary, 0, len(rows))
		for _, r := range rows {
			if want[r.Name] {
				filtered = append(filtered, r)
			}
		}
		rows = filtered
	}
	jsonObj(c, rows, nil)
}

func (a *GroupController) emails(c *gin.Context) {
	name := c.Param("name")
	if allowed := resellerClientGroups(c); allowed != nil {
		ok := false
		for _, g := range allowed {
			if g == name {
				ok = true
				break
			}
		}
		if !ok {
			middleware.AbortForbidden(c, "this action is restricted to the panel administrator")
			return
		}
	}
	emails, err := a.clientService.EmailsByGroup(name)
	if err != nil {
		jsonMsg(c, I18nWeb(c, "somethingWentWrong"), err)
		return
	}
	jsonObj(c, emails, nil)
}

type groupCreateBody struct {
	Name         string   `json:"name"`
	HostGroupIds []string `json:"hostGroupIds"`
}

func (a *GroupController) create(c *gin.Context) {
	var body groupCreateBody
	if err := c.ShouldBindJSON(&body); err != nil {
		jsonMsg(c, I18nWeb(c, "somethingWentWrong"), err)
		return
	}
	if err := a.clientService.CreateGroup(body.Name, body.HostGroupIds); err != nil {
		jsonMsg(c, I18nWeb(c, "somethingWentWrong"), err)
		return
	}
	jsonObj(c, gin.H{"name": body.Name}, nil)
	notifyClientsChanged()
}

type groupRenameBody struct {
	OldName      string    `json:"oldName"`
	NewName      string    `json:"newName"`
	HostGroupIds *[]string `json:"hostGroupIds"`
}

func (a *GroupController) rename(c *gin.Context) {
	var body groupRenameBody
	if err := c.ShouldBindJSON(&body); err != nil {
		jsonMsg(c, I18nWeb(c, "somethingWentWrong"), err)
		return
	}
	var affected int
	var err error
	if body.HostGroupIds != nil {
		affected, err = a.clientService.UpdateGroup(body.OldName, body.NewName, *body.HostGroupIds)
	} else {
		affected, err = a.clientService.RenameGroup(body.OldName, body.NewName)
	}
	if err != nil {
		jsonMsg(c, I18nWeb(c, "somethingWentWrong"), err)
		return
	}
	if strings.TrimSpace(body.OldName) != strings.TrimSpace(body.NewName) {
		a.xrayService.SetToNeedRestart()
	}
	jsonObj(c, gin.H{"affected": affected}, nil)
	notifyClientsChanged()
}

type groupDeleteBody struct {
	Name string `json:"name"`
}

func (a *GroupController) delete(c *gin.Context) {
	var body groupDeleteBody
	if err := c.ShouldBindJSON(&body); err != nil {
		jsonMsg(c, I18nWeb(c, "somethingWentWrong"), err)
		return
	}
	affected, err := a.clientService.DeleteGroup(body.Name)
	if err != nil {
		jsonMsg(c, I18nWeb(c, "somethingWentWrong"), err)
		return
	}
	a.xrayService.SetToNeedRestart()
	jsonObj(c, gin.H{"affected": affected}, nil)
	notifyClientsChanged()
}

type groupResetTrafficBody struct {
	Name string `json:"name"`
}

type groupHostsBody struct {
	HostGroupIds []string `json:"hostGroupIds"`
}

func (a *GroupController) setHosts(c *gin.Context) {
	var body groupHostsBody
	if err := c.ShouldBindJSON(&body); err != nil {
		jsonMsg(c, I18nWeb(c, "somethingWentWrong"), err)
		return
	}
	ids, err := a.clientService.SetGroupHostGroups(c.Param("name"), body.HostGroupIds)
	if err != nil {
		jsonMsg(c, I18nWeb(c, "somethingWentWrong"), err)
		return
	}
	jsonObj(c, gin.H{"hostGroupIds": ids}, nil)
	notifyClientsChanged()
}

func (a *GroupController) resetTraffic(c *gin.Context) {
	var body groupResetTrafficBody
	if err := c.ShouldBindJSON(&body); err != nil {
		jsonMsg(c, I18nWeb(c, "somethingWentWrong"), err)
		return
	}
	if err := a.clientService.ResetGroupTraffic(body.Name); err != nil {
		jsonMsg(c, I18nWeb(c, "somethingWentWrong"), err)
		return
	}
	jsonObj(c, gin.H{"name": body.Name}, nil)
	notifyClientsChanged()
}

type bulkAddToGroupRequest struct {
	Emails []string `json:"emails"`
	Group  string   `json:"group"`
}

func (a *GroupController) bulkAdd(c *gin.Context) {
	var req bulkAddToGroupRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		jsonMsg(c, I18nWeb(c, "somethingWentWrong"), err)
		return
	}
	if strings.TrimSpace(req.Group) == "" {
		jsonMsg(c, I18nWeb(c, "somethingWentWrong"), common.NewError("group name is required"))
		return
	}
	// Resellers may only add clients to their own assigned groups.
	if allowed := resellerClientGroups(c); allowed != nil {
		ok := false
		for _, g := range allowed {
			if g == req.Group {
				ok = true
				break
			}
		}
		if !ok {
			middleware.AbortForbidden(c, "this action is restricted to the panel administrator")
			return
		}
	}
	affected, err := a.clientService.AddToGroup(req.Emails, req.Group)
	if err != nil {
		jsonMsg(c, I18nWeb(c, "somethingWentWrong"), err)
		return
	}
	jsonObj(c, gin.H{"affected": affected}, nil)
	notifyClientsChanged()
}

type bulkRemoveFromGroupRequest struct {
	Emails []string `json:"emails"`
}

func (a *GroupController) bulkRemove(c *gin.Context) {
	var req bulkRemoveFromGroupRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		jsonMsg(c, I18nWeb(c, "somethingWentWrong"), err)
		return
	}
	// A reseller may only take clients out of its own groups, and only clients
	// it owns in the first place.
	if allowed := resellerClientGroups(c); allowed != nil {
		if !requireClientsScope(c, req.Emails) {
			return
		}
		current, err := a.clientService.ClientGroupsByEmail(req.Emails)
		if err != nil {
			jsonMsg(c, I18nWeb(c, "somethingWentWrong"), err)
			return
		}
		for _, group := range current {
			if group == "" {
				continue
			}
			owned := false
			for _, name := range allowed {
				if name == group {
					owned = true
					break
				}
			}
			if !owned {
				middleware.AbortForbidden(c, "this action is restricted to the panel administrator")
				return
			}
		}
	}
	affected, err := a.clientService.RemoveFromGroup(req.Emails)
	if err != nil {
		jsonMsg(c, I18nWeb(c, "somethingWentWrong"), err)
		return
	}
	jsonObj(c, gin.H{"affected": affected}, nil)
	a.xrayService.SetToNeedRestart()
	notifyClientsChanged()
}
