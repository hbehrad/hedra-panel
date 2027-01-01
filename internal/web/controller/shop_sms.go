package controller

import (
	"crypto/subtle"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/mhsanaei/3x-ui/v3/internal/web/service"
	"github.com/mhsanaei/3x-ui/v3/internal/web/shopnotify"
)

// maxShopSMSBodyBytes bounds a forwarded bank SMS; the phone only sends a few
// hundred bytes, so a larger body is a mistake or abuse.
const maxShopSMSBodyBytes = 64 << 10

// ShopSMSController is the public webhook the owner's Android SMS forwarder
// calls. It lives outside /panel/api because the phone has no panel session or
// CSRF token: the per-shop secret token is the authentication.
type ShopSMSController struct {
	shop service.ShopService
}

func NewShopSMSController(g *gin.RouterGroup) *ShopSMSController {
	a := &ShopSMSController{}
	g.POST("/shop/sms", a.receive)
	return a
}

func (a *ShopSMSController) receive(c *gin.Context) {
	config, err := a.shop.GetConfig()
	if err != nil || !config.SmsEnabled || config.SmsToken == "" {
		c.JSON(http.StatusNotFound, gin.H{"success": false, "msg": "not found"})
		return
	}
	token := smsRequestToken(c)
	if subtle.ConstantTimeCompare([]byte(token), []byte(config.SmsToken)) != 1 {
		c.JSON(http.StatusUnauthorized, gin.H{"success": false, "msg": "invalid token"})
		return
	}

	text, sender, ok := readShopSMSBody(c)
	if !ok || strings.TrimSpace(text) == "" {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "msg": "a bank SMS text is required"})
		return
	}

	result, err := a.shop.HandleBankSMS(text, sender)
	if err != nil {
		switch {
		case errors.Is(err, service.ErrShopSMSDisabled):
			c.JSON(http.StatusNotFound, gin.H{"success": false, "msg": "not found"})
		case errors.Is(err, service.ErrShopSMSInvalid):
			c.JSON(http.StatusBadRequest, gin.H{"success": false, "msg": "a bank SMS text is required"})
		default:
			c.JSON(http.StatusInternalServerError, gin.H{"success": false, "msg": "processing failed"})
		}
		return
	}
	if result == nil || result.Receipt == nil {
		c.JSON(http.StatusInternalServerError, gin.H{"success": false, "msg": "processing failed"})
		return
	}
	if result.Outcome == service.SMSOutcomeInvalid {
		c.JSON(http.StatusUnprocessableEntity, gin.H{
			"success": false, "outcome": result.Outcome,
			"msg": "not a supported bank deposit SMS",
		})
		return
	}

	payload := gin.H{"success": true, "outcome": result.Outcome}
	if result.Order != nil {
		payload["orderId"] = result.Order.Id
	}
	if len(result.Candidates) > 0 {
		ids := make([]int, 0, len(result.Candidates))
		for _, candidate := range result.Candidates {
			ids = append(ids, candidate.Id)
		}
		payload["candidates"] = ids
	}
	c.JSON(http.StatusOK, payload)

	// A duplicate retry needs no second notification or restart. Everything
	// else reaches the buyer/admin asynchronously so the phone's request is
	// acknowledged immediately.
	if result.Outcome != service.SMSOutcomeDuplicate {
		if result.Fulfillment != nil && result.Fulfillment.NeedRestart {
			(&service.XrayService{}).SetToNeedRestart()
		}
		go shopnotify.NotifyBankSMS(result)
	}
}

func smsRequestToken(c *gin.Context) string {
	if token := strings.TrimSpace(c.GetHeader("X-Shop-Sms-Token")); token != "" {
		return token
	}
	if token := strings.TrimSpace(c.GetHeader("X-Sms-Token")); token != "" {
		return token
	}
	if token := strings.TrimSpace(c.Query("token")); token != "" {
		return token
	}
	if after, ok := strings.CutPrefix(c.GetHeader("Authorization"), "Bearer "); ok {
		return strings.TrimSpace(after)
	}
	return ""
}

func firstNonEmptySMS(values ...string) string {
	for _, value := range values {
		if trimmed := strings.TrimSpace(value); trimmed != "" {
			return value
		}
	}
	return ""
}

// readShopSMSBody accepts the shapes Android forwarder apps send: JSON with a
// text/message/body/sms field, a form field, or the raw SMS text as the body.
func readShopSMSBody(c *gin.Context) (text, sender string, ok bool) {
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, maxShopSMSBodyBytes)
	body, err := io.ReadAll(c.Request.Body)
	if err != nil {
		return "", "", false
	}
	raw := string(body)
	contentType := strings.ToLower(c.GetHeader("Content-Type"))
	switch {
	case strings.Contains(contentType, "application/json"):
		var payload struct {
			Text    string `json:"text"`
			Message string `json:"message"`
			Body    string `json:"body"`
			SMS     string `json:"sms"`
			Content string `json:"content"`
			Sender  string `json:"sender"`
			From    string `json:"from"`
		}
		if err := json.Unmarshal(body, &payload); err == nil {
			text = firstNonEmptySMS(payload.Text, payload.Message, payload.Body, payload.SMS, payload.Content)
			sender = strings.TrimSpace(firstNonEmptySMS(payload.Sender, payload.From))
			if text == "" {
				text = raw
			}
			return text, sender, true
		}
		return raw, strings.TrimSpace(c.GetHeader("X-Sms-Sender")), true
	case strings.Contains(contentType, "application/x-www-form-urlencoded"):
		values, err := url.ParseQuery(raw)
		if err == nil {
			text = firstNonEmptySMS(values.Get("text"), values.Get("message"), values.Get("body"), values.Get("sms"), values.Get("content"))
			sender = strings.TrimSpace(firstNonEmptySMS(values.Get("sender"), values.Get("from")))
			if text != "" {
				return text, sender, true
			}
		}
		return raw, strings.TrimSpace(c.GetHeader("X-Sms-Sender")), true
	default:
		return raw, strings.TrimSpace(c.GetHeader("X-Sms-Sender")), true
	}
}
