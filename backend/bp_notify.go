package main

// bp_notify.go — Telegram delivery for blueprint (v2) orders.
//
// The customer journey needs two messages the backend did not send before:
//   - an alert to the owner when a customer submits payment proof (claim), and
//   - a confirmation to the linked customer once the owner approves the order.
//
// Both are no-ops unless TELEGRAM_BOT_TOKEN is configured, and every send runs
// in its own goroutine so a slow or failing Telegram API can never block the
// payment service or hold its lock.

import (
	"fmt"
	"log"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
)

// bpTelegramAPIBase is overridable in tests; production uses the real API.
var bpTelegramAPIBase = "https://api.telegram.org"

func bpTelegramToken() string {
	return strings.TrimSpace(os.Getenv("TELEGRAM_BOT_TOKEN"))
}

// bpTelegramSend posts one message to chatID. It never returns an error to the
// caller: notification failure must not change a payment outcome.
func bpTelegramSend(chatID int64, text string) {
	token := bpTelegramToken()
	if token == "" || chatID == 0 || strings.TrimSpace(text) == "" {
		return
	}
	form := url.Values{
		"chat_id": {strconv.FormatInt(chatID, 10)},
		"text":    {text},
	}
	endpoint := bpTelegramAPIBase + "/bot" + token + "/sendMessage"
	go func() {
		resp, err := http.PostForm(endpoint, form)
		if err != nil {
			log.Printf("telegram notify failed: %s", sanitizeBotText(err.Error(), token))
			return
		}
		_ = resp.Body.Close()
	}()
}

// bpAlertText renders the owner-facing alert for a blueprint payment event.
func bpAlertText(kind, orderCode string) string {
	switch kind {
	case "crypto_claim":
		return fmt.Sprintf("PAYMENT CLAIM — order %s\nA customer submitted a crypto transaction. Verify and approve it in the owner console.", orderCode)
	case "needs_review":
		return fmt.Sprintf("PAYMENT NEEDS REVIEW — order %s\nThe amount or transaction did not match. Check the owner console.", orderCode)
	case "invalid_signatures":
		return "PAYMENT ALERT — repeated invalid webhook signatures. Check the provider configuration."
	}
	if orderCode == "" {
		return "PAYMENT ALERT — " + kind
	}
	return fmt.Sprintf("PAYMENT ALERT — %s (order %s)", kind, orderCode)
}

// newBPAlert reports blueprint payment events to TELEGRAM_ADMIN_CHAT_ID.
func newBPAlert() func(kind, orderCode string) {
	return func(kind, orderCode string) {
		chatID, err := strconv.ParseInt(strings.TrimSpace(os.Getenv("TELEGRAM_ADMIN_CHAT_ID")), 10, 64)
		if err != nil || chatID == 0 {
			return
		}
		bpTelegramSend(chatID, bpAlertText(kind, orderCode))
	}
}

// newBPCustomerNotifier sends order updates to a linked customer's Telegram.
func newBPCustomerNotifier() func(telegramID int64, text string) {
	return func(telegramID int64, text string) {
		bpTelegramSend(telegramID, text)
	}
}
