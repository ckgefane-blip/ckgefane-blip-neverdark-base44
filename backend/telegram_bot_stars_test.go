package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
)

func TestStarsTestBotManualFlow(t *testing.T) {
	var updates []string
	var invoice map[string]any
	var checkout []bool
	var refunds int
	username := "production_bot"
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/test/getMe":
			fmt.Fprintf(w, `{"ok":true,"result":{"username":%q}}`, username)
			return
		case "/test/getUpdates":
			fmt.Fprintf(w, `{"ok":true,"result":[%s]}`, strings.Join(updates, ","))
			return
		case "/test/sendInvoice":
			if err := json.NewDecoder(r.Body).Decode(&invoice); err != nil {
				t.Error(err)
			}
		case "/test/answerPreCheckoutQuery":
			var answer struct{ OK bool }
			if err := json.NewDecoder(r.Body).Decode(&answer); err != nil {
				t.Error(err)
			}
			checkout = append(checkout, answer.OK)
		case "/test/refundStarPayment":
			refunds++
		case "/test/sendMessage":
		default:
			t.Errorf("unexpected Telegram call %s", r.URL.Path)
		}
		fmt.Fprint(w, `{"ok":true,"result":true}`)
	}))
	defer server.Close()
	path := filepath.Join(t.TempDir(), "stars.json")
	bot := newSafeTelegramBot("test-token", "10", path)
	bot.apiBase = server.URL + "/test"
	if err := bot.enableStars(); err == nil || bot.stars != nil {
		t.Fatal("wrong bot identity enabled Stars")
	}
	username = "neverdark_test_bot"
	if err := bot.enableStars(); err != nil {
		t.Fatal(err)
	}

	poll := func(messages ...string) {
		t.Helper()
		updates = messages
		if err, conflict := bot.pollOnce(0); err != nil || conflict {
			t.Fatalf("poll: %v, conflict=%v", err, conflict)
		}
	}
	command := func(update, user int, text string) string {
		return fmt.Sprintf(`{"update_id":%d,"message":{"from":{"id":%d},"chat":{"id":%d,"type":"private"},"text":%q}}`, update, user, user, text)
	}
	ref := strings.Repeat("a", 32)
	poll(command(1, 20, "/buy Solo"), command(2, 20, "/paircode "+ref))
	if invoice != nil || len(bot.stars.Codes) != 0 {
		t.Fatal("unpaired buyer or non-owner command accepted")
	}
	poll(command(3, 10, "/paircode "+ref))
	var code string
	for code = range bot.stars.Codes {
	}
	poll(command(4, 20, "/pair "+code), command(5, 30, "/pair "+code), command(6, 20, "/buy Solo"))
	payload, _ := invoice["payload"].(string)
	if payload == "" || invoice["currency"] != "XTR" || bot.stars.Orders[payload].Amount != 1 ||
		bot.stars.Accounts[20] != ref || bot.stars.Accounts[30] != "" {
		t.Fatalf("bad pairing or invoice: %v", invoice)
	}
	pre := func(update, buyer, amount int) string {
		return fmt.Sprintf(`{"update_id":%d,"pre_checkout_query":{"id":"checkout","from":{"id":%d},"currency":"XTR","total_amount":%d,"invoice_payload":%q}}`, update, buyer, amount, payload)
	}
	paid := func(update int) string {
		return fmt.Sprintf(`{"update_id":%d,"message":{"from":{"id":20},"chat":{"id":20,"type":"private"},"successful_payment":{"currency":"XTR","total_amount":1,"invoice_payload":%q,"telegram_payment_charge_id":"charge-1"}}}`, update, payload)
	}
	poll(pre(7, 30, 1), pre(8, 20, 2), pre(9, 20, 1))
	second := starsPayment{Payload: payload, Currency: "XTR", Total: 1}
	second.From.ID = 20
	if err := bot.starsPreCheckout("second", second); err != nil {
		t.Fatal(err)
	}
	poll(paid(10), paid(11))
	if fmt.Sprint(checkout) != "[false false true false]" || bot.stars.Orders[payload].Status != "paid" {
		t.Fatalf("checkout decisions %v, order %v", checkout, bot.stars.Orders[payload])
	}
	poll(command(12, 20, "/done "+payload))
	if bot.stars.Orders[payload].Status != "paid" {
		t.Fatal("buyer could mark activation done")
	}
	bot = newSafeTelegramBot("test-token", "10", path)
	bot.apiBase = server.URL + "/test"
	if err := bot.enableStars(); err != nil {
		t.Fatal(err)
	}
	if bot.offset != 13 || bot.stars.Orders[payload].Charge != "charge-1" {
		t.Fatal("restart lost order or offset")
	}
	poll(command(13, 10, "/pending"), command(14, 10, "/done "+payload), paid(15))
	if bot.stars.Orders[payload].Status != "done" {
		t.Fatal("manual completion or replay failed")
	}
	poll(command(16, 10, "/refund "+payload), command(17, 10, "/refund "+payload))
	if refunds != 1 || bot.stars.Orders[payload].Status != "refunded" {
		t.Fatalf("refund calls = %d", refunds)
	}
}
