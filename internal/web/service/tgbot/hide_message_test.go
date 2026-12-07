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

// Telegram refuses some deletes; the button must still disappear and the tap
// must still be answered instead of leaving a dead control behind.
func TestHideFallsBackToClearingTheKeyboard(t *testing.T) {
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

	if indexOf(calls(), "editMessageReplyMarkup") < 0 {
		t.Errorf("calls = %v, want a keyboard clear after a failed delete", methods(calls()))
	}
	if indexOf(calls(), "answerCallbackQuery") < 0 {
		t.Error("a failed delete left the tap unanswered")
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
