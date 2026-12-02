package tgbot

import (
	"context"
	"errors"
	"fmt"
	"html"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/mhsanaei/3x-ui/v3/internal/logger"
	"github.com/mymmrac/telego"
	tu "github.com/mymmrac/telego/telegoutil"
)

// shopRequiredChannel contains both the API identity and the user-facing join
// link. Public usernames and numeric private-channel IDs are supported.
type shopRequiredChannel struct {
	ID    telego.ChatID
	Label string
	URL   string
}

func numericChannelLink(id int64) string {
	text := strconv.FormatInt(id, 10)
	if strings.HasPrefix(text, "-100") && len(text) > 4 {
		return "https://t.me/c/" + strings.TrimPrefix(text, "-100")
	}
	return ""
}

func parseRequiredChannels(raw string) ([]shopRequiredChannel, error) {
	parts := strings.FieldsFunc(raw, func(r rune) bool {
		return r == ',' || r == ';' || r == '\n' || r == '\r'
	})
	if len(parts) == 0 {
		return nil, nil
	}
	if len(parts) > 10 {
		return nil, errors.New("at most 10 required channels are supported")
	}
	channels := make([]shopRequiredChannel, 0, len(parts))
	seen := make(map[string]bool)
	for _, part := range parts {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		channel := shopRequiredChannel{}
		if strings.HasPrefix(part, "@") {
			name := strings.TrimPrefix(part, "@")
			if len(name) < 3 || len(name) > 32 {
				return nil, fmt.Errorf("invalid channel username %q", part)
			}
			for _, r := range name {
				if (r < 'a' || r > 'z') && (r < 'A' || r > 'Z') && (r < '0' || r > '9') && r != '_' {
					return nil, fmt.Errorf("invalid channel username %q", part)
				}
			}
			channel.ID = tu.Username(part)
			channel.Label = part
			channel.URL = "https://t.me/" + name
		} else if strings.HasPrefix(part, "https://") || strings.HasPrefix(part, "http://") {
			u, err := url.Parse(part)
			if err != nil || (u.Hostname() != "t.me" && u.Hostname() != "telegram.me") {
				return nil, fmt.Errorf("invalid Telegram channel link %q", part)
			}
			path := strings.Trim(u.Path, "/")
			segments := strings.Split(path, "/")
			switch {
			case len(segments) == 1 && segments[0] != "" && !strings.HasPrefix(segments[0], "+"):
				name := segments[0]
				channel.ID = tu.Username("@" + name)
				channel.Label = "@" + name
			case len(segments) >= 2 && segments[0] == "c":
				if _, err := strconv.ParseInt("-100"+segments[1], 10, 64); err != nil {
					return nil, fmt.Errorf("invalid private channel link %q", part)
				}
				id, _ := strconv.ParseInt("-100"+segments[1], 10, 64)
				channel.ID = tu.ID(id)
				channel.Label = strconv.FormatInt(id, 10)
			default:
				return nil, fmt.Errorf("use a public channel link, a t.me/c link, or a numeric ID instead of %q", part)
			}
			channel.URL = part
		} else {
			id, err := strconv.ParseInt(part, 10, 64)
			if err != nil || id >= 0 {
				return nil, fmt.Errorf("channel %q must be @username, a Telegram link, or a negative numeric ID", part)
			}
			channel.ID = tu.ID(id)
			channel.Label = part
			channel.URL = numericChannelLink(id)
		}
		key := channel.ID.String()
		if key == "" {
			return nil, fmt.Errorf("invalid channel %q", part)
		}
		if seen[key] {
			continue
		}
		seen[key] = true
		channels = append(channels, channel)
	}
	return channels, nil
}

type shopMembershipProbe func(context.Context, shopRequiredChannel, int64) (bool, error)

func (t *Tgbot) probeShopMembership(ctx context.Context, channel shopRequiredChannel, userID int64) (bool, error) {
	bot := liveBot()
	if bot == nil {
		return false, errors.New("telegram bot is not running")
	}
	member, err := bot.GetChatMember(ctx, &telego.GetChatMemberParams{ChatID: channel.ID, UserID: userID})
	if err != nil {
		return false, err
	}
	if member == nil {
		return false, errors.New("empty membership response")
	}
	return member.MemberIsMember(), nil
}

func checkRequiredChannels(userID int64, channels []shopRequiredChannel, probe shopMembershipProbe) ([]shopRequiredChannel, error) {
	missing := make([]shopRequiredChannel, 0)
	for _, channel := range channels {
		ctx, cancel := context.WithTimeout(context.Background(), 12*time.Second)
		member, err := probe(ctx, channel, userID)
		cancel()
		if err != nil {
			return nil, fmt.Errorf("check membership in %s: %w", channel.Label, err)
		}
		if !member {
			missing = append(missing, channel)
		}
	}
	return missing, nil
}

func (t *Tgbot) screenShopMembership(chatID int64, channels []shopRequiredChannel, checkErr error) {
	body := "برای استفاده از فروشگاه، ابتدا در کانال‌های زیر عضو شوید و سپس «بررسی عضویت» را بزنید."
	if checkErr != nil {
		body = "برای استفاده از فروشگاه، عضویت در کانال‌های زیر الزامی است. بررسی عضویت انجام نشد؛ مطمئن شوید ربات در کانال‌ها ادمین است و دوباره تلاش کنید."
	}
	rows := make([][]telego.InlineKeyboardButton, 0, len(channels)+2)
	for _, channel := range channels {
		body += "\n• " + html.EscapeString(channel.Label)
		if channel.URL != "" {
			rows = append(rows, tu.InlineKeyboardRow(telego.InlineKeyboardButton{
				Text: "📢 " + channel.Label,
				URL:  channel.URL,
			}))
		}
	}
	rows = append(rows, tu.InlineKeyboardRow(tu.InlineKeyboardButton("🔄 بررسی عضویت").WithCallbackData("shop_joincheck")))
	rows = append(rows, t.backRow())
	t.renderScreen(chatID, t.newScreen("shop", body, rows...))
}

// enforceShopMembership gates every customer shop action, not only the visible
// Buy button, so a forged payment callback cannot bypass the requirement.
func (t *Tgbot) enforceShopMembership(chatID, userID int64) bool {
	if checkAdmin(userID) {
		return true
	}
	raw, err := t.settingService.GetTgBotRequiredChannels()
	if err != nil {
		logger.Warning("Cannot read required Telegram channels: ", err)
		t.sendNotice(chatID, "خواندن تنظیم عضویت کانال ناموفق بود.")
		return false
	}
	channels, err := parseRequiredChannels(raw)
	if err != nil {
		logger.Warning("Invalid required Telegram channels: ", err)
		t.sendNotice(chatID, "تنظیم کانال‌های الزامی معتبر نیست؛ مدیر باید آن را اصلاح کند.")
		return false
	}
	if len(channels) == 0 {
		return true
	}
	missing, err := checkRequiredChannels(userID, channels, t.probeShopMembership)
	if err != nil {
		logger.Debug("Telegram membership check failed: ", err)
		t.screenShopMembership(chatID, channels, err)
		return false
	}
	if len(missing) > 0 {
		t.screenShopMembership(chatID, missing, nil)
		return false
	}
	return true
}
