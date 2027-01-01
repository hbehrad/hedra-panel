package service

import (
	"errors"
	"fmt"
	"math"
	"time"

	"github.com/mhsanaei/3x-ui/v3/internal/database/model"
	"github.com/mhsanaei/3x-ui/v3/internal/xray"
	"gorm.io/gorm"
)

type ShopRenewalCalculation struct {
	NewExpiryTime int64
	NewTotalBytes int64
	FreshWindow   bool
	Reenable      bool
}

func addShopInt64(left, right int64) (int64, error) {
	if right > 0 && left > math.MaxInt64-right {
		return 0, errors.New("renewal exceeds the supported numeric range")
	}
	if right < 0 && left < math.MinInt64-right {
		return 0, errors.New("renewal exceeds the supported numeric range")
	}
	return left + right, nil
}

// CalculateShopRenewal is the single source of ready-plan renewal semantics.
// A live limited quota is increased without touching usage. An expired or
// depleted service gets a fresh quota window; only that lifecycle depletion may
// lift a disabled flag.
func CalculateShopRenewal(nowMs, oldExpiry, oldTotal, up, down, addBytes int64, durationDays int, enabled bool) (*ShopRenewalCalculation, error) {
	if oldExpiry <= 0 {
		return nil, fmt.Errorf("%w: unlimited or first-use (negative) expiry is unsupported; ask an administrator to set a fixed expiry first", ErrShopInvalidRenewal)
	}
	if oldTotal <= 0 {
		return nil, fmt.Errorf("%w: unlimited or invalid traffic quota; ask an administrator to set a limited quota first", ErrShopInvalidRenewal)
	}
	if addBytes <= 0 || durationDays < 0 || int64(durationDays) > math.MaxInt64/86400000 {
		return nil, fmt.Errorf("%w: invalid plan traffic or duration", ErrShopInvalidRenewal)
	}
	base := nowMs
	if oldExpiry > base {
		base = oldExpiry
	}
	newExpiry, err := addShopInt64(base, int64(durationDays)*86400000)
	if err != nil {
		return nil, err
	}
	used, err := addShopInt64(up, down)
	if err != nil {
		// Overflowed usage is necessarily over any positive, representable quota.
		used = math.MaxInt64
	}
	// A zero-day order is a custom volume purchase. Every purchase starts a
	// fresh 30-day validity window, including expired/depleted services. Active
	// limited clients keep usage; expired/depleted clients start a fresh quota.
	if durationDays == 0 {
		newExpiry, err := addShopInt64(nowMs, 30*86400000)
		if err != nil {
			return nil, err
		}
		fresh := oldExpiry <= nowMs || used >= oldTotal
		newTotal := addBytes
		if !fresh {
			newTotal, err = addShopInt64(oldTotal, addBytes)
			if err != nil {
				return nil, err
			}
		}
		return &ShopRenewalCalculation{
			NewExpiryTime: newExpiry,
			NewTotalBytes: newTotal,
			FreshWindow:   fresh,
			Reenable:      !enabled && fresh,
		}, nil
	}
	fresh := oldExpiry <= nowMs || used >= oldTotal
	newTotal := addBytes
	if !fresh {
		newTotal, err = addShopInt64(oldTotal, addBytes)
		if err != nil {
			return nil, err
		}
	}
	return &ShopRenewalCalculation{
		NewExpiryTime: newExpiry,
		NewTotalBytes: newTotal,
		FreshWindow:   fresh,
		Reenable:      !enabled && fresh,
	}, nil
}

func (s *ShopService) renewalCalculation(record *model.ClientRecord, nowMs int64, addBytes int64, durationDays int) (*ShopRenewalCalculation, error) {
	if record == nil {
		return nil, fmt.Errorf("%w: client not found", ErrShopInvalidRenewal)
	}
	oldExpiry, oldTotal := record.ExpiryTime, record.TotalGB
	up, down := int64(0), int64(0)
	enabled := record.Enable
	var traffic xray.ClientTraffic
	err := s.db().Where("email = ?", record.Email).First(&traffic).Error
	if err == nil {
		oldExpiry, oldTotal = traffic.ExpiryTime, traffic.Total
		up, down, enabled = traffic.Up, traffic.Down, traffic.Enable
	} else if !errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, err
	}
	return CalculateShopRenewal(nowMs, oldExpiry, oldTotal, up, down, addBytes, durationDays, enabled)
}

func (s *ShopService) fulfillClientOrder(order *model.ShopOrder) (bool, error) {
	if order == nil {
		return false, errors.New("nil shop order")
	}
	switch order.Type {
	case model.ShopOrderTypePurchase, model.ShopOrderTypeTrial:
		return s.fulfillShopPurchase(order)
	case model.ShopOrderTypeRenew:
		return s.fulfillShopRenewal(order)
	case model.ShopOrderTypeTopup:
		return s.fulfillShopWalletTopup(order)
	default:
		return false, errors.New("unknown shop order type")
	}
}

func (s *ShopService) fulfillShopPurchase(order *model.ShopOrder) (bool, error) {
	if order.BuyerTelegramID <= 0 || order.TrafficBytes <= 0 || order.DurationDays <= 0 ||
		int64(order.DurationDays) > math.MaxInt64/86400000 || order.GroupId <= 0 {
		return false, errors.New("invalid purchase snapshot")
	}
	inbounds := &InboundService{}
	inboundIDs, err := inbounds.GroupInboundIDs(order.GroupId)
	if err != nil {
		return false, err
	}
	if len(inboundIDs) == 0 {
		return false, errors.New("the plan's inbound group has no inbounds")
	}
	expiry, err := addShopInt64(time.Now().UnixMilli(), int64(order.DurationDays)*86400000)
	if err != nil {
		return false, err
	}
	// Deterministic per-order naming makes the fulfillment snapshot auditable
	// and prevents accidental sharing with a pre-existing client identity.
	email := fmt.Sprintf("shop-%d-%d", order.BuyerTelegramID, order.Id)
	order.ClientEmail = email
	client := model.Client{
		Email: email, Enable: true, TotalGB: order.TrafficBytes,
		ExpiryTime: expiry, TgID: order.BuyerTelegramID,
		Group: order.ClientGroup, Comment: fmt.Sprintf("Telegram shop order #%d (%s)", order.Id, order.PlanName),
		LimitIP: order.LimitIP,
	}
	if model.NormalizeShopPlatform(order.Platform) == model.ShopPlatformBale {
		client.TgID = 0
		client.BaleID = order.BuyerTelegramID
		client.Comment = fmt.Sprintf("Bale shop order #%d (%s)", order.Id, order.PlanName)
	}
	clients := &ClientService{}
	needRestart, err := clients.Create(inbounds, &ClientCreatePayload{
		Client: client, InboundIds: inboundIDs, GroupId: order.GroupId, LimitHwid: order.LimitHwid,
	})
	if err != nil {
		return needRestart, err
	}
	record, err := clients.GetRecordByEmail(nil, email)
	if err != nil {
		return needRestart, err
	}
	order.ClientId = record.Id
	return needRestart, nil
}

func (s *ShopService) fulfillShopRenewal(order *model.ShopOrder) (bool, error) {
	clients := &ClientService{}
	record, err := clients.GetRecordByID(order.ClientId)
	if err != nil {
		return false, err
	}
	// The callback's client id is never sufficient authority: ownership is
	// checked again at fulfillment time, after review and possible delays.
	ownerID := record.TgID
	if model.NormalizeShopPlatform(order.Platform) == model.ShopPlatformBale {
		ownerID = record.BaleID
	}
	if ownerID != order.BuyerTelegramID || record.Email != order.ClientEmail {
		return false, ErrShopNotOwner
	}
	calculation, err := s.renewalCalculation(record, time.Now().UnixMilli(), order.TrafficBytes, order.DurationDays)
	if err != nil {
		return false, err
	}
	inbounds := &InboundService{}
	inboundIDs, err := clients.GetInboundIdsForRecord(record.Id)
	if err != nil {
		return false, err
	}
	updated := record.ToClient()
	updated.TotalGB = calculation.NewTotalBytes
	updated.ExpiryTime = calculation.NewExpiryTime
	updated.Enable = record.Enable || calculation.Reenable
	needRestart, err := clients.Update(inbounds, record.Id, *updated, record.LimitHwid)
	if err != nil {
		return needRestart, err
	}
	if calculation.FreshWindow {
		if len(inboundIDs) == 0 {
			if err := inbounds.ResetClientTrafficByEmail(record.Email); err != nil {
				return needRestart, err
			}
		} else {
			// Use the existing reset path so usage archives, cross-node counters,
			// runtime propagation and lifecycle re-enable behavior stay aligned.
			for _, inboundID := range inboundIDs {
				restart, err := inbounds.ResetClientTraffic(inboundID, record.Email)
				needRestart = needRestart || restart
				if err != nil {
					return needRestart, err
				}
			}
		}
	}
	order.ClientEmail = record.Email
	return needRestart, nil
}

// ShopOwnedClients is the bot's renewal allowlist; it deliberately uses the
// same Telegram ownership source as the existing customer home and link checks.
func (s *ShopService) ShopOwnedClients(telegramID int64) ([]*model.ClientRecord, error) {
	if telegramID <= 0 {
		return nil, ErrShopNotOwner
	}
	clients := &ClientService{}
	if s.isBale() {
		return clients.GetRecordsByBaleID(telegramID)
	}
	return clients.GetRecordsByTgID(telegramID)
}
