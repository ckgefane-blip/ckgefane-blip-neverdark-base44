package main

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

type recordedTGCall struct {
	Path string
	Body string
}

func newMockTelegramServer(t *testing.T, updates []safeTGUpdate) (*httptest.Server, *[]recordedTGCall, *[]int64) {
	t.Helper()
	var mu sync.Mutex
	var calls []recordedTGCall
	var offsets []int64
	served := false

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		bodyBytes, _ := io.ReadAll(r.Body)
		mu.Lock()
		defer mu.Unlock()

		if strings.HasSuffix(r.URL.Path, "/getUpdates") {
			var off int64
			if raw := r.URL.Query().Get("offset"); raw != "" {
				_, _ = fmt.Sscan(raw, &off)
			}
			offsets = append(offsets, off)
			var batch []safeTGUpdate
			if !served {
				for _, u := range updates {
					if u.UpdateID >= off {
						batch = append(batch, u)
					}
				}
				served = true
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"ok":     true,
				"result": batch,
			})
			return
		}

		calls = append(calls, recordedTGCall{
			Path: r.URL.Path,
			Body: string(bodyBytes),
		})
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": true, "result": map[string]any{}})
	}))
	return srv, &calls, &offsets
}

func TestSafeTelegramBotCommandsAndSafety(t *testing.T) {
	updates := []safeTGUpdate{
		{
			UpdateID: 101,
			Message: &struct {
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
			}{
				From: &struct {
					ID int64 `json:"id"`
				}{ID: 55501},
				Chat: struct {
					ID   int64  `json:"id"`
					Type string `json:"type"`
				}{ID: 55501, Type: "private"},
				Text: "/start ord_legacy_123",
			},
		},
		{
			UpdateID: 102,
			Message: &struct {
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
			}{
				From: &struct {
					ID int64 `json:"id"`
				}{ID: 55501},
				Chat: struct {
					ID   int64  `json:"id"`
					Type string `json:"type"`
				}{ID: 55501, Type: "private"},
				Text: "/id@neverdark_vpn_bot",
			},
		},
		{
			UpdateID: 103,
			Message: &struct {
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
			}{
				From: &struct {
					ID int64 `json:"id"`
				}{ID: 55501},
				Chat: struct {
					ID   int64  `json:"id"`
					Type string `json:"type"`
				}{ID: 55501, Type: "private"},
				Text: "/terms",
			},
		},
		{
			UpdateID: 104,
			Message: &struct {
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
			}{
				From: &struct {
					ID int64 `json:"id"`
				}{ID: 55501},
				Chat: struct {
					ID   int64  `json:"id"`
					Type string `json:"type"`
				}{ID: 55501, Type: "private"},
				Text: "/paysupport need help with ND-ABCD-EFGH-IJKL-CKZU",
			},
		},
		{
			UpdateID: 105,
			Message: &struct {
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
			}{
				From: &struct {
					ID int64 `json:"id"`
				}{ID: 55501},
				Chat: struct {
					ID   int64  `json:"id"`
					Type string `json:"type"`
				}{ID: 55501, Type: "private"},
				Text: "hello random message",
			},
		},
		{
			UpdateID: 106,
			PreCheckoutQuery: &struct {
				ID             string `json:"id"`
				InvoicePayload string `json:"invoice_payload"`
			}{
				ID:             "pcq_1",
				InvoicePayload: "ord_legacy_123",
			},
		},
		{
			UpdateID: 107,
			Message: &struct {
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
			}{
				From: &struct {
					ID int64 `json:"id"`
				}{ID: 55501},
				Chat: struct {
					ID   int64  `json:"id"`
					Type string `json:"type"`
				}{ID: 55501, Type: "private"},
				SuccessfulPayment: &struct {
					InvoicePayload          string `json:"invoice_payload"`
					TelegramPaymentChargeID string `json:"telegram_payment_charge_id"`
				}{
					InvoicePayload:          "ord_legacy_123",
					TelegramPaymentChargeID: "tg_charge_1",
				},
			},
		},
	}

	srv, calls, offsets := newMockTelegramServer(t, updates)
	defer srv.Close()

	statePath := filepath.Join(t.TempDir(), "telegram_bot_state.json")
	token := "999999:SECRET_TEST_TOKEN_DO_NOT_LOG"
	bot := newSafeTelegramBot(token, "77777", statePath)
	bot.apiBase = srv.URL + "/bot" + token
	var logs []string
	bot.logf = func(format string, args ...any) {
		logs = append(logs, fmt.Sprintf(format, args...))
	}

	if err, conflict := bot.pollOnce(1); err != nil || conflict {
		t.Fatalf("pollOnce failed: err=%v conflict=%v", err, conflict)
	}

	joinedLogs := strings.Join(logs, "\n")
	if strings.Contains(joinedLogs, token) {
		t.Fatalf("token leaked in logs")
	}
	if strings.Contains(joinedLogs, "ND-ABCD-EFGH-IJKL-CKZU") {
		t.Fatalf("full account key leaked in logs: %s", joinedLogs)
	}

	var sawWelcome, sawID, sawTerms, sawSupportAck, sawAdminRedacted, sawHelp, sawPreCheckoutReject bool
	for _, c := range *calls {
		if strings.HasSuffix(c.Path, "/sendInvoice") {
			t.Fatalf("sendInvoice must never be called when payments are off")
		}
		if strings.Contains(c.Body, "ND-ABCD-EFGH-IJKL-CKZU") {
			t.Fatalf("full account key leaked in Telegram API call: %s", c.Body)
		}
		switch {
		case strings.HasSuffix(c.Path, "/sendMessage") && strings.Contains(c.Body, "Welcome to NEVERDARK VPN"):
			sawWelcome = true
		case strings.HasSuffix(c.Path, "/sendMessage") && strings.Contains(c.Body, "Your Telegram ID: 55501"):
			sawID = true
		case strings.HasSuffix(c.Path, "/sendMessage") && strings.Contains(c.Body, "NEVERDARK VPN Terms:"):
			sawTerms = true
		case strings.HasSuffix(c.Path, "/sendMessage") && strings.Contains(c.Body, "Support request received"):
			sawSupportAck = true
		case strings.HasSuffix(c.Path, "/sendMessage") && strings.Contains(c.Body, "ND-****-****-****-CKZU"):
			sawAdminRedacted = true
		case strings.HasSuffix(c.Path, "/sendMessage") && strings.Contains(c.Body, "Unknown command or message"):
			sawHelp = true
		case strings.HasSuffix(c.Path, "/answerPreCheckoutQuery") && strings.Contains(c.Body, `"ok":false`):
			sawPreCheckoutReject = true
		}
	}

	if !sawWelcome || !sawID || !sawTerms || !sawSupportAck || !sawAdminRedacted || !sawHelp || !sawPreCheckoutReject {
		t.Fatalf("missing expected responses: welcome=%v id=%v terms=%v support=%v adminRedacted=%v help=%v pcqReject=%v calls=%+v",
			sawWelcome, sawID, sawTerms, sawSupportAck, sawAdminRedacted, sawHelp, sawPreCheckoutReject, *calls)
	}

	// Simulate Passenger recycle: fresh bot instance reloads persisted offset and ignores already-processed updates.
	bot2 := newSafeTelegramBot(token, "77777", statePath)
	bot2.apiBase = srv.URL + "/bot" + token
	if bot2.offset != 108 {
		t.Fatalf("expected persisted offset 108 after restart, got %d", bot2.offset)
	}

	// Re-run against a server that replays update 107; bot2 must request offset=108 and produce 0 duplicate replies.
	srvReplay, replayCalls, replayOffsets := newMockTelegramServer(t, updates)
	defer srvReplay.Close()
	bot2.apiBase = srvReplay.URL + "/bot" + token
	if err, conflict := bot2.pollOnce(1); err != nil || conflict {
		t.Fatalf("bot2 pollOnce failed: %v %v", err, conflict)
	}
	if len(*replayOffsets) != 1 || (*replayOffsets)[0] != 108 {
		t.Fatalf("expected getUpdates offset=108, got %v", *replayOffsets)
	}
	if len(*replayCalls) != 0 {
		t.Fatalf("expected zero duplicate replies after restart, got %+v", *replayCalls)
	}
	if len(*offsets) != 1 || (*offsets)[0] != 0 {
		t.Fatalf("unexpected initial offsets: %v", *offsets)
	}
}

func TestSafeTelegramBotAccountKeyRedactionAnd409(t *testing.T) {
	if got := redactAccountKeys("my key is ND-1234-ABCD-5678-CKZU ok"); got != "my key is ND-****-****-****-CKZU ok" {
		t.Fatalf("unexpected redaction: %q", got)
	}
	if got := sanitizeBotText("Get https://api.telegram.org/bot123:SECRET/getUpdates: dial timeout", "123:SECRET"); strings.Contains(got, "123:SECRET") {
		t.Fatalf("token leaked in sanitized text: %q", got)
	}

	srv, calls, _ := newMockTelegramServer(t, []safeTGUpdate{
		{
			UpdateID: 201,
			Message: &struct {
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
			}{
				From: &struct {
					ID int64 `json:"id"`
				}{ID: 77701},
				Chat: struct {
					ID   int64  `json:"id"`
					Type string `json:"type"`
				}{ID: 77701, Type: "private"},
				Text: "ND-1234-ABCD-5678-CKZU",
			},
		},
		{
			UpdateID: 202,
			Message: &struct {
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
			}{
				From: &struct {
					ID int64 `json:"id"`
				}{ID: 77701},
				Chat: struct {
					ID   int64  `json:"id"`
					Type string `json:"type"`
				}{ID: 77701, Type: "private"},
				Text: "/paysupport",
			},
		},
	})
	defer srv.Close()
	b := newSafeTelegramBot("123:SECRET", "", filepath.Join(t.TempDir(), "s1.json"))
	b.apiBase = srv.URL + "/bot123:SECRET"
	var logs []string
	b.logf = func(format string, args ...any) {
		logs = append(logs, fmt.Sprintf(format, args...))
	}
	if err, conflict := b.pollOnce(1); err != nil || conflict {
		t.Fatalf("pollOnce failed: %v %v", err, conflict)
	}
	if strings.Contains(strings.Join(logs, "\n"), "ND-1234-ABCD-5678-CKZU") {
		t.Fatalf("full account key leaked in logs")
	}
	var sawKeyWarning, sawPaySupportPrompt bool
	for _, c := range *calls {
		if strings.Contains(c.Body, "do not send your Account Key") {
			sawKeyWarning = true
		}
		if strings.Contains(c.Body, "Describe your issue after the command") {
			sawPaySupportPrompt = true
		}
	}
	if !sawKeyWarning || !sawPaySupportPrompt {
		t.Fatalf("expected key warning (%v) and /paysupport usage (%v)", sawKeyWarning, sawPaySupportPrompt)
	}

	srv409 := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusConflict)
		_, _ = w.Write([]byte(`{"ok":false,"error_code":409,"description":"Conflict: terminated by other getUpdates request"}`))
	}))
	defer srv409.Close()

	bot := newSafeTelegramBot("123:SECRET", "", filepath.Join(t.TempDir(), "state.json"))
	bot.apiBase = srv409.URL + "/bot123:SECRET"
	bot.client = &http.Client{Timeout: 2 * time.Second}
	err, conflict := bot.pollOnce(1)
	if err == nil || !conflict {
		t.Fatalf("expected 409 conflict detection, got err=%v conflict=%v", err, conflict)
	}
}
