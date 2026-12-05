package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"os"
	"strings"
	"time"
)

// StartTelegramBotIfConfigured runs a long-polling Telegram Bot worker when TELEGRAM_BOT_TOKEN is set.
// It supports `/start <orderId>`, Telegram Stars (`XTR`) invoices, and `pre_checkout_query` / `successful_payment`.
func StartTelegramBotIfConfigured(store *Store) {
	token := strings.TrimSpace(os.Getenv("TELEGRAM_BOT_TOKEN"))
	if token == "" {
		return
	}
	go runTelegramBotLoop(token, store)
}

func runTelegramBotLoop(token string, store *Store) {
	apiBase := "https://api.telegram.org/bot" + token
	client := &http.Client{Timeout: 35 * time.Second}
	var offset int64

	log.Println("NEVERDARK Telegram Pay Bot started")

	for {
		url := fmt.Sprintf("%s/getUpdates?timeout=25&offset=%d", apiBase, offset)
		resp, err := client.Get(url)
		if err != nil {
			time.Sleep(5 * time.Second)
			continue
		}

		var upd struct {
			OK     bool `json:"ok"`
			Result []struct {
				UpdateID         int64 `json:"update_id"`
				PreCheckoutQuery *struct {
					ID             string `json:"id"`
					InvoicePayload string `json:"invoice_payload"`
				} `json:"pre_checkout_query"`
				Message *struct {
					Chat struct {
						ID int64 `json:"id"`
					} `json:"chat"`
					Text              string `json:"text"`
					SuccessfulPayment *struct {
						InvoicePayload          string `json:"invoice_payload"`
						TelegramPaymentChargeID string `json:"telegram_payment_charge_id"`
					} `json:"successful_payment"`
				} `json:"message"`
			} `json:"result"`
		}
		_ = json.NewDecoder(resp.Body).Decode(&upd)
		resp.Body.Close()

		for _, u := range upd.Result {
			if u.UpdateID >= offset {
				offset = u.UpdateID + 1
			}
			if u.PreCheckoutQuery != nil {
				ack, _ := json.Marshal(map[string]any{
					"pre_checkout_query_id": u.PreCheckoutQuery.ID,
					"ok":                    true,
				})
				_, _ = client.Post(apiBase+"/answerPreCheckoutQuery", "application/json", bytes.NewReader(ack))
			}
			if u.Message != nil {
				chatID := u.Message.Chat.ID
				if u.Message.SuccessfulPayment != nil {
					orderID := u.Message.SuccessfulPayment.InvoicePayload
					chargeID := u.Message.SuccessfulPayment.TelegramPaymentChargeID
					if _, acc, err := store.CompleteOrderWithTx(orderID, "TELEGRAM_STARS", chargeID); err == nil {
						sendTGText(client, apiBase, chatID, fmt.Sprintf("Payment confirmed! Account %s extended (%d days).", acc.Key, daysRemaining(acc.ExpiresAt)))
					}
					continue
				}
				txt := strings.TrimSpace(u.Message.Text)
				if strings.HasPrefix(txt, "/start") {
					parts := strings.Fields(txt)
					if len(parts) >= 2 {
						orderID := parts[1]
						if o, ok := store.GetOrder(orderID); ok {
							stars := int(o.AmountCents / 2) // ~50 Stars per $1
							if stars < 1 {
								stars = 150
							}
							inv, _ := json.Marshal(map[string]any{
								"chat_id":        chatID,
								"title":          "NEVERDARK " + o.PlanCode,
								"description":    fmt.Sprintf("%d days VPN access (Order %s)", o.Days, o.ID),
								"payload":        o.ID,
								"provider_token": "",
								"currency":       "XTR",
								"prices": []map[string]any{
									{"label": o.PlanCode, "amount": stars},
								},
							})
							_, _ = client.Post(apiBase+"/sendInvoice", "application/json", bytes.NewReader(inv))
							continue
						}
					}
					sendTGText(client, apiBase, chatID, "Welcome to NEVERDARK Pay. Open Checkout inside the NEVERDARK app to start an order.")
				}
			}
		}
	}
}

func sendTGText(client *http.Client, apiBase string, chatID int64, text string) {
	body, _ := json.Marshal(map[string]any{
		"chat_id": chatID,
		"text":    text,
	})
	_, _ = client.Post(apiBase+"/sendMessage", "application/json", bytes.NewReader(body))
}
