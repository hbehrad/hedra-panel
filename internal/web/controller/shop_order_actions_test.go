package controller

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/mhsanaei/3x-ui/v3/internal/database"
	"github.com/mhsanaei/3x-ui/v3/internal/database/dbtest"
	"github.com/mhsanaei/3x-ui/v3/internal/database/model"
	"github.com/mhsanaei/3x-ui/v3/internal/web/service"
)

func shopActionRouter(t *testing.T) (*gin.Engine, *service.ShopService) {
	t.Helper()
	dbtest.InitDB(t, filepath.Join(t.TempDir(), "x-ui.db"))
	gin.SetMode(gin.TestMode)
	router := gin.New()
	NewShopController(router.Group("/panel/api/shop"))
	return router, &service.ShopService{}
}

func callShopAction(t *testing.T, router *gin.Engine, path string) map[string]any {
	t.Helper()
	req := httptest.NewRequest(http.MethodPost, path, nil)
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("POST %s status = %d (%s)", path, rec.Code, rec.Body.String())
	}
	var envelope map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &envelope); err != nil {
		t.Fatalf("POST %s response: %v (%s)", path, err, rec.Body.String())
	}
	return envelope
}

func TestShopOrderApproveActionDeliversTopup(t *testing.T) {
	router, shops := shopActionRouter(t)
	order, err := shops.CreateTopupOrder(8101, "buyer", "Buyer", 50_000)
	if err != nil {
		t.Fatal(err)
	}
	if _, changed, err := shops.AttachReceipt(order.Id, 8101, "receipt-file", 8101, 1); err != nil || !changed {
		t.Fatalf("attach receipt = %v, %v", changed, err)
	}

	path := fmt.Sprintf("/panel/api/shop/orders/%d/approve", order.Id)
	if reply := callShopAction(t, router, path); reply["success"] != true {
		t.Fatalf("approve reply = %+v", reply)
	}
	stored, err := shops.GetOrder(order.Id)
	if err != nil || stored.Status != model.ShopStatusCompleted {
		t.Fatalf("approved order = %+v, %v", stored, err)
	}
	user, err := shops.GetUser(8101)
	if err != nil || user.BalanceToman != order.AmountToman {
		t.Fatalf("buyer wallet = %+v, want paid amount %d, err %v", user, order.AmountToman, err)
	}
	if reply := callShopAction(t, router, path); reply["success"] != false {
		t.Fatalf("second approve reply = %+v", reply)
	}
}

func TestShopOrderRejectActionRejectsOnce(t *testing.T) {
	router, shops := shopActionRouter(t)
	order, err := shops.CreateTopupOrder(8102, "buyer", "Buyer", 25_000)
	if err != nil {
		t.Fatal(err)
	}
	path := fmt.Sprintf("/panel/api/shop/orders/%d/reject", order.Id)
	if reply := callShopAction(t, router, path); reply["success"] != true {
		t.Fatalf("reject reply = %+v", reply)
	}
	stored, err := shops.GetOrder(order.Id)
	if err != nil || stored.Status != model.ShopStatusRejected {
		t.Fatalf("rejected order = %+v, %v", stored, err)
	}
	if reply := callShopAction(t, router, path); reply["success"] != false {
		t.Fatalf("second reject reply = %+v", reply)
	}
}

func TestShopOrderDeleteActionGuardsInFlight(t *testing.T) {
	router, shops := shopActionRouter(t)
	order, err := shops.CreateTopupOrder(8103, "buyer", "Buyer", 30_000)
	if err != nil {
		t.Fatal(err)
	}
	if reply := callShopAction(t, router, fmt.Sprintf("/panel/api/shop/orders/%d/delete", order.Id)); reply["success"] != true {
		t.Fatalf("delete reply = %+v", reply)
	}
	if _, err := shops.GetOrder(order.Id); err == nil {
		t.Fatal("deleted order still exists")
	}

	inFlight, err := shops.CreateTopupOrder(8104, "buyer", "Buyer", 35_000)
	if err != nil {
		t.Fatal(err)
	}
	if err := database.GetDB().Model(&model.ShopOrder{}).Where("id = ?", inFlight.Id).
		UpdateColumn("status", model.ShopStatusFulfilling).Error; err != nil {
		t.Fatal(err)
	}
	if reply := callShopAction(t, router, fmt.Sprintf("/panel/api/shop/orders/%d/delete", inFlight.Id)); reply["success"] != false {
		t.Fatalf("in-flight delete reply = %+v", reply)
	}
	if _, err := shops.GetOrder(inFlight.Id); err != nil {
		t.Fatalf("in-flight order was removed: %v", err)
	}
	if reply := callShopAction(t, router, "/panel/api/shop/orders/not-a-number/delete"); reply["success"] != false {
		t.Fatalf("invalid id delete reply = %+v", reply)
	}
}
