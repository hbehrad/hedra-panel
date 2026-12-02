package service

import (
	"encoding/json"
	"errors"
	"sort"
	"strings"
	"time"

	"github.com/mhsanaei/3x-ui/v3/internal/database"
	"github.com/mhsanaei/3x-ui/v3/internal/database/model"
	"github.com/mhsanaei/3x-ui/v3/internal/util/crypto"

	"gorm.io/gorm"
)

// ResellerService manages restricted administrators ("resellers") and binds
// them to inbound groups. Resellers only see the clients attached to the
// inbounds of their assigned groups.
type ResellerService struct{}

func (s *ResellerService) db() *gorm.DB { return database.GetDB() }

// GetResellers returns every reseller with its assigned inbound-group ids.
func (s *ResellerService) GetResellers() ([]ResellerRecord, error) {
	var rows []model.Reseller
	if err := s.db().Order("id asc").Find(&rows).Error; err != nil {
		return nil, err
	}
	var links []model.ResellerGroup
	if err := s.db().Find(&links).Error; err != nil {
		return nil, err
	}
	byReseller := make(map[int][]int, len(links))
	for _, l := range links {
		byReseller[l.ResellerId] = append(byReseller[l.ResellerId], l.InboundGroupId)
	}
	out := make([]ResellerRecord, 0, len(rows))
	for i := range rows {
		r := ResellerRecord{
			Reseller:     rows[i],
			GroupIds:     byReseller[rows[i].Id],
			ClientGroups: ParseClientGroups(rows[i].ClientGroups),
		}
		if r.GroupIds == nil {
			r.GroupIds = []int{}
		}
		sort.Ints(r.GroupIds)
		out = append(out, r)
	}
	return out, nil
}

// GetReseller returns one reseller with its assigned groups.
func (s *ResellerService) GetReseller(id int) (*ResellerRecord, error) {
	var r model.Reseller
	if err := s.db().First(&r, id).Error; err != nil {
		return nil, err
	}
	var groupIds []int
	if err := s.db().Model(&model.ResellerGroup{}).
		Where("reseller_id = ?", id).Pluck("inbound_group_id", &groupIds).Error; err != nil {
		return nil, err
	}
	if groupIds == nil {
		groupIds = []int{}
	}
	sort.Ints(groupIds)
	return &ResellerRecord{
		Reseller:     r,
		GroupIds:     groupIds,
		ClientGroups: ParseClientGroups(r.ClientGroups),
	}, nil
}

func (s *ResellerService) validateShopTerms(telegramID int64, discountPercent, exceptID int) error {
	if telegramID < 0 {
		return errors.New("telegramId must be zero or a positive Telegram user ID")
	}
	if discountPercent < 0 || discountPercent > 100 {
		return errors.New("discountPercent must be between 0 and 100")
	}
	if telegramID == 0 {
		return nil
	}
	var count int64
	q := s.db().Model(&model.Reseller{}).Where("telegram_id = ?", telegramID)
	if exceptID > 0 {
		q = q.Where("id <> ?", exceptID)
	}
	if err := q.Count(&count).Error; err != nil {
		return err
	}
	if count > 0 {
		return errors.New("telegramId is already assigned to another reseller")
	}
	return nil
}

// FindResellerByUsername is used by the reseller login.
func (s *ResellerService) FindResellerByUsername(username string) (*model.Reseller, error) {
	var r model.Reseller
	err := s.db().Where("username = ?", username).First(&r).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, errors.New("invalid credentials")
	}
	return &r, err
}

// CheckPassword compares the presented password with the stored hash.
func (s *ResellerService) CheckPassword(r *model.Reseller, password string) bool {
	return crypto.CheckPasswordHash(r.Password, password)
}

// CreateReseller creates a reseller without a Telegram shop identity.
func (s *ResellerService) CreateReseller(username, password, note string, groupIds []int, clientGroups []string) (*ResellerRecord, error) {
	return s.CreateResellerWithShop(username, password, note, groupIds, clientGroups, 0, 0)
}

// CreateResellerWithShop creates a reseller and its direct Telegram shop terms.
func (s *ResellerService) CreateResellerWithShop(username, password, note string, groupIds []int, clientGroups []string, telegramID int64, discountPercent int) (*ResellerRecord, error) {
	if err := s.validateShopTerms(telegramID, discountPercent, 0); err != nil {
		return nil, err
	}
	username = strings.TrimSpace(username)
	if username == "" {
		return nil, errors.New("username is required")
	}
	if len(password) < 6 {
		return nil, errors.New("password must be at least 6 characters")
	}
	hash, err := crypto.HashPasswordAsBcrypt(password)
	if err != nil {
		return nil, err
	}
	r := &model.Reseller{
		Username:        username,
		Password:        hash,
		Note:            note,
		Enable:          true,
		ClientGroups:    EncodeClientGroups(clientGroups),
		TelegramID:      telegramID,
		DiscountPercent: discountPercent,
	}
	err = s.db().Transaction(func(tx *gorm.DB) error {
		if err := tx.Create(r).Error; err != nil {
			return err
		}
		return s.syncGroups(tx, r.Id, groupIds)
	})
	if err != nil {
		return nil, err
	}
	return s.GetReseller(r.Id)
}

// UpdateReseller updates credentials/groups/enable of a reseller while leaving
// its Telegram shop terms unchanged. An empty password keeps the current hash.
// clientGroups == nil means "leave unchanged".
func (s *ResellerService) UpdateReseller(id int, username, password, note string, enable *bool, groupIds []int, clientGroups []string) error {
	return s.updateReseller(id, username, password, note, enable, groupIds, clientGroups, nil, nil)
}

// UpdateResellerWithShop also replaces the reseller's direct Telegram shop terms.
func (s *ResellerService) UpdateResellerWithShop(id int, username, password, note string, enable *bool, groupIds []int, clientGroups []string, telegramID int64, discountPercent int) error {
	return s.updateReseller(id, username, password, note, enable, groupIds, clientGroups, &telegramID, &discountPercent)
}

func (s *ResellerService) updateReseller(id int, username, password, note string, enable *bool, groupIds []int, clientGroups []string, telegramID *int64, discountPercent *int) error {
	if telegramID != nil || discountPercent != nil {
		if telegramID == nil || discountPercent == nil {
			return errors.New("telegramId and discountPercent must be supplied together")
		}
		if err := s.validateShopTerms(*telegramID, *discountPercent, id); err != nil {
			return err
		}
	}
	return s.db().Transaction(func(tx *gorm.DB) error {
		updates := map[string]any{"username": strings.TrimSpace(username), "note": note}
		if telegramID != nil {
			updates["telegram_id"] = *telegramID
			updates["discount_percent"] = *discountPercent
		}
		if enable != nil {
			updates["enable"] = *enable
		}
		if strings.TrimSpace(password) != "" {
			if len(password) < 6 {
				return errors.New("password must be at least 6 characters")
			}
			hash, err := crypto.HashPasswordAsBcrypt(password)
			if err != nil {
				return err
			}
			updates["password"] = hash
		}
		if clientGroups != nil {
			updates["client_groups"] = EncodeClientGroups(clientGroups)
		}
		if err := tx.Model(&model.Reseller{}).Where("id = ?", id).Updates(updates).Error; err != nil {
			return err
		}
		if groupIds != nil {
			if err := s.syncGroups(tx, id, groupIds); err != nil {
				return err
			}
		}
		return nil
	})
}

// DeleteReseller removes a reseller and its group bindings.
func (s *ResellerService) DeleteReseller(id int) error {
	return s.db().Transaction(func(tx *gorm.DB) error {
		if err := tx.Where("reseller_id = ?", id).Delete(&model.ResellerGroup{}).Error; err != nil {
			return err
		}
		return tx.Delete(&model.Reseller{}, id).Error
	})
}

// AllowedGroupIds returns the inbound-group ids a reseller may manage.
func (s *ResellerService) AllowedGroupIds(resellerId int) ([]int, error) {
	var ids []int
	if err := s.db().Raw(
		`SELECT inbound_group_id FROM reseller_groups WHERE reseller_id = ? ORDER BY inbound_group_id`,
		resellerId,
	).Pluck("inbound_group_id", &ids).Error; err != nil {
		return nil, err
	}
	if ids == nil {
		ids = []int{}
	}
	return ids, nil
}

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

// Scope resolves the reseller's whole permission set in one go: the inbound
// groups the super-admin assigned to it and the inbounds those groups own.
//
// Both queries are separate on purpose — the group list is the primary unit
// of permission and the inbound list is derived from it. A reseller with no
// groups gets an empty scope and can do nothing.
func (s *ResellerService) Scope(resellerId int) (*ResellerScope, error) {
	groups, err := s.AllowedGroupIds(resellerId)
	if err != nil {
		return nil, err
	}
	inbounds, err := s.AllowedInboundIds(resellerId)
	if err != nil {
		return nil, err
	}
	var r model.Reseller
	clientGroups := []string{}
	if err := s.db().First(&r, resellerId).Error; err == nil {
		clientGroups = ParseClientGroups(r.ClientGroups)
	}
	return &ResellerScope{
		ResellerID:   resellerId,
		GroupIDs:     groups,
		InboundIDs:   inbounds,
		ClientGroups: clientGroups,
	}, nil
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

// AllowedClientEmails returns the emails of every client the reseller may see.
// When the reseller has client-name groups assigned, ONLY clients tagged with
// those groups are visible (inbound scope is ignored). Otherwise the reseller
// sees clients on its inbound groups' inbounds.
func (s *ResellerService) AllowedClientEmails(resellerId int) ([]string, error) {
	var emails []string
	var err error
	// Check if reseller has client groups assigned
	var cgRaw string
	s.db().Raw("SELECT COALESCE(client_groups,'') FROM resellers WHERE id = ?", resellerId).Scan(&cgRaw)
	clientGroups := ParseClientGroups(cgRaw)

	if len(clientGroups) > 0 {
		// Group-based scope only: clients tagged with one of the reseller's groups
		placeholders := make([]string, len(clientGroups))
		args := make([]any, len(clientGroups))
		for i, g := range clientGroups {
			placeholders[i] = "?"
			args[i] = g
		}
		err = s.db().Raw(
			`SELECT DISTINCT cl.email FROM clients cl
			  WHERE cl.group_name <> '' AND cl.group_name IN (`+joinStrings(placeholders, ",")+`)`,
			args...,
		).Pluck("email", &emails).Error
	} else {
		// Inbound-based scope: clients on the reseller's inbounds
		err = s.db().Raw(
			`SELECT DISTINCT cl.email
			   FROM client_inbounds ci
			   JOIN clients cl ON cl.id = ci.client_id
			  WHERE ci.inbound_id IN (
			      SELECT DISTINCT igi.inbound_id
			        FROM inbound_group_inbounds igi
			        JOIN reseller_groups rg ON rg.inbound_group_id = igi.inbound_group_id
			       WHERE rg.reseller_id = ?)`,
			resellerId,
		).Pluck("email", &emails).Error
	}
	if err != nil {
		return nil, err
	}
	if emails == nil {
		emails = []string{}
	}
	return emails, nil
}

func joinStrings(parts []string, sep string) string {
	out := ""
	for i, p := range parts {
		if i > 0 {
			out += sep
		}
		out += p
	}
	return out
}

// ClientInScope reports whether the given client email belongs to the reseller.
// When the reseller has client-name groups assigned, ONLY clients tagged with
// those groups are in scope. Otherwise clients on the reseller's inbounds are.
func (s *ResellerService) ClientInScope(resellerId int, email string) (bool, error) {
	if email == "" {
		return false, nil
	}
	var cgRaw string
	s.db().Raw("SELECT COALESCE(client_groups,'') FROM resellers WHERE id = ?", resellerId).Scan(&cgRaw)
	clientGroups := ParseClientGroups(cgRaw)

	var count int64
	var err error
	if len(clientGroups) > 0 {
		placeholders := make([]string, len(clientGroups))
		args := make([]any, 0, len(clientGroups)+1)
		args = append(args, email)
		for i, g := range clientGroups {
			placeholders[i] = "?"
			args = append(args, g)
		}
		err = s.db().Raw(
			`SELECT COUNT(*) FROM clients cl
			  WHERE cl.email = ? AND cl.group_name <> '' AND cl.group_name IN (`+joinStrings(placeholders, ",")+`)`,
			args...,
		).Scan(&count).Error
	} else {
		err = s.db().Raw(
			`SELECT COUNT(DISTINCT cl.id)
			   FROM clients cl
			   JOIN client_inbounds ci ON ci.client_id = cl.id
			  WHERE cl.email = ?
			    AND ci.inbound_id IN (
			          SELECT DISTINCT igi.inbound_id
			            FROM inbound_group_inbounds igi
			            JOIN reseller_groups rg ON rg.inbound_group_id = igi.inbound_group_id
			           WHERE rg.reseller_id = ?)`,
			email, resellerId,
		).Scan(&count).Error
	}
	if err != nil {
		return false, err
	}
	return count > 0, nil
}

// AllowedInboundIds returns the inbound ids reachable through a reseller's
// groups, computed with a single JOIN. A nil slice (never an error) is
// returned when the reseller has no groups.
func (s *ResellerService) AllowedInboundIds(resellerId int) ([]int, error) {
	var ids []int
	err := s.db().Raw(
		`SELECT DISTINCT igi.inbound_id
		   FROM inbound_group_inbounds igi
		   JOIN reseller_groups rg ON rg.inbound_group_id = igi.inbound_group_id
		  WHERE rg.reseller_id = ?`,
		resellerId,
	).Pluck("inbound_id", &ids).Error
	if err != nil {
		return nil, err
	}
	if ids == nil {
		ids = []int{}
	}
	return ids, nil
}

func (s *ResellerService) syncGroups(tx *gorm.DB, resellerId int, groupIds []int) error {
	if err := tx.Where("reseller_id = ?", resellerId).Delete(&model.ResellerGroup{}).Error; err != nil {
		return err
	}
	seen := make(map[int]struct{}, len(groupIds))
	for _, gid := range groupIds {
		if gid <= 0 {
			continue
		}
		if _, ok := seen[gid]; ok {
			continue
		}
		seen[gid] = struct{}{}
		if err := tx.Create(&model.ResellerGroup{ResellerId: resellerId, InboundGroupId: gid}).Error; err != nil {
			return err
		}
	}
	return nil
}

// ResellerRecord is the API representation of a reseller: the reseller row
// plus the inbound-group ids it owns and the client-name group tags it may use.
// The row is embedded by value so the JSON stays flat and the OpenAPI generator
// can inline its fields.
type ResellerRecord struct {
	model.Reseller
	GroupIds     []int    `json:"groupIds"`
	ClientGroups []string `json:"clientGroups"`
}

// ParseClientGroups decodes the JSON client_groups column into a string slice.
func ParseClientGroups(raw string) []string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return []string{}
	}
	var out []string
	if err := json.Unmarshal([]byte(raw), &out); err != nil {
		return []string{}
	}
	if out == nil {
		out = []string{}
	}
	return out
}

// EncodeClientGroups serialises a client-name group list for storage.
func EncodeClientGroups(groups []string) string {
	if len(groups) == 0 {
		return ""
	}
	b, err := json.Marshal(groups)
	if err != nil {
		return ""
	}
	return string(b)
}

// GroupTrafficReport is the per-inbound-group usage rollup the super-admin and
// resellers both read: raw counters, quota-weighted counters and client counts.
type GroupTrafficReport struct {
	GroupId         int    `json:"groupId"`
	Name            string `json:"name"`
	Description     string `json:"description"`
	InboundCount    int    `json:"inboundCount"`
	InboundIds      []int  `json:"inboundIds"`
	ClientCount     int    `json:"clientCount"`
	Up              int64  `json:"up"`
	Down            int64  `json:"down"`
	Total           int64  `json:"total"`
	DepletedCount   int    `json:"depletedCount"`
	ExpiredCount    int    `json:"expiredCount"`
	DisabledCount   int    `json:"disabledCount"`
	OnlineSupported bool   `json:"-"`
}

// ActivityService records panel mutations for auditing.
type ActivityService struct{}

func (s *ActivityService) db() *gorm.DB { return database.GetDB() }

// Log writes one activity row. actorId == 0 means the panel super-admin.
func (s *ActivityService) Log(actorType string, actorId int, actorName, action, targetType string, targetId int, targetName string, groupId *int, details, ip string) error {
	row := &model.AdminActivityLog{
		ActorType:  actorType,
		ActorId:    actorId,
		ActorName:  actorName,
		Action:     action,
		TargetType: targetType,
		TargetId:   targetId,
		TargetName: targetName,
		GroupId:    groupId,
		Details:    details,
		Ip:         ip,
		CreatedAt:  time.Now().UnixMilli(),
	}
	return s.db().Create(row).Error
}

type ActivityFilter struct {
	ActorType string
	ActorId   int
	Action    string
	GroupId   int
	Since     int64
	Until     int64
	Limit     int
}

func (s *ActivityService) List(f ActivityFilter) ([]*model.AdminActivityLog, int64, error) {
	q := s.db().Model(&model.AdminActivityLog{})
	if f.ActorType != "" {
		q = q.Where("actor_type = ?", f.ActorType)
	}
	if f.ActorId > 0 {
		q = q.Where("actor_id = ?", f.ActorId)
	}
	if f.Action != "" {
		q = q.Where("action LIKE ?", "%"+f.Action+"%")
	}
	if f.GroupId > 0 {
		q = q.Where("group_id = ?", f.GroupId)
	}
	if f.Since > 0 {
		q = q.Where("created_at >= ?", f.Since)
	}
	if f.Until > 0 {
		q = q.Where("created_at <= ?", f.Until)
	}
	var total int64
	if err := q.Count(&total).Error; err != nil {
		return nil, 0, err
	}
	limit := f.Limit
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	var rows []*model.AdminActivityLog
	if err := q.Order("created_at desc, id desc").Limit(limit).Find(&rows).Error; err != nil {
		return nil, 0, err
	}
	return rows, total, nil
}

// GroupTrafficService aggregates client usage per inbound group.
type GroupTrafficService struct{}

func (s *GroupTrafficService) db() *gorm.DB { return database.GetDB() }

// Build reports for specific group ids. An empty list reports all groups.
func (s *GroupTrafficService) Build(groupIds []int) ([]GroupTrafficReport, error) {
	db := s.db()

	var groups []model.InboundGroup
	q := db.Model(&model.InboundGroup{})
	if len(groupIds) > 0 {
		q = q.Where("id IN ?", groupIds)
	}
	if err := q.Order("name").Find(&groups).Error; err != nil {
		return nil, err
	}
	if len(groups) == 0 {
		return []GroupTrafficReport{}, nil
	}

	ids := make([]int, 0, len(groups))
	for i := range groups {
		ids = append(ids, groups[i].Id)
	}

	// group -> inbound ids
	type link struct {
		GroupId   int `gorm:"column:inbound_group_id"`
		InboundId int `gorm:"column:inbound_id"`
	}
	var links []link
	if err := db.Model(&model.InboundGroupInbound{}).
		Where("inbound_group_id IN ?", ids).Find(&links).Error; err != nil {
		return nil, err
	}
	inboundIds := make(map[int][]int, len(links))
	for _, l := range links {
		inboundIds[l.GroupId] = append(inboundIds[l.GroupId], l.InboundId)
	}

	// Per-group inbound aggregates (raw counters, quota-weighted counters).
	type aggRow struct {
		GroupId  int   `gorm:"column:group_id"`
		Clients  int   `gorm:"column:clients"`
		Up       int64 `gorm:"column:up"`
		Down     int64 `gorm:"column:down"`
		Depleted int   `gorm:"column:depleted"`
		Expired  int   `gorm:"column:expired"`
		Disabled int   `gorm:"column:disabled"`
	}
	// Group ids per client come from the client_inbounds join; a client is
	// counted once per group it is attached to.
	aggSQL := `
		SELECT igi.inbound_group_id AS group_id,
		       COUNT(DISTINCT ct.email) AS clients,
		       COALESCE(SUM(ct.up), 0) AS up,
		       COALESCE(SUM(ct.down), 0) AS down,
		       COALESCE(SUM(CASE WHEN ct.total > 0 AND ct.up + ct.down >= ct.total THEN 1 ELSE 0 END), 0) AS depleted,
		       COALESCE(SUM(CASE WHEN ct.expiry_time > 0 AND ct.expiry_time <= ? THEN 1 ELSE 0 END), 0) AS expired,
		       COALESCE(SUM(CASE WHEN NOT ct.enable THEN 1 ELSE 0 END), 0) AS disabled
		  FROM inbound_group_inbounds igi
		  JOIN client_inbounds ci ON ci.inbound_id = igi.inbound_id
		  JOIN clients cl ON cl.id = ci.client_id
		  JOIN client_traffics ct ON ct.email = cl.email
		 WHERE igi.inbound_group_id IN ?
		 GROUP BY igi.inbound_group_id`
	var aggs []aggRow
	if err := db.Raw(aggSQL, time.Now().UnixMilli(), ids).Scan(&aggs).Error; err != nil {
		return nil, err
	}
	aggByID := make(map[int]aggRow, len(aggs))
	for _, a := range aggs {
		aggByID[a.GroupId] = a
	}

	out := make([]GroupTrafficReport, 0, len(groups))
	for i := range groups {
		g := groups[i]
		rep := GroupTrafficReport{
			GroupId:      g.Id,
			Name:         g.Name,
			Description:  g.Description,
			InboundCount: len(inboundIds[g.Id]),
			InboundIds:   inboundIds[g.Id],
		}
		if rep.InboundIds == nil {
			rep.InboundIds = []int{}
		}
		if a, ok := aggByID[g.Id]; ok {
			rep.ClientCount = a.Clients
			rep.Up = a.Up
			rep.Down = a.Down
			rep.Total = a.Up + a.Down
			rep.DepletedCount = a.Depleted
			rep.ExpiredCount = a.Expired
			rep.DisabledCount = a.Disabled
		}
		out = append(out, rep)
	}
	return out, nil
}

// TrafficTotal returns the grand total across all groups.
func (r GroupTrafficReport) BillableTotal() int64 {
	// Quota billing already stores the scaled up/down on client_traffics, so
	// the report's totals are the billed ones by construction.
	return r.Total
}
