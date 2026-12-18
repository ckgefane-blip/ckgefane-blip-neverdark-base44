package main

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"
)

type starsPayment struct {
	Payload  string `json:"invoice_payload"`
	Currency string `json:"currency"`
	Total    int    `json:"total_amount"`
	Charge   string `json:"telegram_payment_charge_id"`
	From     struct {
		ID int64 `json:"id"`
	} `json:"from"`
}

type starsPairCode struct {
	Ref     string
	Expires time.Time
}

type starsOrder struct {
	CheckoutID string
	User       int64
	Ref        string
	Plan       string
	Amount     int
	Charge     string
	Status     string
}

type starsState struct {
	Codes    map[string]starsPairCode
	Accounts map[int64]string
	Orders   map[string]starsOrder
}

var starsRef = regexp.MustCompile(`^[a-fA-F0-9]{32}$`)

var starsPlans = []struct {
	Name    string
	Devices int
	RUB     string
}{
	{"Solo", 1, "149.99"}, {"Plus", 3, "359.99"},
	{"Family", 5, "524.99"}, {"Max", 10, "899.99"},
}

func newStarsID() string {
	var raw [16]byte
	rand.Read(raw[:])
	return hex.EncodeToString(raw[:])
}

func (b *safeTelegramBot) starsCommand(chatID int64, cmd, arg string) (bool, error) {
	now := time.Now()
	s := b.stars
	admin := strconv.FormatInt(chatID, 10) == b.adminChatID
	switch cmd {
	case "/start", "/plans":
		header := "30-day plans. Each test invoice costs 1 test Star."
		devices := "devices"
		if strings.EqualFold(arg, "ru") {
			header = "Тарифы на 30 дней. Тестовый счёт — 1 тестовая звезда."
			devices = "устр."
		}
		for _, plan := range starsPlans {
			header += fmt.Sprintf("\n%s · %d %s · %s RUB", plan.Name, plan.Devices, devices, plan.RUB)
		}
		b.sendText(chatID, header+"\n/plans ru · /pair <code> · /buy <Solo|Plus|Family|Max> · /terms · /paysupport")
	case "/pair":
		code, ok := s.Codes[arg]
		if !ok || !now.Before(code.Expires) {
			b.sendText(chatID, "Pairing code is invalid or expired.")
			break
		}
		old, hadAccount := s.Accounts[chatID]
		delete(s.Codes, arg)
		s.Accounts[chatID] = code.Ref
		if err := b.saveState(); err != nil {
			s.Codes[arg] = code
			if hadAccount {
				s.Accounts[chatID] = old
			} else {
				delete(s.Accounts, chatID)
			}
			return true, err
		}
		b.sendText(chatID, "Test account paired.")
	case "/buy":
		ref := s.Accounts[chatID]
		if ref == "" {
			b.sendText(chatID, "Pair a test account first with /pair.")
			break
		}
		for _, plan := range starsPlans {
			if !strings.EqualFold(arg, plan.Name) {
				continue
			}
			id := newStarsID()
			s.Orders[id] = starsOrder{User: chatID, Ref: ref, Plan: plan.Name, Amount: 1, Status: "open"}
			if err := b.saveState(); err != nil {
				delete(s.Orders, id)
				return true, err
			}
			return true, b.postJSON("sendInvoice", map[string]any{
				"chat_id": chatID, "title": plan.Name + " test",
				"description": "30-day VPN plan test. Activation is manual.",
				"payload":     id, "start_parameter": "stars-test", "currency": "XTR",
				"prices": []map[string]any{{"label": plan.Name, "amount": 1}},
			})
		}
		b.sendText(chatID, "Choose a plan shown in /plans.")
	case "/paircode", "/pending", "/done", "/refund", "/reply":
		if !admin {
			b.sendText(chatID, "Owner command.")
			break
		}
		return true, b.starsAdmin(chatID, cmd, arg, now)
	default:
		return false, nil
	}
	return true, nil
}

func (b *safeTelegramBot) starsAdmin(chatID int64, cmd, arg string, now time.Time) error {
	s := b.stars
	switch cmd {
	case "/paircode":
		// The owner distributes this code out of band to the test-account holder.
		if !starsRef.MatchString(arg) {
			b.sendText(chatID, "Use /paircode <opaque test account reference>.")
			return nil
		}
		code := newStarsID()
		s.Codes[code] = starsPairCode{Ref: arg, Expires: now.Add(10 * time.Minute)}
		if err := b.saveState(); err != nil {
			delete(s.Codes, code)
			return err
		}
		b.sendText(chatID, "Single-use code, valid for 10 minutes: "+code)
	case "/pending":
		found := false
		for id, order := range s.Orders {
			if order.Status == "paid" {
				found = true
				b.sendText(chatID, fmt.Sprintf("%s · %s · %s · %d XTR", id, order.Ref, order.Plan, order.Amount))
			}
		}
		if !found {
			b.sendText(chatID, "No payments awaiting manual activation.")
		}
	case "/done", "/refund":
		order := s.Orders[arg]
		if order.Status != "paid" && !(cmd == "/refund" && order.Status == "done") {
			b.sendText(chatID, "Order is unavailable for this action.")
			return nil
		}
		old := order
		if cmd == "/refund" {
			if err := b.postJSON("refundStarPayment", map[string]any{
				"user_id": order.User, "telegram_payment_charge_id": order.Charge,
			}); err != nil {
				return err
			}
			order.Status = "refunded"
		} else {
			order.Status = "done"
		}
		s.Orders[arg] = order
		if err := b.saveState(); err != nil {
			s.Orders[arg] = old
			return err
		}
		b.sendText(chatID, "Order "+arg+" marked "+order.Status+".")
	case "/reply":
		target, message, _ := strings.Cut(arg, " ")
		id, err := strconv.ParseInt(target, 10, 64)
		if err != nil || id <= 0 || strings.TrimSpace(message) == "" {
			b.sendText(chatID, "Use /reply <Telegram user ID> <message>.")
			return nil
		}
		b.sendText(id, sanitizeBotText(message, b.token))
	}
	return nil
}

func (b *safeTelegramBot) starsPreCheckout(id string, payment starsPayment) error {
	order := b.stars.Orders[payment.Payload]
	ok := id != "" && (order.CheckoutID == "" || order.CheckoutID == id) && order.Status == "open" && order.User == payment.From.ID &&
		payment.Currency == "XTR" && order.Amount == payment.Total
	if ok && order.CheckoutID == "" {
		previous := order
		order.CheckoutID = id
		b.stars.Orders[payment.Payload] = order
		if err := b.saveState(); err != nil {
			b.stars.Orders[payment.Payload] = previous
			return err
		}
	}
	response := map[string]any{"pre_checkout_query_id": id, "ok": ok}
	if !ok {
		response["error_message"] = "This test invoice is invalid or closed."
	}
	return b.postJSON("answerPreCheckoutQuery", response)
}

func (b *safeTelegramBot) recordStarsPayment(user int64, payment starsPayment) error {
	for _, order := range b.stars.Orders {
		if payment.Charge != "" && order.Charge == payment.Charge {
			return nil
		}
	}
	order := b.stars.Orders[payment.Payload]
	if order.Status != "open" || order.CheckoutID == "" || order.User != user || payment.Currency != "XTR" ||
		order.Amount != payment.Total || payment.Charge == "" {
		b.sendText(user, "This test payment could not be matched. Contact /paysupport.")
		return nil
	}
	old := order
	order.Charge, order.Status = payment.Charge, "paid"
	b.stars.Orders[payment.Payload] = order
	if err := b.saveState(); err != nil {
		b.stars.Orders[payment.Payload] = old
		return err
	}
	b.sendText(user, "Test payment recorded. Manual activation is pending.")
	return nil
}
