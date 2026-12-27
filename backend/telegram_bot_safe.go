package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
)

var (
	accountKeyRegex      = regexp.MustCompile(`(?i)\bND-[A-Z0-9]{4}-[A-Z0-9]{4}-[A-Z0-9]{4}-([A-Z0-9]{4})\b`)
	safeBotStartOnce     sync.Once
	safeBotDefaultTerms  = "NEVERDARK VPN Terms:\nSubscriptions grant access for the selected plan period and device limit. Support and refund requests are handled manually via /paysupport."
	safeBotWelcomePrompt = "Welcome to NEVERDARK VPN.\n\nPlans and payments are currently handled in the NEVERDARK app (Settings -> Account -> Choose plan).\n\nCommands:\n/id - Show your Telegram ID\n/terms - Terms of purchase\n/paysupport <message> - Contact support"
	safeBotHelpReply     = "Unknown command or message.\nSend /start for info, /id for your Telegram ID, /terms for terms, or /paysupport <message> for help."
)

type safeTGUpdate struct {
	StarsPre         *starsPayment `json:"-"`
	StarsPaid        *starsPayment `json:"-"`
	UpdateID         int64         `json:"update_id"`
	PreCheckoutQuery *struct {
		ID             string `json:"id"`
		InvoicePayload string `json:"invoice_payload"`
	} `json:"pre_checkout_query"`
	CallbackQuery *struct {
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
	} `json:"callback_query"`
	Message *struct {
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
	} `json:"message"`
}

func (u *safeTGUpdate) UnmarshalJSON(data []byte) error {
	type ordinaryUpdate safeTGUpdate
	var extra struct {
		*ordinaryUpdate
		Pre     *starsPayment `json:"pre_checkout_query"`
		Message *struct {
			Paid *starsPayment `json:"successful_payment"`
		} `json:"message"`
	}
	extra.ordinaryUpdate = (*ordinaryUpdate)(u)
	if err := json.Unmarshal(data, &extra); err != nil {
		return err
	}
	// Decode the ordinary fields separately because the outer fields shadow them.
	if err := json.Unmarshal(data, (*ordinaryUpdate)(u)); err != nil {
		return err
	}
	u.StarsPre = extra.Pre
	if extra.Message != nil {
		u.StarsPaid = extra.Message.Paid
	}
	return nil
}

type safeBotState struct {
	Stars        *starsState `json:"stars,omitempty"`
	Offset       int64       `json:"offset"`
	LastUpdateAt time.Time   `json:"lastUpdateAt,omitempty"`
}

type safeTelegramBot struct {
	token        string
	adminChatID  string
	apiBase      string
	client       *http.Client
	statePath    string
	offset       int64
	lastUpdateAt time.Time
	stars        *starsState
	bp           *bpService
	paySvc       *PayService
	paymentsOn   bool
	logf         func(format string, args ...any)
	notifyOnce   sync.Once
}

// botPaymentsEnabled keeps all bot payment, invoice, and grant paths disabled
// until explicitly enabled and legacy v1 payments are off.
func botPaymentsEnabled() bool {
	return false
}

// redactAccountKeys replaces any NEVERDARK Account Key with a masked suffix.
func redactAccountKeys(s string) string {
	return accountKeyRegex.ReplaceAllString(s, "ND-****-****-****-$1")
}

func containsAccountKey(s string) bool {
	return accountKeyRegex.MatchString(s)
}

func sanitizeBotText(s, token string) string {
	out := redactAccountKeys(s)
	if token != "" {
		out = strings.ReplaceAll(out, token, "[REDACTED]")
	}
	return out
}

// StartSafeTelegramBotIfConfigured starts a single long-polling worker for the
// production-safe informational and support commands while payments remain OFF.
func StartSafeTelegramBotIfConfigured(store *Store) {
	StartTelegramBotWithPayService(store, nil, nil)
}

// StartTelegramBotWithPayService starts the single @neverdark_vpn_bot poller
// and (when paySvc is non-nil) its managed durable notification outbox worker.
func StartTelegramBotWithPayService(store *Store, paySvc *PayService, stop <-chan struct{}) {
	if os.Getenv("TELEGRAM_STARS_TEST_ENABLED") == "true" {
		if store == nil || strings.TrimSpace(store.filePath) == "" {
			log.Print("Telegram Stars test mode requires a persistent state directory")
			return
		}
		bot := newSafeTelegramBot(
			strings.TrimSpace(os.Getenv("TEST_BOT_TOKEN")),
			strings.TrimSpace(os.Getenv("TEST_BOT_ADMIN_CHAT_ID")),
			filepath.Join(filepath.Dir(store.filePath), "telegram_stars_test_state.json"),
		)
		bot.apiBase += "/test"
		safeBotStartOnce.Do(func() {
			go func() {
				if err := bot.enableStars(); err != nil {
					log.Printf("Telegram Stars test mode stopped: %s", sanitizeBotText(err.Error(), bot.token))
					return
				}
				bot.runLoop()
			}()
		})
		return
	}
	token := strings.TrimSpace(os.Getenv("TELEGRAM_BOT_TOKEN"))
	if token == "" {
		return
	}
	statePath := ""
	if store != nil && strings.TrimSpace(store.filePath) != "" {
		statePath = filepath.Join(filepath.Dir(store.filePath), "telegram_bot_state.json")
	}
	bot := newSafeTelegramBot(token, strings.TrimSpace(os.Getenv("TELEGRAM_ADMIN_CHAT_ID")), statePath)
	bot.paySvc = paySvc
	if paySvc != nil {
		paySvc.AdminChatID = func() int64 {
			id, err := strconv.ParseInt(strings.TrimSpace(bot.adminChatID), 10, 64)
			if err != nil || id <= 0 {
				return 0
			}
			return id
		}
	}
	if bot.bp != nil && bot.bp.Alert == nil {
		bot.bp.Alert = func(kind, orderCode string) {
			if orderCode != "" {
				bot.notifyAdmin(fmt.Sprintf("PAYMENT ALERT [%s]: order %s\nUse /pending to review.", kind, orderCode))
				return
			}
			bot.notifyAdmin(fmt.Sprintf("PAYMENT ALERT [%s]\nUse /pending to review.", kind))
		}
	}
	safeBotStartOnce.Do(func() {
		go bot.runLoop()
		if stop != nil && paySvc != nil {
			bot.StartNotificationWorker(stop, 15*time.Second)
		}
	})
}

// StartNotificationWorker runs a single managed outbox delivery loop tied to stop.
// Repeated calls are safe no-ops via sync.Once.
func (b *safeTelegramBot) StartNotificationWorker(stop <-chan struct{}, interval time.Duration) {
	if b.paySvc == nil {
		return
	}
	if interval <= 0 {
		interval = 15 * time.Second
	}
	b.notifyOnce.Do(func() {
		go func() {
			ticker := time.NewTicker(interval)
			defer ticker.Stop()
			for {
				select {
				case <-stop:
					return
				case <-ticker.C:
					b.paySvc.DispatchNotifications(b.sendTextErr)
				}
			}
		}()
	})
}

func newSafeTelegramBot(token, adminChatID, statePath string) *safeTelegramBot {
	b := &safeTelegramBot{
		token:       token,
		adminChatID: adminChatID,
		apiBase:     "https://api.telegram.org/bot" + token,
		client:      &http.Client{Timeout: 35 * time.Second},
		statePath:   statePath,
		bp:          globalBP,
		paymentsOn:  botPaymentsEnabled(),
		logf:        log.Printf,
	}
	b.loadState()
	return b
}

func (b *safeTelegramBot) loadState() {
	if b.statePath == "" {
		return
	}
	data, err := os.ReadFile(b.statePath)
	if err != nil || len(data) == 0 {
		return
	}
	var st safeBotState
	if json.Unmarshal(data, &st) == nil {
		b.offset = st.Offset
		b.lastUpdateAt = st.LastUpdateAt
	}
}

func (b *safeTelegramBot) saveState() error {
	if b.statePath == "" {
		return nil
	}
	dir := filepath.Dir(b.statePath)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	body, err := json.MarshalIndent(safeBotState{
		Stars:        b.stars,
		Offset:       b.offset,
		LastUpdateAt: b.lastUpdateAt,
	}, "", "  ")
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".tg-bot-state-*")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmpName)
		}
	}()
	if _, err := tmp.Write(body); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmpName, b.statePath); err != nil {
		return err
	}
	cleanup = false
	return nil
}

func (b *safeTelegramBot) runLoop() {
	b.logf("NEVERDARK Telegram Bot started (payments_enabled=%v, offset=%d)", b.paymentsOn, b.offset)
	backoff := 2 * time.Second
	hadError := false

	for {
		err, conflict := b.pollOnce(25)
		if err != nil {
			hadError = true
			if conflict && b.stars != nil {
				b.logf("Telegram Stars test poller stopped after conflict (409)")
				return
			}
			if conflict {
				b.logf("telegram bot conflict (409): another poller is active; backing off")
				time.Sleep(15 * time.Second)
				continue
			}
			b.logf("telegram bot poll error: %s", sanitizeBotText(err.Error(), b.token))
			time.Sleep(backoff)
			if backoff < 30*time.Second {
				backoff *= 2
				if backoff > 30*time.Second {
					backoff = 30 * time.Second
				}
			}
			continue
		}
		if hadError {
			b.logf("telegram bot polling recovered (offset=%d, last_update_at=%s)", b.offset, formatBotTime(b.lastUpdateAt))
			hadError = false
		}
		backoff = 2 * time.Second
	}
}

func formatBotTime(t time.Time) string {
	if t.IsZero() {
		return "none"
	}
	return t.UTC().Format(time.RFC3339)
}

func (b *safeTelegramBot) pollOnce(timeoutSec int) (error, bool) {
	reqURL := fmt.Sprintf("%s/getUpdates?timeout=%d&offset=%d", b.apiBase, timeoutSec, b.offset)
	resp, err := b.client.Get(reqURL)
	if err != nil {
		return err, false
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return err, false
	}
	if resp.StatusCode == http.StatusConflict {
		return fmt.Errorf("telegram HTTP 409"), true
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("telegram HTTP %d", resp.StatusCode), false
	}

	var upd struct {
		OK          bool           `json:"ok"`
		Description string         `json:"description"`
		ErrorCode   int            `json:"error_code"`
		Result      []safeTGUpdate `json:"result"`
	}
	if err := json.Unmarshal(body, &upd); err != nil {
		return err, false
	}
	if !upd.OK {
		if upd.ErrorCode == http.StatusConflict {
			return fmt.Errorf("telegram API 409"), true
		}
		return fmt.Errorf("telegram API error %d: %s", upd.ErrorCode, sanitizeBotText(upd.Description, b.token)), false
	}

	for _, u := range upd.Result {
		if u.UpdateID < b.offset {
			continue
		}
		kind := ""
		if b.stars != nil {
			var err error
			kind, err = b.handleStarsUpdate(u)
			if err != nil {
				return err, false
			}
		}
		if kind == "" {
			kind = b.handleUpdate(u)
		}
		oldOffset, oldTime := b.offset, b.lastUpdateAt
		b.offset = u.UpdateID + 1
		b.lastUpdateAt = time.Now().UTC()
		if err := b.saveState(); err != nil {
			if b.stars != nil {
				b.offset, b.lastUpdateAt = oldOffset, oldTime
				return err, false
			}
			b.logf("telegram bot state save error: %s", sanitizeBotText(err.Error(), b.token))
		}
		b.logf("telegram bot processed update_id=%d type=%s offset=%d last_update_at=%s",
			u.UpdateID, kind, b.offset, formatBotTime(b.lastUpdateAt))
	}
	return nil, false
}

func (b *safeTelegramBot) handleUpdate(u safeTGUpdate) string {
	if u.PreCheckoutQuery != nil {
		// Payments are OFF: never approve pre-checkout queries.
		b.postJSON("answerPreCheckoutQuery", map[string]any{
			"pre_checkout_query_id": u.PreCheckoutQuery.ID,
			"ok":                    false,
			"error_message":         "Payments in this bot are currently disabled. Use the NEVERDARK app.",
		})
		return "pre_checkout_rejected"
	}

	if u.CallbackQuery != nil {
		b.postJSON("answerCallbackQuery", map[string]any{
			"callback_query_id": u.CallbackQuery.ID,
		})
		chatID := u.CallbackQuery.From.ID
		if u.CallbackQuery.Message != nil && u.CallbackQuery.Message.Chat.ID != 0 {
			chatID = u.CallbackQuery.Message.Chat.ID
		}
		if strings.HasPrefix(u.CallbackQuery.Data, "pay:") {
			// Buying in Telegram is retired: orders are created in the app or on
			// the website, through the single PayService engine.
			if chatID != 0 {
				b.sendText(chatID, "Buying in Telegram is retired. Open the NEVERDARK app or the website to pay: Solo 149.99, Plus 359.99, Family 524.99, Max 899.99 RUB for 30 days.")
			}
			return "pay_callback_retired"
		}
		if chatID != 0 {
			b.sendText(chatID, safeBotHelpReply)
		}
		return "callback_ignored"
	}

	if u.Message == nil {
		return "other"
	}
	if u.Message.Chat.Type != "" && u.Message.Chat.Type != "private" {
		return "non_private_ignored"
	}

	chatID := u.Message.Chat.ID
	userID := chatID
	if u.Message.From != nil && u.Message.From.ID != 0 {
		userID = u.Message.From.ID
	}

	if u.Message.SuccessfulPayment != nil {
		// Payments are OFF: never grant, complete orders, or touch store.
		b.logf("telegram bot ignored unexpected successful_payment while payments_enabled=false (update_id=%d)", u.UpdateID)
		b.sendText(chatID, "Bot payments are currently disabled. Please contact /paysupport if you were charged.")
		return "successful_payment_ignored"
	}

	rawText := strings.TrimSpace(u.Message.Text)
	if rawText == "" {
		b.sendText(chatID, safeBotHelpReply)
		return "empty_message"
	}

	cmd, arg := parseBotCommand(rawText)
	if cmd == "/link" && b.telegramLinkEnabled() {
		return b.handleLinkCommand(chatID, userID, arg)
	}
	if b.paySvc != nil {
		if kind := b.handlePayServiceCommand(chatID, userID, cmd, arg); kind != "" {
			return kind
		}
	} else if b.bp != nil && b.bp.cfg.MasterEnabled {
		if kind := b.handleBlueprintCommand(chatID, userID, cmd, arg); kind != "" {
			return kind
		}
	}
	switch cmd {
	case "/start":
		// Even when `/start <orderId>` is sent, payments are OFF: never send an invoice.
		b.sendText(chatID, safeBotWelcomePrompt)
		return "cmd_start"
	case "/bybitcheck":
		b.sendText(chatID, handleBybitCheckCommand(arg))
		return "cmd_bybitcheck"
	case "/id":
		b.sendText(chatID, fmt.Sprintf("Your Telegram ID: %d", userID))
		return "cmd_id"
	case "/terms":
		b.sendText(chatID, safeBotDefaultTerms)
		return "cmd_terms"
	case "/paysupport", "/support":
		if arg == "" {
			b.sendText(chatID, "Describe your issue after the command, for example:\n/paysupport I paid in the app and need help")
			return "cmd_paysupport_prompt"
		}
		redacted := redactAccountKeys(arg)
		if b.forwardSupport(userID, redacted) {
			b.sendText(chatID, "Support request received. We will reply here.")
			return "cmd_paysupport_sent"
		}
		b.sendText(chatID, "Support messaging is temporarily unavailable. Please try again later.")
		return "cmd_paysupport_unavailable"
	default:
		if containsAccountKey(rawText) {
			b.sendText(chatID, "For your security, do not send your Account Key in Telegram chat. Use /start or /paysupport if you need help.")
			return "account_key_redacted"
		}
		b.sendText(chatID, safeBotHelpReply)
		return "unknown_message"
	}
}

func parseBotCommand(text string) (string, string) {
	fields := strings.Fields(text)
	if len(fields) == 0 || !strings.HasPrefix(fields[0], "/") {
		return "", ""
	}
	cmd := strings.ToLower(fields[0])
	if at := strings.IndexByte(cmd, '@'); at >= 0 {
		cmd = cmd[:at]
	}
	idx := strings.Index(text, fields[0])
	rest := strings.TrimSpace(text[idx+len(fields[0]):])
	return cmd, rest
}

func (b *safeTelegramBot) notifyAdmin(message string) bool {
	if strings.TrimSpace(b.adminChatID) == "" {
		return false
	}
	adminID, err := strconv.ParseInt(strings.TrimSpace(b.adminChatID), 10, 64)
	if err != nil || adminID <= 0 {
		return false
	}
	return b.postJSON("sendMessage", map[string]any{
		"chat_id": adminID,
		"text":    sanitizeBotText(message, b.token),
	}) == nil
}

func (b *safeTelegramBot) forwardSupport(userID int64, safeMessage string) bool {
	msg := fmt.Sprintf("SUPPORT from user %d:\n%s\nReply with: /reply %d <message>", userID, safeMessage, userID)
	return b.notifyAdmin(msg)
}

func (b *safeTelegramBot) sendText(chatID int64, text string) {
	_ = b.sendTextErr(chatID, text)
}

func (b *safeTelegramBot) sendTextErr(chatID int64, text string) error {
	return b.postJSON("sendMessage", map[string]any{
		"chat_id": chatID,
		"text":    sanitizeBotText(text, b.token),
	})
}

func formatBotButtonLabel(data string) string {
	parts := strings.Split(data, ":")
	if len(parts) < 2 || parts[0] != "pay" {
		return data
	}
	switch parts[1] {
	case "plan":
		if len(parts) >= 3 {
			d, _ := strconv.Atoi(parts[2])
			if p, ok := bpPriceMinor("RUB", d); ok {
				return fmt.Sprintf("%s (%d dev) · %s RUB", bpPlanCodeForDevices(d), d, bpFormatMinor(p, 2))
			}
			return fmt.Sprintf("%s (%d dev)", bpPlanCodeForDevices(d), d)
		}
	case "cur":
		if len(parts) >= 3 {
			return parts[2]
		}
	case "method":
		if len(parts) >= 3 {
			switch parts[2] {
			case "sbp":
				return "SBP (Instant RUB)"
			case "card":
				return "Bank Card"
			case "bybit_uid":
				return "USDT (Bybit UID)"
			case "cryptobot":
				return "CryptoBot (USDT)"
			case "ngn_transfer":
				return "NGN Transfer"
			case "ngn_card":
				return "NGN Card"
			default:
				return parts[2]
			}
		}
	case "check":
		return "Check payment status"
	case "cancel":
		return "Cancel order"
	case "status":
		return "My subscription"
	}
	return data
}

func (b *safeTelegramBot) sendBotReply(chatID int64, reply bpBotReply) {
	payload := map[string]any{
		"chat_id": chatID,
		"text":    reply.Text,
	}
	if len(reply.Buttons) > 0 {
		var rows [][]map[string]string
		for _, data := range reply.Buttons {
			rows = append(rows, []map[string]string{{
				"text":          formatBotButtonLabel(data),
				"callback_data": data,
			}})
		}
		payload["reply_markup"] = map[string]any{"inline_keyboard": rows}
	}
	b.postJSON("sendMessage", payload)
}

func (b *safeTelegramBot) isAdminUser(userID int64) bool {
	if b.adminChatID == "" || userID == 0 {
		return false
	}
	adminID, err := strconv.ParseInt(strings.TrimSpace(b.adminChatID), 10, 64)
	return err == nil && adminID != 0 && adminID == userID
}

func (b *safeTelegramBot) telegramLinkEnabled() bool {
	if envBool("TELEGRAM_LINK_ENABLED") {
		return true
	}
	return b.bp != nil && b.bp.cfg.TelegramLinkEnabled
}

func (b *safeTelegramBot) handleLinkCommand(chatID, userID int64, arg string) string {
	if arg == "" {
		b.sendText(chatID, "Send /link <code> using the 8-character code from NEVERDARK Settings -> Account.")
		return "bp_link_help"
	}
	var err error
	if b.paySvc != nil {
		_, err = b.paySvc.LinkRedeem(arg, userID)
	} else if b.bp != nil {
		_, err = b.bp.LinkRedeem(arg, userID)
	} else {
		b.sendText(chatID, "Account linking is currently unavailable.")
		return "bp_link_unavailable"
	}
	if err != nil {
		b.sendText(chatID, "Link code is invalid or expired. Generate a new one in the app.")
		return "bp_link_invalid"
	}
	b.sendText(chatID, "Account linked! Return to the NEVERDARK app to confirm your linked status.")
	return "bp_link_ok"
}

// handlePayServiceCommand routes all active Telegram payment and owner commands
// through the single authoritative PayService engine.
func (b *safeTelegramBot) handlePayServiceCommand(chatID, userID int64, cmd, arg string) string {
	switch cmd {
	case "/buy", "/plans":
		b.sendText(chatID, "To purchase or renew a NEVERDARK plan, open the NEVERDARK app -> Settings -> Account -> Choose plan.")
		return "pay_buy_app"
	case "/orders":
		acct, linked := b.paySvc.AccountForTelegram(userID)
		if !linked {
			b.sendText(chatID, "Link your account first: open NEVERDARK app -> Settings -> Account -> Link Telegram, then send /link <code> here.")
			return "pay_orders_unlinked"
		}
		orders := b.paySvc.ListForAccount(acct)
		if len(orders) == 0 {
			b.sendText(chatID, "No payment orders found for your linked account.")
			return "pay_orders_empty"
		}
		var lines []string
		for _, o := range orders {
			lines = append(lines, fmt.Sprintf("%s · %s · %s %s · %s",
				o.Code, o.Plan, PayFormat(o.Way, o.TotalMinor), o.Currency, o.Status))
		}
		b.sendText(chatID, "Recent orders:\n"+strings.Join(lines, "\n"))
		return "pay_orders"
	case "/tx":
		acct, linked := b.paySvc.AccountForTelegram(userID)
		if !linked {
			b.sendText(chatID, "Link your account first with /link <code>.")
			return "pay_tx_unlinked"
		}
		target, ref, _ := strings.Cut(strings.TrimSpace(arg), " ")
		ref = strings.TrimSpace(ref)
		if target == "" || ref == "" {
			b.sendText(chatID, "Usage: /tx <order_id_or_code> <payment_reference>")
			return "pay_tx_usage"
		}
		ord, err := b.paySvc.FindOrderForAccount(acct, target)
		if err != nil {
			b.sendText(chatID, "Order not found for your linked account.")
			return "pay_tx_not_found"
		}
		updated, err := b.paySvc.Claim(ord.ID, acct, ref)
		if err != nil {
			b.sendText(chatID, "Could not record payment proof: "+err.Error())
			return "pay_tx_err"
		}
		b.sendText(chatID, fmt.Sprintf("Order %s updated. Status: %s\nWaiting for owner verification.", updated.Code, updated.Status))
		return "pay_tx_ok"
	case "/pending":
		if !b.isAdminUser(userID) {
			b.sendText(chatID, "Owner command.")
			return "pay_admin_denied"
		}
		rows := b.paySvc.ListPendingClaims()
		if len(rows) == 0 {
			b.sendText(chatID, "No orders awaiting manual confirmation.")
			return "pay_pending_empty"
		}
		var lines []string
		for _, o := range rows {
			note := ""
			if o.ClaimNote != "" {
				note = " ref=" + o.ClaimNote
			}
			lines = append(lines, fmt.Sprintf("%s (%s) · ...%s · %s · %s %s · %s%s",
				o.Code, o.ID, payLast4(o.AccountKey), o.Plan, PayFormat(o.Way, o.TotalMinor), o.Currency, o.Status, note))
		}
		b.sendText(chatID, "Pending manual confirmation:\n"+strings.Join(lines, "\n"))
		return "pay_pending"
	case "/done":
		if !b.isAdminUser(userID) {
			b.sendText(chatID, "Owner command.")
			return "pay_admin_denied"
		}
		target := strings.TrimSpace(arg)
		if target == "" {
			b.sendText(chatID, "Usage: /done <order_id_or_code>")
			return "pay_done_usage"
		}
		ord, err := b.paySvc.FindOrder(target)
		if err != nil {
			b.sendText(chatID, "Order not found: "+target)
			return "pay_done_not_found"
		}
		res, err := b.paySvc.Confirm(ord.ID, "owner-tg", 0)
		if err != nil {
			b.sendText(chatID, "Cannot confirm "+ord.Code+": "+err.Error())
			return "pay_done_err"
		}
		expLine := ""
		if res.EndsAt != nil && !res.EndsAt.IsZero() {
			expLine = "\nExpires: " + res.EndsAt.UTC().Format("2006-01-02 15:04 UTC")
		}
		b.sendText(chatID, fmt.Sprintf("Order %s confirmed (%s, %d days).%s", res.Code, res.Plan, res.CreditedDays, expLine))
		return "pay_done_ok"
	case "/refund":
		if !b.isAdminUser(userID) {
			b.sendText(chatID, "Owner command.")
			return "pay_admin_denied"
		}
		// One reviewed refund flow: /refund records the review, and only an
		// explicit second message with the external reference completes it.
		target, reason, _ := strings.Cut(strings.TrimSpace(arg), " ")
		reason = strings.TrimSpace(reason)
		if target == "" || reason == "" {
			b.sendText(chatID, "Usage: /refund <order_id_or_code> <reason>")
			return "pay_refund_usage"
		}
		ord, err := b.paySvc.FindOrder(target)
		if err != nil {
			b.sendText(chatID, "Order not found: "+target)
			return "pay_refund_not_found"
		}
		res, err := b.paySvc.RefundReview(ord.ID, "owner-tg", reason, "", "preserve_entitlement", false)
		if err != nil {
			b.sendText(chatID, "Cannot review a refund for "+ord.Code+": "+err.Error())
			return "pay_refund_err"
		}
		b.sendText(chatID, fmt.Sprintf("Refund review recorded for %s: %s\nTo complete it, send:\n/refund-confirm %s <external-ref> %s", res.Code, reason, res.Code, reason))
		return "pay_refund_review"
	case "/refund-confirm":
		if !b.isAdminUser(userID) {
			b.sendText(chatID, "Owner command.")
			return "pay_admin_denied"
		}
		parts := strings.SplitN(strings.TrimSpace(arg), " ", 3)
		if len(parts) < 3 || strings.TrimSpace(parts[1]) == "" || strings.TrimSpace(parts[2]) == "" {
			b.sendText(chatID, "Usage: /refund-confirm <order_id_or_code> <external-ref> <reason>")
			return "pay_refund_usage"
		}
		ord, err := b.paySvc.FindOrder(parts[0])
		if err != nil {
			b.sendText(chatID, "Order not found: "+parts[0])
			return "pay_refund_not_found"
		}
		res, err := b.paySvc.RefundReview(ord.ID, "owner-tg", parts[2], parts[1], "preserve_entitlement", true)
		if err != nil {
			b.sendText(chatID, "Cannot refund "+ord.Code+": "+err.Error())
			return "pay_refund_err"
		}
		b.sendText(chatID, fmt.Sprintf("Order %s marked REFUNDED (external ref %s).", res.Code, parts[1]))
		return "pay_refund_ok"
	case "/reply":
		if !b.isAdminUser(userID) {
			b.sendText(chatID, "Owner command.")
			return "pay_admin_denied"
		}
		target, msg, _ := strings.Cut(strings.TrimSpace(arg), " ")
		id, err := strconv.ParseInt(target, 10, 64)
		if err != nil || id <= 0 || strings.TrimSpace(msg) == "" {
			b.sendText(chatID, "Usage: /reply <telegram_user_id> <message>")
			return "pay_reply_usage"
		}
		b.sendText(id, sanitizeBotText(msg, b.token))
		b.sendText(chatID, "Reply sent.")
		return "pay_reply_ok"
	}
	return ""
}

func (b *safeTelegramBot) handleBlueprintCommand(chatID, userID int64, cmd, arg string) string {
	switch cmd {
	case "/link", "/pair":
		return b.handleLinkCommand(chatID, userID, arg)
	case "/buy", "/plans":
		if _, linked := b.bp.AccountForTelegram(userID); !linked {
			b.sendText(chatID, "Pair your account first: generate a Link Code in the NEVERDARK app and send /link <code>.")
			return "bp_buy_unlinked"
		}
		ru := strings.EqualFold(strings.TrimSpace(arg), "ru")
		text := "NEVERDARK 30-day plans:\n• Solo (1 device) — 149.99 RUB\n• Plus (3 devices) — 359.99 RUB\n• Family (5 devices) — 524.99 RUB\n• Max (10 devices) — 899.99 RUB"
		if ru {
			text = "Тарифы NEVERDARK на 30 дней:\n• Solo (1 устр.) — 149.99 RUB\n• Plus (3 устр.) — 359.99 RUB\n• Family (5 устр.) — 524.99 RUB\n• Max (10 устр.) — 899.99 RUB"
		}
		b.sendText(chatID, text+"\n\nBuy in the NEVERDARK app or on the website. Telegram checkout is retired.")
		return "bp_buy"
	case "/orders":
		acct, linked := b.bp.AccountForTelegram(userID)
		if !linked {
			b.sendText(chatID, "Link your account first with /link <code>.")
			return "bp_orders_unlinked"
		}
		orders := b.bp.OrdersForAccount(acct)
		if len(orders) == 0 {
			b.sendText(chatID, "No payment orders found for your linked account.")
			return "bp_orders_empty"
		}
		var lines []string
		for _, o := range orders {
			lines = append(lines, fmt.Sprintf("%s · %s (%d dev) · %s %s · %s",
				o.Code, bpPlanCodeForDevices(o.Devices), o.Devices,
				bpFormatMinor(o.AmountMinor, bpScale(o.Currency)), o.Currency, o.State))
		}
		b.sendText(chatID, "Recent orders:\n"+strings.Join(lines, "\n"))
		return "bp_orders"
	case "/tx":
		acct, linked := b.bp.AccountForTelegram(userID)
		if !linked {
			b.sendText(chatID, "Link your account first with /link <code>.")
			return "bp_tx_unlinked"
		}
		fields := strings.Fields(arg)
		if len(fields) < 2 {
			b.sendText(chatID, "Usage: /tx <order-code> <txid> [sender_uid]")
			return "bp_tx_usage"
		}
		senderUID := ""
		if len(fields) >= 3 {
			senderUID = fields[2]
		}
		ord, err := b.bp.ClaimCryptoByCode(acct, fields[0], senderUID, fields[1])
		if err != nil {
			b.sendText(chatID, "Could not record transaction: "+err.Error())
			return "bp_tx_err"
		}
		if globalBybit != nil && globalBybit.enabled && globalBybit.lister != nil && ord.TxID != "" {
			st := b.bp.ReconcileCryptoTx(context.Background(), ord.ID, globalBybit.lister)
			if st != "" {
				ord.State = st
			}
		}
		b.sendText(chatID, fmt.Sprintf("Order %s updated (%s). Status: %s\nWaiting for owner verification.", ord.Code, ord.TxID, ord.State))
		b.notifyAdmin(fmt.Sprintf("PAYMENT PROOF SUBMITTED\nOrder: %s (%s)\nAccount: ...%s\nPlan: %s (%d dev) · %s %s\nTX: %s\nStatus: %s\nApprove with: /done %s",
			ord.Code, ord.ID, payLast4(ord.AccountRef), bpPlanCodeForDevices(ord.Devices), ord.Devices,
			bpFormatMinor(ord.AmountMinor, bpScale(ord.Currency)), ord.Currency, ord.TxID, ord.State, ord.Code))
		return "bp_tx_ok"
	case "/pending":
		if !b.isAdminUser(userID) {
			b.sendText(chatID, "Owner command.")
			return "bp_admin_denied"
		}
		rows := b.bp.PendingOrders()
		if len(rows) == 0 {
			b.sendText(chatID, "No orders awaiting manual confirmation.")
			return "bp_pending_empty"
		}
		var lines []string
		for _, o := range rows {
			txNote := ""
			if o.TxID != "" {
				txNote = " tx=" + o.TxID
			}
			lines = append(lines, fmt.Sprintf("%s (%s) · ...%s · %s (%d dev) · %s %s · %s%s",
				o.Code, o.ID, payLast4(o.AccountRef), bpPlanCodeForDevices(o.Devices), o.Devices,
				bpFormatMinor(o.AmountMinor, bpScale(o.Currency)), o.Currency, o.State, txNote))
		}
		b.sendText(chatID, "Pending manual activation:\n"+strings.Join(lines, "\n"))
		return "bp_pending"
	case "/done":
		if !b.isAdminUser(userID) {
			b.sendText(chatID, "Owner command.")
			return "bp_admin_denied"
		}
		target, reason, _ := strings.Cut(strings.TrimSpace(arg), " ")
		if target == "" {
			b.sendText(chatID, "Usage: /done <orderId_or_code> [reason]")
			return "bp_done_usage"
		}
		if reason == "" {
			reason = "owner telegram /done"
		}
		ord, err := b.bp.AdminAccept(target, "owner-tg", reason)
		if err != nil {
			b.sendText(chatID, "Cannot activate "+target+": "+err.Error())
			return "bp_done_err"
		}
		planName := bpPlanCodeForDevices(ord.Devices)
		expiryLine := ""
		if ord.Grant != nil && !ord.Grant.ExpiresAt.IsZero() {
			expiryLine = "\nExpires: " + ord.Grant.ExpiresAt.UTC().Format("2006-01-02 15:04 UTC")
			if ord.Grant.GrandfatherUntil != nil && !ord.Grant.GrandfatherUntil.IsZero() {
				expiryLine += "\nExisting devices keep working until: " + ord.Grant.GrandfatherUntil.UTC().Format("2006-01-02 15:04 UTC")
			}
		}
		b.sendText(chatID, fmt.Sprintf("Order %s activated (%s, %d devices).%s", ord.Code, planName, ord.Devices, expiryLine))
		if tgID, ok := b.bp.TelegramForAccount(ord.AccountRef); ok {
			b.sendText(tgID, fmt.Sprintf("Your NEVERDARK %s plan (%d devices, order %s) is now active!%s", planName, ord.Devices, ord.Code, expiryLine))
		}
		return "bp_done_ok"
	case "/refund":
		if !b.isAdminUser(userID) {
			b.sendText(chatID, "Owner command.")
			return "bp_admin_denied"
		}
		// Reviewed refund: the first message records the review, the explicit
		// confirmation marks the legacy order refunded.
		target, reason, _ := strings.Cut(strings.TrimSpace(arg), " ")
		if target == "" || strings.TrimSpace(reason) == "" {
			b.sendText(chatID, "Usage: /refund <orderId_or_code> <reason>")
			return "bp_refund_usage"
		}
		b.sendText(chatID, fmt.Sprintf("Refund review recorded for %s: %s\nTo complete it, send:\n/refund-confirm %s %s", target, reason, target, reason))
		return "bp_refund_review"
	case "/refund-confirm":
		if !b.isAdminUser(userID) {
			b.sendText(chatID, "Owner command.")
			return "bp_admin_denied"
		}
		target, reason, _ := strings.Cut(strings.TrimSpace(arg), " ")
		if target == "" || strings.TrimSpace(reason) == "" {
			b.sendText(chatID, "Usage: /refund-confirm <orderId_or_code> <reason>")
			return "bp_refund_usage"
		}
		ord, err := b.bp.AdminRefundMark(target, "owner-tg", reason)
		if err != nil {
			b.sendText(chatID, "Cannot refund "+target+": "+err.Error())
			return "bp_refund_err"
		}
		b.sendText(chatID, fmt.Sprintf("Order %s marked REFUNDED.", ord.Code))
		if tgID, ok := b.bp.TelegramForAccount(ord.AccountRef); ok {
			b.sendText(tgID, fmt.Sprintf("Order %s has been marked refunded.", ord.Code))
		}
		return "bp_refund_ok"
	case "/reply":
		if !b.isAdminUser(userID) {
			b.sendText(chatID, "Owner command.")
			return "bp_admin_denied"
		}
		target, msg, _ := strings.Cut(strings.TrimSpace(arg), " ")
		id, err := strconv.ParseInt(target, 10, 64)
		if err != nil || id <= 0 || strings.TrimSpace(msg) == "" {
			b.sendText(chatID, "Usage: /reply <telegram_user_id> <message>")
			return "bp_reply_usage"
		}
		b.sendText(id, sanitizeBotText(msg, b.token))
		b.sendText(chatID, "Reply sent.")
		return "bp_reply_ok"
	}
	return ""
}

func (b *safeTelegramBot) postJSON(method string, payload map[string]any) error {
	body, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	resp, err := b.client.Post(b.apiBase+"/"+method, "application/json", bytes.NewReader(body))
	if err != nil {
		b.logf("telegram bot %s error: %s", method, sanitizeBotText(err.Error(), b.token))
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		b.logf("telegram bot %s HTTP %d", method, resp.StatusCode)
		return fmt.Errorf("telegram %s HTTP %d", method, resp.StatusCode)
	}
	if b.stars != nil {
		var result struct {
			OK bool `json:"ok"`
		}
		if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&result); err != nil {
			return err
		}
		if !result.OK {
			return fmt.Errorf("telegram %s failed", method)
		}
	}
	return nil
}

func (b *safeTelegramBot) enableStars() error {
	admin, err := strconv.ParseInt(b.adminChatID, 10, 64)
	if b.token == "" || err != nil || admin <= 0 || b.statePath == "" {
		return fmt.Errorf("test token, private admin ID and state path are required")
	}
	resp, err := b.client.Get(b.apiBase + "/getMe")
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	var identity struct {
		OK     bool `json:"ok"`
		Result struct {
			Username string `json:"username"`
		} `json:"result"`
	}
	if resp.StatusCode != http.StatusOK ||
		json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&identity) != nil ||
		!identity.OK || !strings.EqualFold(identity.Result.Username, "neverdark_test_bot") {
		return fmt.Errorf("dedicated test endpoint did not verify @neverdark_test_bot")
	}
	data, err := os.ReadFile(b.statePath)
	switch {
	case os.IsNotExist(err):
		b.stars = &starsState{
			Codes:    make(map[string]starsPairCode),
			Accounts: make(map[int64]string),
			Orders:   make(map[string]starsOrder),
		}
		return b.saveState()
	case err != nil:
		return err
	}
	var state safeBotState
	if json.Unmarshal(data, &state) != nil || state.Stars == nil ||
		state.Stars.Codes == nil || state.Stars.Accounts == nil || state.Stars.Orders == nil {
		return fmt.Errorf("invalid Stars state file")
	}
	b.stars, b.offset, b.lastUpdateAt = state.Stars, state.Offset, state.LastUpdateAt
	return nil
}

func (b *safeTelegramBot) handleStarsUpdate(u safeTGUpdate) (string, error) {
	if u.StarsPre != nil && u.PreCheckoutQuery != nil {
		if err := b.starsPreCheckout(u.PreCheckoutQuery.ID, *u.StarsPre); err != nil {
			b.logf("Telegram test checkout answer failed: %s", sanitizeBotText(err.Error(), b.token))
		}
		return "stars_checkout", nil
	}
	msg := u.Message
	if msg == nil {
		return "", nil
	}
	if msg.Chat.Type != "private" || msg.From == nil || msg.Chat.ID != msg.From.ID {
		return "stars_non_private_ignored", nil
	}
	if u.StarsPaid != nil {
		return "stars_payment", b.recordStarsPayment(msg.From.ID, *u.StarsPaid)
	}
	cmd, arg := parseBotCommand(strings.TrimSpace(msg.Text))
	handled, err := b.starsCommand(msg.Chat.ID, cmd, arg)
	if handled {
		return "stars_command", err
	}
	return "", err
}
