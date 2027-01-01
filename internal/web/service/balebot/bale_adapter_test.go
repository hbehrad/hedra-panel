package balebot

import (
	"encoding/json"
	"strings"
	"testing"

	ta "github.com/mymmrac/telego/telegoapi"
)

func TestPlaceholderTokenSatisfiesTelegoRegexp(t *testing.T) {
	if !placeholderTokenRegexp.MatchString(balePlaceholderToken) {
		t.Fatalf("placeholder token %q does not match telego's validation regexp", balePlaceholderToken)
	}
}

func TestRewriteBaleURL(t *testing.T) {
	const base = "https://tapi.bale.ai"
	const token = "123456:REALBALETOKEN"

	tests := []struct {
		name string
		url  string
		want string
	}{
		{
			name: "api method",
			url:  "https://api.telegram.org" + baleTokenPrefix() + "/sendMessage",
			want: base + "/bot" + token + "/sendMessage",
		},
		{
			name: "api method with custom base",
			url:  "https://example.test" + baleTokenPrefix() + "/getMe",
			want: base + "/bot" + token + "/getMe",
		},
		{
			name: "file download",
			url:  "https://api.telegram.org/file" + baleTokenPrefix() + "/photos/file_1.jpg",
			want: base + "/file/bot" + token + "/photos/file_1.jpg",
		},
		{
			name: "unknown shape untouched",
			url:  "https://api.telegram.org/unknown",
			want: "https://api.telegram.org/unknown",
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			got := rewriteBaleURL(test.url, base, token)
			if got != test.want {
				t.Fatalf("rewriteBaleURL(%q) = %q, want %q", test.url, got, test.want)
			}
		})
	}
}

func TestBaleFileDownloadURL(t *testing.T) {
	got := BaleFileDownloadURL("https://tapi.bale.ai/", "tok", "docs/file_1.pdf")
	if got != "https://tapi.bale.ai/file/bottok/docs/file_1.pdf" {
		t.Fatalf("BaleFileDownloadURL = %q", got)
	}
}

func TestHTMLToBaleMarkdown(t *testing.T) {
	tests := []struct {
		name  string
		input string
		want  string
	}{
		{
			name:  "bold gets surrounding spaces",
			input: "<b>hello</b> world",
			want:  "*hello* world",
		},
		{
			name:  "italic gets surrounding spaces",
			input: "say _this_ <i>now</i>",
			want:  "say _this_ _now_",
		},
		{
			name:  "code keeps backticks",
			input: "id: <code>42</code>",
			want:  "id: `42`",
		},
		{
			name:  "pre becomes fenced block",
			input: "<pre>line1\nline2</pre>",
			want:  "```\nline1\nline2\n```",
		},
		{
			name:  "link becomes markdown link",
			input: `<a href="https://bale.ai">Bale</a>`,
			want:  "[Bale](https://bale.ai)",
		},
		{
			name:  "entities are unescaped",
			input: "<b>5 &lt; 6</b>",
			want:  "*5 < 6*",
		},
		{
			name:  "underline and spoiler keep text",
			input: "<u>kept</u> <span class=\"tg-spoiler\">hidden</span>",
			want:  "kept hidden",
		},
		{
			name:  "plain text passes through",
			input: "just text",
			want:  "just text",
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			got := htmlToBaleMarkdown(test.input)
			if got != test.want {
				t.Fatalf("htmlToBaleMarkdown(%q) = %q, want %q", test.input, got, test.want)
			}
		})
	}
}

func TestTransformBaleBodyStripsTelegramOnlyFields(t *testing.T) {
	body := map[string]any{
		"chat_id":      float64(123),
		"text":         "<b>hi</b>",
		"parse_mode":   "HTML",
		"secret_token": "abc",
		"reply_markup": map[string]any{
			"inline_keyboard": []any{
				[]any{
					map[string]any{"text": "ok", "callback_data": "shop_buy"},
				},
			},
		},
	}
	transformBaleBody(body)

	if _, ok := body["parse_mode"]; ok {
		t.Error("parse_mode was not stripped")
	}
	if _, ok := body["secret_token"]; ok {
		t.Error("secret_token was not stripped")
	}
	if text, _ := body["text"].(string); text != "*hi*" {
		t.Errorf("text = %q, want *hi*", text)
	}
}

func TestBaleRequestConstructorJSON(t *testing.T) {
	constructor := &baleRequestConstructor{inner: ta.DefaultConstructor{}}
	data, err := constructor.JSONRequest(map[string]any{
		"chat_id":    42,
		"text":       "<i>ital</i>",
		"parse_mode": "HTML",
	})
	if err != nil {
		t.Fatal(err)
	}
	var body map[string]any
	if err := json.Unmarshal(data.BodyRaw, &body); err != nil {
		t.Fatal(err)
	}
	if _, ok := body["parse_mode"]; ok {
		t.Error("parse_mode survived serialization")
	}
	if text, _ := body["text"].(string); !strings.Contains(text, "_ital_") {
		t.Errorf("text = %q, want it to contain _ital_", text)
	}
}
