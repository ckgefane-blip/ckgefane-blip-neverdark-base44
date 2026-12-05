package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"strings"
	"time"
)

type DirectCryptoConfig struct {
	BEP20Address string `json:"bep20Address"`
	TONAddress   string `json:"tonAddress"`
	BybitUID     string `json:"bybitUid"`
	TelegramBot  string `json:"telegramBot"`
	SBPPhone     string `json:"sbpPhone"`
	SBPBank      string `json:"sbpBank"`
	SBPRecipient string `json:"sbpRecipient"`
	NGNBankName  string `json:"ngnBankName"`
	NGNAccountNo string `json:"ngnAccountNumber"`
	NGNAccountNm string `json:"ngnAccountName"`
}

func LoadDirectCryptoConfig() DirectCryptoConfig {
	return DirectCryptoConfig{
		BEP20Address: strings.TrimSpace(os.Getenv("USDT_BEP20_ADDRESS")),
		TONAddress:   strings.TrimSpace(os.Getenv("TON_ADDRESS")),
		BybitUID:     strings.TrimSpace(os.Getenv("BYBIT_UID")),
		TelegramBot:  strings.TrimPrefix(strings.TrimSpace(os.Getenv("TELEGRAM_BOT_USERNAME")), "@"),
		SBPPhone:     strings.TrimSpace(os.Getenv("SBP_PHONE")),
		SBPBank:      strings.TrimSpace(os.Getenv("SBP_BANK")),
		SBPRecipient: strings.TrimSpace(os.Getenv("SBP_RECIPIENT")),
		NGNBankName:  strings.TrimSpace(os.Getenv("NGN_BANK_NAME")),
		NGNAccountNo: strings.TrimSpace(os.Getenv("NGN_ACCOUNT_NUMBER")),
		NGNAccountNm: strings.TrimSpace(os.Getenv("NGN_ACCOUNT_NAME")),
	}
}

// VerifyOnChainTx queries public blockchain RPCs (BSC RPC for BEP20,
// TonCenter for TON) to verify that txHash succeeded on-chain.
func VerifyOnChainTx(network, txHash string, cfg DirectCryptoConfig) error {
	tx := strings.TrimSpace(txHash)
	if len(tx) < 16 {
		return errors.New("invalid transaction hash")
	}

	client := &http.Client{Timeout: 12 * time.Second}
	switch strings.ToUpper(strings.TrimSpace(network)) {
	case "BEP20":
		if cfg.BEP20Address == "" {
			return errors.New("USDT_BEP20_ADDRESS not configured on server")
		}
		rpcURL := os.Getenv("BSC_RPC_URL")
		if rpcURL == "" {
			rpcURL = "https://bsc-dataseed.binance.org/"
		}
		payload, _ := json.Marshal(map[string]any{
			"jsonrpc": "2.0",
			"id":      1,
			"method":  "eth_getTransactionReceipt",
			"params":  []string{tx},
		})
		resp, err := client.Post(rpcURL, "application/json", bytes.NewReader(payload))
		if err != nil {
			return err
		}
		defer resp.Body.Close()
		var out struct {
			Result map[string]any `json:"result"`
		}
		if err := json.NewDecoder(resp.Body).Decode(&out); err != nil || out.Result == nil {
			return errors.New("BEP20 transaction receipt not found")
		}
		if out.Result["status"] != "0x1" {
			return fmt.Errorf("BEP20 transaction failed (status=%v)", out.Result["status"])
		}
		return nil

	case "TON":
		if cfg.TONAddress == "" {
			return errors.New("TON_ADDRESS not configured on server")
		}
		url := fmt.Sprintf("https://toncenter.com/api/v2/getTransactions?address=%s&limit=15", cfg.TONAddress)
		resp, err := client.Get(url)
		if err != nil {
			return err
		}
		defer resp.Body.Close()
		var out struct {
			OK     bool `json:"ok"`
			Result []struct {
				TransactionID struct {
					Hash string `json:"hash"`
				} `json:"transaction_id"`
			} `json:"result"`
		}
		if err := json.NewDecoder(resp.Body).Decode(&out); err != nil || !out.OK {
			return errors.New("TON query failed on TonCenter")
		}
		for _, item := range out.Result {
			if strings.EqualFold(item.TransactionID.Hash, tx) {
				return nil
			}
		}
		return errors.New("TON transaction hash not found in recent deposits")

	default:
		return fmt.Errorf("unsupported network %q (use BEP20 or TON)", network)
	}
}
