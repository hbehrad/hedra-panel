package balebot

import (
	"context"
	"errors"
	"html"
	"strings"
	"sync"
	"time"

	"github.com/mhsanaei/3x-ui/v3/internal/logger"

	"github.com/mymmrac/telego"
	"github.com/mymmrac/telego/telegoapi"
	tu "github.com/mymmrac/telego/telegoutil"
)

// botCaptionLimit is Telegram's caption ceiling; a longer caption is a hard API
// error, so a screen pages its body instead of risking a lost render.
const botCaptionLimit = 1024

type screenDelivery uint8

const (
	screenEditOrReplace screenDelivery = iota
	screenSendNew
)

// screen is the bot's chat surface: callbacks edit its caption and keyboard,
// while typed commands replace it with a newly sent menu.
type screen struct {
	msgID int
	kind  string
	// root marks a screen that IS the viewer's top level: it must not offer a
	// back button, because there is nothing above it to go back to.
	root bool
	// qrPicture is the sheet of QR codes a "qr" screen shows instead of the
	// shared avatar: a code belongs to one client, so it is rendered per screen.
	qrPicture *telego.InputFile
	// qrSource is the subscription URL the sheet was built from.
	qrSource string
	// attachment is a picture built for this one screen (a QR). It is uploaded
	// on send and remembered by content, so an edit reuses the same picture.
	attachment *telego.InputFile
	photo      string // file_id to reuse for an edit; empty means upload or text
	hasPhoto   bool   // whether the tracked message carries a picture
	header     string
	body       string
	pages      []string
	page       int
	rows       [][]telego.InlineKeyboardButton
	markup     *telego.InlineKeyboardMarkup
	text       string
	pageMax    int
}

// screenStore keeps the live screen per chat. The msgID inside it belongs to
// that chat, so a stale keyboard cannot address another chat's screen. It also
// tracks temporary shop messages (Stars invoices, notices) so leaving the shop
// can remove the clutter they would otherwise leave in the chat.
type screenStore struct {
	mu        sync.Mutex
	chats     map[int64]*screen
	transient map[int64][]int
}

const maxTransientMessages = 25

var screens = &screenStore{chats: map[int64]*screen{}, transient: map[int64][]int{}}

// addTransient remembers a bot message that belongs to the current shop step
// and should disappear once the buyer navigates away.
func (s *screenStore) addTransient(chatID int64, msgID int) {
	if msgID == 0 {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.transient == nil {
		s.transient = map[int64][]int{}
	}
	ids := append(s.transient[chatID], msgID)
	if len(ids) > maxTransientMessages {
		ids = ids[len(ids)-maxTransientMessages:]
	}
	s.transient[chatID] = ids
}

// takeTransient hands back and forgets every temporary message for a chat.
func (s *screenStore) takeTransient(chatID int64) []int {
	s.mu.Lock()
	defer s.mu.Unlock()
	ids := s.transient[chatID]
	delete(s.transient, chatID)
	return ids
}

func (s *screenStore) get(chatID int64) (*screen, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	sc, ok := s.chats[chatID]
	return sc, ok
}

func (s *screenStore) put(chatID int64, sc *screen) {
	s.mu.Lock()
	s.chats[chatID] = sc
	s.mu.Unlock()
}

func (s *screenStore) clear(chatID int64) {
	s.mu.Lock()
	delete(s.chats, chatID)
	s.mu.Unlock()
}

func (s *screenStore) reset() {
	s.mu.Lock()
	s.chats = map[int64]*screen{}
	s.transient = map[int64][]int{}
	s.mu.Unlock()
}

// newScreen assembles a screen: breadcrumb header, body paged into
// caption-sized chunks, and the caller's keyboard rows.

// rootScreen builds the viewer's own top level, so the way-out invariant does
// not apply: a back button there would lead to the same screen.
func (t *Balebot) rootScreen(kind, body string, rows ...[]telego.InlineKeyboardButton) *screen {
	sc := t.newScreen(kind, body, append(rows, t.backRow())...)
	sc.root = true
	sc.rows = stripWayOut(sc.rows)
	if sc.markup != nil {
		sc.markup = tu.InlineKeyboard(sc.rows...)
	}
	return sc
}

// stripWayOut removes the home row. Used only when building a root screen, where
// a way out would be a link to itself.
func stripWayOut(rows [][]telego.InlineKeyboardButton) [][]telego.InlineKeyboardButton {
	out := make([][]telego.InlineKeyboardButton, 0, len(rows))
	for _, row := range rows {
		kept := make([]telego.InlineKeyboardButton, 0, len(row))
		for _, btn := range row {
			if btn.CallbackData != cbHome {
				kept = append(kept, btn)
			}
		}
		if len(kept) > 0 {
			out = append(out, kept)
		}
	}
	return out
}

func (t *Balebot) newScreen(kind, body string, rows ...[]telego.InlineKeyboardButton) *screen {
	// One header builder for every screen, so none can open as a dead end.
	// Terminal callbacks beyond "home" are registered by the caller.
	rows = t.ensureWayOut(rows)
	header := ""
	if kind == "shop" {
		header = "<b>" + html.EscapeString(t.shopDisplayName()) + "</b>\r\n"
	} else if crumb := t.breadcrumb(kind); crumb != "" {
		header = "<b>" + crumb + "</b>\r\n"
	}
	// Bodies arrive with either line ending; paging splits on CRLF, so a body
	// built with bare LF would silently stay one over-long page.
	body = strings.ReplaceAll(body, "\r\n", "\n")
	body = strings.ReplaceAll(body, "\n", "\r\n")
	pages := pageMessage(body, botCaptionLimit-len(header))
	if len(pages) == 0 {
		pages = []string{""}
	}
	return &screen{kind: kind, header: header, body: body, pages: pages, rows: rows, pageMax: len(pages)}
}

// renderScreen edits the current menu unless a command requests a new message.
// A typed command must not depend on the old message still being visible.
func (t *Balebot) renderScreen(chatID int64, sc *screen, delivery ...screenDelivery) {
	if sc == nil || liveBot() == nil {
		return
	}
	// A QR screen carries its own picture: the codes being shown are what the
	// screen was opened for, and a file beside it is just clutter.
	if sc.qrPicture != nil {
		sc.hasPhoto, sc.attachment = true, sc.qrPicture
	} else {
		t.attachArt(sc)
	}
	sc.text = sc.header + sc.pages[min(sc.page, len(sc.pages)-1)]
	rows := sc.rows
	if row := t.pagerRow(sc); row != nil {
		rows = append(append([][]telego.InlineKeyboardButton{}, sc.rows...), row)
	}
	sc.markup = tu.InlineKeyboard(rows...)

	sendNew := len(delivery) > 0 && delivery[0] == screenSendNew
	if prev, ok := t.screens().get(chatID); !sendNew && ok && prev.msgID != 0 {
		if t.editScreen(chatID, prev, sc) {
			sc.msgID = prev.msgID
			t.screens().put(chatID, sc)
			return
		}
	}
	t.replaceScreen(chatID, sc)
}

// attachArt is a no-op on Bale: the platform has no getUserProfilePhotos and
// no editMessageMedia, so screens stay plain text messages. QR/attachment
// screens still send their picture through SendPhoto, which Bale supports.
func (t *Balebot) attachArt(sc *screen) {}

// screens keeps one call site for the store, so a test can swap it.
func (t *Balebot) screens() *screenStore { return screens }

// editScreen edits the tracked message into the new screen. false means the
// caller must replace it: the message is gone, too old, or of another type.
func (t *Balebot) editScreen(chatID int64, prev *screen, next *screen) bool {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	var err error
	switch {
	case next.hasPhoto || next.attachment != nil:
		if !prev.hasPhoto && prev.attachment == nil {
			// Bale has no editMessageMedia: a text message cannot become a
			// photo one, so let the caller replace it instead.
			return false
		}
		_, err = requestScreenPhoto(next, func(photo telego.InputFile) (*telego.Message, error) {
			return liveBot().EditMessageMedia(ctx, &telego.EditMessageMediaParams{
				ChatID: tu.ID(chatID), MessageID: prev.msgID,
				Media:       &telego.InputMediaPhoto{Type: "photo", Media: photo, Caption: next.text, ParseMode: "HTML"},
				ReplyMarkup: next.markup,
			})
		})
	case prev.hasPhoto:
		// A photo message cannot become a text one: drop the picture and let
		// its caption carry the screen.
		_, err = liveBot().EditMessageCaption(ctx, &telego.EditMessageCaptionParams{
			ChatID: tu.ID(chatID), MessageID: prev.msgID,
			Caption: next.text, ParseMode: "HTML", ReplyMarkup: next.markup,
		})
	default:
		_, err = liveBot().EditMessageText(ctx, &telego.EditMessageTextParams{
			ChatID:      tu.ID(chatID),
			MessageID:   prev.msgID,
			Text:        next.text,
			ParseMode:   "HTML",
			ReplyMarkup: next.markup,
		})
	}
	if err == nil || isTelegramNotModifiedError(err) {
		return true
	}
	logger.Debug("Screen not editable, replacing:", err)
	return false
}

// replaceScreen sends the new screen BEFORE deleting the old one: with a slow
// send, delete-first leaves the chat empty and reads as broken.
func (t *Balebot) replaceScreen(chatID int64, sc *screen) int {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	prev, hadPrev := t.screens().get(chatID)
	var sent *telego.Message
	var err error
	switch {
	case sc.hasPhoto || sc.attachment != nil:
		sent, err = requestScreenPhoto(sc, func(photo telego.InputFile) (*telego.Message, error) {
			return liveBot().SendPhoto(ctx, &telego.SendPhotoParams{
				ChatID: tu.ID(chatID), MessageThreadID: adminTopic(chatID), Photo: photo,
				Caption: sc.text, ParseMode: "HTML", ReplyMarkup: sc.markup,
			})
		})
	default:
		sent, err = liveBot().SendMessage(ctx, &telego.SendMessageParams{
			ChatID: tu.ID(chatID), MessageThreadID: adminTopic(chatID), Text: sc.text, ParseMode: "HTML", ReplyMarkup: sc.markup,
		})
	}
	if err != nil {
		logger.Warning("Failed to send a screen:", err)
		return 0
	}
	if hadPrev && prev.msgID != 0 && !t.deleteOwnMessage(chatID, prev.msgID) {
		t.editMessageCallbackTgBot(chatID, prev.msgID, &telego.InlineKeyboardMarkup{
			InlineKeyboard: [][]telego.InlineKeyboardButton{},
		})
	}
	sc.msgID = sent.MessageID
	// Telegram hands back the file_id of the uploaded tile: remembering it keeps
	// every later edit a cheap media edit instead of another upload.
	if sc.hasPhoto && sc.photo == "" && len(sent.Photo) > 0 {
		sc.photo = sent.Photo[len(sent.Photo)-1].FileID
		cacheArtFileID(sc.kind, sc.photo)
	}
	t.screens().put(chatID, sc)
	return sent.MessageID
}

// Only a rejected cached decoration gets one upload retry; QR pictures remain intact.
// The cache is invalidated only after the same caption and keyboard succeed without that id.
func requestScreenPhoto(sc *screen, request func(telego.InputFile) (*telego.Message, error)) (*telego.Message, error) {
	var photo telego.InputFile
	switch {
	case sc.hasPhoto && sc.photo != "":
		photo = tu.FileFromID(sc.photo)
	case sc.attachment != nil:
		photo = *sc.attachment
	default:
		var ok bool
		photo, ok = artUpload(sc.kind)
		if !ok {
			return nil, errors.New("screen artwork is unavailable")
		}
	}
	sent, err := request(photo)
	var apiErr *telegoapi.Error
	if err == nil || sc.photo == "" || sc.qrPicture != nil || sc.attachment != nil ||
		!errors.As(err, &apiErr) || apiErr.ErrorCode != 400 || isTelegramNotModifiedError(err) {
		return sent, err
	}
	upload, ok := artUpload(sc.kind)
	if !ok {
		return sent, err
	}
	sent, err = request(upload)
	if err != nil {
		return sent, err
	}
	rejectArtFileID(sc.photo)
	sc.photo = ""
	if sent != nil && len(sent.Photo) > 0 {
		sc.photo = sent.Photo[len(sent.Photo)-1].FileID
		cacheArtFileID(sc.kind, sc.photo)
	}
	return sent, nil
}

// ensureBackRow guarantees every screen can be left (a screen with only its own
// actions traps the user) and checks by callback, not label.

// wayOutNotes are callbacks that already return to a root menu, so a screen
// carrying one must not gain a second, confusing back row.
var wayOutNotes = []string{cbHome}

// terminalCallbacks extends wayOutNotes: an engine may register the callbacks
// its own root menu answers to. Guarded because tests and the panel install in.
var (
	terminalCallbacksMu sync.RWMutex
	terminalCallbacks   []string
)

func registerTerminalCallbacks(data ...string) {
	terminalCallbacksMu.Lock()
	terminalCallbacks = append(terminalCallbacks, data...)
	terminalCallbacksMu.Unlock()
}

// hasWayOut reports whether any button on the screen is a route back to a root
// menu, so that a screen offering one is not a dead end.
func hasWayOut(rows [][]telego.InlineKeyboardButton) bool {
	terminalCallbacksMu.RLock()
	known := append(append([]string{}, wayOutNotes...), terminalCallbacks...)
	terminalCallbacksMu.RUnlock()
	for _, row := range rows {
		for _, btn := range row {
			for _, want := range known {
				if btn.CallbackData == want {
					return true
				}
			}
		}
	}
	return false
}

// ensureWayOut appends the home row to a screen that offers no exit. This is
// the one place screens are built, so no new screen can forget it.
func (t *Balebot) ensureWayOut(rows [][]telego.InlineKeyboardButton) [][]telego.InlineKeyboardButton {
	if hasWayOut(rows) {
		return rows
	}
	return append(append([][]telego.InlineKeyboardButton{}, rows...), t.backRow())
}

// breadcrumb names the screen's place in the tree, so a user who was away can
// see where a stale keyboard left them.
func (t *Balebot) breadcrumb(kind string) string {
	key := "tgbot.screens." + kind
	crumb := t.I18nBot(key)
	if crumb == "" || crumb == key {
		return ""
	}
	return t.I18nBot("tgbot.screens.panel") + " › " + crumb
}

// pagerRow adds the page controls when the body did not fit one caption; the
// arrows are callback data, never a bare icon-only target.
func (t *Balebot) pagerRow(sc *screen) []telego.InlineKeyboardButton {
	if sc.pageMax <= 1 {
		return nil
	}
	prev := tu.InlineKeyboardButton("‹").WithCallbackData("pg:prev")
	if sc.page <= 0 {
		prev = tu.InlineKeyboardButton("·").WithCallbackData("pg:none")
	}
	next := tu.InlineKeyboardButton("›").WithCallbackData("pg:next")
	if sc.page >= sc.pageMax-1 {
		next = tu.InlineKeyboardButton("·").WithCallbackData("pg:none")
	}
	return tu.InlineKeyboardRow(prev, tu.InlineKeyboardButton(t.pageLabel(sc.page, sc.pageMax)).WithCallbackData("pg:none"), next)
}

// pageLabel renders "Стр. 2 из 5" through the locale, never a raw "2/5".
func (t *Balebot) pageLabel(page, pages int) string {
	return t.I18nBot("tgbot.buttons.page", "Page=="+itoa(page+1), "Pages=="+itoa(pages))
}

// showPage re-renders the stored screen at another page of its body.
func (t *Balebot) showPage(chatID int64, page int) {
	sc, ok := t.screens().get(chatID)
	if !ok || sc.pageMax <= 1 || page < 0 || page >= sc.pageMax {
		return
	}
	sc.page = page
	sc.pages = pageMessage(sc.body, botCaptionLimit-len(sc.header))
	t.renderScreen(chatID, sc)
}

// deleteScreenMessage is best effort: the user may have removed the screen, or
// Telegram may refuse past the 48-hour window. Neither is worth operator noise.
func (t *Balebot) deleteScreenMessage(chatID int64, msgID int) { t.deleteOwnMessage(chatID, msgID) }

// deleteIncoming removes a message the user sent: the wizard's text replies and
// the pilot taps must not pile up in the chat.
func (t *Balebot) deleteIncoming(message *telego.Message) {
	if message == nil || liveBot() == nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	if err := liveBot().DeleteMessage(ctx, &telego.DeleteMessageParams{ChatID: tu.ID(message.Chat.ID), MessageID: message.MessageID}); err != nil {
		logger.Debug("Cannot delete a user message:", err)
	}
}

// deleteIncomingID removes one of the user's own messages by id, for flows that
// hold ids rather than message structs (the broadcast's composing messages).
func (t *Balebot) deleteIncomingID(chatID int64, messageID int) {
	if messageID == 0 {
		return
	}
	t.deleteOwnMessage(chatID, messageID)
}

// cleanupShopMessages removes the temporary messages a shop step left behind
// (a Stars invoice, "not confirmed" notices) once the buyer navigates away.
// When Telegram refuses deletion past its 48-hour window, the content and its
// buttons are still taken away so a stale invoice cannot be paid by mistake.
func (t *Balebot) cleanupShopMessages(chatID int64) {
	for _, msgID := range t.screens().takeTransient(chatID) {
		if t.deleteOwnMessage(chatID, msgID) {
			continue
		}
		t.hideMessageContent(chatID, msgID)
		t.clearMessageKeyboard(chatID, msgID)
	}
}

// deleteOwnMessage reports whether a message was removed. Failures are expected
// when it is already gone or outside Telegram's deletion window.
func (t *Balebot) deleteOwnMessage(chatID int64, msgID int) bool {
	b := liveBot()
	if msgID == 0 || b == nil {
		return false
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	if err := b.DeleteMessage(ctx, &telego.DeleteMessageParams{ChatID: tu.ID(chatID), MessageID: msgID}); err != nil {
		logger.Debug("Cannot delete a bot message:", err)
		return false
	}
	return true
}

// hiddenMessageText marks a message Telegram would not delete. Editing a bot's
// own message has no 48-hour window, so the body can still be taken away.
const hiddenMessageText = "🙈"

// hideMessageContent replaces a message's text or caption when Telegram refuses
// to delete it: the deletion window is 48 hours for every bot, while editing a
// bot's own message has no such limit. The keyboard is cleared in the same call,
// so the tapped control never survives a refused delete. It reports whether the
// message was changed.
func (t *Balebot) hideMessageContent(chatID int64, msgID int) bool {
	b := liveBot()
	if msgID == 0 || b == nil {
		return false
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	empty := &telego.InlineKeyboardMarkup{}
	_, err := b.EditMessageText(ctx, &telego.EditMessageTextParams{
		ChatID: tu.ID(chatID), MessageID: msgID, Text: hiddenMessageText, ReplyMarkup: empty,
	})
	if err == nil || isTelegramNotModifiedError(err) {
		return true
	}
	logger.Debug("Cannot hide a bot message text:", err)
	// Media messages keep their content in the caption; dropping it still takes
	// the notification's text away, even though the attachment itself remains.
	_, err = b.EditMessageCaption(ctx, &telego.EditMessageCaptionParams{
		ChatID: tu.ID(chatID), MessageID: msgID, Caption: hiddenMessageText, ReplyMarkup: empty,
	})
	if err == nil || isTelegramNotModifiedError(err) {
		return true
	}
	logger.Debug("Cannot hide a bot message caption:", err)
	return false
}

// clearMessageKeyboard drops one message's inline buttons without touching its
// text: the fallback for a message Telegram refuses to delete. It reports
// whether Telegram accepted the keyboard edit.
func (t *Balebot) clearMessageKeyboard(chatID int64, msgID int) bool {
	b := liveBot()
	if msgID == 0 || b == nil {
		return false
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	if _, err := b.EditMessageReplyMarkup(ctx, &telego.EditMessageReplyMarkupParams{
		ChatID: tu.ID(chatID), MessageID: msgID, ReplyMarkup: &telego.InlineKeyboardMarkup{},
	}); err != nil {
		if isTelegramNotModifiedError(err) {
			return true
		}
		logger.Debug("Cannot clear a bot message keyboard:", err)
		return false
	}
	return true
}

// clearInlineKeyboard drops the buttons of an inline (shared) message, which a
// bot cannot delete at all.
func (t *Balebot) clearInlineKeyboard(inlineMessageID string) {
	b := liveBot()
	if inlineMessageID == "" || b == nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	if _, err := b.EditMessageReplyMarkup(ctx, &telego.EditMessageReplyMarkupParams{
		InlineMessageID: inlineMessageID, ReplyMarkup: &telego.InlineKeyboardMarkup{},
	}); err != nil && !isTelegramNotModifiedError(err) {
		logger.Debug("Cannot clear an inline message keyboard:", err)
	}
}

// hideButton is the keyboard of a non-screen message: one tap clears it.
func (t *Balebot) hideButton() *telego.InlineKeyboardMarkup {
	return hideButtonMarkup()
}

// hideButtonMarkup is the hide keyboard for callers with no Balebot (e.g. a
// broadcast copy); the label falls back to English when the key cannot resolve.
func hideButtonMarkup() *telego.InlineKeyboardMarkup {
	label := (&Balebot{}).I18nBot("tgbot.buttons.hide")
	if strings.TrimSpace(label) == "" {
		label = "🙈 Hide"
	}
	return tu.InlineKeyboard(tu.InlineKeyboardRow(
		tu.InlineKeyboardButton(label).WithCallbackData("hide"),
	))
}

// answerSilent acknowledges a callback without a toast, for taps whose only
// effect is visible in the message itself.
func (t *Balebot) answerSilent(callbackID string) {
	if liveBot() == nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	if err := liveBot().AnswerCallbackQuery(ctx, &telego.AnswerCallbackQueryParams{CallbackQueryID: callbackID}); err != nil {
		logger.Debug("Answer callback query failed:", err)
	}
}

func itoa(v int) string {
	if v == 0 {
		return "0"
	}
	neg := v < 0
	if neg {
		v = -v
	}
	var buf [20]byte
	i := len(buf)
	for v > 0 {
		i--
		buf[i] = byte('0' + v%10)
		v /= 10
	}
	if neg {
		i--
		buf[i] = '-'
	}
	return string(buf[i:])
}

// I18nBotStatic is gone; labels are built on the Balebot receiver.
