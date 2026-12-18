package controller

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/mhsanaei/3x-ui/v3/internal/database/dbtest"
	"github.com/mhsanaei/3x-ui/v3/internal/web/service"
)

const webhookTestToken = "0123456789abcdef0123"

const webhookVipadSMS = "777.888.12192401.1+1,000,000\n09/27_08:11\nمانده: 55,578,065"

func TestShopSMSWebhookRequiresTokenAndRecordsSMS(t *testing.T) {
	dbtest.InitDB(t, filepath.Join(t.TempDir(), "x-ui.db"))
	shops := &service.ShopService{}
	if err := shops.SaveConfig(service.ShopConfig{
		SmsEnabled: true, SmsToken: webhookTestToken, SmsAutoDeliver: true,
		SmsAmountUnit: "rial", SmsWindowHours: 24,
	}); err != nil {
		t.Fatal(err)
	}

	gin.SetMode(gin.TestMode)
	router := gin.New()
	NewShopSMSController(router.Group("/sonic"))

	post := func(contentType, token, body string) (int, map[string]any) {
		t.Helper()
		req := httptest.NewRequest(http.MethodPost, "/sonic/shop/sms", strings.NewReader(body))
		req.Header.Set("Content-Type", contentType)
		if token != "" {
			req.Header.Set("X-Shop-Sms-Token", token)
		}
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		var payload map[string]any
		if err := json.Unmarshal(rec.Body.Bytes(), &payload); err != nil {
			t.Fatalf("response %d: %s", rec.Code, rec.Body.String())
		}
		return rec.Code, payload
	}

	if code, payload := post("text/plain", "wrong-token", webhookVipadSMS); code != http.StatusUnauthorized || payload["success"] != false {
		t.Fatalf("wrong token = %d %+v", code, payload)
	}
	if code, payload := post("text/plain", "", webhookVipadSMS); code != http.StatusUnauthorized || payload["success"] != false {
		t.Fatalf("missing token = %d %+v", code, payload)
	}
	code, payload := post("text/plain", webhookTestToken, webhookVipadSMS)
	if code != http.StatusOK || payload["success"] != true || payload["outcome"] != service.SMSOutcomeUnmatched {
		t.Fatalf("valid webhook = %d %+v", code, payload)
	}
	code, payload = post("text/plain", webhookTestToken, webhookVipadSMS)
	if code != http.StatusOK || payload["outcome"] != service.SMSOutcomeDuplicate {
		t.Fatalf("replayed webhook = %d %+v", code, payload)
	}

	jsonSMS := "777.888.12192401.2+1,000,000\n09/27_08:12\nمانده: 54,578,065"
	code, payload = post("application/json", webhookTestToken, `{"text":`+mustJSON(t, jsonSMS)+`,"sender":"Vipad"}`)
	if code != http.StatusOK || payload["outcome"] != service.SMSOutcomeUnmatched {
		t.Fatalf("JSON webhook = %d %+v", code, payload)
	}
	code, payload = post("text/plain", webhookTestToken, "hello from the phone")
	if code != http.StatusUnprocessableEntity || payload["outcome"] != service.SMSOutcomeInvalid {
		t.Fatalf("non-bank SMS = %d %+v", code, payload)
	}
}

func TestShopSMSWebhookHiddenWhenDisabled(t *testing.T) {
	dbtest.InitDB(t, filepath.Join(t.TempDir(), "x-ui.db"))
	gin.SetMode(gin.TestMode)
	router := gin.New()
	NewShopSMSController(router.Group("/sonic"))

	req := httptest.NewRequest(http.MethodPost, "/sonic/shop/sms", strings.NewReader(webhookVipadSMS))
	req.Header.Set("Content-Type", "text/plain")
	req.Header.Set("X-Shop-Sms-Token", webhookTestToken)
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("disabled webhook status = %d (%s)", rec.Code, rec.Body.String())
	}
}

func mustJSON(t *testing.T, value string) string {
	t.Helper()
	raw, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}
