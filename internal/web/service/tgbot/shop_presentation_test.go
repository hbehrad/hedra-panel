package tgbot

import (
	"testing"

	"github.com/mhsanaei/3x-ui/v3/internal/database/model"
)

func TestShopPlanButtonPremiumEmoji(t *testing.T) {
	numeric := shopPlanButton(model.ShopPlan{PremiumEmoji: "5361234567890"}, "shop_plan:1", "Plan")
	if numeric.IconCustomEmojiID != "5361234567890" {
		t.Fatalf("premium icon id = %q", numeric.IconCustomEmojiID)
	}
	unicode := shopPlanButton(model.ShopPlan{PremiumEmoji: "🔥"}, "shop_plan:1", "Plan")
	if unicode.Text != "🔥 Plan" || unicode.IconCustomEmojiID != "" {
		t.Fatalf("unicode plan button = %+v", unicode)
	}
}
