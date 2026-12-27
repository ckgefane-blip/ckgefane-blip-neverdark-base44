package main

// bp_telegram_journey_test.go — one integration test for the whole Telegram
// customer journey: link, plans, order, payment instructions, claim, owner
// alert, approval, entitlement and customer confirmation.
//
// Telegram itself is replaced by a local mock: no real bot token, no real
// message, and no real payment is used.

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

type tgButton struct {
	Text         string `json:"text"`
	CallbackData string `json:"callback_data"`
}

type tgSent struct {
	ChatID int64  `json:"chat_id"`
	Text   string `json:"text"`
	Markup struct {
		InlineKeyboard [][]tgButton `json:"inline_keyboard"`
	} `json:"reply_markup"`
}

type tgRecorder struct {
	mu   sync.Mutex
	sent []tgSent
}

func (r *tgRecorder) add(s tgSent) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.sent = append(r.sent, s)
}

// messagesTo returns every recorded message sent to chatID, oldest first.
func (r *tgRecorder) messagesTo(chatID int64) []tgSent {
	r.mu.Lock()
	defer r.mu.Unlock()
	var out []tgSent
	for _, s := range r.sent {
		if s.ChatID == chatID {
			out = append(out, s)
		}
	}
	return out
}

// waitForMessage polls until a message to chatID contains want (the alert and
// confirmation are sent from goroutines, so they arrive after the call returns).
func (r *tgRecorder) waitForMessage(t *testing.T, chatID int64, want string) tgSent {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		for _, s := range r.messagesTo(chatID) {
			if strings.Contains(s.Text, want) {
				return s
			}
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("no message to chat %d containing %q; got %+v", chatID, want, r.messagesTo(chatID))
	return tgSent{}
}

func newTGMock(t *testing.T) (*httptest.Server, *tgRecorder) {
	t.Helper()
	rec := &tgRecorder{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		if strings.HasSuffix(r.URL.Path, "/sendMessage") {
			var s tgSent
			if json.Unmarshal(body, &s) == nil {
				rec.add(s)
			} else if form, err := url.ParseQuery(string(body)); err == nil {
				// The notifier posts form-encoded, the bot posts JSON.
				id, _ := strconv.ParseInt(form.Get("chat_id"), 10, 64)
				rec.add(tgSent{ChatID: id, Text: form.Get("text")})
			}
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": true, "result": map[string]any{}})
	}))
	t.Cleanup(srv.Close)
	return srv, rec
}

func tgUpdate(t *testing.T, raw string) safeTGUpdate {
	t.Helper()
	var u safeTGUpdate
	if err := json.Unmarshal([]byte(raw), &u); err != nil {
		t.Fatalf("bad update fixture %s: %v", raw, err)
	}
	return u
}

func tgText(id int64, userID int64, text string) string {
	return `{"update_id":` + itoa(id) + `,"message":{"from":{"id":` + itoa(userID) +
		`},"chat":{"id":` + itoa(userID) + `,"type":"private"},"text":"` + text + `"}}`
}

func tgCallback(id int64, userID int64, data string) string {
	return `{"update_id":` + itoa(id) + `,"callback_query":{"id":"cb` + itoa(id) +
		`","from":{"id":` + itoa(userID) + `},"data":"` + data +
		`","message":{"chat":{"id":` + itoa(userID) + `}}}}`
}

func itoa(v int64) string {
	return strconv.FormatInt(v, 10)
}

// TestTelegramPaymentJourney drives steps 2-10 of the customer journey.
func TestTelegramPaymentJourney(t *testing.T) {
	const customer, admin = int64(770001), int64(880001)
	t.Setenv("PAYMENTS_V2_ENABLED", "1")
	t.Setenv("BYBIT_ENABLED", "1")
	t.Setenv("BYBIT_RECEIVING_UID", "123456789")
	t.Setenv("PAY_PRICE_USDT_1", "3.00")
	t.Setenv("TELEGRAM_BOT_TOKEN", "journey-test-token")
	t.Setenv("TELEGRAM_ADMIN_CHAT_ID", "880001")

	mock, rec := newTGMock(t)
	prevBase := bpTelegramAPIBase
	bpTelegramAPIBase = mock.URL
	t.Cleanup(func() { bpTelegramAPIBase = prevBase })

	bp, err := newBPService(filepath.Join(t.TempDir(), "pay_blueprint.json"))
	if err != nil {
		t.Fatal(err)
	}
	if !bp.cfg.MasterEnabled {
		t.Fatal("test needs PAYMENTS_V2_ENABLED=1")
	}
	bp.Alert = newBPAlert()
	bp.NotifyCustomer = newBPCustomerNotifier()
	var grants int
	bp.ManualActivator = func(o *bpOrder, actor string) error {
		grants++
		return nil
	}

	bot := newSafeTelegramBot("journey-test-token", "880001", "")
	bot.apiBase = mock.URL + "/bot"
	bot.bp = bp

	// The owner approves through the real HTTP route, with the real auth check.
	const adminSecret = "journey-admin-secret"
	store, err := NewStore(filepath.Join(t.TempDir(), "state.json"))
	if err != nil {
		t.Fatal(err)
	}
	srv := NewServer(store)
	srv.adminSecret = adminSecret
	srv.bpSvc = bp // the service under test, not a second copy
	handler := srv.Handler()
	approve := func(orderID, secret string) int {
		req := httptest.NewRequest("POST", "/admin/orders/"+orderID+"/accept",
			strings.NewReader(`{"reason":"verified in Bybit"}`))
		if secret != "" {
			req.Header.Set("X-Admin-Secret", secret)
		}
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		return rec.Code
	}

	// 1. The app issues a link code for the customer's account.
	const accountRef = "ND-JRNY-0001-TEST"
	code, err := bp.LinkCode(accountRef)
	if err != nil {
		t.Fatal(err)
	}

	// 2. The customer links the account in the bot.
	bot.handleUpdate(tgUpdate(t, tgText(1, customer, "/link "+code)))
	if got := rec.messagesTo(customer); len(got) == 0 || !strings.Contains(got[len(got)-1].Text, "Account linked") {
		t.Fatalf("expected a link confirmation, got %+v", got)
	}
	if _, linked := bp.AccountForTelegram(customer); !linked {
		t.Fatal("customer was not linked")
	}

	// 3. Plans are offered as buttons.
	bot.handleUpdate(tgUpdate(t, tgText(2, customer, "/plans")))
	plans := rec.messagesTo(customer)
	last := plans[len(plans)-1]
	if len(last.Markup.InlineKeyboard) == 0 {
		t.Fatalf("expected plan buttons, got %+v", last)
	}
	var planCallback string
	for _, row := range last.Markup.InlineKeyboard {
		if strings.HasPrefix(row[0].CallbackData, "pay:plan:") {
			planCallback = row[0].CallbackData
			break
		}
	}
	if planCallback == "" {
		t.Fatalf("no plan button in %+v", last.Markup.InlineKeyboard)
	}

	// 4. Plan -> currency -> method creates the order.
	bot.handleUpdate(tgUpdate(t, tgCallback(3, customer, planCallback)))
	cur := rec.messagesTo(customer)
	curMsg := cur[len(cur)-1]
	var curCallback string
	for _, row := range curMsg.Markup.InlineKeyboard {
		if strings.HasPrefix(row[0].CallbackData, "pay:cur:USDT:") {
			curCallback = row[0].CallbackData
		}
	}
	if curCallback == "" {
		t.Fatalf("no USDT currency button in %+v", curMsg.Markup.InlineKeyboard)
	}
	bot.handleUpdate(tgUpdate(t, tgCallback(4, customer, curCallback)))
	method := rec.messagesTo(customer)
	methodMsg := method[len(method)-1]
	var methodCallback string
	for _, row := range methodMsg.Markup.InlineKeyboard {
		if strings.HasPrefix(row[0].CallbackData, "pay:method:bybit_uid:") {
			methodCallback = row[0].CallbackData
		}
	}
	if methodCallback == "" {
		t.Fatalf("no bybit_uid method button in %+v", methodMsg.Markup.InlineKeyboard)
	}
	bot.handleUpdate(tgUpdate(t, tgCallback(5, customer, methodCallback)))

	// 5. Payment instructions name the amount and the receiving UID.
	instr := rec.messagesTo(customer)
	instrMsg := instr[len(instr)-1]
	if !strings.Contains(instrMsg.Text, "Send 3 USDT to UID 123456789") {
		t.Fatalf("unexpected payment instructions: %q", instrMsg.Text)
	}
	var orderID, orderCode string
	for _, row := range instrMsg.Markup.InlineKeyboard {
		if strings.HasPrefix(row[0].CallbackData, "pay:check:") {
			orderID = strings.TrimPrefix(row[0].CallbackData, "pay:check:")
		}
	}
	if orderID == "" {
		t.Fatalf("no order id in %+v", instrMsg.Markup.InlineKeyboard)
	}
	bp.mu.Lock()
	order := bp.state.Orders[orderID]
	if order != nil {
		orderCode = order.Code
	}
	bp.mu.Unlock()
	if order == nil {
		t.Fatalf("order %s was not stored", orderID)
	}

	// 6. The owner route is closed without the secret, and an unclaimed order
	// cannot be approved: nothing has been submitted yet.
	if code := approve(orderID, ""); code != 403 {
		t.Fatalf("approval without the owner secret = %d, want 403", code)
	}
	if code := approve(orderID, "wrong-secret"); code != 403 {
		t.Fatalf("approval with a wrong secret = %d, want 403", code)
	}
	if code := approve(orderID, adminSecret); code != 409 {
		t.Fatalf("approval of an unclaimed order = %d, want 409", code)
	}

	// 7. The customer submits the transaction; the owner is alerted.
	if _, err := bp.ClaimCrypto(orderID, "770001", "tx-journey-0001"); err != nil {
		t.Fatalf("claim failed: %v", err)
	}
	alert := rec.waitForMessage(t, admin, "PAYMENT CLAIM")
	if !strings.Contains(alert.Text, orderCode) {
		t.Fatalf("alert does not name order %s: %q", orderCode, alert.Text)
	}

	// 8-9. Owner approves through the admin route; entitlement is granted once.
	if code := approve(orderID, adminSecret); code != 200 {
		t.Fatalf("approval = %d, want 200", code)
	}
	bp.mu.Lock()
	fulfilled := *bp.state.Orders[orderID]
	bp.mu.Unlock()
	if fulfilled.State != bpFulfilled || grants != 1 {
		t.Fatalf("expected FULFILLED with one grant, got %s / %d", fulfilled.State, grants)
	}

	// 10. The customer receives the confirmation.
	confirm := rec.waitForMessage(t, customer, "Payment confirmed")
	if !strings.Contains(confirm.Text, orderCode) || !strings.Contains(confirm.Text, "30 days") {
		t.Fatalf("unexpected confirmation: %q", confirm.Text)
	}

	// A repeated approval stays idempotent: no second grant, no second message.
	before := len(rec.messagesTo(customer))
	if code := approve(orderID, adminSecret); code != 200 {
		t.Fatalf("idempotent retry = %d, want 200", code)
	}
	if grants != 1 {
		t.Fatalf("retry granted again: %d grants", grants)
	}
	time.Sleep(100 * time.Millisecond)
	if after := len(rec.messagesTo(customer)); after != before {
		t.Fatalf("retry sent another message (%d -> %d)", before, after)
	}
}

// TestBotPlansRequiresLinkAndMasterSwitch keeps the safety posture: no plan
// buttons when payments are off, and no order flow for an unlinked user.
func TestBotPlansRequiresLinkAndMasterSwitch(t *testing.T) {
	const customer = int64(770002)
	t.Setenv("PAYMENTS_V2_ENABLED", "")
	t.Setenv("TELEGRAM_BOT_TOKEN", "journey-test-token")

	mock, rec := newTGMock(t)
	bp, err := newBPService(filepath.Join(t.TempDir(), "pay_blueprint.json"))
	if err != nil {
		t.Fatal(err)
	}
	bot := newSafeTelegramBot("journey-test-token", "", "")
	bot.apiBase = mock.URL + "/bot"
	bot.bp = bp

	bot.handleUpdate(tgUpdate(t, tgText(1, customer, "/plans")))
	off := rec.messagesTo(customer)
	if len(off) == 0 || strings.Contains(off[len(off)-1].Text, "Choose your plan") {
		t.Fatalf("plans must stay closed while payments are off: %+v", off)
	}

	bp.cfg.MasterEnabled = true
	bot.handleUpdate(tgUpdate(t, tgText(2, customer, "/plans")))
	unlinked := rec.messagesTo(customer)
	if !strings.Contains(unlinked[len(unlinked)-1].Text, "/link CODE") {
		t.Fatalf("unlinked customer must be asked to link: %+v", unlinked[len(unlinked)-1])
	}
}
