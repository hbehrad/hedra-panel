package controller

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"

	"github.com/mhsanaei/3x-ui/v3/internal/database/model"
	"github.com/mhsanaei/3x-ui/v3/internal/util/wirecodec"
	"github.com/mhsanaei/3x-ui/v3/internal/util/wirecodec/nodepb"
	"github.com/mhsanaei/3x-ui/v3/internal/web/entity"
	"github.com/mhsanaei/3x-ui/v3/internal/web/middleware"
	"github.com/mhsanaei/3x-ui/v3/internal/web/runtime"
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
	g.GET("/userSuggestions", a.userSuggestions)
	g.GET("/attachCandidates", a.attachCandidates)
	g.GET("/detachCandidates", a.detachCandidates)
	g.POST("/detachCandidates/freeze", a.freezeDetachCandidates)
	g.GET("/get", a.get)
	g.GET("/get/:email", a.get)
	g.GET("/get/subId/:subId", a.getBySubId)
	g.GET("/get/tgId/:tgId", a.getByTgId)
	g.GET("/traffic/:email", a.getTrafficByEmail)
	g.GET("/usageHistory/:email", a.getUsageHistory)
	g.GET("/subLinks/:subId", a.getSubLinks)
	g.POST("/subLinks/lookup", a.lookupSubLinkIdentities)
	g.GET("/links/:email", a.getClientLinks)
	g.GET("/inbound-groups/:email", a.getClientInboundGroups)
	g.POST("/happLink/:id", a.generateHappLink)

	g.POST("/add", a.create)
	g.POST("/renewalPreview", a.renewalPreview)
	g.POST("/update", a.update)
	g.POST("/update/:email", a.update)
	g.POST("/del", a.delete)
	g.DELETE("/del", a.delete)
	g.POST("/del/:email", a.delete)
	g.POST("/retireReplica", a.retireReplica)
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
	g.GET("/unattachedAudit", a.unattachedAudit)
	g.POST("/resetAllTraffics", a.resetAllTraffics)
	g.POST("/delDepleted", a.delDepleted)
	g.POST("/bulkAdjust", a.bulkAdjust)
	g.POST("/bulkEnable", a.bulkEnable)
	g.POST("/bulkDisable", a.bulkDisable)
	g.POST("/bulkDel", a.bulkDelete)
	g.POST("/bulkCreate", a.bulkCreate)
	g.POST("/bulkAttach", a.bulkAttach)
	g.GET("/bulkAttach/:id", a.attachStatus)
	g.POST("/bulkDetach", a.bulkDetach)
	g.GET("/bulkDetach/:id", a.detachStatus)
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

func (a *ClientController) attachCandidates(c *gin.Context) {
	var params service.AttachCandidateParams
	if err := c.ShouldBindQuery(&params); err != nil {
		jsonMsg(c, I18nWeb(c, "pages.inbounds.toasts.obtain"), err)
		return
	}
	result, err := a.clientService.ListAttachCandidates(c.Request.Context(), params)
	if err != nil {
		jsonMsg(c, I18nWeb(c, "pages.inbounds.toasts.obtain"), err)
		return
	}
	jsonObj(c, result, nil)
}

func (a *ClientController) userSuggestions(c *gin.Context) {
	result, err := a.clientService.ListUserSuggestions(c.Request.Context(), c.Query("search"))
	jsonObj(c, result, err)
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
	if c.Request.URL.Query().Has("deleteBinding") && c.GetHeader(wirecodec.MasterPushHeader) == "1" {
		id, version, err := a.clientService.BindNodeClientDelete(c.Request.Context(), email, c.Query("deleteBinding"))
		result := gin.H{"deleteRecordId": id, "deleteVersion": version}
		bindingState := ""
		if errors.Is(err, service.ErrNodeDeleteOriginalUnknown) {
			bindingState = "original_identity_unavailable"
			result["deleteBindingState"] = bindingState
		} else if errors.Is(err, service.ErrNodeDeleteBindingMismatch) {
			bindingState = "receiver_identity_mismatch"
			result["deleteBindingState"] = bindingState
		}
		writeNodeMsgObj(c, I18nWeb(c, "pages.inbounds.toasts.obtain"), result, err, func() *nodepb.Envelope {
			id64 := int64(id)
			return &nodepb.Envelope{
				Obj: &nodepb.Envelope_DeleteBinding{
					DeleteBinding: &nodepb.DeleteBindingResult{
						DeleteRecordId:     &id64,
						DeleteVersion:      version,
						DeleteBindingState: bindingState,
					},
				},
			}
		})
		return
	}
	rec, err := a.clientService.GetRecordByEmail(nil, email)
	if err != nil {
		jsonMsg(c, I18nWeb(c, "pages.inbounds.toasts.obtain"), err)
		return
	}
	payloads, err := a.clientService.BuildClientPayloads(&a.inboundService, []*model.ClientRecord{rec})
	if err != nil {
		jsonMsg(c, I18nWeb(c, "pages.inbounds.toasts.obtain"), err)
		return
	}
	jsonObj(c, payloads[0], nil)
}

const maxSubLinkLookupEmails = 1000

func (a *ClientController) lookupSubLinkIdentities(c *gin.Context) {
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 1<<20)
	var req struct {
		Emails []string `json:"emails"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		jsonMsg(c, I18nWeb(c, "somethingWentWrong"), err)
		return
	}
	if len(req.Emails) == 0 || len(req.Emails) > maxSubLinkLookupEmails {
		jsonMsg(c, I18nWeb(c, "somethingWentWrong"), fmt.Errorf("provide between 1 and %d client emails", maxSubLinkLookupEmails))
		return
	}
	rows, err := a.clientService.LookupSubLinkIdentities(c.Request.Context(), req.Emails)
	if err != nil {
		jsonMsg(c, I18nWeb(c, "pages.inbounds.toasts.obtain"), err)
		return
	}
	c.Header("Cache-Control", "no-store")
	jsonObj(c, rows, nil)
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
	if !requireClientsScope(c, recordEmails(records)) {
		return
	}
	results, err := a.clientService.BuildClientPayloads(&a.inboundService, records)
	if err != nil {
		jsonMsg(c, I18nWeb(c, "pages.inbounds.toasts.obtain"), err)
		return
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
	results, err := a.clientService.BuildClientPayloads(&a.inboundService, records)
	if err != nil {
		jsonMsg(c, I18nWeb(c, "get"), err)
		return
	}
	jsonObj(c, results, nil)
}

func (a *ClientController) create(c *gin.Context) {
	var payload service.ClientCreatePayload
	if isProtobufRequest(c) {
		var pbReq nodepb.ClientCreateRequest
		if err := readProtoBody(c, wirecodec.MaxDecodedConfigBytes, &pbReq, func(raw []byte) error {
			if err := nodepb.ValidatePackedInt64Count(raw, 2, 65536); err != nil {
				return err
			}
			return nodepb.ValidateClientRequestBounds(raw, nodepb.DefaultEnvelopeLimits.MaxMapValues)
		}); err != nil {
			jsonMsg(c, I18nWeb(c, "somethingWentWrong"), err)
			return
		}
		payload = clientCreateFromProto(&pbReq)
	} else if err := c.ShouldBindJSON(&payload); err != nil {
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
	clientSvc := a.clientService.TrackNodeApplies()
	clientSvc.FromNodeSync = isMasterPush(c)
	clientSvc.MasterGuid = masterPushGuid(c)
	if !clientSvc.FromNodeSync {
		clientSvc.WriteOrigin = service.ClientWriteOriginLocalOperator
	}
	needRestart, err := clientSvc.CreateWithContext(c.Request.Context(), &a.inboundService, &payload)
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
	resp := clientSvc.NodeApplyResponse()
	if err != nil {
		writeNodeMsgObj(c, I18nWeb(c, "somethingWentWrong"), resp, err, func() *nodepb.Envelope {
			return clientNodeApplyEnvelope(resp)
		})
		return
	}
	a.logActivity(c, "client.create", "client", payload.Client.Email, 0, fmt.Sprintf("inboundIds=%v", payload.InboundIds))
	writeNodeMsgObj(c, I18nWeb(c, "pages.inbounds.toasts.inboundClientAddSuccess"), resp, nil, func() *nodepb.Envelope {
		return clientNodeApplyEnvelope(resp)
	})
}

func (a *ClientController) update(c *gin.Context) {
	email, ok := clientEmailParam(c)
	if !ok {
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
	clientSvc := a.clientService.TrackNodeApplies()
	clientSvc.FromNodeSync = isMasterPush(c)
	clientSvc.MasterGuid = masterPushGuid(c)
	if !clientSvc.FromNodeSync {
		clientSvc.WriteOrigin = service.ClientWriteOriginLocalOperator
	}
	var needRestart bool
	var err error
	if isProtobufRequest(c) {
		var pbReq nodepb.ClientUpdateRequest
		if rerr := readProtoBody(c, wirecodec.MaxDecodedConfigBytes, &pbReq, func(raw []byte) error {
			return nodepb.ValidateClientRequestBounds(raw, nodepb.DefaultEnvelopeLimits.MaxMapValues)
		}); rerr != nil {
			jsonMsg(c, I18nWeb(c, "somethingWentWrong"), rerr)
			return
		}
		updated, limitHwid, keys := runtime.ClientFromProto(pbReq.Client)
		needRestart, err = clientSvc.UpdateByEmailClient(&a.inboundService, email, updated, limitHwid, keys, inboundFilter...)
	} else {
		body, rerr := c.GetRawData()
		if rerr != nil {
			jsonMsg(c, I18nWeb(c, "somethingWentWrong"), rerr)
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
		needRestart, err = clientSvc.UpdateByEmailJSON(&a.inboundService, email, body, inboundFilter...)
	}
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
	resp := clientSvc.NodeApplyResponse()
	if err != nil {
		writeNodeMsgObj(c, I18nWeb(c, "somethingWentWrong"), resp, err, func() *nodepb.Envelope {
			return clientNodeApplyEnvelope(resp)
		})
		return
	}
	a.logActivity(c, "client.update", "client", email, 0, "")
	writeNodeMsgObj(c, I18nWeb(c, "pages.inbounds.toasts.inboundClientUpdateSuccess"), resp, nil, func() *nodepb.Envelope {
		return clientNodeApplyEnvelope(resp)
	})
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
	clientSvc := a.clientService.TrackNodeApplies()
	masterPush := c.GetHeader(wirecodec.MasterPushHeader) == "1"
	bound := c.Request.Method == http.MethodDelete
	if !bound && masterPush && c.Query("legacyOnly") == "1" {
		jsonMsg(c, I18nWeb(c, "somethingWentWrong"), errors.New("receiver now requires a bound deletion"))
		return
	}
	nodeOutcome := masterPush && (bound || c.Query("deleteOutcome") == "1")
	if bound && !masterPush {
		jsonMsg(c, I18nWeb(c, "somethingWentWrong"), errors.New("bound deletion requires a node push"))
		return
	}
	deleteCtx := context.Background()
	if nodeOutcome {
		deleteCtx = c.Request.Context()
	}
	var needRestart bool
	var err error
	if bound {
		id, parseErr := strconv.Atoi(c.Query("recordId"))
		if parseErr != nil || id < 0 {
			jsonMsg(c, I18nWeb(c, "somethingWentWrong"), errors.New("invalid bound record"))
			return
		}
		needRestart, err = clientSvc.DeleteBoundNodeClient(deleteCtx, &a.inboundService, email, c.Query("identity"), id)
	} else {
		needRestart, err = clientSvc.DeleteByEmailContext(deleteCtx, &a.inboundService, email, keepTraffic)
	}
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
	response := clientSvc.NodeApplyResponse()
	var pendingReason runtime.DeletePendingReason
	if nodeOutcome && (err == nil || service.IsClientAlreadyAbsent(err) || errors.As(err, &pendingReason)) {
		if response == nil {
			response = &service.ClientNodeApplyResponse{}
		}
		response.DeleteOutcome = "pending"
		if pendingReason != "" {
			response.DeletePendingReason = string(pendingReason)
		} else if response.NodePending {
			response.DeletePendingReason = string(runtime.DeleteChildPending)
		} else if !needRestart {
			verified, verifyErr := a.xrayService.VerifyNodeClientDeletion(c.Request.Context(), email)
			if verifyErr == nil && verified {
				response.DeleteOutcome = "applied"
				if service.IsClientAlreadyAbsent(err) {
					response.DeleteOutcome = "verified_absent"
				}
			} else {
				reason := runtime.DeleteInventoryUnavailable
				_ = errors.As(verifyErr, &reason)
				response.DeletePendingReason = string(reason)
			}
		}
		response.NodePending = response.DeleteOutcome == "pending"
		err = nil
	}
	if err != nil {
		writeNodeMsgObj(c, I18nWeb(c, "somethingWentWrong"), response, err, func() *nodepb.Envelope {
			return clientNodeApplyEnvelope(response)
		})
		return
	}
	a.logActivity(c, "client.delete", "client", email, 0, fmt.Sprintf("keepTraffic=%v", keepTraffic))
	writeNodeMsgObj(c, I18nWeb(c, "pages.inbounds.toasts.inboundClientDeleteSuccess"), response, nil, func() *nodepb.Envelope {
		return clientNodeApplyEnvelope(response)
	})
}

func (a *ClientController) retireReplica(c *gin.Context) {
	if !isMasterPush(c) {
		jsonMsg(c, I18nWeb(c, "somethingWentWrong"), errors.New("conditional replica retirement requires a node push"))
		return
	}
	var req runtime.RetireReplicaRequest
	if isProtobufRequest(c) {
		var pbReq nodepb.RetireReplicaRequest
		if err := readProtoBody(c, maxSmallProtoBodyBytes, &pbReq, nil); err != nil {
			jsonMsg(c, I18nWeb(c, "somethingWentWrong"), err)
			return
		}
		req = runtime.RetireReplicaRequest{
			Email:      pbReq.Email,
			Identity:   pbReq.Identity,
			MasterGuid: pbReq.MasterGuid,
		}
	} else if err := c.ShouldBindJSON(&req); err != nil {
		jsonMsg(c, I18nWeb(c, "somethingWentWrong"), err)
		return
	}
	if headerGuid := masterPushGuid(c); headerGuid != "" && req.MasterGuid != "" && headerGuid != req.MasterGuid {
		writeNodeMsgObj(c, I18nWeb(c, "somethingWentWrong"), gin.H{
			"retireOutcome":  "conflict",
			"retireConflict": string(runtime.ReplicaConflictMasterRequired),
		}, nil, func() *nodepb.Envelope {
			return &nodepb.Envelope{
				Obj: &nodepb.Envelope_RetireReplica{
					RetireReplica: &nodepb.RetireReplicaResult{
						RetireOutcome:  "conflict",
						RetireConflict: string(runtime.ReplicaConflictMasterRequired),
					},
				},
			}
		})
		return
	}
	if req.MasterGuid == "" {
		req.MasterGuid = masterPushGuid(c)
	}
	downstreamPending, err := a.clientService.RetireManagedReplica(c.Request.Context(), req)
	var conflict runtime.ReplicaRetireConflict
	if errors.As(err, &conflict) {
		writeNodeMsgObj(c, I18nWeb(c, "pages.inbounds.toasts.inboundClientDeleteSuccess"), gin.H{
			"retireOutcome":  "conflict",
			"retireConflict": string(conflict),
		}, nil, func() *nodepb.Envelope {
			return &nodepb.Envelope{
				Obj: &nodepb.Envelope_RetireReplica{
					RetireReplica: &nodepb.RetireReplicaResult{
						RetireOutcome:  "conflict",
						RetireConflict: string(conflict),
					},
				},
			}
		})
		return
	}
	var pendingReason runtime.DeletePendingReason
	if err == nil || service.IsClientAlreadyAbsent(err) || errors.As(err, &pendingReason) {
		if err == nil {
			notifyClientsChanged()
		}
		outcome := "pending"
		reason := ""
		conflictCode := ""
		if pendingReason != "" {
			reason = string(pendingReason)
		} else if downstreamPending {
			reason = string(runtime.DeleteChildPending)
		} else {
			verified, verifyErr := a.xrayService.VerifyNodeReplicaRetirement(c.Request.Context(), req.Email)
			if verifyErr == nil && verified {
				outcome = "applied"
				if service.IsClientAlreadyAbsent(err) {
					outcome = "verified_absent"
				}
			} else if errors.As(verifyErr, &conflict) {
				outcome = "conflict"
				conflictCode = string(conflict)
			} else {
				r := runtime.DeleteInventoryUnavailable
				_ = errors.As(verifyErr, &r)
				reason = string(r)
			}
		}
		resp := gin.H{
			"retireOutcome": outcome,
			"nodePending":   outcome == "pending",
		}
		if reason != "" {
			resp["retirePendingReason"] = reason
		}
		if conflictCode != "" {
			resp["retireConflict"] = conflictCode
		}
		writeNodeMsgObj(c, I18nWeb(c, "pages.inbounds.toasts.inboundClientDeleteSuccess"), resp, nil, func() *nodepb.Envelope {
			return &nodepb.Envelope{
				Obj: &nodepb.Envelope_RetireReplica{
					RetireReplica: &nodepb.RetireReplicaResult{
						NodePending:         outcome == "pending",
						RetireOutcome:       outcome,
						RetirePendingReason: reason,
						RetireConflict:      conflictCode,
					},
				},
			}
		})
		return
	}
	jsonMsg(c, I18nWeb(c, "somethingWentWrong"), err)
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
	clientSvc := a.clientService.TrackNodeApplies()
	clientSvc.FromNodeSync = isMasterPush(c)
	clientSvc.MasterGuid = masterPushGuid(c)
	if !clientSvc.FromNodeSync {
		clientSvc.WriteOrigin = service.ClientWriteOriginLocalOperator
	}
	needRestart, err := clientSvc.AttachByEmail(&a.inboundService, email, body.InboundIds)
	if needRestart {
		a.xrayService.SetToNeedRestart()
	}
	// A partly-applied call committed real clients; a rejected one touched
	// nothing, and broadcasting those would refetch every panel for nothing.
	if needRestart || err == nil {
		notifyClientsChanged()
	}
	if err != nil {
		jsonMsgObj(c, I18nWeb(c, "somethingWentWrong"), clientSvc.NodeApplyResponse(), err)
		return
	}
	jsonMsgObj(c, I18nWeb(c, "pages.inbounds.toasts.inboundClientAddSuccess"), clientSvc.NodeApplyResponse(), nil)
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
	Group         string                      `json:"group"`
	ScopeToken    string                      `json:"scopeToken"`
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
	clientSvc := a.clientService.TrackNodeApplies()
	scope, err := resolveGroupBulkScope(c, req.Emails, req.Group, req.ScopeToken)
	if err != nil {
		jsonMsg(c, I18nWeb(c, "somethingWentWrong"), err)
		return
	}
	var result service.BulkAdjustResult
	var needRestart bool
	if req.ExternalLinks != nil {
		if req.AddDays != 0 || req.AddBytes != 0 || req.Flow != "" || req.LimitHwid != nil || req.AdTag != "" {
			jsonMsg(c, "append external links separately from other adjustments", errors.New("externalLinks cannot be combined with other adjustments"))
			return
		}
		if scope == nil {
			result, err = clientSvc.BulkAppendExternalLinks(req.Emails, req.ExternalLinks)
		} else {
			result, err = clientSvc.BulkAppendGroupExternalLinks(scope, req.ExternalLinks)
		}
	} else if scope == nil {
		result, needRestart, err = clientSvc.BulkAdjust(&a.inboundService, req.Emails, req.AddDays, req.AddBytes, req.Flow, req.LimitHwid, req.AdTag)
	} else {
		result, needRestart, err = clientSvc.BulkAdjustGroup(&a.inboundService, scope, req.AddDays, req.AddBytes, req.Flow, req.LimitHwid, req.AdTag)
	}
	if err != nil {
		jsonMsg(c, I18nWeb(c, "somethingWentWrong"), err)
		return
	}
	if req.Group != "" && len(result.Skipped) > 0 {
		result.SkippedCount = len(result.Skipped)
		result.Skipped = result.Skipped[:min(len(result.Skipped), 20)]
	}
	if report := clientSvc.NodeApplyResponse(); report != nil {
		result.ClientNodeApplyResponse = *report
	}
	jsonObj(c, result, nil)
	if needRestart {
		a.xrayService.SetToNeedRestart()
	}
	notifyClientsChanged()
}

type bulkDeleteRequest struct {
	Group       string   `json:"group"`
	ScopeToken  string   `json:"scopeToken"`
	Emails      []string `json:"emails"`
	KeepTraffic bool     `json:"keepTraffic"`
}

func resolveGroupBulkScope(c *gin.Context, emails []string, group, scopeToken string) (*service.GroupBulkScope, error) {
	if group == "" && scopeToken == "" {
		return nil, nil
	}
	if len(emails) != 0 || strings.TrimSpace(group) == "" {
		return nil, errors.New("use either emails or a group scope")
	}
	return service.ResolveGroupBulkScope(c.Request.Context(), group, scopeToken)
}

type bulkAttachRequest struct {
	Emails     []string                 `json:"emails"`
	InboundIds []int                    `json:"inboundIds"`
	Selection  *service.AttachSelection `json:"selection,omitempty"`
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
	if req.Selection != nil {
		if len(req.Emails) > 0 {
			jsonMsg(c, I18nWeb(c, "somethingWentWrong"), fmt.Errorf("use either emails or an attachment selection"))
			return
		}
		a.beginBulkAttach(c, req.InboundIds, *req.Selection)
		return
	}
	clientSvc := a.clientService.TrackNodeApplies()
	if !isMasterPush(c) {
		clientSvc.WriteOrigin = service.ClientWriteOriginLocalOperator
	}
	result, needRestart, err := clientSvc.BulkAttach(&a.inboundService, req.Emails, req.InboundIds)
	if err != nil {
		jsonMsg(c, I18nWeb(c, "somethingWentWrong"), err)
		return
	}
	if report := clientSvc.NodeApplyResponse(); report != nil {
		result.ClientNodeApplyResponse = *report
	}
	jsonObj(c, result, nil)
	if needRestart {
		a.xrayService.SetToNeedRestart()
	}
	notifyClientsChanged()
}

type bulkDetachRequest struct {
	Emails     []string                 `json:"emails"`
	InboundIds []int                    `json:"inboundIds"`
	Selection  *service.DetachSelection `json:"selection,omitempty"`
	RequestID  string                   `json:"requestId,omitempty"`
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
	if req.Selection != nil {
		a.beginBulkDetach(c, req)
		return
	}
	clientSvc := a.clientService.TrackNodeApplies()
	result, needRestart, err := clientSvc.BulkDetach(&a.inboundService, req.Emails, req.InboundIds)
	if err != nil {
		jsonMsg(c, I18nWeb(c, "somethingWentWrong"), err)
		return
	}
	if report := clientSvc.NodeApplyResponse(); report != nil {
		result.ClientNodeApplyResponse = *report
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
	clientSvc := a.clientService.TrackNodeApplies()
	scope, err := resolveGroupBulkScope(c, req.Emails, req.Group, req.ScopeToken)
	if err != nil {
		jsonMsg(c, I18nWeb(c, "somethingWentWrong"), err)
		return
	}
	var result service.BulkDeleteResult
	var needRestart bool
	if scope == nil {
		result, needRestart, err = clientSvc.BulkDelete(&a.inboundService, req.Emails, req.KeepTraffic)
	} else {
		result, needRestart, err = clientSvc.BulkDeleteGroup(&a.inboundService, scope, req.KeepTraffic)
	}
	if needRestart {
		a.xrayService.SetToNeedRestart()
	}
	if err == nil || result.CommittedDetach || needRestart {
		notifyClientsChanged()
	}
	if req.Group != "" && len(result.Skipped) > 0 {
		result.SkippedCount = len(result.Skipped)
		result.Skipped = result.Skipped[:min(len(result.Skipped), 20)]
	}
	if report := clientSvc.NodeApplyResponse(); report != nil {
		result.ClientNodeApplyResponse = *report
	}
	if err != nil {
		jsonMsgObj(c, I18nWeb(c, "somethingWentWrong"), result, err)
		return
	}
	jsonObj(c, result, nil)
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
	clientSvc := a.clientService.TrackNodeApplies()
	if !isMasterPush(c) {
		clientSvc.WriteOrigin = service.ClientWriteOriginLocalOperator
	}
	result, needRestart, err := clientSvc.BulkSetEnable(&a.inboundService, req.Emails, enable)
	if err != nil {
		jsonMsg(c, I18nWeb(c, "somethingWentWrong"), err)
		return
	}
	if report := clientSvc.NodeApplyResponse(); report != nil {
		result.ClientNodeApplyResponse = *report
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
	clientSvc := a.clientService.TrackNodeApplies()
	if !isMasterPush(c) {
		clientSvc.WriteOrigin = service.ClientWriteOriginLocalOperator
	}
	result, needRestart, err := clientSvc.BulkCreate(&a.inboundService, payloads)
	if err != nil {
		jsonMsg(c, I18nWeb(c, "somethingWentWrong"), err)
		return
	}
	if report := clientSvc.NodeApplyResponse(); report != nil {
		result.ClientNodeApplyResponse = *report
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
	deleted, err := a.clientService.DeleteOrphansContext(c.Request.Context())
	if err != nil {
		jsonMsg(c, I18nWeb(c, "somethingWentWrong"), err)
		return
	}
	jsonObj(c, gin.H{"deleted": deleted}, nil)
	if deleted != 0 {
		notifyClientsChanged()
	}
}

func (a *ClientController) unattachedAudit(c *gin.Context) {
	var params service.UnattachedClientAuditParams
	if err := c.ShouldBindQuery(&params); err != nil {
		jsonMsg(c, I18nWeb(c, "pages.inbounds.toasts.obtain"), err)
		return
	}
	if _, explicit := c.GetQuery("includeSummary"); !explicit {
		params.IncludeSummary = params.AfterID == 0
	}
	report, err := a.clientService.AuditUnattachedClients(c.Request.Context(), params)
	if err != nil {
		jsonMsg(c, I18nWeb(c, "pages.inbounds.toasts.obtain"), err)
		return
	}
	c.Header("Cache-Control", "no-store")
	jsonObj(c, report, nil)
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
	data = filterClientIpsForRequest(c, data)
	writeNodeObj(c, data, err, func() *nodepb.Envelope {
		return &nodepb.Envelope{
			Obj: &nodepb.Envelope_ClientIpsByGuid{
				ClientIpsByGuid: runtime.ClientIPsByGuidToProto(data),
			},
		}
	})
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
	data := filterOnlineEmailsForRequest(c, a.inboundService.GetOnlineClients())
	writeNodeObj(c, data, nil, func() *nodepb.Envelope {
		return &nodepb.Envelope{
			Obj: &nodepb.Envelope_StringList{
				StringList: runtime.StringListToProto(data),
			},
		}
	})
}

func (a *ClientController) onlinesByGuid(c *gin.Context) {
	// Panel-wide: filter to the reseller's own inbounds instead of guarding an
	// email that this route does not even carry.
	data := filterOnlineGuidsForRequest(c, a.inboundService.GetOnlineClientsByGuid())
	writeNodeObj(c, data, nil, func() *nodepb.Envelope {
		return &nodepb.Envelope{
			Obj: &nodepb.Envelope_StringListMap{
				StringListMap: runtime.StringListMapToProto(data),
			},
		}
	})
}

func (a *ClientController) activeInbounds(c *gin.Context) {
	// Panel-wide: a reseller only learns which of its own inbounds are busy.
	data := filterActiveInboundsForRequest(c, a.inboundService.GetActiveInboundsByGuid())
	writeNodeObj(c, data, nil, func() *nodepb.Envelope {
		return &nodepb.Envelope{
			Obj: &nodepb.Envelope_StringListMap{
				StringListMap: runtime.StringListMapToProto(data),
			},
		}
	})
}

func (a *ClientController) lastOnline(c *gin.Context) {
	data, err := a.inboundService.GetClientsLastOnline()
	data = filterLastOnlineForRequest(c, data)
	writeNodeObj(c, data, err, func() *nodepb.Envelope {
		return &nodepb.Envelope{
			Obj: &nodepb.Envelope_LastOnlineMap{
				LastOnlineMap: runtime.LastOnlineMapToProto(data),
			},
		}
	})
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
	if isProtobufRequest(c) {
		var pbReq nodepb.ClientDetachRequest
		if err := readProtoBody(c, maxSmallProtoBodyBytes, &pbReq, func(raw []byte) error {
			return nodepb.ValidatePackedInt64Count(raw, 1, 65536)
		}); err != nil {
			jsonMsg(c, I18nWeb(c, "somethingWentWrong"), err)
			return
		}
		body.InboundIds = runtime.Int64sToInts(pbReq.InboundIds)
	} else if err := c.ShouldBindJSON(&body); err != nil {
		jsonMsg(c, I18nWeb(c, "somethingWentWrong"), err)
		return
	}
	if !requireClientScope(c, email) {
		return
	}
	if !requireInboundsScope(c, body.InboundIds) {
		return
	}
	clientSvc := a.clientService.TrackNodeApplies()
	needRestart, err := clientSvc.DetachByEmailMany(&a.inboundService, email, body.InboundIds)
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
	resp := clientSvc.NodeApplyResponse()
	if err != nil {
		writeNodeMsgObj(c, I18nWeb(c, "somethingWentWrong"), resp, err, func() *nodepb.Envelope {
			return clientNodeApplyEnvelope(resp)
		})
		return
	}
	writeNodeMsgObj(c, I18nWeb(c, "pages.inbounds.toasts.inboundClientDeleteSuccess"), resp, nil, func() *nodepb.Envelope {
		return clientNodeApplyEnvelope(resp)
	})
}

type bulkResetRequest struct {
	Emails []string `json:"emails"`
}

func (a *ClientController) bulkResetTraffic(c *gin.Context) {
	var req bulkResetRequest
	if isProtobufRequest(c) {
		var pbReq nodepb.BulkResetTrafficRequest
		if err := readProtoBody(c, wirecodec.MaxDecodedConfigBytes, &pbReq, func(raw []byte) error {
			return nodepb.ValidateRepeatedCount(raw, 1, 1<<20)
		}); err != nil {
			jsonMsg(c, I18nWeb(c, "somethingWentWrong"), err)
			return
		}
		req.Emails = pbReq.Emails
	} else if err := c.ShouldBindJSON(&req); err != nil {
		jsonMsg(c, I18nWeb(c, "somethingWentWrong"), err)
		return
	}
	if !requireClientsScope(c, req.Emails) {
		return
	}
	affected, needRestart, err := a.clientService.BulkResetTrafficWithRestart(&a.inboundService, req.Emails)
	if err != nil {
		jsonMsg(c, I18nWeb(c, "somethingWentWrong"), err)
		return
	}
	writeNodeObj(c, gin.H{"affected": affected}, nil, func() *nodepb.Envelope {
		return &nodepb.Envelope{
			Obj: &nodepb.Envelope_BulkResetTraffic{
				BulkResetTraffic: &nodepb.BulkResetTrafficResult{Affected: int64(affected)},
			},
		}
	})
	if needRestart {
		a.xrayService.SetToNeedRestart()
	}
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
