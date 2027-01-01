package job

import (
	"context"
	"time"

	"github.com/mhsanaei/3x-ui/v3/internal/database/model"
	"github.com/mhsanaei/3x-ui/v3/internal/logger"
	"github.com/mhsanaei/3x-ui/v3/internal/web/service"
	"github.com/mhsanaei/3x-ui/v3/internal/web/shopnotify"
)

// ShopGramPaymentJob checks the shop's TON wallet for direct GRAM transfers.
// Stars need no job because Telegram pushes successful_payment to the bot; a
// self-custody wallet has no push channel, so polling is the delivery path.
type ShopGramPaymentJob struct {
	shopService service.ShopService
}

func NewShopGramPaymentJob() *ShopGramPaymentJob { return new(ShopGramPaymentJob) }

func (j *ShopGramPaymentJob) Run() {
	config, err := j.shopService.GetConfig()
	if err != nil {
		logger.Warning("shop gram poll: failed to load shop config:", err)
		return
	}
	if config.GramWallet == "" {
		return
	}
	orders, err := j.shopService.PendingGramOrders(50)
	if err != nil {
		logger.Warning("shop gram poll: failed to list pending orders:", err)
		return
	}
	if len(orders) == 0 {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()
	// One chain read serves every pending order: all of them share the wallet.
	transactions, err := service.ListGramTransactions(ctx, config.GramWallet, config.GramApiKey, 100)
	if err != nil {
		logger.Warning("shop gram poll: failed to read the wallet:", err)
		return
	}
	for i := range orders {
		order := orders[i]
		result, paid, err := j.shopService.MatchGramPayment(&order, transactions)
		if err != nil {
			logger.Warningf("shop gram poll: order %d: %v", order.Id, err)
			continue
		}
		if !paid || result == nil || result.Order == nil {
			continue
		}
		if result.NeedRestart {
			(&service.XrayService{}).SetToNeedRestart()
		}
		if result.Delivered {
			shopnotify.NotifyShopPaid(result.Order)
		} else if result.Order.Status == model.ShopStatusFailed {
			shopnotify.NotifyShopPaymentFailed(result.Order)
		}
	}
}
