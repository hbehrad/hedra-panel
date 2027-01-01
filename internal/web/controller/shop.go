package controller

import (
	"errors"
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/mhsanaei/3x-ui/v3/internal/database/model"
	"github.com/mhsanaei/3x-ui/v3/internal/web/service"
	"github.com/mhsanaei/3x-ui/v3/internal/web/shopnotify"
)

// ShopController exposes administrator-only shop configuration and commerce
// state. Telegram purchasing itself stays in the existing tgbot service.
type ShopController struct {
	shop service.ShopService
}

func NewShopController(g *gin.RouterGroup) *ShopController {
	a := &ShopController{}
	g.GET("/config", a.getConfig)
	g.POST("/config", a.saveConfig)
	g.GET("/plans", a.listPlans)
	g.POST("/plans", a.savePlan)
	g.POST("/plans/delete/:id", a.deletePlan)
	g.GET("/orders", a.listOrders)
	g.POST("/orders/:id/approve", a.approveOrder)
	g.POST("/orders/:id/reject", a.rejectOrder)
	g.POST("/orders/:id/delete", a.deleteOrder)
	g.GET("/users", a.listUsers)
	g.POST("/users/balance", a.adjustBalance)
	return a
}

func (a *ShopController) getConfig(c *gin.Context) {
	if !requireAdmin(c) {
		return
	}
	config, err := a.shop.GetConfig()
	jsonObj(c, config, err)
}

func (a *ShopController) saveConfig(c *gin.Context) {
	if !requireAdmin(c) {
		return
	}
	var config service.ShopConfig
	if err := c.ShouldBindJSON(&config); err != nil {
		jsonObj(c, nil, err)
		return
	}
	if err := a.shop.SaveConfig(config); err != nil {
		jsonObj(c, nil, err)
		return
	}
	saved, err := a.shop.GetConfig()
	jsonObj(c, saved, err)
}

func (a *ShopController) listPlans(c *gin.Context) {
	if !requireAdmin(c) {
		return
	}
	var (
		plans []model.ShopPlan
		err   error
	)
	if platform, ok := shopPlatformParam(c); ok {
		plans, err = shopForPlatform(a.shop, platform).ListPlans()
	} else {
		plans, err = a.shop.ListAllPlans()
	}
	jsonObj(c, plans, err)
}

// shopPlatformParam reads the optional ?platform= filter. The second result is
// false when no (valid) platform was requested, meaning "every platform".
func shopPlatformParam(c *gin.Context) (string, bool) {
	switch strings.ToLower(strings.TrimSpace(c.Query("platform"))) {
	case model.ShopPlatformTelegram:
		return model.ShopPlatformTelegram, true
	case model.ShopPlatformBale:
		return model.ShopPlatformBale, true
	default:
		return "", false
	}
}

// shopForPlatform returns a copy of the shop service scoped to one platform.
func shopForPlatform(base service.ShopService, platform string) *service.ShopService {
	svc := base
	svc.Platform = model.NormalizeShopPlatform(platform)
	return &svc
}

func (a *ShopController) savePlan(c *gin.Context) {
	if !requireAdmin(c) {
		return
	}
	var plan model.ShopPlan
	if err := c.ShouldBindJSON(&plan); err != nil {
		jsonObj(c, nil, err)
		return
	}
	saved, err := a.shop.SavePlan(&plan)
	jsonObj(c, saved, err)
}

func (a *ShopController) deletePlan(c *gin.Context) {
	if !requireAdmin(c) {
		return
	}
	id, err := strconv.Atoi(c.Param("id"))
	if err != nil || id <= 0 {
		jsonObj(c, nil, errors.New("valid plan id is required"))
		return
	}
	jsonObj(c, gin.H{"deleted": id}, a.shop.DeletePlan(id))
}

func (a *ShopController) listOrders(c *gin.Context) {
	if !requireAdmin(c) {
		return
	}
	var (
		orders []model.ShopOrder
		err    error
	)
	if platform, ok := shopPlatformParam(c); ok {
		orders, err = shopForPlatform(a.shop, platform).ListOrders()
	} else {
		orders, err = a.shop.ListAllOrders()
	}
	jsonObj(c, orders, err)
}

func shopOrderID(c *gin.Context) (int, bool) {
	id, err := strconv.Atoi(c.Param("id"))
	if err != nil || id <= 0 {
		jsonObj(c, nil, errors.New("valid order id is required"))
		return 0, false
	}
	return id, true
}

func (a *ShopController) approveOrder(c *gin.Context) {
	if !requireAdmin(c) {
		return
	}
	id, ok := shopOrderID(c)
	if !ok {
		return
	}
	result, err := a.shop.ApproveReceipt(id)
	if result != nil && result.NeedRestart {
		(&service.XrayService{}).SetToNeedRestart()
	}
	if err != nil {
		payload := gin.H{"delivered": false}
		if result != nil && result.Order != nil {
			payload["order"] = result.Order
			payload["delivered"] = result.Delivered
			if result.Order.Status != model.ShopStatusPendingReview && result.Order.Status != model.ShopStatusAwaitingReceipt {
				shopnotify.CleanupShopOrderMessages(result.Order)
			}
			shopnotify.NotifyShopOrderApprovalFailed(result.Order, err)
		}
		jsonObj(c, payload, err)
		return
	}
	if result == nil || result.Order == nil {
		jsonObj(c, nil, errors.New("order not found"))
		return
	}
	if !result.Delivered {
		shopnotify.CleanupShopOrderMessages(result.Order)
		jsonObj(c, gin.H{"order": result.Order, "delivered": false}, service.ErrShopOrderNotPending)
		return
	}
	shopnotify.CleanupShopOrderMessages(result.Order)
	shopnotify.NotifyShopOrderApproved(result.Order)
	jsonObj(c, gin.H{"order": result.Order, "delivered": true}, nil)
}

func (a *ShopController) rejectOrder(c *gin.Context) {
	if !requireAdmin(c) {
		return
	}
	id, ok := shopOrderID(c)
	if !ok {
		return
	}
	order, changed, err := a.shop.RejectReceipt(id)
	if err != nil {
		jsonObj(c, nil, err)
		return
	}
	shopnotify.CleanupShopOrderMessages(order)
	if !changed {
		jsonObj(c, gin.H{"order": order, "rejected": false}, service.ErrShopOrderNotPending)
		return
	}
	shopnotify.NotifyShopOrderRejected(order)
	jsonObj(c, gin.H{"order": order, "rejected": true}, nil)
}

func (a *ShopController) deleteOrder(c *gin.Context) {
	if !requireAdmin(c) {
		return
	}
	id, ok := shopOrderID(c)
	if !ok {
		return
	}
	order, err := a.shop.DeleteOrder(id)
	if err != nil {
		jsonObj(c, nil, err)
		return
	}
	shopnotify.CleanupShopOrderMessages(order)
	shopnotify.NotifyShopOrderDeleted(order)
	jsonObj(c, gin.H{"deleted": id, "order": order}, nil)
}

func (a *ShopController) listUsers(c *gin.Context) {
	if !requireAdmin(c) {
		return
	}
	var (
		users []model.ShopUser
		err   error
	)
	if platform, ok := shopPlatformParam(c); ok {
		users, err = shopForPlatform(a.shop, platform).ListUsers()
	} else {
		users, err = a.shop.ListAllUsers()
	}
	jsonObj(c, users, err)
}

func (a *ShopController) adjustBalance(c *gin.Context) {
	if !requireAdmin(c) {
		return
	}
	var body struct {
		Platform    string `json:"platform"`
		TelegramID  int64  `json:"telegramId"`
		AmountToman int64  `json:"amountToman"`
	}
	if err := c.ShouldBindJSON(&body); err != nil {
		jsonObj(c, nil, err)
		return
	}
	svc := &a.shop
	if body.Platform != "" {
		svc = shopForPlatform(a.shop, body.Platform)
	}
	user, err := svc.AdjustWallet(body.TelegramID, body.AmountToman)
	jsonObj(c, user, err)
}
