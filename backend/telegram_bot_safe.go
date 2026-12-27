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
	safeBotHelpReply     = "Unknown command or message.\nSend /start for info, /id for your Telegram ID, /plans to buy, /link CODE to link your account, /terms for terms, or /paysupport <message> for help."

	// safeBotPayWelcomePrompt is used only while bot payments are enabled
	// (PAYMENTS_V2_ENABLED=1 and a provider flag on).
	safeBotPayWelcomePrompt = "Welcome to NEVERDARK VPN.\n\nCommands:\n/plans - Choose a plan and pay\n/link CODE - Link your NEVERDARK account\n/id - Show your Telegram ID\n/terms - Terms of purchase\n/paysupport <message> - Contact support"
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
	paymentsOn   bool
	bp           *bpService // blueprint pay: callbacks; flag-gated in dispatch
	logf         func(format string, args ...any)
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
	bot.bp = globalBP
	safeBotStartOnce.Do(func() {
		go bot.runLoop()
	})
}

func newSafeTelegramBot(token, adminChatID, statePath string) *safeTelegramBot {
	b := &safeTelegramBot{
		token:       token,
		adminChatID: adminChatID,
		apiBase:     "https://api.telegram.org/bot" + token,
		client:      &http.Client{Timeout: 35 * time.Second},
		statePath:   statePath,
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
		if strings.HasPrefix(u.CallbackQuery.Data, "pay:") && b.bp != nil && b.bp.cfg.MasterEnabled {
			acct, linked := b.bp.AccountForTelegram(u.CallbackQuery.From.ID)
			if !linked {
				if chatID != 0 {
					b.sendText(chatID, "Link your account first: open the NEVERDARK app, get a link code, and redeem it here.")
				}
				return "pay_callback_unlinked"
			}
			reply := b.bp.BotCallback(context.Background(), acct, u.CallbackQuery.Data)
			if chatID != 0 {
				b.sendBotReply(chatID, reply)
			}
			return "pay_callback"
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
	switch cmd {
	case "/start":
		// `/start <orderId>` never sends an invoice; payment links come from /plans.
		if b.bp != nil && b.bp.cfg.MasterEnabled {
			b.sendText(chatID, safeBotPayWelcomePrompt)
			return "cmd_start_pay"
		}
		b.sendText(chatID, safeBotWelcomePrompt)
		return "cmd_start"
	case "/link":
		if b.bp == nil {
			b.sendText(chatID, "Account linking is unavailable right now. Use the NEVERDARK app.")
			return "cmd_link_unavailable"
		}
		if strings.TrimSpace(arg) == "" {
			b.sendText(chatID, "Open the NEVERDARK app, choose Link Telegram, then send:\n/link CODE")
			return "cmd_link_prompt"
		}
		acct, err := b.bp.LinkRedeem(arg, userID)
		if err != nil {
			b.sendText(chatID, "That link code is invalid or has expired. Create a new one in the NEVERDARK app.")
			return "cmd_link_failed"
		}
		b.sendText(chatID, fmt.Sprintf("Account linked (...%s). Payment confirmations will arrive here.", last4(acct)))
		return "cmd_link_ok"
	case "/plans", "/pay", "/buy":
		if b.bp == nil || !b.bp.cfg.MasterEnabled {
			b.sendText(chatID, safeBotWelcomePrompt)
			return "cmd_plans_disabled"
		}
		if _, linked := b.bp.AccountForTelegram(userID); !linked {
			b.sendText(chatID, "Link your account first: open the NEVERDARK app, get a link code, then send /link CODE.")
			return "cmd_plans_unlinked"
		}
		var buttons []string
		for _, d := range bpDevices {
			buttons = append(buttons, fmt.Sprintf("pay:plan:%d", d))
		}
		b.sendBotReply(chatID, bpBotReply{Text: "Choose your plan (30 days):", Buttons: buttons})
		return "cmd_plans"
	case "/bybitcheck":
		// Reconcile-only: never grants, never invoices. Flag default off.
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
		b.forwardSupport(userID, redacted)
		b.sendText(chatID, "Support request received. We will reply here.")
		return "cmd_paysupport_sent"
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

func (b *safeTelegramBot) forwardSupport(userID int64, safeMessage string) {
	if b.adminChatID == "" {
		return
	}
	adminID, err := strconv.ParseInt(b.adminChatID, 10, 64)
	if err != nil || adminID == 0 {
		return
	}
	msg := fmt.Sprintf("SUPPORT from user %d:\n%s", userID, safeMessage)
	b.sendText(adminID, msg)
}

// sendBotReply sends text plus inline buttons (callback_data values).
func (b *safeTelegramBot) sendBotReply(chatID int64, reply bpBotReply) {
	payload := map[string]any{"chat_id": chatID, "text": reply.Text}
	if len(reply.Buttons) > 0 {
		var rows []any
		for _, data := range reply.Buttons {
			rows = append(rows, []any{map[string]any{"text": botButtonLabel(data), "callback_data": data}})
		}
		payload["reply_markup"] = map[string]any{"inline_keyboard": rows}
	}
	b.postJSON("sendMessage", payload)
}

// botButtonLabel turns a callback_data value into a caption a customer can read.
func botButtonLabel(data string) string {
	parts := strings.Split(data, ":")
	if len(parts) >= 2 {
		switch parts[1] {
		case "plan":
			if len(parts) == 3 {
				return parts[2] + " device(s) — 30 days"
			}
		case "cur":
			if len(parts) == 4 {
				return parts[2]
			}
		case "method":
			if len(parts) == 5 {
				return bpMethodLabel(parts[2])
			}
		case "check":
			return "I have paid"
		case "cancel":
			return "Cancel order"
		}
	}
	if len(parts) > 1 {
		return strings.Join(parts[1:], " ")
	}
	return data
}

// bpMethodLabel is the customer-facing name of a blueprint payment method.
func bpMethodLabel(method string) string {
	switch method {
	case "card":
		return "Card"
	case "sbp":
		return "SBP transfer (RUB)"
	case "bybit_uid":
		return "USDT (Bybit UID)"
	case "cryptobot":
		return "USDT (CryptoBot)"
	case "ngn_card":
		return "Card (NGN)"
	case "ngn_transfer":
		return "Bank transfer (NGN)"
	}
	return method
}

func (b *safeTelegramBot) sendText(chatID int64, text string) {
	b.postJSON("sendMessage", map[string]any{
		"chat_id": chatID,
		"text":    text,
	})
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
