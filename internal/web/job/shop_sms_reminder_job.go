package job

import (
	"time"

	"github.com/mhsanaei/3x-ui/v3/internal/logger"
	"github.com/mhsanaei/3x-ui/v3/internal/web/service"
	"github.com/mhsanaei/3x-ui/v3/internal/web/shopnotify"
)

// ShopSMSReminderJob reminds admins about card orders that still have no
// receipt/SMS (phone off, crashed forwarder) or whose receipt/SMS was not
// approved or rejected. The repeat interval comes from shop settings.
type ShopSMSReminderJob struct {
	shopService service.ShopService
}

func NewShopSMSReminderJob() *ShopSMSReminderJob { return new(ShopSMSReminderJob) }

func (j *ShopSMSReminderJob) Run() {
	// Retry Telegram cleanup even when SMS reminders are off: a panel delete can
	// happen while the bot is offline, and those order messages must still go.
	shopnotify.CleanupOrphanShopOrderMessages(50)
	config, err := j.shopService.GetConfig()
	if err != nil {
		logger.Warning("shop sms reminder: failed to load shop config:", err)
		return
	}
	if !config.SmsEnabled {
		return
	}
	if deleted, err := j.shopService.CleanupSupersededCardOrders(); err != nil {
		logger.Warning("shop sms reminder: failed to clean superseded card orders:", err)
	} else if deleted > 0 {
		logger.Infof("shop sms reminder: removed %d superseded awaiting-receipt card order(s)", deleted)
	}
	if !config.SmsReminderEnabled {
		return
	}
	interval := time.Duration(config.SmsReminderMinutes) * time.Minute
	if interval <= 0 {
		return
	}
	now := time.Now().UnixMilli()
	orders, err := j.shopService.DueCardOrderReminders(interval, now, 50)
	if err != nil {
		logger.Warning("shop sms reminder: failed to list pending orders:", err)
		return
	}
	for i := range orders {
		order := &orders[i]
		shopnotify.NotifyShopOrderReminder(order)
		if err := j.shopService.MarkCardOrderReminded(order.Id, now); err != nil {
			logger.Warningf("shop sms reminder: order %d: %v", order.Id, err)
		}
	}
}
