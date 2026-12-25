package service

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/mhsanaei/3x-ui/v3/internal/database/model"
	"github.com/mhsanaei/3x-ui/v3/internal/logger"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// Bank SMS confirmation outcomes. They are also the receipt statuses the panel
// stores, so an admin can audit every forwarded message.
const (
	SMSOutcomeDelivered    = "delivered"
	SMSOutcomePendingAdmin = "pending_admin"
	SMSOutcomeAmbiguous    = "ambiguous"
	SMSOutcomeUnmatched    = "unmatched"
	SMSOutcomeDuplicate    = "duplicate"
	SMSOutcomeInvalid      = "invalid"
	SMSOutcomeFailed       = "failed"
)

var (
	ErrShopSMSDisabled = errors.New("bank SMS confirmation is disabled")
	ErrShopSMSInvalid  = errors.New("the message is not a supported bank deposit SMS")

	smsAmountPattern         = regexp.MustCompile(`\+[ \t]*([0-9][0-9, ]*)`)
	smsDatePattern           = regexp.MustCompile(`(?m)^[ \t]*([0-9]{1,2}/[0-9]{1,2})[_\s-]+([0-9]{1,2}:[0-9]{2})[ \t]*$`)
	smsCompactDatePattern    = regexp.MustCompile(`(?m)^[ \t]*([0-9]{4})[-_]([0-9]{1,2}:[0-9]{2})[ \t]*$`)
	smsBalancePattern        = regexp.MustCompile(`(?:مانده|موجودی)[ \t]*[:：]?[ \t]*([0-9][0-9, ]*)`)
	smsEmbeddedAmountPattern = regexp.MustCompile(`\+\s*([0-9][0-9,]*)`)
	smsAccountPattern        = regexp.MustCompile(`(?:حساب|کارت)\s*[:：]?\s*([0-9]{4,})`)
)

// SMSDepositResult is what one forwarded bank SMS produced. Candidates is only
// populated when several pending orders share the amount; the admin then picks
// one from the bot instead of the panel guessing.
type SMSDepositResult struct {
	Receipt     *model.ShopSMSReceipt
	Order       *model.ShopOrder
	Fulfillment *ShopFulfillmentResult
	Outcome     string
	Candidates  []model.ShopOrder
}

type bankSMS struct {
	Reference string
	Amount    int64
	Date      string
	Balance   int64
}

// normalizeBankSMS makes Persian/Arabic digits and separators comparable with
// the ASCII pattern the parser uses, while keeping line breaks.
func normalizeBankSMS(text string) string {
	replacer := strings.NewReplacer(
		"۰", "0", "۱", "1", "۲", "2", "۳", "3", "۴", "4",
		"۵", "5", "۶", "6", "۷", "7", "۸", "8", "۹", "9",
		"٠", "0", "١", "1", "٢", "2", "٣", "3", "٤", "4",
		"٥", "5", "٦", "6", "٧", "7", "٨", "8", "٩", "9",
		"٬", ",", "،", ",", "\u00a0", " ", "\u200c", " ",
		"\u200e", "", "\u200f", "", "\ufeff", "",
		// Arabic yeh/kaf are common in bank SMS templates; normalize them so
		// keywords such as واریز match regardless of the keyboard used.
		"\u064a", "\u06cc", "\u0643", "\u06a9",
	)
	return replacer.Replace(text)
}

func parseSMSNumber(value string) (int64, error) {
	cleaned := strings.NewReplacer(",", "", " ", "", "\t", "").Replace(strings.TrimSpace(value))
	if cleaned == "" {
		return 0, errors.New("empty number")
	}
	number, err := strconv.ParseInt(cleaned, 10, 64)
	if err != nil || number <= 0 {
		return 0, fmt.Errorf("invalid amount %q", value)
	}
	return number, nil
}

// parseBankSMS reads the Vipad/Pasargad deposit shape:
//
//	777.888.12192401.1+1,000,000
//	09/27_08:11
//	مانده: 55,578,065
//
// Some Pasargad variants put the reference and the signed amount on separate
// lines:
//
//	777.888.12192401.1
//	+1,000,000
//	09/27_08:11
//	مانده: 55,578,065
//
// Either the date line or the balance line must exist so a random "+" cannot
// match.
func parseBankSMS(normalized string) (*bankSMS, error) {
	parsed := &bankSMS{}
	lines := strings.Split(normalized, "\n")
	for _, line := range lines {
		plus := strings.Index(line, "+")
		if plus <= 0 {
			continue
		}
		reference := strings.TrimSpace(line[:plus])
		amountText := strings.TrimSpace(line[plus+1:])
		if !validSMSReference(reference) || !validSMSAmountText(amountText) {
			continue
		}
		amount, err := parseSMSNumber(amountText)
		if err != nil {
			continue
		}
		parsed.Reference = truncateSMS(reference, 64)
		parsed.Amount = amount
		break
	}
	if parsed.Amount <= 0 {
		// A reference on its own line followed by a line that starts with the
		// signed amount. Only the nearest valid reference line counts; date and
		// balance lines must never be used as a reference.
		lastReference := ""
		for _, line := range lines {
			trimmed := strings.TrimSpace(line)
			if trimmed == "" {
				continue
			}
			if strings.HasPrefix(trimmed, "+") {
				amountText := strings.TrimSpace(trimmed[1:])
				if lastReference != "" && validSMSAmountText(amountText) {
					if amount, err := parseSMSNumber(amountText); err == nil {
						parsed.Reference = truncateSMS(lastReference, 64)
						parsed.Amount = amount
						break
					}
				}
			}
			if validSMSReference(trimmed) {
				lastReference = trimmed
			} else {
				lastReference = ""
			}
		}
	}
	if parsed.Amount <= 0 {
		// Some formats embed the signed amount in a Persian sentence, e.g.
		// "واریز یارانه:+8,000,000حساب:710148079233". Require a deposit keyword
		// so an unrelated phone number starting with "+" cannot be mistaken for
		// a deposit.
		if reference, amount, ok := parseEmbeddedBankSMS(lines); ok {
			parsed.Reference = truncateSMS(reference, 64)
			parsed.Amount = amount
		}
	}
	if parsed.Amount <= 0 {
		return nil, errors.New("no deposit amount with a reference was found")
	}
	if match := smsDatePattern.FindStringSubmatch(normalized); match != nil {
		parsed.Date = truncateSMS(match[1]+"_"+match[2], 32)
	} else if match := smsCompactDatePattern.FindStringSubmatch(normalized); match != nil {
		date := match[1]
		if len(date) == 4 {
			date = date[:2] + "/" + date[2:]
		}
		parsed.Date = truncateSMS(date+"_"+match[2], 32)
	}
	if match := smsBalancePattern.FindStringSubmatch(normalized); match != nil {
		if balance, err := parseSMSNumber(match[1]); err == nil {
			parsed.Balance = balance
		}
	}
	if parsed.Date == "" && parsed.Balance == 0 {
		return nil, errors.New("the message has neither a bank date nor a balance line")
	}
	return parsed, nil
}

func parseEmbeddedBankSMS(lines []string) (reference string, amount int64, ok bool) {
	for _, line := range lines {
		if !strings.Contains(line, "واریز") {
			continue
		}
		for _, match := range smsEmbeddedAmountPattern.FindAllStringSubmatch(line, -1) {
			raw := match[1]
			digits := strings.NewReplacer(",", "", " ", "").Replace(raw)
			if !strings.Contains(raw, ",") && len(digits) >= 11 && (strings.HasPrefix(digits, "98") || strings.HasPrefix(digits, "0")) {
				continue
			}
			parsed, err := parseSMSNumber(raw)
			if err != nil {
				continue
			}
			reference = ""
			if account := smsAccountPattern.FindStringSubmatch(line); account != nil {
				reference = account[1]
			}
			return reference, parsed, true
		}
	}
	return "", 0, false
}

func validSMSReference(reference string) bool {
	if reference == "" || len(reference) > 64 {
		return false
	}
	digits := 0
	for _, r := range reference {
		switch {
		case r >= '0' && r <= '9':
			digits++
		case r == '.' || r == '-' || r == '_' || r == '/' || r == ' ':
		case (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z'):
		default:
			return false
		}
	}
	return digits >= 4
}

func validSMSAmountText(text string) bool {
	if text == "" || len(text) > 32 {
		return false
	}
	for _, r := range text {
		if (r < '0' || r > '9') && r != ',' && r != ' ' && r != '\t' {
			return false
		}
	}
	return true
}

// smsAmountToToman converts the reported bank amount using the configured unit.
// Vipad reports Rial, which must be divisible by 10 to be a whole Toman.
func smsAmountToToman(amount int64, unit string) (rial, toman int64, err error) {
	if amount <= 0 {
		return 0, 0, errors.New("deposit amount must be positive")
	}
	if strings.EqualFold(strings.TrimSpace(unit), "toman") {
		if amount > (1<<63-1)/10 {
			return 0, 0, errors.New("deposit amount is too large")
		}
		return amount * 10, amount, nil
	}
	if amount%10 != 0 {
		return 0, 0, errors.New("the Rial amount is not a whole Toman")
	}
	return amount, amount / 10, nil
}

func smsReceiptHash(normalized string) string {
	lines := make([]string, 0, 8)
	for _, line := range strings.Split(normalized, "\n") {
		if trimmed := strings.TrimSpace(line); trimmed != "" {
			lines = append(lines, trimmed)
		}
	}
	sum := sha256.Sum256([]byte(strings.Join(lines, "\n")))
	return hex.EncodeToString(sum[:])
}

func truncateSMS(value string, max int) string {
	runes := []rune(strings.TrimSpace(value))
	if len(runes) <= max {
		return string(runes)
	}
	return string(runes[:max])
}

func (s *ShopService) findSMSReceipt(hash string) (*model.ShopSMSReceipt, error) {
	var row model.ShopSMSReceipt
	err := s.db().Where("hash = ?", hash).First(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &row, nil
}

func (s *ShopService) setSMSReceiptStatus(id int, status, note string, orderID int) {
	if id <= 0 {
		return
	}
	updates := map[string]any{"status": status}
	if note != "" {
		updates["note"] = truncateSMS(note, 2000)
	}
	if orderID > 0 {
		updates["order_id"] = orderID
	}
	if err := s.db().Model(&model.ShopSMSReceipt{}).Where("id = ?", id).Updates(updates).Error; err != nil {
		logger.Warning("shop sms: updating a receipt failed:", err)
	}
}

// smsRoundedAmountToleranceToman is how far a deposit may be from a single
// open card order's payable amount when the buyer rounded the transfer. It is
// only used when exactly one open order is that close and none matches exactly.
const smsRoundedAmountToleranceToman = int64(1000)

func absTomanDistance(a, b int64) int64 {
	if a >= b {
		return a - b
	}
	return b - a
}

// HandleBankSMS is the entry point for one forwarded bank SMS. It records every
// message first (the hash makes replays harmless), then matches the amount to
// recent card orders. An exact match wins; when there is no exact match and
// only one open order is within 1000 Toman (rounded transfer), that order is
// used. Several orders are never guessed between: only an exact match may be
// auto-confirmed, otherwise the admin chooses or the deposit stays unmatched.
// Delivery still follows the owner's auto-delivery setting.
func (s *ShopService) HandleBankSMS(rawText, sender string) (*SMSDepositResult, error) {
	config, err := s.GetConfig()
	if err != nil {
		return nil, err
	}
	if !config.SmsEnabled {
		return nil, ErrShopSMSDisabled
	}
	normalized := normalizeBankSMS(rawText)
	if strings.TrimSpace(normalized) == "" {
		return nil, ErrShopSMSInvalid
	}
	hash := smsReceiptHash(normalized)
	existing, err := s.findSMSReceipt(hash)
	if err != nil {
		return nil, err
	}
	if existing != nil {
		return &SMSDepositResult{Receipt: existing, Outcome: SMSOutcomeDuplicate}, nil
	}

	sender = truncateSMS(sender, 128)
	raw := truncateSMS(rawText, 4096)
	parsed, parseErr := parseBankSMS(normalized)
	if parseErr != nil {
		receipt := &model.ShopSMSReceipt{
			Hash: hash, Sender: sender, RawText: raw,
			Status: model.ShopSMSStatusInvalid, Note: parseErr.Error(),
		}
		if err := s.db().Create(receipt).Error; err != nil {
			if duplicate, findErr := s.findSMSReceipt(hash); findErr == nil && duplicate != nil {
				return &SMSDepositResult{Receipt: duplicate, Outcome: SMSOutcomeDuplicate}, nil
			}
			return nil, err
		}
		return &SMSDepositResult{Receipt: receipt, Outcome: SMSOutcomeInvalid}, nil
	}

	amountRial, amountToman, convErr := smsAmountToToman(parsed.Amount, config.SmsAmountUnit)
	receipt := &model.ShopSMSReceipt{
		Hash: hash, Sender: sender, RawText: raw, Reference: parsed.Reference,
		SMSDate: parsed.Date, AmountRial: amountRial, AmountToman: amountToman,
		BalanceRial: parsed.Balance, Status: model.ShopSMSStatusProcessing,
	}
	if convErr != nil {
		receipt.Status = model.ShopSMSStatusInvalid
		receipt.Note = convErr.Error()
	}
	if err := s.db().Create(receipt).Error; err != nil {
		if duplicate, findErr := s.findSMSReceipt(hash); findErr == nil && duplicate != nil {
			return &SMSDepositResult{Receipt: duplicate, Outcome: SMSOutcomeDuplicate}, nil
		}
		return nil, err
	}
	if convErr != nil {
		return &SMSDepositResult{Receipt: receipt, Outcome: SMSOutcomeInvalid}, nil
	}

	// Remove older abandoned duplicates so two identical orders cannot turn
	// a matching deposit into an ambiguous choice.
	if _, cleanupErr := s.CleanupSupersededCardOrders(); cleanupErr != nil {
		logger.Warning("shop sms: failed to clean superseded card orders:", cleanupErr)
	}
	cutoff := time.Now().Add(-time.Duration(config.SmsWindowHours) * time.Hour).UnixMilli()
	candidates := make([]model.ShopOrder, 0, 4)
	err = s.db().
		Where("payment_method = ? AND status IN ? AND amount_toman BETWEEN ? AND ? AND paid_at = 0 AND created_at >= ?",
			model.ShopPaymentCard,
			[]string{model.ShopStatusAwaitingReceipt, model.ShopStatusPendingReview},
			amountToman-smsRoundedAmountToleranceToman, amountToman+smsRoundedAmountToleranceToman, cutoff).
		Order("id asc").Limit(50).Find(&candidates).Error
	if err != nil {
		s.setSMSReceiptStatus(receipt.Id, model.ShopSMSStatusFailed, err.Error(), 0)
		return nil, err
	}

	exact := make([]model.ShopOrder, 0, len(candidates))
	near := make([]model.ShopOrder, 0, len(candidates))
	for _, candidate := range candidates {
		if candidate.AmountToman == amountToman {
			exact = append(exact, candidate)
		} else {
			near = append(near, candidate)
		}
	}
	ambiguous := func(orders []model.ShopOrder, reason string) (*SMSDepositResult, error) {
		ids := make([]string, 0, len(orders))
		for _, candidate := range orders {
			ids = append(ids, strconv.Itoa(candidate.Id))
		}
		receipt.Status = model.ShopSMSStatusAmbiguous
		receipt.Note = reason + ": " + strings.Join(ids, ",")
		s.setSMSReceiptStatus(receipt.Id, receipt.Status, receipt.Note, 0)
		return &SMSDepositResult{Receipt: receipt, Outcome: SMSOutcomeAmbiguous, Candidates: orders}, nil
	}

	var order model.ShopOrder
	matchNote := ""
	switch {
	case len(exact) > 1:
		return ambiguous(exact, "several pending card orders share this exact amount")
	case len(exact) == 1:
		order = exact[0]
	case len(near) == 1:
		// The buyer rounded a unique open order's amount; allowance is capped
		// at 1000 Toman and never applied when several orders are plausible.
		order = near[0]
		matchNote = fmt.Sprintf("rounded deposit matched the unique open order within %d Toman: order amount %d",
			smsRoundedAmountToleranceToman, order.AmountToman)
	case len(near) > 1:
		return ambiguous(near, fmt.Sprintf("several pending card orders are within %d Toman and none matches exactly",
			smsRoundedAmountToleranceToman))
	default:
		receipt.Status = model.ShopSMSStatusUnmatched
		receipt.Note = fmt.Sprintf("no pending card order matched %d Toman", amountToman)
		s.setSMSReceiptStatus(receipt.Id, receipt.Status, receipt.Note, 0)
		return &SMSDepositResult{Receipt: receipt, Outcome: SMSOutcomeUnmatched}, nil
	}
	if config.SmsAutoDeliver {
		result, fulfillErr := s.confirmCardSMSOrder(order.Id, receipt.Id)
		if fulfillErr != nil {
			if errors.Is(fulfillErr, ErrShopOrderNotPending) {
				receipt.Status = model.ShopSMSStatusUnmatched
				receipt.Note = "the matched order changed before the SMS was applied"
				s.setSMSReceiptStatus(receipt.Id, receipt.Status, receipt.Note, 0)
				return &SMSDepositResult{Receipt: receipt, Order: &order, Outcome: SMSOutcomeUnmatched}, nil
			}
			receipt.Status = model.ShopSMSStatusFailed
			receipt.Note = fulfillErr.Error()
			s.setSMSReceiptStatus(receipt.Id, receipt.Status, receipt.Note, order.Id)
			finalOrder := &order
			if result != nil && result.Order != nil {
				finalOrder = result.Order
			}
			return &SMSDepositResult{
				Receipt: receipt, Order: finalOrder, Fulfillment: result, Outcome: SMSOutcomeFailed,
			}, nil
		}
		if result == nil || !result.Delivered {
			receipt.Status = model.ShopSMSStatusUnmatched
			receipt.Note = "the matched order was already processed"
			s.setSMSReceiptStatus(receipt.Id, receipt.Status, receipt.Note, order.Id)
			return &SMSDepositResult{Receipt: receipt, Order: &order, Outcome: SMSOutcomeUnmatched}, nil
		}
		receipt.Status = model.ShopSMSStatusDelivered
		receipt.OrderId = order.Id
		if matchNote != "" {
			receipt.Note = matchNote
		}
		s.setSMSReceiptStatus(receipt.Id, receipt.Status, matchNote, order.Id)
		return &SMSDepositResult{
			Receipt: receipt, Order: result.Order, Fulfillment: result, Outcome: SMSOutcomeDelivered,
		}, nil
	}

	updated, markErr := s.markCardSMSOrderPending(order.Id, receipt.Id)
	if markErr != nil {
		if errors.Is(markErr, ErrShopOrderNotPending) {
			receipt.Status = model.ShopSMSStatusUnmatched
			receipt.Note = "the matched order changed before the SMS was applied"
			s.setSMSReceiptStatus(receipt.Id, receipt.Status, receipt.Note, 0)
			return &SMSDepositResult{Receipt: receipt, Order: &order, Outcome: SMSOutcomeUnmatched}, nil
		}
		receipt.Status = model.ShopSMSStatusFailed
		receipt.Note = markErr.Error()
		s.setSMSReceiptStatus(receipt.Id, receipt.Status, receipt.Note, order.Id)
		return &SMSDepositResult{Receipt: receipt, Order: &order, Outcome: SMSOutcomeFailed}, nil
	}
	receipt.Status = model.ShopSMSStatusPendingAdmin
	receipt.OrderId = updated.Id
	if matchNote != "" {
		receipt.Note = matchNote
	}
	s.setSMSReceiptStatus(receipt.Id, receipt.Status, matchNote, updated.Id)
	return &SMSDepositResult{Receipt: receipt, Order: updated, Outcome: SMSOutcomePendingAdmin}, nil
}

// confirmCardSMSOrder claims one card order for a bank-SMS deposit and delivers
// it exactly once, using the same fulfillment path as an approved receipt.
func (s *ShopService) confirmCardSMSOrder(orderID, receiptID int) (*ShopFulfillmentResult, error) {
	var order model.ShopOrder
	now := time.Now().UnixMilli()
	err := s.db().Transaction(func(tx *gorm.DB) error {
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&order, orderID).Error; err != nil {
			return err
		}
		if order.PaymentMethod != model.ShopPaymentCard || order.PaidAt != 0 {
			return ErrShopOrderNotPending
		}
		res := tx.Model(&model.ShopOrder{}).
			Where("id = ? AND status IN ? AND paid_at = 0", orderID,
				[]string{model.ShopStatusAwaitingReceipt, model.ShopStatusPendingReview}).
			Updates(map[string]any{
				"status": model.ShopStatusFulfilling, "paid_at": now, "approved_at": now,
				"sms_receipt_id": receiptID, "updated_at": now,
			})
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected != 1 {
			return ErrShopOrderNotPending
		}
		order.Status = model.ShopStatusFulfilling
		order.PaidAt, order.ApprovedAt = now, now
		order.SmsReceiptId = receiptID
		return nil
	})
	if err != nil {
		return nil, err
	}
	return s.runClaimedFulfillment(&order)
}

// markCardSMSOrderPending records the SMS deposit but leaves delivery to an
// admin, for owners who do not want the panel to deliver on its own.
func (s *ShopService) markCardSMSOrderPending(orderID, receiptID int) (*model.ShopOrder, error) {
	var order model.ShopOrder
	now := time.Now().UnixMilli()
	err := s.db().Transaction(func(tx *gorm.DB) error {
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&order, orderID).Error; err != nil {
			return err
		}
		if order.PaymentMethod != model.ShopPaymentCard || order.PaidAt != 0 {
			return ErrShopOrderNotPending
		}
		res := tx.Model(&model.ShopOrder{}).
			Where("id = ? AND status IN ? AND paid_at = 0", orderID,
				[]string{model.ShopStatusAwaitingReceipt, model.ShopStatusPendingReview}).
			Updates(map[string]any{
				"status": model.ShopStatusPendingReview, "paid_at": now,
				"sms_receipt_id": receiptID, "updated_at": now,
			})
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected != 1 {
			return ErrShopOrderNotPending
		}
		order.Status = model.ShopStatusPendingReview
		order.PaidAt = now
		order.SmsReceiptId = receiptID
		return nil
	})
	if err != nil {
		return nil, err
	}
	return &order, nil
}

// AssignSMSReceipt lets an admin attach an ambiguous (or late) deposit to one
// chosen order. The receipt row is claimed in the same transaction, so two taps
// cannot deliver two orders from one deposit.
func (s *ShopService) AssignSMSReceipt(receiptID, orderID int) (*ShopFulfillmentResult, error) {
	if receiptID <= 0 || orderID <= 0 {
		return nil, errors.New("valid receipt and order ids are required")
	}
	var order model.ShopOrder
	now := time.Now().UnixMilli()
	err := s.db().Transaction(func(tx *gorm.DB) error {
		var receipt model.ShopSMSReceipt
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&receipt, receiptID).Error; err != nil {
			return err
		}
		if receipt.OrderId != 0 || (receipt.Status != model.ShopSMSStatusAmbiguous && receipt.Status != model.ShopSMSStatusUnmatched) {
			return errors.New("this bank SMS has already been handled")
		}
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&order, orderID).Error; err != nil {
			return err
		}
		if order.PaymentMethod != model.ShopPaymentCard {
			return errors.New("the selected order is not a card order")
		}
		if absTomanDistance(order.AmountToman, receipt.AmountToman) > smsRoundedAmountToleranceToman {
			return errors.New("the order amount does not match the deposit")
		}
		if order.PaidAt != 0 {
			return ErrShopOrderNotPending
		}
		res := tx.Model(&model.ShopOrder{}).
			Where("id = ? AND status IN ? AND paid_at = 0", orderID,
				[]string{model.ShopStatusAwaitingReceipt, model.ShopStatusPendingReview}).
			Updates(map[string]any{
				"status": model.ShopStatusFulfilling, "paid_at": now, "approved_at": now,
				"sms_receipt_id": receiptID, "updated_at": now,
			})
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected != 1 {
			return ErrShopOrderNotPending
		}
		res = tx.Model(&model.ShopSMSReceipt{}).
			Where("id = ? AND order_id = 0 AND status IN ?", receiptID,
				[]string{model.ShopSMSStatusAmbiguous, model.ShopSMSStatusUnmatched}).
			Updates(map[string]any{"status": model.ShopSMSStatusDelivered, "order_id": orderID})
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected != 1 {
			return errors.New("this bank SMS has already been handled")
		}
		order.Status = model.ShopStatusFulfilling
		order.PaidAt, order.ApprovedAt = now, now
		order.SmsReceiptId = receiptID
		return nil
	})
	if err != nil {
		return nil, err
	}
	result, fulfillErr := s.runClaimedFulfillment(&order)
	if fulfillErr != nil {
		s.setSMSReceiptStatus(receiptID, model.ShopSMSStatusFailed, fulfillErr.Error(), orderID)
	}
	return result, fulfillErr
}

// DueCardOrderReminders lists pending card-to-card orders that need an admin
// reminder: awaiting a receipt when the phone/forwarder was offline, or a
// receipt/SMS that has not been approved or rejected yet. The first reminder
// is due after interval from creation, then repeated after interval from the
// previous reminder until the order leaves a pending status.
func (s *ShopService) DueCardOrderReminders(interval time.Duration, now int64, limit int) ([]model.ShopOrder, error) {
	if interval <= 0 {
		return nil, errors.New("reminder interval must be positive")
	}
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	cutoff := now - interval.Milliseconds()
	orders := make([]model.ShopOrder, 0, limit)
	err := s.db().
		Where("payment_method = ? AND status IN ? AND paid_at = 0", model.ShopPaymentCard,
			[]string{model.ShopStatusAwaitingReceipt, model.ShopStatusPendingReview}).
		Where("((sms_reminder_at = 0 AND created_at <= ?) OR (sms_reminder_at > 0 AND sms_reminder_at <= ?))", cutoff, cutoff).
		Order("id asc").Limit(limit).Find(&orders).Error
	return orders, err
}

// MarkCardOrderReminded records one reminder attempt. The timestamp is stored
// even when the bot is unreachable so a broken proxy cannot make the job retry
// every minute; the next reminder follows after the configured interval.
func (s *ShopService) MarkCardOrderReminded(orderID int, now int64) error {
	if orderID <= 0 {
		return nil
	}
	return s.db().Model(&model.ShopOrder{}).
		Where("id = ? AND payment_method = ? AND status IN ? AND paid_at = 0", orderID,
			model.ShopPaymentCard,
			[]string{model.ShopStatusAwaitingReceipt, model.ShopStatusPendingReview}).
		Update("sms_reminder_at", now).Error
}
