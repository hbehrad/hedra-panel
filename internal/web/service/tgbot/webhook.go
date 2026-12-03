package tgbot

import (
	"context"
	"errors"

	"github.com/mhsanaei/3x-ui/v3/internal/logger"
	"github.com/mymmrac/telego"
)

var telegramWebhookHandler telego.WebhookHandler

// OnReceiveWebhook is the webhook counterpart of OnReceive. Telegram posts
// updates directly to the panel, so another getUpdates instance cannot consume
// the shop callbacks first.
func (t *Tgbot) OnReceiveWebhook(webhookURL, secret string) {
	tgBotMutex.Lock()
	if botCancel != nil || isRunning {
		tgBotMutex.Unlock()
		logger.Warning("TgBot OnReceiveWebhook called while already running; ignoring.")
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	botCancel = cancel
	isRunning = true
	tgBotMutex.Unlock()

	pollBot := liveBot()
	updates, err := pollBot.UpdatesViaWebhook(ctx, func(handler telego.WebhookHandler) error {
		tgBotMutex.Lock()
		telegramWebhookHandler = handler
		tgBotMutex.Unlock()
		return nil
	}, telego.WithWebhookSet(ctx, &telego.SetWebhookParams{URL: webhookURL, SecretToken: secret}))
	if err != nil {
		logger.Error("Telegram webhook setup failed:", err)
		tgBotMutex.Lock()
		cancel()
		botCancel = nil
		isRunning = false
		tgBotMutex.Unlock()
		return
	}

	botWG.Add(1)
	logger.Info("Telegram webhook receiver started")
	go t.runUpdateHandler(pollBot, updates)
}

// HandleWebhook validates and decodes one Telegram update through telego's
// normal webhook path. The request context is detached because handlers run
// asynchronously after the HTTP response has completed.
func (t *Tgbot) HandleWebhook(ctx context.Context, data []byte) error {
	tgBotMutex.Lock()
	handler := telegramWebhookHandler
	tgBotMutex.Unlock()
	if handler == nil {
		return errors.New("telegram webhook receiver is not ready")
	}
	return handler(context.WithoutCancel(ctx), data)
}
