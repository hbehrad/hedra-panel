package tgbot

import (
	"testing"

	"github.com/mhsanaei/3x-ui/v3/internal/web/service"
	"github.com/mymmrac/telego"
)

// A user pastes the whole subscription URL, not the bare SubID, so every shape
// of that link must resolve to the token the panel stores.
func TestSubscriptionTokenFromInput(t *testing.T) {
	cases := map[string]string{
		"https://panel.example:2096/sub/abc123":       "abc123",
		"https://panel.example/sub/abc123/":           "abc123",
		"https://panel.example/sub/abc123?name=phone": "abc123",
		"https://panel.example/sub/abc123#frag":       "abc123",
		"  <https://panel.example/sub/abc123>  ":      "abc123",
		"panel.example/sub/abc123":                    "abc123",
		"abc123":                                      "abc123",
		"  abc123  ":                                  "abc123",
		"https://panel.example/":                      "",
		"":                                            "",
		"   ":                                         "",
	}
	for input, want := range cases {
		if got := subscriptionTokenFromInput(input); got != want {
			t.Errorf("subscriptionTokenFromInput(%q) = %q, want %q", input, got, want)
		}
	}
}

// The add-old button is the recovery path for a service an admin created without
// a Telegram id: a pasted link must bind it exactly like an invite does.
func TestShopAddOldBindsAnExistingSubscription(t *testing.T) {
	tb, _ := newInviteTgbot(t, "old@x")
	userID := int64(6060)
	t.Cleanup(func() { userStateMgr.clear(chatUser{chatID: userID, userID: userID}) })

	actor := chatUser{chatID: userID, userID: userID}
	userStateMgr.set(actor, shopAddOldState)
	tb.handleShopAddOld(&telego.Message{
		MessageID: 9,
		From:      &telego.User{ID: userID, FirstName: "Old"},
		Chat:      telego.Chat{ID: userID, Type: telego.ChatTypePrivate},
		Text:      "https://panel.example/sub/sub-invite/",
	}, actor)

	if _, exists := userStateMgr.get(actor); exists {
		t.Error("the awaiting state survived a successful claim")
	}
	records, err := (&service.ClientService{}).GetRecordsByTgID(userID)
	if err != nil {
		t.Fatal(err)
	}
	if len(records) != 1 || records[0].Email != "old@x" {
		t.Fatalf("records after add-old = %+v, want old@x bound to %d", records, userID)
	}
}

// An unrelated message must keep the flow open: the user can simply resend the
// link instead of tapping the button again.
func TestShopAddOldKeepsWaitingForALink(t *testing.T) {
	tb, calls := newScreenTgbot(t, false)
	userID := int64(6061)
	actor := chatUser{chatID: userID, userID: userID}
	t.Cleanup(func() { userStateMgr.clear(actor) })

	userStateMgr.set(actor, shopAddOldState)
	tb.handleShopAddOld(&telego.Message{
		MessageID: 10,
		From:      &telego.User{ID: userID, FirstName: "Old"},
		Chat:      telego.Chat{ID: userID, Type: telego.ChatTypePrivate},
		Text:      "سلام، لینک اشتراکم را پیدا نکردم",
	}, actor)

	if _, exists := userStateMgr.get(actor); !exists {
		t.Error("an invalid input cleared the awaiting state")
	}
	if indexOf(calls(), "sendMessage") < 0 {
		t.Error("an invalid input sent no hint")
	}
}
