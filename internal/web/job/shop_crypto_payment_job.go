package job

import (
	"context"
	"time"

	"github.com/mhsanaei/3x-ui/v3/internal/database/model"
	"github.com/mhsanaei/3x-ui/v3/internal/logger"
	"github.com/mhsanaei/3x-ui/v3/internal/web/service"
	"github.com/mhsanaei/3x-ui/v3/internal/web/service/tgbot"
)

// ShopCryptoPaymentJob polls Crypto Pay for unpaid shop invoices. Stars need no
// job because Telegram pushes successful_payment to the bot; Crypto Pay has no
// such update without a public webhook, so polling is the delivery path.
type ShopCryptoPaymentJob struct {
	shopService service.ShopService
}

func NewShopCryptoPaymentJob() *ShopCryptoPaymentJob { return new(ShopCryptoPaymentJob) }

func (j *ShopCryptoPaymentJob) Run() {
	config, err := j.shopService.GetConfig()
	if err != nil {
		logger.Warning("shop crypto poll: failed to load shop config:", err)
		return
	}
	if config.CryptoPayToken == "" {
		return
	}
	orders, err := j.shopService.PendingCryptoOrders(25)
	if err != nil {
		logger.Warning("shop crypto poll: failed to list pending orders:", err)
		return
	}
	if len(orders) == 0 {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()
	for i := range orders {
		order := orders[i]
		result, paid, err := j.shopService.CheckCryptoOrderPayment(ctx, config.CryptoPayToken, order.Id)
		if err != nil {
			logger.Warningf("shop crypto poll: order %d: %v", order.Id, err)
			continue
		}
		if !paid || result == nil || result.Order == nil {
			continue
		}
		if result.NeedRestart {
			(&service.XrayService{}).SetToNeedRestart()
		}
		if result.Delivered {
			tgbot.NotifyShopPaid(result.Order)
		} else if result.Order != nil && result.Order.Status == model.ShopStatusFailed {
			tgbot.NotifyShopPaymentFailed(result.Order)
		}
	}
}
