package balebot

import (
	"context"
	"encoding/json"
	"fmt"
	"html"
	"regexp"
	"strings"

	ta "github.com/mymmrac/telego/telegoapi"
)

// Bale speaks the Telegram Bot API HTTP dialect, but with a different base URL,
// a different token shape, Markdown-only message text, and a smaller method
// subset. telego validates its token against Telegram's shape and always posts
// JSON to <api>/bot<token>/<method>, so the bot is created with a placeholder
// token and every request is rewritten here:
//
//   - the URL is rewritten to the Bale base URL and the real Bale token,
//   - the JSON body loses parse_mode (Bale has no HTML parse mode),
//   - HTML text/caption is converted to Bale's Markdown,
//   - Telegram-only fields (secret_token, request_users, …) are stripped.
//
// The placeholder only has to satisfy telego's token regexp; it never leaves
// the process because the caller replaces the whole path prefix.
const (
	// balePlaceholderToken matches telego's ^\d+:[\w-]{35}$ validation.
	balePlaceholderToken = "1234567890:baleapitokenplaceholder000000000000"
	// BaleAPIServer is the default Bale bot API base URL.
	BaleAPIServer = "https://tapi.bale.ai"
)

var (
	_                      ta.Caller             = (*baleCaller)(nil)
	_                      ta.RequestConstructor = (*baleRequestConstructor)(nil)
	placeholderTokenRegexp                       = regexp.MustCompile(`^\d+:[\w-]{35}$`)
)

// baleTokenPrefix returns the URL path prefix telego builds for the placeholder
// bot, e.g. "/bot1234567890:baleapitokenplaceholder00000000000".
func baleTokenPrefix() string {
	return "/bot" + balePlaceholderToken
}

// baleCaller rewrites every telego request URL to the real Bale endpoint.
// telego calls Call with url = apiURL + "/bot" + placeholderToken + "/" + method,
// so swapping the prefix swaps both the server and the token.
type baleCaller struct {
	inner     ta.Caller
	apiBase   string
	realToken string
}

func (c *baleCaller) Call(ctx context.Context, url string, data *ta.RequestData) (*ta.Response, error) {
	rewritten := rewriteBaleURL(url, c.apiBase, c.realToken)
	return c.inner.Call(ctx, rewritten, data)
}

// rewriteBaleURL maps a Telegram-shaped API or file URL onto Bale. telego
// builds "<api>/bot<placeholder>/<method>", so the placeholder prefix is
// swapped for the real Bale token on the configured base. Unknown shapes are
// returned untouched so a future telego path degrades visibly.
func rewriteBaleURL(url, apiBase, realToken string) string {
	base := strings.TrimRight(apiBase, "/")
	// File downloads use /file/bot<token>/<path>. This must be checked first:
	// the file URL also contains the plain /bot<token> prefix as a substring.
	filePrefix := "/file" + baleTokenPrefix()
	if idx := strings.Index(url, filePrefix); idx >= 0 {
		return base + "/file/bot" + realToken + url[idx+len(filePrefix):]
	}
	prefix := baleTokenPrefix()
	if idx := strings.Index(url, prefix); idx >= 0 {
		return base + "/bot" + realToken + url[idx+len(prefix):]
	}
	return url
}

// BaleFileDownloadURL builds the Bale file download URL for a file path.
func BaleFileDownloadURL(apiBase, realToken, filePath string) string {
	return strings.TrimRight(apiBase, "/") + "/file/bot" + realToken + "/" + strings.TrimPrefix(filePath, "/")
}

// baleRequestConstructor strips Telegram-only parameters and converts HTML
// message text into Bale's Markdown before the body is serialized.
type baleRequestConstructor struct {
	inner ta.RequestConstructor
}

func (c *baleRequestConstructor) JSONRequest(parameters any) (*ta.RequestData, error) {
	data, err := c.inner.JSONRequest(parameters)
	if err != nil {
		return nil, err
	}
	if len(data.BodyRaw) == 0 {
		return data, nil
	}
	var body map[string]any
	if err := json.Unmarshal(data.BodyRaw, &body); err != nil {
		// Not a JSON object (should not happen); send as-is.
		return data, nil
	}
	transformBaleBody(body)
	encoded, err := json.Marshal(body)
	if err != nil {
		return nil, fmt.Errorf("encode bale json: %w", err)
	}
	data.BodyRaw = encoded
	return data, nil
}

func (c *baleRequestConstructor) MultipartRequest(parameters map[string]string, filesParameters map[string]ta.NamedReader) (*ta.RequestData, error) {
	// Bale file upload accepts multipart like Telegram; only the fields that
	// Bale does not know are removed.
	cleaned := make(map[string]string, len(parameters))
	for key, value := range parameters {
		if isBaleUnsupportedField(key) {
			continue
		}
		cleaned[key] = value
	}
	return c.inner.MultipartRequest(cleaned, filesParameters)
}

// isBaleUnsupportedField reports top-level (or multipart) parameter names the
// Bale API rejects. Bale has no webhook secret header, no user-picker buttons
// and no inline-query switch tokens.
func isBaleUnsupportedField(key string) bool {
	switch key {
	case "parse_mode", "secret_token", "request_users", "inline_query",
		"business_connection_id", "show_caption_above_media":
		return true
	default:
		return false
	}
}

// transformBaleBody rewrites one serialized API request in place.
func transformBaleBody(body map[string]any) {
	for key := range body {
		if isBaleUnsupportedField(key) {
			delete(body, key)
		}
	}
	for _, field := range []string{"text", "caption"} {
		if text, ok := body[field].(string); ok && text != "" {
			body[field] = htmlToBaleMarkdown(text)
		}
	}
	// reply_markup may carry Telegram-only keyboard features.
	if markup, ok := body["reply_markup"].(map[string]any); ok {
		transformBaleReplyMarkup(markup)
	}
}

func transformBaleReplyMarkup(markup map[string]any) {
	// Inline keyboard buttons: drop Telegram-only button fields.
	if rows, ok := markup["inline_keyboard"].([]any); ok {
		for _, row := range rows {
			buttons, ok := row.([]any)
			if !ok {
				continue
			}
			for _, cell := range buttons {
				button, ok := cell.(map[string]any)
				if !ok {
					continue
				}
				for _, key := range []string{"login_url", "pay", "request_users"} {
					delete(button, key)
				}
			}
		}
	}
	// Reply keyboard buttons: request_users is Telegram-only.
	if rows, ok := markup["keyboard"].([]any); ok {
		for _, row := range rows {
			buttons, ok := row.([]any)
			if !ok {
				continue
			}
			for _, cell := range buttons {
				button, ok := cell.(map[string]any)
				if !ok {
					continue
				}
				delete(button, "request_users")
			}
		}
	}
}

// HTML→Bale Markdown conversion.
//
// Bale renders every message as Markdown with a small subset:
// bold is `*text*` (with a space before the first and after the last star),
// italic is `_text_` (with surrounding spaces), links are `[text](url)`,
// and code uses backticks. Telegram HTML tags are converted to the closest
// Bale equivalent; unsupported decorations (underline, strike, spoiler,
// blockquote) keep their inner text.

var (
	htmlTagRegexp      = regexp.MustCompile(`</?[a-zA-Z][^>]*>`)
	htmlBoldRegexp     = regexp.MustCompile(`(?s)<b>(.*?)</b>`)
	htmlStrongRegexp   = regexp.MustCompile(`(?s)<strong>(.*?)</strong>`)
	htmlItalicRegexp   = regexp.MustCompile(`(?s)<i>(.*?)</i>`)
	htmlEmRegexp       = regexp.MustCompile(`(?s)<em>(.*?)</em>`)
	htmlCodeRegexp     = regexp.MustCompile(`(?s)<code>(.*?)</code>`)
	htmlPreRegexp      = regexp.MustCompile(`(?s)<pre>(?:<code(?: class="language-[^"]*")?>)?(.*?)</pre>`)
	htmlPreCodeRegexp  = regexp.MustCompile(`(?s)<pre><code(?: class="language-[^"]*")?>(.*?)</code></pre>`)
	htmlLinkRegexp     = regexp.MustCompile(`(?s)<a href="([^"]*)">(.*?)</a>`)
	htmlSpoilerRegexp  = regexp.MustCompile(`(?s)<span class="tg-spoiler">(.*?)</span>`)
	htmlBlockquoteExpr = `(?s)<blockquote>(.*?)</blockquote>`
)

var htmlBlockquoteRegexp = regexp.MustCompile(htmlBlockquoteExpr)

// htmlToBaleMarkdown converts a Telegram HTML message into Bale Markdown.
// Conversion is best-effort and never fails: anything it does not understand
// is stripped to its text, and HTML entities are always unescaped.
func htmlToBaleMarkdown(input string) string {
	if input == "" {
		return input
	}
	text := input

	// Links first: their inner text may contain other tags.
	text = htmlLinkRegexp.ReplaceAllStringFunc(text, func(match string) string {
		parts := htmlLinkRegexp.FindStringSubmatch(match)
		if len(parts) != 3 {
			return match
		}
		url := html.UnescapeString(parts[1])
		label := strings.TrimSpace(stripHTMLTags(parts[2]))
		if label == "" {
			label = url
		}
		if strings.ContainsAny(label, `[]\`) {
			label = strings.NewReplacer(`\`, `\\`, `[`, `\[`, `]`, `\]`).Replace(label)
		}
		return "[" + label + "](" + url + ")"
	})

	// Code blocks before inline code.
	text = htmlPreCodeRegexp.ReplaceAllStringFunc(text, func(match string) string {
		parts := htmlPreCodeRegexp.FindStringSubmatch(match)
		if len(parts) != 2 {
			return match
		}
		return "```\n" + html.UnescapeString(parts[1]) + "\n```"
	})
	text = htmlPreRegexp.ReplaceAllStringFunc(text, func(match string) string {
		parts := htmlPreRegexp.FindStringSubmatch(match)
		if len(parts) != 2 {
			return match
		}
		return "```\n" + html.UnescapeString(parts[1]) + "\n```"
	})
	text = htmlCodeRegexp.ReplaceAllStringFunc(text, func(match string) string {
		parts := htmlCodeRegexp.FindStringSubmatch(match)
		if len(parts) != 2 {
			return match
		}
		return "`" + html.UnescapeString(parts[1]) + "`"
	})

	// Bold and italic need the surrounding spaces Bale requires.
	text = wrapBaleMarks(htmlBoldRegexp, text, "*")
	text = wrapBaleMarks(htmlStrongRegexp, text, "*")
	text = wrapBaleMarks(htmlItalicRegexp, text, "_")
	text = wrapBaleMarks(htmlEmRegexp, text, "_")

	// Spoiler and blockquote keep their text.
	text = htmlSpoilerRegexp.ReplaceAllString(text, "$1")
	text = htmlBlockquoteRegexp.ReplaceAllStringFunc(text, func(match string) string {
		parts := htmlBlockquoteRegexp.FindStringSubmatch(match)
		if len(parts) != 2 {
			return match
		}
		return strings.TrimSpace(parts[1])
	})

	// Everything left: strip remaining tags, unescape entities.
	text = stripHTMLTags(text)
	text = html.UnescapeString(text)

	// Collapse the double spaces the mark wrapping introduces around newlines.
	text = strings.ReplaceAll(text, " *\n", "*\n")
	text = strings.ReplaceAll(text, "\n *", "\n*")
	text = strings.ReplaceAll(text, " _\n", "_\n")
	text = strings.ReplaceAll(text, "\n _", "\n_")
	// The wrapping adds one space on each side of every mark; when a mark sat
	// next to existing whitespace that doubles up. Collapse runs of spaces
	// adjacent to * or _ marks to a single space — backtick code blocks and
	// ordinary double spaces elsewhere are untouched.
	text = collapseSpacesAroundMarks(text)
	return strings.TrimSpace(text)
}

// spaceAroundMarkRegexp matches two-or-more spaces next to a Bale mark char.
var spaceAroundMarkRegexp = regexp.MustCompile(` {2,}([*_])|([*_]) {2,}`)

// collapseSpacesAroundMarks reduces "  *"/"*  " (and _ equivalents) to one
// space, keeping the mark itself.
func collapseSpacesAroundMarks(text string) string {
	return spaceAroundMarkRegexp.ReplaceAllStringFunc(text, func(match string) string {
		if strings.HasPrefix(match, " ") {
			return " " + match[len(strings.TrimLeft(match, " ")):]
		}
		return strings.TrimRight(match, " ") + " "
	})
}

// wrapBaleMarks replaces <tag>text</tag> with ` *text* ` (space-padded marks).
func wrapBaleMarks(pattern *regexp.Regexp, text, mark string) string {
	return pattern.ReplaceAllStringFunc(text, func(match string) string {
		parts := pattern.FindStringSubmatch(match)
		if len(parts) != 2 {
			return match
		}
		inner := strings.TrimSpace(parts[1])
		if inner == "" {
			return ""
		}
		return " " + mark + inner + mark + " "
	})
}

func stripHTMLTags(text string) string {
	return htmlTagRegexp.ReplaceAllString(text, "")
}
