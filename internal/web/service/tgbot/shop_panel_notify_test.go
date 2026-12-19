package tgbot

import (
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/mhsanaei/3x-ui/v3/internal/database/model"
)

func buyerMessages(calls []apiCall, chatID string) []string {
	out := make([]string, 0, 1)
	for _, call := range calls {
		if call.Method != "sendMessage" && call.Method != "sendPhoto" {
			continue
		}
		if fmt.Sprint(call.Payload["chat_id"]) != chatID {
			continue
		}
		if text, ok := call.Payload["text"].(string); ok {
			out = append(out, text)
		}
		if caption, ok := call.Payload["caption"].(string); ok {
			out = append(out, caption)
		}
	}
	return out
}

func TestNotifyShopOrderRejectedSendsBuyerNotice(t *testing.T) {
	_, calls := newScreenTgbot(t, false)
	initReportDB(t)

	NotifyShopOrderRejected(&model.ShopOrder{Id: 41, BuyerTelegramID: 7001})
	messages := buyerMessages(calls(), "7001")
	if len(messages) == 0 || !strings.Contains(messages[0], "رد شد") {

		t.Fatalf("rejection notice to buyer = %v", messages)
	}
}

func TestNotifyShopOrderDeletedSendsBuyerNotice(t *testing.T) {
	_, calls := newScreenTgbot(t, false)
	initReportDB(t)

	NotifyShopOrderDeleted(&model.ShopOrder{Id: 42, BuyerTelegramID: 7002})
	messages := buyerMessages(calls(), "7002")
	if len(messages) == 0 || !strings.Contains(messages[0], "حذف شد") {
		t.Fatalf("deletion notice to buyer = %v", messages)
	}
}

func TestNotifyShopOrderApprovalFailedSendsBuyerNotice(t *testing.T) {
	_, calls := newScreenTgbot(t, false)
	initReportDB(t)

	NotifyShopOrderApprovalFailed(&model.ShopOrder{Id: 43, BuyerTelegramID: 7003}, errors.New("boom"))
	messages := buyerMessages(calls(), "7003")
	if len(messages) == 0 || !strings.Contains(messages[0], "ناموفق") || !strings.Contains(messages[0], "boom") {
		t.Fatalf("approval failure notice to buyer = %v", messages)
	}
}

func TestNotifyShopOrderApprovedSendsSuccessScreen(t *testing.T) {
	_, calls := newScreenTgbot(t, false)
	initReportDB(t)

	NotifyShopOrderApproved(&model.ShopOrder{
		Id: 44, BuyerTelegramID: 7004, Type: model.ShopOrderTypeTopup,
		AmountToman: 50_000, Status: model.ShopStatusCompleted,
	})
	messages := buyerMessages(calls(), "7004")
	if len(messages) == 0 || !strings.Contains(messages[0], "کیف پول شما شارژ شد") {
		t.Fatalf("approval success screen to buyer = %v", messages)
	}
}
