package tgbot

import (
	"context"
	"errors"
	"testing"
)

func TestParseRequiredChannels(t *testing.T) {
	channels, err := parseRequiredChannels("@public, https://t.me/other\nhttps://t.me/c/123456/7, -100987654")
	if err != nil {
		t.Fatal(err)
	}
	if len(channels) != 4 {
		t.Fatalf("got %d channels, want 4: %+v", len(channels), channels)
	}
	if channels[0].ID.Username != "@public" || channels[0].URL != "https://t.me/public" {
		t.Fatalf("unexpected public channel: %+v", channels[0])
	}
	if channels[1].ID.Username != "@other" {
		t.Fatalf("unexpected Telegram link: %+v", channels[1])
	}
	if channels[2].ID.ID != -100123456 || channels[2].URL != "https://t.me/c/123456/7" {
		t.Fatalf("unexpected private link: %+v", channels[2])
	}
	if channels[3].ID.ID != -100987654 || channels[3].URL != "https://t.me/c/987654" {
		t.Fatalf("unexpected numeric channel: %+v", channels[3])
	}

	duplicates, err := parseRequiredChannels("@same,@same")
	if err != nil || len(duplicates) != 1 {
		t.Fatalf("duplicates were not removed: %+v, %v", duplicates, err)
	}
	if empty, err := parseRequiredChannels(" \n"); err != nil || len(empty) != 0 {
		t.Fatalf("empty setting should disable the requirement: %+v, %v", empty, err)
	}
	for _, invalid := range []string{"https://t.me/+invite", "not-a-channel", "@bad-name"} {
		if _, err := parseRequiredChannels(invalid); err == nil {
			t.Errorf("%q was accepted", invalid)
		}
	}
}

func TestCheckRequiredChannels(t *testing.T) {
	channels, err := parseRequiredChannels("@one,@two")
	if err != nil {
		t.Fatal(err)
	}
	probe := func(_ context.Context, channel shopRequiredChannel, userID int64) (bool, error) {
		if userID != 42 {
			t.Fatalf("user ID = %d, want 42", userID)
		}
		return channel.ID.Username == "@one", nil
	}
	missing, err := checkRequiredChannels(42, channels, probe)
	if err != nil {
		t.Fatal(err)
	}
	if len(missing) != 1 || missing[0].ID.Username != "@two" {
		t.Fatalf("missing = %+v, want only @two", missing)
	}

	probe = func(context.Context, shopRequiredChannel, int64) (bool, error) {
		return false, errors.New("bot is not an administrator")
	}
	if _, err := checkRequiredChannels(42, channels, probe); err == nil {
		t.Fatal("membership API errors must fail closed")
	}
}
