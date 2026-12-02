package controller

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/mhsanaei/3x-ui/v3/internal/database"
	"github.com/mhsanaei/3x-ui/v3/internal/database/dbtest"
	"github.com/mhsanaei/3x-ui/v3/internal/database/model"
)

func TestShopAPIUsesMsgObjectAndConfirmedPaths(t *testing.T) {
	dbtest.InitDB(t, filepath.Join(t.TempDir(), "x-ui.db"))
	gin.SetMode(gin.TestMode)
	router := gin.New()
	NewShopController(router.Group("/panel/api/shop"))
	group := model.InboundGroup{Name: "shop-api"}
	if err := database.GetDB().Create(&group).Error; err != nil {
		t.Fatal(err)
	}
	inbound := model.Inbound{Remark: "shop-api", Tag: "shop-api", Protocol: model.VLESS}
	if err := database.GetDB().Create(&inbound).Error; err != nil {
		t.Fatal(err)
	}
	if err := database.GetDB().Create(&model.InboundGroupInbound{InboundGroupId: group.Id, InboundId: inbound.Id}).Error; err != nil {
		t.Fatal(err)
	}

	do := func(method, path string, body any) map[string]any {
		t.Helper()
		var payload *bytes.Reader
		if body == nil {
			payload = bytes.NewReader(nil)
		} else {
			raw, err := json.Marshal(body)
			if err != nil {
				t.Fatal(err)
			}
			payload = bytes.NewReader(raw)
		}
		req := httptest.NewRequest(method, path, payload)
		req.Header.Set("Content-Type", "application/json")
		response := httptest.NewRecorder()
		router.ServeHTTP(response, req)
		if response.Code != http.StatusOK {
			t.Fatalf("%s %s status = %d", method, path, response.Code)
		}
		var envelope map[string]any
		if err := json.Unmarshal(response.Body.Bytes(), &envelope); err != nil {
			t.Fatalf("%s %s response: %v (%s)", method, path, err, response.Body.String())
		}
		if _, ok := envelope["obj"]; !ok {
			t.Fatalf("%s %s omitted msg.obj: %s", method, path, response.Body.String())
		}
		return envelope
	}

	config := do(http.MethodGet, "/panel/api/shop/config", nil)
	if config["success"] != true || config["obj"].(map[string]any)["currency"] != "Toman" {
		t.Fatalf("default config = %+v", config)
	}
	saved := do(http.MethodPost, "/panel/api/shop/config", map[string]any{
		"cardNumber": "6037-0000", "cardHolder": "Shop", "currency": "Toman",
	})
	if saved["obj"].(map[string]any)["cardNumber"] != "6037-0000" {
		t.Fatalf("saved config = %+v", saved)
	}
	plan := do(http.MethodPost, "/panel/api/shop/plans", map[string]any{
		"name": "Ready", "description": "d", "trafficBytes": 1024,
		"durationDays": 30, "priceToman": 1000, "groupId": group.Id,
		"clientGroup": "buyers", "enable": true,
	})
	if plan["success"] != true || plan["obj"].(map[string]any)["trafficBytes"] != float64(1024) {
		t.Fatalf("saved plan = %+v", plan)
	}
	plans := do(http.MethodGet, "/panel/api/shop/plans", nil)
	if len(plans["obj"].([]any)) != 1 {
		t.Fatalf("plans = %+v", plans)
	}
	balance := do(http.MethodPost, "/panel/api/shop/users/balance", map[string]any{
		"telegramId": 55, "amountToman": 500,
	})
	if balance["obj"].(map[string]any)["balanceToman"] != float64(500) {
		t.Fatalf("balance = %+v", balance)
	}
	users := do(http.MethodGet, "/panel/api/shop/users", nil)
	if len(users["obj"].([]any)) != 1 || users["obj"].([]any)[0].(map[string]any)["telegramId"] != float64(55) {
		t.Fatalf("users = %+v", users)
	}
	orders := do(http.MethodGet, "/panel/api/shop/orders", nil)
	if orders["obj"] == nil || len(orders["obj"].([]any)) != 0 {
		t.Fatalf("orders = %+v", orders)
	}
}
