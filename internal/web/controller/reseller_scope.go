package controller

import (
	"errors"

	"github.com/gin-gonic/gin"

	"github.com/mhsanaei/3x-ui/v3/internal/database/model"
	"github.com/mhsanaei/3x-ui/v3/internal/web/middleware"
	"github.com/mhsanaei/3x-ui/v3/internal/web/service"
)

// ========== Reseller scope guards ==========
//
// Every reseller-reachable endpoint routes its authorization through these
// helpers so the rule stays in one place:
//
//   - the inbound group is the unit of permission;
//   - a reseller may only touch inbounds of the groups it owns;
//   - a client belongs to a reseller as soon as it is attached to one of
//     those inbounds.
//
// Admin requests pass every guard (the scope is nil).

// errResellerScope is the message returned when a reseller reaches outside
// its groups.
var errResellerScope = errors.New("reseller is not allowed to manage this resource")

// errInboundGroupMismatch is returned when the inbounds sent with a group
// reference include IDs that don't belong to that group.
var errInboundGroupMismatch = errors.New("inbound belongs to a different group")

// requireAdmin aborts the request when the caller is a reseller.
func requireAdmin(c *gin.Context) bool {
	if middleware.IsAdmin(c) {
		return true
	}
	middleware.AbortForbidden(c, "this action is restricted to the panel administrator")
	return false
}

// requireGroupScope aborts the request when the inbound group named by the
// :id route parameter is not owned by the reseller.
func requireGroupScope(c *gin.Context, groupId int) bool {
	if middleware.IsAdmin(c) {
		return true
	}
	scope := middleware.Scope(c)
	if scope != nil && scope.HasGroup(groupId) {
		return true
	}
	middleware.AbortForbidden(c, errResellerScope.Error())
	return false
}

// requireInboundGroupMembership verifies that every inbound in the provided
// list actually belongs to the specified group. Admin requests skip the check.
// An empty group id (0) skips the check as well.
func requireInboundGroupMembership(c *gin.Context, groupID int, inboundIds []int) bool {
	if middleware.IsAdmin(c) {
		return true
	}
	if groupID <= 0 {
		return true
	}
	svc := service.InboundService{}
	groupInboundIDs, err := svc.GroupInboundIDs(groupID)
	if err != nil {
		middleware.AbortBadRequest(c, err)
		return false
	}
	allowed := make(map[int]struct{}, len(groupInboundIDs))
	for _, id := range groupInboundIDs {
		allowed[id] = struct{}{}
	}
	for _, id := range inboundIds {
		if _, ok := allowed[id]; !ok {
			middleware.AbortBadRequest(c, errInboundGroupMismatch)
			return false
		}
	}
	return true
}

// requireInboundsScope aborts the request when any of the inbounds is outside
// the reseller's scope. An empty list is rejected for resellers: it would
// otherwise be a way to sidestep the check entirely.
func requireInboundsScope(c *gin.Context, inboundIds []int) bool {
	if middleware.IsAdmin(c) {
		return true
	}
	if len(inboundIds) == 0 {
		return true
	}
	scope := middleware.Scope(c)
	if scope != nil && scope.HasAllInbounds(inboundIds) {
		return true
	}
	middleware.AbortForbidden(c, errResellerScope.Error())
	return false
}

// requireClientScope aborts the request when the client is not owned by the
// reseller (i.e. it is not attached to one of the reseller's inbounds).
func requireClientScope(c *gin.Context, email string) bool {
	if middleware.IsAdmin(c) {
		return true
	}
	scope := middleware.Scope(c)
	if scope == nil {
		middleware.AbortForbidden(c, errResellerScope.Error())
		return false
	}
	svc := service.ResellerService{}
	inScope, err := svc.ClientInScope(scope.ResellerID, email)
	if err != nil || !inScope {
		middleware.AbortForbidden(c, errResellerScope.Error())
		return false
	}
	return true
}

// requireClientsScope aborts the request when any of the clients is not owned
// by the reseller.
func requireClientsScope(c *gin.Context, emails []string) bool {
	if middleware.IsAdmin(c) {
		return true
	}
	scope := middleware.Scope(c)
	if scope == nil || len(emails) == 0 {
		middleware.AbortForbidden(c, errResellerScope.Error())
		return false
	}
	svc := service.ResellerService{}
	for _, email := range emails {
		inScope, err := svc.ClientInScope(scope.ResellerID, email)
		if err != nil || !inScope {
			middleware.AbortForbidden(c, errResellerScope.Error())
			return false
		}
	}
	return true
}

// filterGroupsForRequest narrows an inbound-group list to the groups the
// reseller owns. Admin requests return the input untouched.
func filterGroupsForRequest(c *gin.Context, groups []*model.InboundGroup) []*model.InboundGroup {
	if middleware.IsAdmin(c) {
		return groups
	}
	scope := middleware.Scope(c)
	if scope == nil {
		return nil
	}
	allowed := scope.GroupSet()
	out := make([]*model.InboundGroup, 0, len(groups))
	for _, g := range groups {
		if _, ok := allowed[g.Id]; ok {
			out = append(out, g)
		}
	}
	return out
}

// filterGroupClientsForRequest narrows a client list to the clients owned by
// the reseller. Admin requests return the input untouched.
func filterGroupClientsForRequest(c *gin.Context, clients []*model.ClientRecord) []*model.ClientRecord {
	if middleware.IsAdmin(c) {
		return clients
	}
	scope := middleware.Scope(c)
	if scope == nil {
		return nil
	}
	svc := service.ResellerService{}
	emails, err := svc.AllowedClientEmails(scope.ResellerID)
	if err != nil {
		return nil
	}
	allowed := make(map[string]struct{}, len(emails))
	for _, e := range emails {
		allowed[e] = struct{}{}
	}
	out := make([]*model.ClientRecord, 0, len(clients))
	for _, cl := range clients {
		if cl == nil {
			continue
		}
		if _, ok := allowed[cl.Email]; ok {
			out = append(out, cl)
		}
	}
	return out
}

// resellerInboundIds returns the inbound ids the reseller may use, or nil for
// an admin request (meaning "no restriction").
func resellerInboundIds(c *gin.Context) []int {
	if middleware.IsAdmin(c) {
		return nil
	}
	scope := middleware.Scope(c)
	if scope == nil {
		return []int{}
	}
	return scope.InboundIDs
}

// resellerClientGroupNames returns the client-name group tags the reseller may
// see/assign, or nil for an admin request (meaning "no restriction").
func resellerClientGroupNames(c *gin.Context) []string {
	if middleware.IsAdmin(c) {
		return nil
	}
	scope := middleware.Scope(c)
	if scope == nil {
		return []string{}
	}
	return scope.ClientGroups
}

// requireClientGroupNameScope aborts the request when the client-name group tag
// (string) is not one of the reseller's assigned client groups. Admin passes.
func requireClientGroupNameScope(c *gin.Context, name string) bool {
	if middleware.IsAdmin(c) {
		return true
	}
	scope := middleware.Scope(c)
	if scope != nil && scope.HasClientGroup(name) {
		return true
	}
	middleware.AbortForbidden(c, errResellerScope.Error())
	return false
}

// ========== Identifier-keyed guards ==========
//
// Not every reseller-reachable endpoint is keyed by email. A couple carry a
// subscription id, and one carries a numeric client id; these helpers resolve
// the identifying value to an email and then apply the same scope rule, so a
// caller cannot reach a client by a different handle.

// requireClientIdScope resolves a client id to its email and applies the
// client-scope guard. The admin path is the common case, so it is checked
// first and does no work.
func requireClientIdScope(c *gin.Context, clientId int) bool {
	if middleware.IsAdmin(c) {
		return true
	}
	svc := service.ClientService{}
	rec, err := svc.GetRecordByID(clientId)
	if err != nil || rec == nil {
		middleware.AbortForbidden(c, errResellerScope.Error())
		return false
	}
	return requireClientScope(c, rec.Email)
}

// allowedSubIdForCaller reports whether the subscription id belongs to one of
// the caller's own clients. A sub id is enough to download a full
// configuration, so an unguarded lookup is an enumeration of every
// subscription on the panel.
func allowedSubIdForCaller(c *gin.Context, subId string) bool {
	if middleware.IsAdmin(c) {
		return true
	}
	if subId == "" {
		return false
	}
	svc := service.ClientService{}
	records, err := svc.GetRecordsBySubID(subId)
	if err != nil {
		return false
	}
	return requireClientsScope(c, recordEmails(records))
}

// ========== Panel-wide aggregate filters ==========
//
// The live-status and IP-attribution endpoints return every client on the
// panel. A reseller needs its own slice of those maps, so they are filtered
// rather than gated: gating would remove the feature the page actually uses.

// allowedEmailSet returns the emails the caller may see, or nil for the admin
// (meaning "no filtering").
func allowedEmailSet(c *gin.Context) map[string]struct{} {
	if middleware.IsAdmin(c) {
		return nil
	}
	scope := middleware.Scope(c)
	if scope == nil {
		return map[string]struct{}{}
	}
	svc := service.ResellerService{}
	emails, err := svc.AllowedClientEmails(scope.ResellerID)
	if err != nil {
		return map[string]struct{}{}
	}
	out := make(map[string]struct{}, len(emails))
	for _, e := range emails {
		out[e] = struct{}{}
	}
	return out
}

// allowedInboundTags returns the tags of the inbounds the caller may see, or
// nil for the admin. The live-status maps are keyed by inbound tag rather than
// by id, so the tag set is what a filter has to compare against.
func allowedInboundTags(c *gin.Context) map[string]struct{} {
	if middleware.IsAdmin(c) {
		return nil
	}
	scope := middleware.Scope(c)
	if scope == nil {
		return map[string]struct{}{}
	}
	svc := service.InboundService{}
	inbounds, err := svc.GetAllInbounds()
	if err != nil {
		return map[string]struct{}{}
	}
	out := make(map[string]struct{}, len(inbounds))
	for _, ib := range inbounds {
		if _, ok := scope.InboundSet()[ib.Id]; ok {
			out[ib.Tag] = struct{}{}
		}
	}
	return out
}

// filterOnlineEmailsForRequest keeps only the online clients the caller may
// see. Admin requests return the input untouched.
func filterOnlineEmailsForRequest(c *gin.Context, emails []string) []string {
	allowed := allowedEmailSet(c)
	if allowed == nil {
		return emails
	}
	out := make([]string, 0, len(emails))
	for _, email := range emails {
		if _, ok := allowed[email]; ok {
			out = append(out, email)
		}
	}
	return out
}

// filterOnlineGuidsForRequest keeps only the caller's online emails from a
// guid -> emails live-status map.
func filterOnlineGuidsForRequest(c *gin.Context, byGuid map[string][]string) map[string][]string {
	allowed := allowedEmailSet(c)
	if allowed == nil {
		return byGuid
	}
	out := make(map[string][]string, len(byGuid))
	for guid, emails := range byGuid {
		kept := make([]string, 0, len(emails))
		for _, email := range emails {
			if _, ok := allowed[email]; ok {
				kept = append(kept, email)
			}
		}
		out[guid] = kept
	}
	return out
}

// filterClientIpsForRequest keeps only the caller's clients from a
// guid -> email -> IPs attribution map.
func filterClientIpsForRequest(c *gin.Context, byGuid map[string]map[string][]model.ClientIpEntry) map[string]map[string][]model.ClientIpEntry {
	allowed := allowedEmailSet(c)
	if allowed == nil {
		return byGuid
	}
	out := make(map[string]map[string][]model.ClientIpEntry, len(byGuid))
	for guid, byEmail := range byGuid {
		kept := make(map[string][]model.ClientIpEntry, len(byEmail))
		for email, ips := range byEmail {
			if _, ok := allowed[email]; ok {
				kept[email] = ips
			}
		}
		out[guid] = kept
	}
	return out
}

// filterLastOnlineForRequest keeps only the caller's clients from an
// email -> timestamp last-seen map.
func filterLastOnlineForRequest(c *gin.Context, lastOnline map[string]int64) map[string]int64 {
	allowed := allowedEmailSet(c)
	if allowed == nil {
		return lastOnline
	}
	out := make(map[string]int64, len(lastOnline))
	for email, ts := range lastOnline {
		if _, ok := allowed[email]; ok {
			out[email] = ts
		}
	}
	return out
}

// filterActiveInboundsForRequest keeps only the caller's inbounds from a
// guid -> inbound-tags activity map.
func filterActiveInboundsForRequest(c *gin.Context, byGuid map[string][]string) map[string][]string {
	allowed := allowedInboundTags(c)
	if allowed == nil {
		return byGuid
	}
	out := make(map[string][]string, len(byGuid))
	for guid, tags := range byGuid {
		kept := make([]string, 0, len(tags))
		for _, tag := range tags {
			if _, ok := allowed[tag]; ok {
				kept = append(kept, tag)
			}
		}
		out[guid] = kept
	}
	return out
}
