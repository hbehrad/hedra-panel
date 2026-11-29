package controller

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"

	"github.com/mhsanaei/3x-ui/v3/internal/database/model"
	"github.com/mhsanaei/3x-ui/v3/internal/web/entity"
	"github.com/mhsanaei/3x-ui/v3/internal/web/middleware"
	"github.com/mhsanaei/3x-ui/v3/internal/web/service"
	"github.com/mhsanaei/3x-ui/v3/internal/web/session"
	"github.com/mhsanaei/3x-ui/v3/internal/web/websocket"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

func notifyClientsChanged() {
	websocket.BroadcastInvalidate(websocket.MessageTypeClients)
}

func parseInboundIdsQuery(raw string) []int {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil
	}
	parts := strings.Split(raw, ",")
	ids := make([]int, 0, len(parts))
	for _, p := range parts {
		if id, err := strconv.Atoi(strings.TrimSpace(p)); err == nil {
			ids = append(ids, id)
		}
	}
	return ids
}

type ClientController struct {
	clientService  service.ClientService
	inboundService service.InboundService
	xrayService    service.XrayService
	settingService service.SettingService
	happGenerator  service.HappLinkGenerator
}

func NewClientController(g *gin.RouterGroup) *ClientController {
	a := &ClientController{}
	a.happGenerator = service.NewHappService(&a.clientService, &a.settingService)
	a.initRouter(g)
	return a
}

func (a *ClientController) initRouter(g *gin.RouterGroup) {
	g.GET("/list", a.list)
	g.GET("/list/paged", a.listPaged)
	g.GET("/get", a.get)
	g.GET("/get/:email", a.get)
	g.GET("/get/subId/:subId", a.getBySubId)
	g.GET("/get/tgId/:tgId", a.getByTgId)
	g.GET("/traffic/:email", a.getTrafficByEmail)
	g.GET("/usageHistory/:email", a.getUsageHistory)
	g.GET("/subLinks/:subId", a.getSubLinks)
	g.GET("/links/:email", a.getClientLinks)
	g.GET("/inbound-groups/:email", a.getClientInboundGroups)
	g.POST("/happLink/:id", a.generateHappLink)

	g.POST("/add", a.create)
	g.POST("/renewalPreview", a.renewalPreview)
	g.POST("/update", a.update)
	g.POST("/update/:email", a.update)
	g.POST("/del", a.delete)
	g.POST("/del/:email", a.delete)
	g.POST("/:email/attach", a.attach)
	g.POST("/:email/detach", a.detach)
	g.POST("/:email/externalLinks", a.setExternalLinks)
	g.GET("/wireguardDevices", a.wireguardDevices)
	g.POST("/wireguardDevices", a.addWireguardDevice)
	g.PUT("/wireguardDevices/limit", a.setWireguardDeviceLimit)
	g.PATCH("/wireguardDevices/:deviceId", a.updateWireguardDevice)
	g.DELETE("/wireguardDevices/:deviceId", a.deleteWireguardDevice)
	g.GET("/export", a.export)
	g.POST("/import", a.importClients)
	g.POST("/delOrphans", a.delOrphans)
	g.POST("/resetAllTraffics", a.resetAllTraffics)
	g.POST("/delDepleted", a.delDepleted)
	g.POST("/bulkAdjust", a.bulkAdjust)
	g.POST("/bulkEnable", a.bulkEnable)
	g.POST("/bulkDisable", a.bulkDisable)
	g.POST("/bulkDel", a.bulkDelete)
	g.POST("/bulkCreate", a.bulkCreate)
	g.POST("/bulkAttach", a.bulkAttach)
	g.POST("/bulkDetach", a.bulkDetach)
	g.POST("/bulkResetTraffic", a.bulkResetTraffic)
	g.POST("/resetTraffic/:email", a.resetTrafficByEmail)
	g.POST("/updateTraffic/:email", a.updateTrafficByEmail)
	g.POST("/ips/:email", a.getIps)
	g.POST("/clearIps/:email", a.clearIps)
	g.POST("/hwids/:email", a.getHwids)
	g.DELETE("/hwids/:email", a.clearHwids)
	g.DELETE("/hwids/:email/:id", a.deleteHwid)
	g.POST("/hwids/:email/:id/block", a.setHwidBlocked)
	g.POST("/onlines", a.onlines)
	g.POST("/onlinesByGuid", a.onlinesByGuid)
	g.POST("/clientIpsByGuid", a.clientIpsByGuid)
	g.POST("/activeInbounds", a.activeInbounds)
	g.POST("/lastOnline", a.lastOnline)
}

func (a *ClientController) list(c *gin.Context) {
	rows, err := a.clientService.List()
	if err != nil {
		jsonMsg(c, I18nWeb(c, "pages.inbounds.toasts.obtain"), err)
		return
	}
	jsonObj(c, filterClientsForReseller(c, rows), nil)
}

func (a *ClientController) renewalPreview(c *gin.Context) {
	var request service.ClientRenewalPreviewRequest
	if err := c.ShouldBindJSON(&request); err != nil {
		jsonObj(c, nil, err)
		return
	}
	preview, err := a.clientService.PreviewRenewal(request, &a.settingService)
	jsonObj(c, preview, err)
}

func (a *ClientController) listPaged(c *gin.Context) {
	var params service.ClientPageParams
	if err := c.ShouldBindQuery(&params); err != nil {
		jsonMsg(c, I18nWeb(c, "pages.inbounds.toasts.obtain"), err)
		return
	}
	// A reseller with client-name groups assigned sees ONLY group-tagged
	// clients; otherwise it sees clients on its inbound groups' inbounds.
	// The scope is injected server-side, never read from the query string.
	params.ScopeClientGroups = resellerClientGroupNames(c)
	if len(params.ScopeClientGroups) > 0 {
		params.ScopeInboundIDs = nil
	} else {
		params.ScopeInboundIDs = resellerInboundIds(c)
	}
	resp, err := a.clientService.ListPaged(&a.inboundService, &a.settingService, params)
	if err != nil {
		jsonMsg(c, I18nWeb(c, "pages.inbounds.toasts.obtain"), err)
		return
	}
	jsonObj(c, resp, nil)
}

func (a *ClientController) buildClientPayload(rec *model.ClientRecord) (gin.H, error) {
	inboundIds, err := a.clientService.GetInboundIdsForRecord(rec.Id)
	if err != nil {
		return nil, err
	}
	externalLinks, err := a.clientService.GetExternalLinksForRecord(rec.Id)
	if err != nil {
		return nil, err
	}
	flow, err := a.clientService.EffectiveFlow(nil, rec.Id)
	if err != nil {
		return nil, err
	}
	rec.Flow = flow
	var usedTraffic int64
	if t, tErr := a.inboundService.GetClientTrafficByEmail(rec.Email); tErr == nil && t != nil {
		usedTraffic = t.Up + t.Down
	}
	tunnelAllowedIPs, err := a.clientService.TunnelAllowedIPsByInbound(&a.inboundService, rec.Email, inboundIds)
	if err != nil {
		return nil, err
	}
	return gin.H{
		"client":           rec,
		"inboundIds":       inboundIds,
		"externalLinks":    externalLinks,
		"usedTraffic":      usedTraffic,
		"tunnelAllowedIPs": tunnelAllowedIPs,
	}, nil
}

// Query aliases keep legacy dot-segment names addressable without changing path clients.
func clientEmailParam(c *gin.Context) (string, bool) {
	email := c.Param("email")
	if email == "" {
		email = c.Query("email")
	}
	if email == "" {
		jsonMsg(c, I18nWeb(c, "somethingWentWrong"), errors.New("client email is required"))
		return "", false
	}
	return email, true
}

func (a *ClientController) get(c *gin.Context) {
	email, ok := clientEmailParam(c)
	if !ok {
		return
	}
	if !requireClientScope(c, email) {
		return
	}
	rec, err := a.clientService.GetRecordByEmail(nil, email)
	if err != nil {
		jsonMsg(c, I18nWeb(c, "pages.inbounds.toasts.obtain"), err)
		return
	}
	payload, err := a.buildClientPayload(rec)
	if err != nil {
		jsonMsg(c, I18nWeb(c, "pages.inbounds.toasts.obtain"), err)
		return
	}
	jsonObj(c, payload, nil)
}

func (a *ClientController) getBySubId(c *gin.Context) {
	records, err := a.clientService.GetRecordsBySubID(c.Param("subId"))
	if err == nil && len(records) == 0 {
		err = gorm.ErrRecordNotFound
	}
	if err != nil {
		jsonMsg(c, I18nWeb(c, "pages.inbounds.toasts.obtain"), err)
		return
	}
	// A reseller may only resolve a sub id that belongs to one of its own
	// clients, otherwise it could probe the whole panel's subscriptions.
	if !requireClientsScope(c, recordEmails(records)) {
		return
	}
	results := make([]gin.H, 0, len(records))
	for _, rec := range records {
		payload, err := a.buildClientPayload(rec)
		if err != nil {
			jsonMsg(c, I18nWeb(c, "pages.inbounds.toasts.obtain"), err)
			return
		}
		results = append(results, payload)
	}
	jsonObj(c, results, nil)
}

func (a *ClientController) getByTgId(c *gin.Context) {
	tgIdStr := c.Param("tgId")
	tgId, err := strconv.ParseInt(tgIdStr, 10, 64)
	if err != nil {
		jsonMsg(c, I18nWeb(c, "pages.inbounds.toasts.obtain"), err)
		return
	}
	records, err := a.clientService.GetRecordsByTgID(tgId)
	if err != nil {
		jsonMsg(c, I18nWeb(c, "pages.inbounds.toasts.obtain"), err)
		return
	}
	if !requireClientsScope(c, recordEmails(records)) {
		return
	}
	results := make([]gin.H, 0, len(records))
	for _, rec := range records {
		payload, err := a.buildClientPayload(rec)
		if err != nil {
			jsonMsg(c, I18nWeb(c, "get"), err)
			return
		}
		results = append(results, payload)
	}
	jsonObj(c, results, nil)
}

func (a *ClientController) create(c *gin.Context) {
	var payload service.ClientCreatePayload
	if err := c.ShouldBindJSON(&payload); err != nil {
		jsonMsg(c, I18nWeb(c, "somethingWentWrong"), err)
		return
	}
	// The reseller may only create a client on inbounds of its own groups.
	if !requireInboundsScope(c, payload.InboundIds) {
		return
	}
	// A named group must be one of the reseller's own, or the client would be
	// linked to a group the reseller does not own.
	if payload.GroupId > 0 && !requireGroupScope(c, payload.GroupId) {
		return
	}
	// The client-name group tag (string) must also be one of the reseller's
	// assigned client groups, if any are set.
	if g := strings.TrimSpace(payload.Client.Group); g != "" && !requireClientGroupNameScope(c, g) {
		return
	}
	// Reseller MUST provide a client group tag from their allowed groups.
	if middleware.IsResellerRequest(c) {
		if strings.TrimSpace(payload.Client.Group) == "" {
			jsonMsg(c, I18nWeb(c, "pages.clients.clientGroupRequired"), errors.New("client group is required for reseller"))
			return
		}
	}
	// When a group is specified, every inbound must belong to that group,
	// so a crafted request cannot attach a client to inbounds outside the
	// group that is being linked to it.
	if payload.GroupId > 0 {
		if !requireInboundGroupMembership(c, payload.GroupId, payload.InboundIds) {
			return
		}
	}
	needRestart, err := a.clientService.Create(&a.inboundService, &payload)
	// Flagged before the error check: a partly-applied create leaves clients
	// committed on the inbounds that succeeded, and those still need the restart.
	if needRestart {
		a.xrayService.SetToNeedRestart()
	}
	// A partly-applied call committed real clients; a rejected one touched
	// nothing, and broadcasting those would refetch every panel for nothing.
	if needRestart || err == nil {
		notifyClientsChanged()
	}
	if err != nil {
		jsonMsg(c, I18nWeb(c, "somethingWentWrong"), err)
		return
	}
	a.logActivity(c, "client.create", "client", payload.Client.Email, 0, fmt.Sprintf("inboundIds=%v", payload.InboundIds))
	jsonMsgObj(c, I18nWeb(c, "pages.inbounds.toasts.inboundClientAddSuccess"), pendingNodeObj(a.inboundService.AnyNodePending(payload.InboundIds)), nil)
}

func (a *ClientController) update(c *gin.Context) {
	email, ok := clientEmailParam(c)
	if !ok {
		return
	}
	body, err := c.GetRawData()
	if err != nil {
		jsonMsg(c, I18nWeb(c, "somethingWentWrong"), err)
		return
	}
	inboundFilter := parseInboundIdsQuery(c.Query("inboundIds"))
	// Three things have to hold for an edit: the client belongs to the reseller,
	// every inbound the query narrows to is inside the reseller's groups, and
	// — because an omitted key keeps the stored value — the body carries no
	// target outside the scope. Checking only the filter would let a reseller
	// rewrite a client that lives on an inbound it does not own.
	if !requireClientScope(c, email) {
		return
	}
	if !requireInboundsScope(c, inboundFilter) {
		return
	}
	if bodyInbounds, present := bodyInboundIds(body); present {
		if !requireInboundsScope(c, bodyInbounds) {
			return
		}
	}
	// A group named in the body re-points the client at that group, so the
	// group must be inside the reseller's scope too.
	if groupID, present := bodyGroupId(body); present && groupID > 0 {
		if !requireGroupScope(c, groupID) {
			return
		}
		// All inbounds in the body must belong to that group.
		if bodyInbounds, present := bodyInboundIds(body); present {
			if !requireInboundGroupMembership(c, groupID, bodyInbounds) {
				return
			}
		}
	}
	// The client-name group tag ("group") must be one of the reseller's own.
	if g, present := bodyClientGroupName(body); present {
		if !requireClientGroupNameScope(c, strings.TrimSpace(g)) {
			return
		}
	}
	// Reseller MUST provide a client group tag from their allowed groups.
	// Cannot clear the group either.
	if middleware.IsResellerRequest(c) {
		if g, present := bodyClientGroupName(body); present {
			if strings.TrimSpace(g) == "" {
				jsonMsg(c, I18nWeb(c, "pages.clients.clientGroupRequired"), errors.New("client group is required for reseller"))
				return
			}
		} else {
			// If group is not in the body at all, that's also not allowed
			// for resellers — they must always send a group.
			jsonMsg(c, I18nWeb(c, "pages.clients.clientGroupRequired"), errors.New("client group is required for reseller"))
			return
		}
	}
	needRestart, err := a.clientService.UpdateByEmailJSON(&a.inboundService, email, body, inboundFilter...)
	// Flagged before the error check: a partly-applied edit leaves the change
	// committed on the inbounds that succeeded, and those still need the restart.
	if needRestart {
		a.xrayService.SetToNeedRestart()
	}
	// A partly-applied call committed real changes; a rejected one touched
	// nothing, and broadcasting those would refetch every panel for nothing.
	if needRestart || err == nil {
		notifyClientsChanged()
	}
	if err != nil {
		jsonMsg(c, I18nWeb(c, "somethingWentWrong"), err)
		return
	}
	a.logActivity(c, "client.update", "client", email, 0, "")
	jsonMsgObj(c, I18nWeb(c, "pages.inbounds.toasts.inboundClientUpdateSuccess"), pendingNodeObj(a.clientService.HasPendingNode(&a.inboundService, email)), nil)
}

func (a *ClientController) delete(c *gin.Context) {
	// The email can arrive in the path or the query string; the guard has to
	// see the resolved value, not the (often empty) path parameter.
	email, ok := clientEmailParam(c)
	if !ok {
		return
	}
	if !requireClientScope(c, email) {
		return
	}
	keepTraffic := c.Query("keepTraffic") == "1"
	needRestart, err := a.clientService.DeleteByEmail(&a.inboundService, email, keepTraffic)
	// Flagged before the error check: a partly-applied delete already removed
	// the client from the inbounds that succeeded, and those need the restart.
	if needRestart {
		a.xrayService.SetToNeedRestart()
	}
	// A partly-applied call committed real removals; a rejected one touched
	// nothing, and broadcasting those would refetch every panel for nothing.
	if needRestart || err == nil {
		notifyClientsChanged()
	}
	if err != nil {
		jsonMsg(c, I18nWeb(c, "somethingWentWrong"), err)
		return
	}
	a.logActivity(c, "client.delete", "client", email, 0, fmt.Sprintf("keepTraffic=%v", keepTraffic))
	jsonMsg(c, I18nWeb(c, "pages.inbounds.toasts.inboundClientDeleteSuccess"), nil)
}

type attachDetachBody struct {
	InboundIds []int `json:"inboundIds"`
	// GroupId, when present and > 0, requires all inboundIds to belong to that
	// group, so the caller cannot attach an inbound outside the group being
	// linked to the client.
	GroupId int `json:"groupId"`
}

type externalLinksBody struct {
	ExternalLinks []service.ExternalLinkInput `json:"externalLinks"`
}

func (a *ClientController) attach(c *gin.Context) {
	email := c.Param("email")
	var body attachDetachBody
	if err := c.ShouldBindJSON(&body); err != nil {
		jsonMsg(c, I18nWeb(c, "somethingWentWrong"), err)
		return
	}
	if !requireClientScope(c, email) {
		return
	}
	if !requireInboundsScope(c, body.InboundIds) {
		return
	}
	// When a group is specified, every inbound must belong to that group.
	if body.GroupId > 0 {
		if !requireInboundGroupMembership(c, body.GroupId, body.InboundIds) {
			return
		}
	}
	needRestart, err := a.clientService.AttachByEmail(&a.inboundService, email, body.InboundIds)
	if needRestart {
		a.xrayService.SetToNeedRestart()
	}
	// A partly-applied call committed real clients; a rejected one touched
	// nothing, and broadcasting those would refetch every panel for nothing.
	if needRestart || err == nil {
		notifyClientsChanged()
	}
	if err != nil {
		jsonMsg(c, I18nWeb(c, "somethingWentWrong"), err)
		return
	}
	jsonMsgObj(c, I18nWeb(c, "pages.inbounds.toasts.inboundClientAddSuccess"), pendingNodeObj(a.inboundService.AnyNodePending(body.InboundIds)), nil)
}

func (a *ClientController) setExternalLinks(c *gin.Context) {
	if !requireClientScope(c, c.Param("email")) {
		return
	}
	email := c.Param("email")
	var body externalLinksBody
	if err := c.ShouldBindJSON(&body); err != nil {
		jsonMsg(c, I18nWeb(c, "somethingWentWrong"), err)
		return
	}
	if err := a.clientService.SetExternalLinksByEmail(email, body.ExternalLinks); err != nil {
		jsonMsg(c, I18nWeb(c, "somethingWentWrong"), err)
		return
	}
	jsonMsg(c, I18nWeb(c, "pages.inbounds.toasts.inboundClientUpdateSuccess"), nil)
	notifyClientsChanged()
}

func (a *ClientController) resetAllTraffics(c *gin.Context) {
	// These operate on every client on the panel, not on one reseller's
	// groups: a reseller resetting all traffic would wipe other
	// resellers' counters.
	if !requireAdmin(c) {
		return
	}
	needRestart, err := a.clientService.ResetAllTraffics()
	if err != nil {
		jsonMsg(c, I18nWeb(c, "somethingWentWrong"), err)
		return
	}
	jsonMsg(c, I18nWeb(c, "pages.inbounds.toasts.resetAllClientTrafficSuccess"), nil)
	if needRestart {
		a.xrayService.SetToNeedRestart()
	}
	notifyClientsChanged()
}

type bulkAdjustRequest struct {
	Emails        []string                    `json:"emails"`
	AddDays       int                         `json:"addDays"`
	AddBytes      int64                       `json:"addBytes"`
	Flow          string                      `json:"flow"`
	LimitHwid     *int                        `json:"limitHwid"`
	AdTag         string                      `json:"adTag"`
	ExternalLinks []service.ExternalLinkInput `json:"externalLinks"`
}

func (a *ClientController) bulkAdjust(c *gin.Context) {
	var req bulkAdjustRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		jsonMsg(c, I18nWeb(c, "somethingWentWrong"), err)
		return
	}
	if !requireClientsScope(c, req.Emails) {
		return
	}
	var result service.BulkAdjustResult
	var needRestart bool
	var err error
	if req.ExternalLinks != nil {
		if req.AddDays != 0 || req.AddBytes != 0 || req.Flow != "" || req.LimitHwid != nil || req.AdTag != "" {
			jsonMsg(c, "append external links separately from other adjustments", errors.New("externalLinks cannot be combined with other adjustments"))
			return
		}
		result, err = a.clientService.BulkAppendExternalLinks(req.Emails, req.ExternalLinks)
	} else {
		result, needRestart, err = a.clientService.BulkAdjust(&a.inboundService, req.Emails, req.AddDays, req.AddBytes, req.Flow, req.LimitHwid, req.AdTag)
	}
	if err != nil {
		jsonMsg(c, I18nWeb(c, "somethingWentWrong"), err)
		return
	}
	jsonObj(c, result, nil)
	if needRestart {
		a.xrayService.SetToNeedRestart()
	}
	notifyClientsChanged()
}

type bulkDeleteRequest struct {
	Emails      []string `json:"emails"`
	KeepTraffic bool     `json:"keepTraffic"`
}

type bulkAttachRequest struct {
	Emails     []string `json:"emails"`
	InboundIds []int    `json:"inboundIds"`
}

func (a *ClientController) bulkAttach(c *gin.Context) {
	var req bulkAttachRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		jsonMsg(c, I18nWeb(c, "somethingWentWrong"), err)
		return
	}
	if !requireClientsScope(c, req.Emails) {
		return
	}
	if !requireInboundsScope(c, req.InboundIds) {
		return
	}
	result, needRestart, err := a.clientService.BulkAttach(&a.inboundService, req.Emails, req.InboundIds)
	if err != nil {
		jsonMsg(c, I18nWeb(c, "somethingWentWrong"), err)
		return
	}
	jsonObj(c, result, nil)
	if needRestart {
		a.xrayService.SetToNeedRestart()
	}
	notifyClientsChanged()
}

type bulkDetachRequest struct {
	Emails     []string `json:"emails"`
	InboundIds []int    `json:"inboundIds"`
}

func (a *ClientController) bulkDetach(c *gin.Context) {
	var req bulkDetachRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		jsonMsg(c, I18nWeb(c, "somethingWentWrong"), err)
		return
	}
	if !requireClientsScope(c, req.Emails) {
		return
	}
	if !requireInboundsScope(c, req.InboundIds) {
		return
	}
	result, needRestart, err := a.clientService.BulkDetach(&a.inboundService, req.Emails, req.InboundIds)
	if err != nil {
		jsonMsg(c, I18nWeb(c, "somethingWentWrong"), err)
		return
	}
	jsonObj(c, result, nil)
	if needRestart {
		a.xrayService.SetToNeedRestart()
	}
	notifyClientsChanged()
}

func (a *ClientController) bulkDelete(c *gin.Context) {
	var req bulkDeleteRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		jsonMsg(c, I18nWeb(c, "somethingWentWrong"), err)
		return
	}
	if !requireClientsScope(c, req.Emails) {
		return
	}
	result, needRestart, err := a.clientService.BulkDelete(&a.inboundService, req.Emails, req.KeepTraffic)
	if err != nil {
		jsonMsg(c, I18nWeb(c, "somethingWentWrong"), err)
		return
	}
	jsonObj(c, result, nil)
	if needRestart {
		a.xrayService.SetToNeedRestart()
	}
	notifyClientsChanged()
}

type bulkEnableRequest struct {
	Emails []string `json:"emails"`
}

func (a *ClientController) bulkEnable(c *gin.Context) {
	a.bulkSetEnable(c, true)
}

func (a *ClientController) bulkDisable(c *gin.Context) {
	a.bulkSetEnable(c, false)
}

func (a *ClientController) bulkSetEnable(c *gin.Context, enable bool) {
	var req bulkEnableRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		jsonMsg(c, I18nWeb(c, "somethingWentWrong"), err)
		return
	}
	if !requireClientsScope(c, req.Emails) {
		return
	}
	result, needRestart, err := a.clientService.BulkSetEnable(&a.inboundService, req.Emails, enable)
	if err != nil {
		jsonMsg(c, I18nWeb(c, "somethingWentWrong"), err)
		return
	}
	jsonObj(c, result, nil)
	if needRestart {
		a.xrayService.SetToNeedRestart()
	}
	notifyClientsChanged()
}

func (a *ClientController) bulkCreate(c *gin.Context) {
	var payloads []service.ClientCreatePayload
	if err := c.ShouldBindJSON(&payloads); err != nil {
		jsonMsg(c, I18nWeb(c, "somethingWentWrong"), err)
		return
	}
	// Bulk create targets whole groups of inbounds at once, so every payload is
	// checked against the scope before anything is committed.
	for _, p := range payloads {
		if !requireInboundsScope(c, p.InboundIds) {
			return
		}
		// If a group is specified, all inbounds must belong to it.
		if p.GroupId > 0 {
			if !requireInboundGroupMembership(c, p.GroupId, p.InboundIds) {
				return
			}
		}
	}
	result, needRestart, err := a.clientService.BulkCreate(&a.inboundService, payloads)
	if err != nil {
		jsonMsg(c, I18nWeb(c, "somethingWentWrong"), err)
		return
	}
	jsonObj(c, result, nil)
	if needRestart {
		a.xrayService.SetToNeedRestart()
	}
	notifyClientsChanged()
}

func (a *ClientController) delDepleted(c *gin.Context) {
	// These operate on every client on the panel, not on one reseller's
	// groups: a reseller resetting all traffic would wipe other
	// resellers' counters.
	if !requireAdmin(c) {
		return
	}
	deleted, needRestart, err := a.clientService.DelDepleted(&a.inboundService)
	if err != nil {
		jsonMsg(c, I18nWeb(c, "somethingWentWrong"), err)
		return
	}
	jsonObj(c, gin.H{"deleted": deleted}, nil)
	if needRestart {
		a.xrayService.SetToNeedRestart()
	}
	notifyClientsChanged()
}

// export returns every client as a {client, inboundIds} list in the standard
// envelope. The frontend renders it in a read-only CodeMirror viewer (Copy /
// Download), so this hands back data rather than streaming a file attachment.
func (a *ClientController) export(c *gin.Context) {
	// These operate on every client on the panel, not on one reseller's
	// groups: a reseller resetting all traffic would wipe other
	// resellers' counters.
	if !requireAdmin(c) {
		return
	}
	items, err := a.clientService.ExportAll()
	if err != nil {
		jsonMsg(c, I18nWeb(c, "somethingWentWrong"), err)
		return
	}
	jsonObj(c, items, nil)
}

type importClientsRequest struct {
	Data string `json:"data"`
}

// importClients accepts the pasted export text as a JSON body { "data": "..." },
// mirroring the inbound import flow. The data string is itself a JSON-encoded
// []ClientCreatePayload, so it is unmarshalled in a second step.
func (a *ClientController) importClients(c *gin.Context) {
	// These operate on every client on the panel, not on one reseller's
	// groups: a reseller resetting all traffic would wipe other
	// resellers' counters.
	if !requireAdmin(c) {
		return
	}
	var req importClientsRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		jsonMsg(c, I18nWeb(c, "somethingWentWrong"), err)
		return
	}
	var items []service.ClientCreatePayload
	if err := json.Unmarshal([]byte(req.Data), &items); err != nil {
		jsonMsg(c, I18nWeb(c, "somethingWentWrong"), err)
		return
	}
	result, needRestart, err := a.clientService.ImportClients(&a.inboundService, items)
	// Flagged before the error check: a failed traffic restore still leaves the
	// clients created before it committed, and those need the restart and refresh.
	if needRestart {
		a.xrayService.SetToNeedRestart()
	}
	if needRestart || result.Created > 0 || err == nil {
		notifyClientsChanged()
	}
	if err != nil {
		jsonMsg(c, I18nWeb(c, "somethingWentWrong"), err)
		return
	}
	jsonObj(c, result, nil)
}

func (a *ClientController) delOrphans(c *gin.Context) {
	// These operate on every client on the panel, not on one reseller's
	// groups: a reseller resetting all traffic would wipe other
	// resellers' counters.
	if !requireAdmin(c) {
		return
	}
	deleted, err := a.clientService.DeleteOrphans()
	if err != nil {
		jsonMsg(c, I18nWeb(c, "somethingWentWrong"), err)
		return
	}
	jsonObj(c, gin.H{"deleted": deleted}, nil)
	notifyClientsChanged()
}

func (a *ClientController) resetTrafficByEmail(c *gin.Context) {
	if !requireClientScope(c, c.Param("email")) {
		return
	}
	email := c.Param("email")
	needRestart, err := a.clientService.ResetTrafficByEmail(&a.inboundService, email)
	if err != nil {
		jsonMsg(c, I18nWeb(c, "somethingWentWrong"), err)
		return
	}
	jsonMsg(c, I18nWeb(c, "pages.inbounds.toasts.resetInboundClientTrafficSuccess"), nil)
	if needRestart {
		a.xrayService.SetToNeedRestart()
	}
	notifyClientsChanged()
}

type trafficUpdateRequest struct {
	Upload   int64 `json:"upload"`
	Download int64 `json:"download"`
}

func (a *ClientController) updateTrafficByEmail(c *gin.Context) {
	if !requireClientScope(c, c.Param("email")) {
		return
	}
	email := c.Param("email")
	var req trafficUpdateRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		jsonMsg(c, I18nWeb(c, "somethingWentWrong"), err)
		return
	}
	if err := a.inboundService.UpdateClientTrafficByEmail(email, req.Upload, req.Download); err != nil {
		jsonMsg(c, I18nWeb(c, "somethingWentWrong"), err)
		return
	}
	jsonMsg(c, I18nWeb(c, "pages.inbounds.toasts.inboundClientUpdateSuccess"), nil)
	notifyClientsChanged()
}

func (a *ClientController) getIps(c *gin.Context) {
	if !requireClientScope(c, c.Param("email")) {
		return
	}
	email := c.Param("email")
	infos, err := a.inboundService.GetClientIpsWithNodes(email)
	jsonObj(c, infos, err)
}

func (a *ClientController) clientIpsByGuid(c *gin.Context) {
	// Panel-wide: the live-IP map is only useful for the owning reseller.
	data, err := a.inboundService.GetClientIpsByGuid()
	if err != nil {
		jsonObj(c, nil, err)
		return
	}
	jsonObj(c, filterClientIpsForRequest(c, data), nil)
}

func (a *ClientController) clearIps(c *gin.Context) {
	if !requireClientScope(c, c.Param("email")) {
		return
	}
	email := c.Param("email")
	if err := a.inboundService.ClearClientIps(email); err != nil {
		jsonMsg(c, I18nWeb(c, "pages.inbounds.toasts.updateSuccess"), err)
		return
	}
	jsonMsg(c, I18nWeb(c, "pages.inbounds.toasts.logCleanSuccess"), nil)
}

func (a *ClientController) getHwids(c *gin.Context) {
	if !requireClientScope(c, c.Param("email")) {
		return
	}
	infos, err := a.clientService.ListClientHwids(c.Param("email"))
	jsonObj(c, infos, err)
}

func (a *ClientController) clearHwids(c *gin.Context) {
	if !requireClientScope(c, c.Param("email")) {
		return
	}
	if err := a.clientService.ClearClientHwids(c.Param("email")); err != nil {
		jsonMsg(c, I18nWeb(c, "pages.inbounds.toasts.updateSuccess"), err)
		return
	}
	jsonMsg(c, I18nWeb(c, "pages.inbounds.toasts.logCleanSuccess"), nil)
}

func (a *ClientController) deleteHwid(c *gin.Context) {
	if !requireClientScope(c, c.Param("email")) {
		return
	}
	id, err := strconv.Atoi(c.Param("id"))
	if err != nil {
		jsonMsg(c, I18nWeb(c, "somethingWentWrong"), err)
		return
	}
	if err := a.clientService.DeleteClientHwid(c.Param("email"), id); err != nil {
		jsonMsg(c, I18nWeb(c, "somethingWentWrong"), err)
		return
	}
	jsonMsg(c, I18nWeb(c, "pages.clients.hwidDeleted"), nil)
}

func (a *ClientController) setHwidBlocked(c *gin.Context) {
	if !requireClientScope(c, c.Param("email")) {
		return
	}
	id, err := strconv.Atoi(c.Param("id"))
	if err != nil || id <= 0 {
		jsonMsg(c, I18nWeb(c, "somethingWentWrong"), errors.New("invalid device id"))
		return
	}
	var body struct {
		Blocked *bool `json:"blocked" binding:"required"`
	}
	if err := c.ShouldBindJSON(&body); err != nil {
		jsonMsg(c, I18nWeb(c, "somethingWentWrong"), err)
		return
	}
	err = a.clientService.SetClientHwidBlocked(c.Param("email"), id, *body.Blocked)
	jsonMsg(c, I18nWeb(c, "pages.inbounds.toasts.updateSuccess"), err)
}

func (a *ClientController) onlines(c *gin.Context) {
	jsonObj(c, filterOnlineEmailsForRequest(c, a.inboundService.GetOnlineClients()), nil)
}

func (a *ClientController) onlinesByGuid(c *gin.Context) {
	// Panel-wide: filter to the reseller's own inbounds instead of guarding an
	// email that this route does not even carry.
	jsonObj(c, filterOnlineGuidsForRequest(c, a.inboundService.GetOnlineClientsByGuid()), nil)
}

func (a *ClientController) activeInbounds(c *gin.Context) {
	// Panel-wide: a reseller only learns which of its own inbounds are busy.
	jsonObj(c, filterActiveInboundsForRequest(c, a.inboundService.GetActiveInboundsByGuid()), nil)
}

func (a *ClientController) lastOnline(c *gin.Context) {
	data, err := a.inboundService.GetClientsLastOnline()
	if err != nil {
		jsonObj(c, nil, err)
		return
	}
	jsonObj(c, filterLastOnlineForRequest(c, data), nil)
}

func (a *ClientController) getTrafficByEmail(c *gin.Context) {
	if !requireClientScope(c, c.Param("email")) {
		return
	}
	email := c.Param("email")
	traffic, err := a.inboundService.GetClientTrafficByEmail(email)
	if err != nil {
		jsonMsg(c, I18nWeb(c, "pages.inbounds.toasts.trafficGetError"), err)
		return
	}
	jsonObj(c, traffic, nil)
}

func (a *ClientController) getUsageHistory(c *gin.Context) {
	if !requireClientScope(c, c.Param("email")) {
		return
	}
	email := c.Param("email")
	history, err := a.clientService.GetUsageHistory(email)
	if err != nil {
		jsonMsg(c, I18nWeb(c, "pages.inbounds.toasts.trafficGetError"), err)
		return
	}
	jsonObj(c, history, nil)
}

func (a *ClientController) getSubLinks(c *gin.Context) {
	// The subscription content is keyed by sub id alone: without this guard a
	// reseller could read any subscription on the panel by guessing one.
	if !allowedSubIdForCaller(c, c.Param("subId")) {
		return
	}
	links, err := a.inboundService.GetSubLinks(resolveHost(c), c.Param("subId"))
	if err != nil {
		jsonMsg(c, I18nWeb(c, "pages.inbounds.toasts.obtain"), err)
		return
	}
	jsonObj(c, links, nil)
}

func (a *ClientController) getClientLinks(c *gin.Context) {
	if !requireClientScope(c, c.Param("email")) {
		return
	}
	links, err := a.inboundService.GetAllClientLinks(resolveHost(c), c.Param("email"))
	if err != nil {
		jsonMsg(c, I18nWeb(c, "pages.inbounds.toasts.obtain"), err)
		return
	}
	jsonObj(c, links, nil)
}

// getClientInboundGroups returns the inbound groups a client is linked to.
// The client form preselects the group from this, so the membership survives
// an edit that does not touch the dropdown.
func (a *ClientController) getClientInboundGroups(c *gin.Context) {
	email := c.Param("email")
	if !requireClientScope(c, email) {
		return
	}
	rec, err := a.clientService.GetRecordByEmail(nil, email)
	if err != nil {
		jsonMsg(c, I18nWeb(c, "get"), err)
		return
	}
	groups, err := a.inboundService.GetClientInboundGroups(rec.Id)
	if err != nil {
		jsonMsg(c, I18nWeb(c, "get"), err)
		return
	}
	jsonObj(c, groups, nil)
}

func (a *ClientController) generateHappLink(c *gin.Context) {
	c.Header("Cache-Control", "no-store")
	clientID, err := strconv.Atoi(c.Param("id"))
	if err != nil || clientID < 1 {
		jsonMsg(c, I18nWeb(c, "somethingWentWrong"), service.ErrHappLinkUnavailable)
		return
	}
	// The route carries a client id, so the guard has to resolve the client's
	// email before it can check it against the reseller's scope.
	if !requireClientIdScope(c, clientID) {
		return
	}
	result, err := a.happGenerator.Generate(c.Request.Context(), clientID, c.Request.Host)
	if err != nil {
		if errors.Is(err, service.ErrHappSourceTooLong) {
			// Keep the code exact so clients can localize it without exposing internal error details.
			c.JSON(http.StatusOK, entity.Msg{Success: false, Msg: "happ_source_too_long", Obj: nil})
			return
		}
		jsonMsg(c, I18nWeb(c, "somethingWentWrong"), service.ErrHappLinkUnavailable)
		return
	}
	jsonObj(c, result, nil)
}

func (a *ClientController) detach(c *gin.Context) {
	email := c.Param("email")
	var body attachDetachBody
	if err := c.ShouldBindJSON(&body); err != nil {
		jsonMsg(c, I18nWeb(c, "somethingWentWrong"), err)
		return
	}
	if !requireClientScope(c, email) {
		return
	}
	if !requireInboundsScope(c, body.InboundIds) {
		return
	}
	needRestart, err := a.clientService.DetachByEmailMany(&a.inboundService, email, body.InboundIds)
	// Flagged before the error check: a partly-applied detach already removed
	// the client from the inbounds that succeeded, and those need the restart.
	if needRestart {
		a.xrayService.SetToNeedRestart()
	}
	// A partly-applied call committed real removals; a rejected one touched
	// nothing, and broadcasting those would refetch every panel for nothing.
	if needRestart || err == nil {
		notifyClientsChanged()
	}
	if err != nil {
		jsonMsg(c, I18nWeb(c, "somethingWentWrong"), err)
		return
	}
	jsonMsgObj(c, I18nWeb(c, "pages.inbounds.toasts.inboundClientDeleteSuccess"), pendingNodeObj(a.inboundService.AnyNodePending(body.InboundIds)), nil)
}

type bulkResetRequest struct {
	Emails []string `json:"emails"`
}

func (a *ClientController) bulkResetTraffic(c *gin.Context) {
	var req bulkResetRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		jsonMsg(c, I18nWeb(c, "somethingWentWrong"), err)
		return
	}
	if !requireClientsScope(c, req.Emails) {
		return
	}
	affected, err := a.clientService.BulkResetTraffic(&a.inboundService, req.Emails)
	if err != nil {
		jsonMsg(c, I18nWeb(c, "somethingWentWrong"), err)
		return
	}
	jsonObj(c, gin.H{"affected": affected}, nil)
	a.xrayService.SetToNeedRestart()
	notifyClientsChanged()
}

// logActivity records an audit row for a client-side mutation. Failures are
// swallowed: losing an audit line must never fail the operation it describes.
func (a *ClientController) logActivity(c *gin.Context, action, targetType, targetName string, targetId int, details string) {
	actorType := "admin"
	actorId := 0
	actorName := "admin"
	if u := session.GetLoginUser(c); u != nil {
		actorId = u.Id
		actorName = u.Username
	}
	activitySvc := service.ActivityService{}
	_ = activitySvc.Log(actorType, actorId, actorName, action, targetType, targetId, targetName, nil, details, c.ClientIP())
}

// ========== Reseller scoping helpers ==========

// filterClientsForReseller keeps only the clients the reseller may see.
// When the reseller has client-name groups assigned, ONLY clients tagged with
// one of those groups are visible (inbound scope is ignored). Otherwise the
// clients attached to at least one of its inbounds are visible. Admin requests
// return the list untouched.
func filterClientsForReseller(c *gin.Context, rows []service.ClientWithAttachments) []service.ClientWithAttachments {
	if middleware.IsAdmin(c) {
		return rows
	}

	clientGroups := make(map[string]struct{})
	for _, name := range resellerClientGroupNames(c) {
		clientGroups[name] = struct{}{}
	}

	allowed := middleware.ResellerInboundIDs(c)
	allowedSet := make(map[int]struct{}, len(allowed))
	for _, id := range allowed {
		allowedSet[id] = struct{}{}
	}

	out := make([]service.ClientWithAttachments, 0, len(rows))
	for _, row := range rows {
		visible := false
		if len(clientGroups) > 0 {
			_, visible = clientGroups[row.Group]
		} else {
			for _, id := range row.InboundIds {
				if _, ok := allowedSet[id]; ok {
					visible = true
					break
				}
			}
		}
		if visible {
			out = append(out, row)
		}
	}
	return out
}

// recordEmails collects the emails of a client record slice so a scope guard
// can check a whole lookup result in one call.
func recordEmails(records []*model.ClientRecord) []string {
	emails := make([]string, 0, len(records))
	for _, rec := range records {
		if rec == nil {
			continue
		}
		emails = append(emails, rec.Email)
	}
	return emails
}

// bodyInboundIds reports the inbound ids named by a partial-update body and
// whether the key was present at all.
//
// The distinction matters: an omitted key keeps the stored value, so it must
// not be treated as "attach to nothing", while an explicit list is the real
// target set the reseller is moving the client onto.
func bodyInboundIds(body []byte) ([]int, bool) {
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(body, &raw); err != nil {
		return nil, false
	}
	if _, ok := raw["inboundIds"]; !ok {
		return nil, false
	}
	var ids []int
	if err := json.Unmarshal(raw["inboundIds"], &ids); err != nil {
		return nil, false
	}
	return ids, true
}

// bodyGroupId reports the inbound-group id named by a partial-update body and
// whether the key was present at all. An omitted key keeps the stored group;
// an explicit 0 clears it.
func bodyGroupId(body []byte) (int, bool) {
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(body, &raw); err != nil {
		return 0, false
	}
	value, ok := raw["groupId"]
	if !ok {
		return 0, false
	}
	var id int
	if err := json.Unmarshal(value, &id); err != nil {
		return 0, false
	}
	return id, true
}

// bodyClientGroupName reports the client-name group tag ("group") named by a
// partial-update body and whether the key was present at all.
func bodyClientGroupName(body []byte) (string, bool) {
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(body, &raw); err != nil {
		return "", false
	}
	value, ok := raw["group"]
	if !ok {
		return "", false
	}
	var name string
	if err := json.Unmarshal(value, &name); err != nil {
		return "", false
	}
	return name, true
}
