package tgbot

import (
	"testing"

	"github.com/mymmrac/telego"
)

// A shared (inline) result cannot be deleted by the bot, but its hide button
// still has to go: the keyboard is cleared and the tap is answered.
func TestHideClearsAnInlineMessageKeyboard(t *testing.T) {
	srv, calls := recordingServer(t, false, map[string]any{
		"editMessageReplyMarkup": map[string]any{"ok": true, "result": true},
	})
	swapTestBot(t, srv.URL)
	t.Cleanup(srv.Close)
	tb := &Tgbot{}

	tb.hideMessage(&telego.CallbackQuery{ID: "q-inline", InlineMessageID: "inline-1"})

	if indexOf(calls(), "deleteMessage") >= 0 {
		t.Error("hide tried to delete an inline message")
	}
	if indexOf(calls(), "editMessageReplyMarkup") < 0 {
		t.Errorf("calls = %v, want an editMessageReplyMarkup", methods(calls()))
	}
	if indexOf(calls(), "answerCallbackQuery") < 0 {
		t.Error("an inline hide left the tap unanswered")
	}
}

// Past the 48-hour deletion window Telegram refuses the delete, but the bot's
// own message can still be edited: its body must not stay visible.
func TestHideReplacesTheBodyWhenDeleteFails(t *testing.T) {
	srv, calls := recordingServer(t, false, map[string]any{
		"deleteMessage": map[string]any{"ok": false, "error_code": 400, "description": "Bad Request: message can't be deleted"},
	})
	swapTestBot(t, srv.URL)
	t.Cleanup(srv.Close)
	tb := &Tgbot{}

	tb.hideMessage(&telego.CallbackQuery{
		ID:      "q-old",
		Message: &telego.Message{MessageID: 77, Chat: telego.Chat{ID: 5}},
	})

	got := calls()
	if indexOf(got, "editMessageText") < 0 {
		t.Fatalf("calls = %v, want the body replaced after a failed delete", methods(got))
	}
	for _, call := range got {
		if call.Method != "editMessageText" {
			continue
		}
		if call.text() != hiddenMessageText {
			t.Errorf("hidden text = %q, want %q", call.text(), hiddenMessageText)
		}
		if markup, ok := call.Payload["reply_markup"].(map[string]any); ok {
			if rows, ok := markup["inline_keyboard"].([]any); ok && len(rows) != 0 {
				t.Errorf("reply_markup = %v, want an empty keyboard", call.Payload["reply_markup"])
			}
		}
	}
	if indexOf(got, "answerCallbackQuery") < 0 {
		t.Error("a failed delete left the tap unanswered")
	}
}

// Media messages cannot be edited as text; their caption is the hideable part.
func TestHideReplacesTheCaptionWhenTextEditFails(t *testing.T) {
	srv, calls := recordingServer(t, false, map[string]any{
		"deleteMessage":   map[string]any{"ok": false, "error_code": 400, "description": "Bad Request: message can't be deleted"},
		"editMessageText": map[string]any{"ok": false, "error_code": 400, "description": "Bad Request: there is no text in the message to edit"},
	})
	swapTestBot(t, srv.URL)
	t.Cleanup(srv.Close)
	tb := &Tgbot{}

	tb.hideMessage(&telego.CallbackQuery{
		ID:      "q-photo",
		Message: &telego.Message{MessageID: 78, Chat: telego.Chat{ID: 5}},
	})

	got := calls()
	if indexOf(got, "editMessageCaption") < 0 {
		t.Fatalf("calls = %v, want the caption replaced after a failed text edit", methods(got))
	}
	if indexOf(got, "answerCallbackQuery") < 0 {
		t.Error("a failed text edit left the tap unanswered")
	}
}

// A message the bot cannot edit at all (e.g. a forwarded copy) can at least
// lose its keyboard, and the tap still has to be answered.
func TestHideClearsTheKeyboardWhenTheBodyCannotBeEdited(t *testing.T) {
	denied := map[string]any{"ok": false, "error_code": 400, "description": "Bad Request: message can't be edited"}
	srv, calls := recordingServer(t, false, map[string]any{
		"deleteMessage":          denied,
		"editMessageText":        denied,
		"editMessageCaption":     denied,
		"editMessageReplyMarkup": map[string]any{"ok": true, "result": true},
	})
	swapTestBot(t, srv.URL)
	t.Cleanup(srv.Close)
	tb := &Tgbot{}

	tb.hideMessage(&telego.CallbackQuery{
		ID:      "q-forward",
		Message: &telego.Message{MessageID: 79, Chat: telego.Chat{ID: 5}},
	})

	if indexOf(calls(), "editMessageReplyMarkup") < 0 {
		t.Errorf("calls = %v, want a keyboard clear when the body cannot be edited", methods(calls()))
	}
	if indexOf(calls(), "answerCallbackQuery") < 0 {
		t.Error("an uneditable hide left the tap unanswered")
	}
}

// Strangers are normally refused, but hide and the add-old prompt expose
// nothing: both only act on what the sender already holds.
func TestGateCallbackAdmitsStrangersToHideAndAddOld(t *testing.T) {
	tb, calls := newLevelTgbot(t)
	for _, data := range []string{cbHide, shopCallbackAddOld} {
		query := &telego.CallbackQuery{ID: "q1", From: telego.User{ID: 777}, Data: data}
		if isAdmin, ok := tb.gateCallback(query); !ok || isAdmin {
			t.Errorf("gateCallback(%q) = (%v, %v), want (false, true)", data, isAdmin, ok)
		}
	}
	if n := calls("answerCallbackQuery"); n != 0 {
		t.Errorf("answerCallbackQuery calls = %d, want 0: both taps are handled, not refused", n)
	}
}
