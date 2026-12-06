package controller

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strings"
	"testing"

	"github.com/gin-contrib/sessions"
	"github.com/gin-contrib/sessions/cookie"
	"github.com/gin-gonic/gin"

	"github.com/mhsanaei/3x-ui/v3/internal/database/dbtest"
	"github.com/mhsanaei/3x-ui/v3/internal/web/locale"
	"github.com/mhsanaei/3x-ui/v3/internal/web/service"
	"github.com/mhsanaei/3x-ui/v3/internal/web/session"
)

// Enabling the admin's two-factor code must not lock resellers out: their
// login endpoint never asks for a code and their accounts hold no TOTP secret.
// The login page now hides the field in reseller mode; this test keeps the
// endpoint itself from starting to demand one.
func TestResellerLoginNeedsNoTwoFactorCode(t *testing.T) {
	gin.SetMode(gin.TestMode)
	dbtest.InitDB(t, filepath.Join(t.TempDir(), "x-ui.db"))

	if _, err := (&service.ResellerService{}).CreateReseller("shopreseller", "secret1", "", nil, nil); err != nil {
		t.Fatal(err)
	}
	settings := &service.SettingService{}
	if err := settings.SetTwoFactorEnable(true); err != nil {
		t.Fatal(err)
	}
	if err := settings.SetTwoFactorToken("JBSWY3DPEHPK3PXP"); err != nil {
		t.Fatal(err)
	}

	previous := resellerServiceInst
	resellerServiceInst = service.ResellerService{}
	t.Cleanup(func() { resellerServiceInst = previous })

	engine := gin.New()
	engine.Use(sessions.Sessions("3x-ui", cookie.NewStore([]byte("reseller-login-test-secret"))))
	engine.Use(func(c *gin.Context) {
		c.Set("I18n", func(_ locale.I18nType, key string, _ ...string) string { return key })
		c.Next()
	})
	NewIndexController(engine.Group("/"))

	tokenReq := httptest.NewRequest(http.MethodGet, "/csrf-token", nil)
	tokenRec := httptest.NewRecorder()
	engine.ServeHTTP(tokenRec, tokenReq)
	var token struct{ Obj string }
	if err := json.Unmarshal(tokenRec.Body.Bytes(), &token); err != nil || token.Obj == "" {
		t.Fatalf("csrf token: %v %s", err, tokenRec.Body.String())
	}

	// No twoFactorCode is submitted: a reseller has no code to submit.
	form := url.Values{"username": {"shopreseller"}, "password": {"secret1"}}
	req := httptest.NewRequest(http.MethodPost, "/reseller/login", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set(session.CSRFHeaderName, token.Obj)
	for _, c := range tokenRec.Result().Cookies() {
		req.AddCookie(c)
	}
	rec := httptest.NewRecorder()
	engine.ServeHTTP(rec, req)

	var resp struct {
		Success bool `json:"success"`
		Obj     struct {
			Reseller bool `json:"reseller"`
		} `json:"obj"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatalf("decode: %v %s", err, rec.Body.String())
	}
	if !resp.Success || !resp.Obj.Reseller {
		t.Fatalf("reseller login with 2FA enabled = %s, want success", rec.Body.String())
	}
}
