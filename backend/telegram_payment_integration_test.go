package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
)

type tgSentMessage struct {
	ChatID int64  `json:"chat_id"`
	Text   string `json:"text"`
}

func newMockTelegramBot(t *testing.T, srv *Server, adminChatID string) (*safeTelegramBot, *[]tgSentMessage, *sync.Mutex) {
	t.Helper()
	var mu sync.Mutex
	var sent []tgSentMessage
	mockTG := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/sendMessage") {
			var msg tgSentMessage
			_ = json.NewDecoder(r.Body).Decode(&msg)
			mu.Lock()
			sent = append(sent, msg)
			mu.Unlock()
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": true})
	}))
	t.Cleanup(mockTG.Close)

	bot := newSafeTelegramBot("test-token", adminChatID, "")
	bot.bp = srv.bp()
	bot.apiBase = mockTG.URL
	bot.client = mockTG.Client()
	return bot, &sent, &mu
}

func makeTGTextUpdate(updateID, userID int64, text string) safeTGUpdate {
	var u safeTGUpdate
	u.UpdateID = updateID
	u.Message = &struct {
		From *struct {
			ID int64 `json:"id"`
		} `json:"from"`
		Chat struct {
			ID   int64  `json:"id"`
			Type string `json:"type"`
		} `json:"chat"`
		Text              string `json:"text"`
		SuccessfulPayment *struct {
			InvoicePayload          string `json:"invoice_payload"`
			TelegramPaymentChargeID string `json:"telegram_payment_charge_id"`
		} `json:"successful_payment"`
	}{}
	u.Message.From = &struct {
		ID int64 `json:"id"`
	}{ID: userID}
	u.Message.Chat.ID = userID
	u.Message.Chat.Type = "private"
	u.Message.Text = text
	return u
}

func makeTGCallbackUpdate(updateID, userID int64, data string) safeTGUpdate {
	var u safeTGUpdate
	u.UpdateID = updateID
	u.CallbackQuery = &struct {
		ID   string `json:"id"`
		From struct {
			ID int64 `json:"id"`
		} `json:"from"`
		Data    string `json:"data"`
		Message *struct {
			Chat struct {
				ID int64 `json:"id"`
			} `json:"chat"`
		} `json:"message"`
	}{}
	u.CallbackQuery.ID = "cb-1"
	u.CallbackQuery.From.ID = userID
	u.CallbackQuery.Data = data
	u.CallbackQuery.Message = &struct {
		Chat struct {
			ID int64 `json:"id"`
		} `json:"chat"`
	}{}
	u.CallbackQuery.Message.Chat.ID = userID
	return u
}

func lastMessageFor(sent []tgSentMessage, chatID int64) string {
	for i := len(sent) - 1; i >= 0; i-- {
		if sent[i].ChatID == chatID {
			return sent[i].Text
		}
	}
	return ""
}

func TestTelegramPaymentIntegration002EndToEnd(t *testing.T) {
	srv, _, acc := newFulfilmentTestEnv(t)
	const (
		customerID = int64(2001)
		adminID    = int64(9001)
	)
	bot, sent, mu := newMockTelegramBot(t, srv, "9001")

	// 1. /start, /id, /terms
	if k := bot.handleUpdate(makeTGTextUpdate(1, customerID, "/start")); k != "cmd_start" {
		t.Fatalf("/start kind=%s", k)
	}
	if k := bot.handleUpdate(makeTGTextUpdate(2, customerID, "/id")); k != "cmd_id" {
		t.Fatalf("/id kind=%s", k)
	}
	if k := bot.handleUpdate(makeTGTextUpdate(3, customerID, "/terms")); k != "cmd_terms" {
		t.Fatalf("/terms kind=%s", k)
	}

	// 2. Link customer account with single-use pair code.
	linkCode, err := srv.bp().LinkCode(acc.Key)
	if err != nil {
		t.Fatal(err)
	}
	if k := bot.handleUpdate(makeTGTextUpdate(4, customerID, "/link "+linkCode)); k != "bp_link_ok" {
		t.Fatalf("/link kind=%s", k)
	}

	// 3. /buy -> inline callbacks -> order created via Blueprint service.
	if k := bot.handleUpdate(makeTGTextUpdate(5, customerID, "/buy")); k != "bp_buy" {
		t.Fatalf("/buy kind=%s", k)
	}
	// Buying in Telegram is retired: the callbacks create nothing, and the rest
	// of the journey runs on an order created through the engine.
	for _, data := range []string{"pay:plan:3", "pay:cur:RUB:3", "pay:method:sbp:RUB:3"} {
		if k := bot.handleUpdate(makeTGCallbackUpdate(6, customerID, data)); k != "pay_callback_retired" {
			t.Fatalf("%s kind=%s", data, k)
		}
	}
	if orders := srv.bp().OrdersForAccount(acc.Key); len(orders) != 0 {
		t.Fatalf("telegram callbacks must not create orders, got %d", len(orders))
	}
	ord, _, err := srv.bp().CreateOrder(context.Background(), acc.Key, 3, "RUB", "sbp", "telegram", "tg-e2e-order-3", "")
	if err != nil {
		t.Fatal(err)
	}

	// 4. /orders tracks created order.
	if k := bot.handleUpdate(makeTGTextUpdate(9, customerID, "/orders")); k != "bp_orders" {
		t.Fatalf("/orders kind=%s", k)
	}

	// 5. Customer submits proof with /tx -> admin receives notification.
	if k := bot.handleUpdate(makeTGTextUpdate(10, customerID, "/tx "+ord.Code+" tx-e2e-123 uid-77")); k != "bp_tx_ok" {
		t.Fatalf("/tx kind=%s", k)
	}
	mu.Lock()
	adminNotice := lastMessageFor(*sent, adminID)
	mu.Unlock()
	if !strings.Contains(adminNotice, "PAYMENT PROOF SUBMITTED") || !strings.Contains(adminNotice, ord.Code) || !strings.Contains(adminNotice, "tx-e2e-123") {
		t.Fatalf("admin did not receive proof notification: %q", adminNotice)
	}

	// 6. Non-owner /done is rejected.
	if k := bot.handleUpdate(makeTGTextUpdate(11, customerID, "/done "+ord.Code)); k != "bp_admin_denied" {
		t.Fatalf("non-owner /done kind=%s", k)
	}

	// 7. Owner /done activates exactly once and sends customer confirmation with expiry.
	// Move order to PAID_ELIGIBLE as provider/admin verification would.
	ev := bpEvent{EventID: "ev-e2e", OrderID: ord.ID, Status: "paid", AmountMinor: ord.AmountMinor, Currency: "RUB"}
	srv.bp().ApplyEvent("lava_top", ev)

	if k := bot.handleUpdate(makeTGTextUpdate(12, adminID, "/pending")); k != "bp_pending" {
		t.Fatalf("/pending kind=%s", k)
	}
	if k := bot.handleUpdate(makeTGTextUpdate(13, adminID, "/done "+ord.Code+" verified")); k != "bp_done_ok" {
		t.Fatalf("owner /done kind=%s", k)
	}
	mu.Lock()
	custConfirm := lastMessageFor(*sent, customerID)
	adminConfirm := lastMessageFor(*sent, adminID)
	mu.Unlock()
	if !strings.Contains(custConfirm, "PLUS") || !strings.Contains(custConfirm, "3 devices") || !strings.Contains(custConfirm, "Expires:") {
		t.Fatalf("customer confirmation missing plan/limit/expiry: %q", custConfirm)
	}
	if !strings.Contains(adminConfirm, "Expires:") {
		t.Fatalf("admin confirmation missing expiry: %q", adminConfirm)
	}

	// 8. Repeat /done stays idempotent (1 sale ledger row).
	if k := bot.handleUpdate(makeTGTextUpdate(14, adminID, "/done "+ord.Code+" retry")); k != "bp_done_ok" {
		t.Fatalf("repeat /done kind=%s", k)
	}
	if got := countSaleLedgerRows(srv.paySvc, ord.ID); got != 1 {
		t.Fatalf("sale ledger rows=%d, want 1", got)
	}

	// 9. /paysupport delivers to admin & replies truthfully; /reply reaches customer.
	if k := bot.handleUpdate(makeTGTextUpdate(15, customerID, "/paysupport Need help with order "+ord.Code)); k != "cmd_paysupport_sent" {
		t.Fatalf("/paysupport kind=%s", k)
	}
	if k := bot.handleUpdate(makeTGTextUpdate(16, adminID, "/reply 2001 Checking your order now")); k != "bp_reply_ok" {
		t.Fatalf("/reply kind=%s", k)
	}
	mu.Lock()
	replyMsg := lastMessageFor(*sent, customerID)
	mu.Unlock()
	if !strings.Contains(replyMsg, "Checking your order now") {
		t.Fatalf("customer did not receive /reply: %q", replyMsg)
	}

	// 10. Reviewed refund: /refund records the review, /refund-confirm completes it.
	if k := bot.handleUpdate(makeTGTextUpdate(17, adminID, "/refund "+ord.Code+" duplicate-charge")); k != "bp_refund_review" {
		t.Fatalf("/refund kind=%s", k)
	}
	if k := bot.handleUpdate(makeTGTextUpdate(18, adminID, "/refund-confirm "+ord.Code+" duplicate-charge")); k != "bp_refund_ok" {
		t.Fatalf("/refund-confirm kind=%s", k)
	}
	mu.Lock()
	refundMsg := lastMessageFor(*sent, customerID)
	mu.Unlock()
	if !strings.Contains(refundMsg, "refunded") {
		t.Fatalf("customer did not receive refund notice: %q", refundMsg)
	}
}

func TestTelegramPaySupportFailsTruthfullyWhenUnavailable(t *testing.T) {
	srv, _, _ := newFulfilmentTestEnv(t)
	// No adminChatID configured.
	bot, sent, mu := newMockTelegramBot(t, srv, "")
	if k := bot.handleUpdate(makeTGTextUpdate(1, 3001, "/paysupport Hello")); k != "cmd_paysupport_unavailable" {
		t.Fatalf("expected cmd_paysupport_unavailable, got %s", k)
	}
	mu.Lock()
	reply := lastMessageFor(*sent, 3001)
	mu.Unlock()
	if !strings.Contains(reply, "temporarily unavailable") {
		t.Fatalf("expected truthful unavailable reply, got %q", reply)
	}
}
