package balebot

import (
	"context"
	"errors"

	"github.com/mhsanaei/3x-ui/v3/internal/logger"
	"github.com/mymmrac/telego"
)

var baleWebhookHandler telego.WebhookHandler

// OnReceiveWebhook is the webhook counterpart of OnReceive. Bale posts
// updates directly to the panel, so another getUpdates instance cannot consume
// the shop callbacks first.
func (t *Balebot) OnReceiveWebhook(webhookURL, secret string) {
	tgBotMutex.Lock()
	if botCancel != nil || isRunning {
		tgBotMutex.Unlock()
		logger.Warning("BaleBot OnReceiveWebhook called while already running; ignoring.")
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	botCancel = cancel
	isRunning = true
	tgBotMutex.Unlock()

	pollBot := liveBot()
	updates, err := pollBot.UpdatesViaWebhook(ctx, func(handler telego.WebhookHandler) error {
		tgBotMutex.Lock()
		baleWebhookHandler = handler
		tgBotMutex.Unlock()
		return nil
	}, telego.WithWebhookSet(ctx, &telego.SetWebhookParams{URL: webhookURL, SecretToken: secret}))
	if err != nil {
		logger.Error("Bale webhook setup failed:", err)
		tgBotMutex.Lock()
		cancel()
		botCancel = nil
		isRunning = false
		tgBotMutex.Unlock()
		return
	}

	botWG.Add(1)
	logger.Info("Bale webhook receiver started")
	go t.runUpdateHandler(pollBot, updates)
}

// HandleWebhook validates and decodes one Bale update through telego's
// normal webhook path. The request context is detached because handlers run
// asynchronously after the HTTP response has completed.
func (t *Balebot) HandleWebhook(ctx context.Context, data []byte) error {
	tgBotMutex.Lock()
	handler := baleWebhookHandler
	tgBotMutex.Unlock()
	if handler == nil {
		return errors.New("bale webhook receiver is not ready")
	}
	return handler(context.WithoutCancel(ctx), data)
}
