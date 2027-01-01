package balebot

import (
	"github.com/mhsanaei/3x-ui/v3/internal/database/model"
	"github.com/mhsanaei/3x-ui/v3/internal/web/service"
)

// baleShops returns the shop service scoped to the Bale platform. Every plan,
// wallet, order and trial created through the Bale bot is isolated from the
// Telegram shop by the platform column.
func baleShops() *service.ShopService {
	return &service.ShopService{Platform: model.ShopPlatformBale}
}

// baleShopConfig loads the shared shop configuration with Telegram Stars
// forced off: Bale has no Stars rail, so the Bale bot never offers it.
func baleShopConfig() (service.ShopConfig, error) {
	config, err := baleShops().GetConfig()
	if err != nil {
		return config, err
	}
	config.StarsEnabled = false
	return config, nil
}
