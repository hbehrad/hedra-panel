package controller

import (
	"crypto/subtle"
	"io"
	"net/http"
	"text/template"
	"time"

	"github.com/mhsanaei/3x-ui/v3/internal/logger"
	"github.com/mhsanaei/3x-ui/v3/internal/web/middleware"
	"github.com/mhsanaei/3x-ui/v3/internal/web/service"
	"github.com/mhsanaei/3x-ui/v3/internal/web/service/balebot"
	"github.com/mhsanaei/3x-ui/v3/internal/web/service/panel"
	"github.com/mhsanaei/3x-ui/v3/internal/web/service/tgbot"
	"github.com/mhsanaei/3x-ui/v3/internal/web/session"

	"github.com/gin-gonic/gin"
)

// LoginForm represents the login request structure.
type LoginForm struct {
	Username      string `json:"username" form:"username"`
	Password      string `json:"password" form:"password"`
	TwoFactorCode string `json:"twoFactorCode" form:"twoFactorCode"`
}

// IndexController handles the main index and login-related routes.
type IndexController struct {
	BaseController

	settingService service.SettingService
	userService    panel.UserService
	tgbot          tgbot.Tgbot
	balebot        balebot.Balebot
}

// NewIndexController creates a new IndexController and initializes its routes.
func NewIndexController(g *gin.RouterGroup) *IndexController {
	a := &IndexController{}
	a.initRouter(g)
	return a
}

// initRouter sets up the routes for index, login, logout, and two-factor authentication.
func (a *IndexController) initRouter(g *gin.RouterGroup) {
	g.GET("/", a.index)
	g.GET("/csrf-token", a.csrfToken)

	// The route carries three short fields; anything longer is refused unread.
	g.POST("/login", middleware.MaxBodyBytes(16<<10), middleware.CSRFMiddleware(getRemoteIp), a.login)
	g.POST("/reseller/login", middleware.MaxBodyBytes(16<<10), middleware.CSRFMiddleware(getRemoteIp), a.resellerLogin)
	g.POST("/reseller/logout", middleware.CSRFMiddleware(getRemoteIp), a.resellerLogout)
	g.GET("/reseller/me", a.resellerMe)
	g.POST("/logout", middleware.CSRFMiddleware(getRemoteIp), a.logout)
	g.POST("/getTwoFactorEnable", middleware.CSRFMiddleware(getRemoteIp), a.getTwoFactorEnable)
	g.POST("/telegram/webhook/:secret", middleware.MaxBodyBytes(2<<20), a.telegramWebhook)
	g.POST("/bale/webhook/:secret", middleware.MaxBodyBytes(2<<20), a.baleWebhook)
}

// telegramWebhook accepts authenticated Telegram updates without any session
// or CSRF cookie. The random secret path and Telegram's secret header are both
// required before the update reaches the normal bot router.
func (a *IndexController) telegramWebhook(c *gin.Context) {
	secret, err := a.settingService.GetTgWebhookSecret()
	if err != nil || secret == "" || subtle.ConstantTimeCompare([]byte(secret), []byte(c.Param("secret"))) != 1 {
		c.Status(http.StatusNotFound)
		return
	}
	if c.GetHeader("X-Telegram-Bot-Api-Secret-Token") != secret {
		c.Status(http.StatusUnauthorized)
		return
	}
	data, err := io.ReadAll(c.Request.Body)
	if err != nil {
		c.Status(http.StatusBadRequest)
		return
	}
	if err := a.tgbot.HandleWebhook(c.Request.Context(), data); err != nil {
		logger.Warning("Telegram webhook handling failed:", err)
		c.Status(http.StatusServiceUnavailable)
		return
	}
	c.Status(http.StatusOK)
}

// baleWebhook accepts authenticated Bale updates without any session or CSRF
// cookie. Bale has no secret header, so the random path secret alone guards the
// endpoint before the update reaches the normal bot router.
func (a *IndexController) baleWebhook(c *gin.Context) {
	secret, err := a.settingService.GetBaleWebhookSecret()
	if err != nil || secret == "" || subtle.ConstantTimeCompare([]byte(secret), []byte(c.Param("secret"))) != 1 {
		c.Status(http.StatusNotFound)
		return
	}
	data, err := io.ReadAll(c.Request.Body)
	if err != nil {
		c.Status(http.StatusBadRequest)
		return
	}
	if err := a.balebot.HandleWebhook(c.Request.Context(), data); err != nil {
		logger.Warning("Bale webhook handling failed:", err)
		c.Status(http.StatusServiceUnavailable)
		return
	}
	c.Status(http.StatusOK)
}

// index handles the root route, redirecting logged-in users to the panel or showing the login page.
func (a *IndexController) index(c *gin.Context) {
	if session.IsLogin(c) || session.IsResellerLogin(c) {
		c.Header("Cache-Control", "no-store")
		c.Redirect(http.StatusTemporaryRedirect, c.GetString("base_path")+"panel/")
		return
	}
	serveDistPage(c, http.StatusOK, "login.html")
}

// login handles user authentication and session creation.
func (a *IndexController) login(c *gin.Context) {
	var form LoginForm

	if err := c.ShouldBind(&form); err != nil {
		pureJsonMsg(c, http.StatusOK, false, I18nWeb(c, "pages.login.toasts.invalidFormData"))
		return
	}
	if form.Username == "" {
		pureJsonMsg(c, http.StatusOK, false, I18nWeb(c, "pages.login.toasts.emptyUsername"))
		return
	}
	if form.Password == "" {
		pureJsonMsg(c, http.StatusOK, false, I18nWeb(c, "pages.login.toasts.emptyPassword"))
		return
	}

	remoteIP := getRemoteIp(c)
	// No stored name is longer; the log buffer, the limiter and the notifiers keep what follows.
	if len(form.Username) > panel.MaxUsernameLength {
		logger.Warningf("failed login: IP=%q, reason=%q", remoteIP, "username too long")
		pureJsonMsg(c, http.StatusOK, false, I18nWeb(c, "pages.login.toasts.wrongUsernameOrPassword"))
		return
	}
	safeUser := template.HTMLEscapeString(form.Username)
	timeStr := time.Now().Format("2006-01-02 15:04:05")
	if blockedUntil, ok := defaultLoginLimiter.allow(remoteIP, form.Username); !ok {
		reason := "too many failed attempts"
		logger.Warningf("failed login: username=%q, IP=%q, reason=%q, blocked_until=%s", form.Username, remoteIP, reason, blockedUntil.Format(time.RFC3339))
		a.tgbot.UserLoginNotify(tgbot.LoginAttempt{
			Username: safeUser,
			IP:       remoteIP,
			Time:     timeStr,
			Status:   tgbot.LoginFail,
			Reason:   reason,
		})
		pureJsonMsg(c, http.StatusOK, false, I18nWeb(c, "pages.login.toasts.wrongUsernameOrPassword"))
		return
	}

	user, checkErr := a.userService.CheckUser(form.Username, form.Password, form.TwoFactorCode)

	if user == nil {
		reason := loginFailureReason(checkErr)
		if blockedUntil, blocked := defaultLoginLimiter.registerFailure(remoteIP, form.Username); blocked {
			logger.Warningf("failed login: username=%q, IP=%q, reason=%q, blocked_until=%s", form.Username, remoteIP, reason, blockedUntil.Format(time.RFC3339))
		} else {
			logger.Warningf("failed login: username=%q, IP=%q, reason=%q", form.Username, remoteIP, reason)
		}
		a.tgbot.UserLoginNotify(tgbot.LoginAttempt{
			Username: safeUser,
			IP:       remoteIP,
			Time:     timeStr,
			Status:   tgbot.LoginFail,
			Reason:   reason,
		})
		pureJsonMsg(c, http.StatusOK, false, I18nWeb(c, "pages.login.toasts.wrongUsernameOrPassword"))
		return
	}

	defaultLoginLimiter.registerSuccess(remoteIP, form.Username)
	logger.Infof("logged in successfully: username=%q, IP=%q", form.Username, remoteIP)
	a.tgbot.UserLoginNotify(tgbot.LoginAttempt{
		Username: safeUser,
		IP:       remoteIP,
		Time:     timeStr,
		Status:   tgbot.LoginSuccess,
	})

	if err := session.SetLoginUser(c, user); err != nil {
		logger.Warning("Unable to save session:", err)
		return
	}

	jsonMsg(c, I18nWeb(c, "pages.login.toasts.successLogin"), nil)
}

func loginFailureReason(err error) string {
	if err != nil && err.Error() == "invalid 2fa code" {
		return "invalid 2FA code"
	}
	return "invalid credentials"
}

func (a *IndexController) logout(c *gin.Context) {
	user := session.GetLoginUser(c)
	if user != nil {
		logger.Infof("logged out successfully: username=%q", user.Username)
	}
	if err := session.ClearSession(c); err != nil {
		logger.Warning("Unable to clear session on logout:", err)
	}
	c.Header("Cache-Control", "no-store")
	c.JSON(http.StatusOK, gin.H{"success": true})
}

// csrfToken returns the session CSRF token. Public — the login page
// needs a token before authenticating.
func (a *IndexController) csrfToken(c *gin.Context) {
	token, err := session.EnsureCSRFToken(c)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"success": false, "msg": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "obj": token})
}

// getTwoFactorEnable retrieves the current status of two-factor authentication.
func (a *IndexController) getTwoFactorEnable(c *gin.Context) {
	status, err := a.settingService.GetTwoFactorEnable()
	jsonObj(c, status, err)
}

// ========== Reseller login ==========
//
// Reseller login lives here so it can reuse the CSRF middleware the admin
// login uses, and so the reseller session is written by the same cookie store.

var resellerServiceInst service.ResellerService

func (a *IndexController) resellerLogin(c *gin.Context) {
	var form struct {
		Username string `json:"username" form:"username"`
		Password string `json:"password" form:"password"`
	}
	if err := c.ShouldBind(&form); err != nil {
		pureJsonMsg(c, http.StatusOK, false, I18nWeb(c, "pages.login.toasts.invalidFormData"))
		return
	}
	if form.Username == "" || form.Password == "" {
		pureJsonMsg(c, http.StatusOK, false, I18nWeb(c, "pages.login.toasts.wrongUsernameOrPassword"))
		return
	}
	r, err := resellerServiceInst.FindResellerByUsername(form.Username)
	if err != nil || !r.Enable || !resellerServiceInst.CheckPassword(r, form.Password) {
		logger.Warningf("failed reseller login: username=%q IP=%q", form.Username, getRemoteIp(c))
		pureJsonMsg(c, http.StatusOK, false, I18nWeb(c, "pages.login.toasts.wrongUsernameOrPassword"))
		return
	}
	if err := session.SetResellerUser(c, r.Id); err != nil {
		pureJsonMsg(c, http.StatusOK, false, I18nWeb(c, "somethingWentWrong"))
		return
	}
	logger.Infof("reseller logged in: id=%d username=%q", r.Id, r.Username)
	jsonObj(c, gin.H{"reseller": true}, nil)
}

func (a *IndexController) resellerLogout(c *gin.Context) {
	if err := session.LogoutReseller(c); err != nil {
		pureJsonMsg(c, http.StatusOK, false, I18nWeb(c, "somethingWentWrong"))
		return
	}
	pureJsonMsg(c, http.StatusOK, true, I18nWeb(c, "you have successfully logged out"))
}

// resellerMe reports the caller's reseller identity, or null for the admin.
// The frontend uses it to hide admin-only menu items from a reseller session.
func (a *IndexController) resellerMe(c *gin.Context) {
	id := session.GetResellerUser(c)
	if id == 0 {
		jsonObj(c, gin.H{"reseller": false}, nil)
		return
	}
	r, err := resellerServiceInst.GetReseller(id)
	if err != nil {
		jsonObj(c, gin.H{"reseller": false}, nil)
		return
	}
	jsonObj(c, gin.H{
		"reseller":     true,
		"id":           r.Id,
		"username":     r.Username,
		"note":         r.Note,
		"groupIds":     r.GroupIds,
		"clientGroups": r.ClientGroups,
	}, nil)
}
