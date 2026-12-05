package main

import (
	"bytes"
	"crypto/hmac"
	"crypto/sha256"
	"crypto/sha512"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"sort"
	"strconv"
	"strings"
	"time"
)

type PlanSpec struct {
	Code    string
	Days    int
	USDCent int64
}

var Plans = map[string]PlanSpec{
	"M1":  {Code: "M1", Days: 30, USDCent: 300},
	"M3":  {Code: "M3", Days: 90, USDCent: 800},
	"M12": {Code: "M12", Days: 365, USDCent: 2400},
}

// ProviderStatus reports which payment gateways have live credentials configured.
func ProviderStatus() map[string]bool {
	return map[string]bool{
		"USD":    os.Getenv("STRIPE_SECRET_KEY") != "",
		"NGN":    os.Getenv("PAYSTACK_SECRET_KEY") != "",
		"RUB":    os.Getenv("YOOKASSA_SHOP_ID") != "" && os.Getenv("YOOKASSA_SECRET_KEY") != "",
		"Crypto": os.Getenv("BYBIT_API_KEY") != "" && os.Getenv("BYBIT_API_SECRET") != "",
	}
}

// CreateProviderCheckout calls the configured real payment gateway API
// (Stripe for USD, Paystack for NGN, YooKassa for RUB, NOWPayments for Crypto).
func CreateProviderCheckout(order *Order) (string, string, error) {
	client := &http.Client{Timeout: 12 * time.Second}

	switch strings.ToUpper(order.Currency) {
	case "USD":
		key := os.Getenv("STRIPE_SECRET_KEY")
		if key == "" {
			return "", "", errors.New("STRIPE_SECRET_KEY not configured on server")
		}
		form := url.Values{}
		form.Set("mode", "payment")
		successURL := os.Getenv("CHECKOUT_SUCCESS_URL")
		if successURL == "" {
			successURL = "https://neverdark.otsi.local/success?order=" + order.ID
		}
		form.Set("success_url", successURL)
		form.Set("cancel_url", "https://neverdark.otsi.local/cancel?order="+order.ID)
		form.Set("client_reference_id", order.ID)
		form.Set("line_items[0][price_data][currency]", "usd")
		form.Set("line_items[0][price_data][product_data][name]", "NEVERDARK "+order.PlanCode)
		form.Set("line_items[0][price_data][unit_amount]", fmt.Sprintf("%d", order.AmountCents))
		form.Set("line_items[0][quantity]", "1")

		req, _ := http.NewRequest("POST", "https://api.stripe.com/v1/checkout/sessions", strings.NewReader(form.Encode()))
		req.Header.Set("Authorization", "Bearer "+key)
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		resp, err := client.Do(req)
		if err != nil {
			return "", "", err
		}
		defer resp.Body.Close()
		body, _ := io.ReadAll(resp.Body)
		var out map[string]any
		_ = json.Unmarshal(body, &out)
		if resp.StatusCode >= 300 {
			return "", "", fmt.Errorf("stripe error (%d): %s", resp.StatusCode, string(body))
		}
		u, _ := out["url"].(string)
		ref, _ := out["id"].(string)
		return u, ref, nil

	case "NGN":
		key := os.Getenv("PAYSTACK_SECRET_KEY")
		if key == "" {
			return "", "", errors.New("PAYSTACK_SECRET_KEY not configured on server")
		}
		kobo := (order.AmountCents / 100) * 1550 * 100
		payload, _ := json.Marshal(map[string]any{
			"email":     "anonymous+" + order.ID + "@neverdark.invalid",
			"amount":    kobo,
			"currency":  "NGN",
			"reference": order.ID,
		})
		req, _ := http.NewRequest("POST", "https://api.paystack.co/transaction/initialize", bytes.NewReader(payload))
		req.Header.Set("Authorization", "Bearer "+key)
		req.Header.Set("Content-Type", "application/json")
		resp, err := client.Do(req)
		if err != nil {
			return "", "", err
		}
		defer resp.Body.Close()
		body, _ := io.ReadAll(resp.Body)
		var out map[string]any
		_ = json.Unmarshal(body, &out)
		if resp.StatusCode >= 300 {
			return "", "", fmt.Errorf("paystack error (%d): %s", resp.StatusCode, string(body))
		}
		data, _ := out["data"].(map[string]any)
		u, _ := data["authorization_url"].(string)
		return u, order.ID, nil

	case "CRYPTO":
		apiKey := os.Getenv("BYBIT_API_KEY")
		apiSecret := os.Getenv("BYBIT_API_SECRET")
		if apiKey == "" || apiSecret == "" {
			return "", "", errors.New("BYBIT_API_KEY / BYBIT_API_SECRET not configured on server")
		}
		endpoint := os.Getenv("BYBIT_PAY_CREATE_URL")
		if endpoint == "" {
			endpoint = "https://api.bybit.com/v5/pay/order/create"
		}
		usd := float64(order.AmountCents) / 100.0
		payloadMap := map[string]any{
			"merchantOrderNo": order.ID,
			"amount":          fmt.Sprintf("%.2f", usd),
			"currency":        "USDT",
			"goodsName":       "NEVERDARK " + order.PlanCode,
			"redirectUrl":     "https://neverdark.otsi.local/success?order=" + order.ID,
		}
		jsonBodyBytes, _ := json.Marshal(payloadMap)
		jsonBody := string(jsonBodyBytes)
		ts := fmt.Sprintf("%d", time.Now().UnixMilli())
		recvWindow := "5000"
		signPayload := ts + apiKey + recvWindow + jsonBody

		mac := hmac.New(sha256.New, []byte(apiSecret))
		mac.Write([]byte(signPayload))
		sig := hex.EncodeToString(mac.Sum(nil))

		req, _ := http.NewRequest("POST", endpoint, bytes.NewReader(jsonBodyBytes))
		req.Header.Set("X-BAPI-API-KEY", apiKey)
		req.Header.Set("X-BAPI-TIMESTAMP", ts)
		req.Header.Set("X-BAPI-SIGN", sig)
		req.Header.Set("X-BAPI-SIGN-TYPE", "2")
		req.Header.Set("X-BAPI-RECV-WINDOW", recvWindow)
		req.Header.Set("Content-Type", "application/json")
		resp, err := client.Do(req)
		if err != nil {
			return "", "", err
		}
		defer resp.Body.Close()
		body, _ := io.ReadAll(resp.Body)
		var out map[string]any
		_ = json.Unmarshal(body, &out)
		if resp.StatusCode >= 300 {
			return "", "", fmt.Errorf("bybit error (%d): %s", resp.StatusCode, string(body))
		}
		resultObj, _ := out["result"].(map[string]any)
		u, _ := resultObj["checkoutUrl"].(string)
		if u == "" {
			u, _ = resultObj["payUrl"].(string)
		}
		ref, _ := resultObj["orderNo"].(string)
		return u, ref, nil

	case "RUB":
		shopID := os.Getenv("YOOKASSA_SHOP_ID")
		secret := os.Getenv("YOOKASSA_SECRET_KEY")
		if shopID == "" || secret == "" {
			return "", "", errors.New("YOOKASSA_SHOP_ID / YOOKASSA_SECRET_KEY not configured on server")
		}
		rub := (order.AmountCents / 100) * 93
		payload, _ := json.Marshal(map[string]any{
			"amount": map[string]string{
				"value":    fmt.Sprintf("%d.00", rub),
				"currency": "RUB",
			},
			"confirmation": map[string]string{
				"type":       "redirect",
				"return_url": "https://neverdark.otsi.local/success?order=" + order.ID,
			},
			"capture":     true,
			"description": "NEVERDARK " + order.PlanCode,
			"metadata": map[string]string{
				"order_id": order.ID,
			},
		})
		req, _ := http.NewRequest("POST", "https://api.yookassa.ru/v3/payments", bytes.NewReader(payload))
		req.SetBasicAuth(shopID, secret)
		req.Header.Set("Idempotence-Key", order.ID)
		req.Header.Set("Content-Type", "application/json")
		resp, err := client.Do(req)
		if err != nil {
			return "", "", err
		}
		defer resp.Body.Close()
		body, _ := io.ReadAll(resp.Body)
		var out map[string]any
		_ = json.Unmarshal(body, &out)
		if resp.StatusCode >= 300 {
			return "", "", fmt.Errorf("yookassa error (%d): %s", resp.StatusCode, string(body))
		}
		conf, _ := out["confirmation"].(map[string]any)
		u, _ := conf["confirmation_url"].(string)
		ref, _ := out["id"].(string)
		return u, ref, nil

	default:
		return "", "", fmt.Errorf("unsupported currency %q", order.Currency)
	}
}

// VerifyOrderWithProvider actively queries the gateway API to confirm if an order is paid.
func VerifyOrderWithProvider(order *Order) (bool, string, error) {
	client := &http.Client{Timeout: 12 * time.Second}

	switch strings.ToLower(order.Provider) {
	case "paystack":
		key := os.Getenv("PAYSTACK_SECRET_KEY")
		if key == "" {
			return false, order.Status, errors.New("PAYSTACK_SECRET_KEY not configured")
		}
		req, _ := http.NewRequest("GET", "https://api.paystack.co/transaction/verify/"+url.PathEscape(order.ID), nil)
		req.Header.Set("Authorization", "Bearer "+key)
		resp, err := client.Do(req)
		if err != nil {
			return false, order.Status, err
		}
		defer resp.Body.Close()
		var out struct {
			Data struct {
				Status string `json:"status"`
			} `json:"data"`
		}
		_ = json.NewDecoder(resp.Body).Decode(&out)
		if strings.EqualFold(out.Data.Status, "success") {
			return true, "active", nil
		}
		return false, "waiting", nil

	case "stripe":
		key := os.Getenv("STRIPE_SECRET_KEY")
		if key == "" || order.ProviderRef == "" {
			return false, order.Status, errors.New("STRIPE_SECRET_KEY or session ref missing")
		}
		req, _ := http.NewRequest("GET", "https://api.stripe.com/v1/checkout/sessions/"+url.PathEscape(order.ProviderRef), nil)
		req.Header.Set("Authorization", "Bearer "+key)
		resp, err := client.Do(req)
		if err != nil {
			return false, order.Status, err
		}
		defer resp.Body.Close()
		var out struct {
			PaymentStatus string `json:"payment_status"`
		}
		_ = json.NewDecoder(resp.Body).Decode(&out)
		if strings.EqualFold(out.PaymentStatus, "paid") {
			return true, "active", nil
		}
		return false, "waiting", nil

	case "yookassa":
		shopID := os.Getenv("YOOKASSA_SHOP_ID")
		secret := os.Getenv("YOOKASSA_SECRET_KEY")
		if shopID == "" || secret == "" || order.ProviderRef == "" {
			return false, order.Status, errors.New("yookassa credentials or payment id missing")
		}
		req, _ := http.NewRequest("GET", "https://api.yookassa.ru/v3/payments/"+url.PathEscape(order.ProviderRef), nil)
		req.SetBasicAuth(shopID, secret)
		resp, err := client.Do(req)
		if err != nil {
			return false, order.Status, err
		}
		defer resp.Body.Close()
		var out struct {
			Status string `json:"status"`
		}
		_ = json.NewDecoder(resp.Body).Decode(&out)
		if strings.EqualFold(out.Status, "succeeded") {
			return true, "active", nil
		}
		return false, "waiting", nil

	default:
		return false, order.Status, nil
	}
}

// VerifyPaystackSignature checks Paystack's X-Paystack-Signature (HMAC-SHA512 of raw body).
func VerifyPaystackSignature(rawBody []byte, sigHeader, secret string) bool {
	if secret == "" || sigHeader == "" {
		return false
	}
	mac := hmac.New(sha512.New, []byte(secret))
	mac.Write(rawBody)
	expected := hex.EncodeToString(mac.Sum(nil))
	return hmac.Equal([]byte(strings.ToLower(sigHeader)), []byte(expected))
}

// VerifyStripeSignature checks Stripe-Signature header (t=...,v1=...).
func VerifyStripeSignature(rawBody []byte, sigHeader, secret string) bool {
	if secret == "" || sigHeader == "" {
		return false
	}
	var timestamp, v1 string
	for _, part := range strings.Split(sigHeader, ",") {
		kv := strings.SplitN(strings.TrimSpace(part), "=", 2)
		if len(kv) != 2 {
			continue
		}
		if kv[0] == "t" {
			timestamp = kv[1]
		} else if kv[0] == "v1" {
			v1 = kv[1]
		}
	}
	if timestamp == "" || v1 == "" {
		return false
	}
	if ts, err := strconv.ParseInt(timestamp, 10, 64); err == nil {
		if time.Since(time.Unix(ts, 0)) > 10*time.Minute {
			return false
		}
	}
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte(timestamp + "."))
	mac.Write(rawBody)
	expected := hex.EncodeToString(mac.Sum(nil))
	return hmac.Equal([]byte(strings.ToLower(v1)), []byte(expected))
}

// VerifyNowPaymentsSignature checks x-nowpayments-sig (HMAC-SHA512 of sorted JSON keys).
func VerifyNowPaymentsSignature(rawBody []byte, sigHeader, ipnSecret string) bool {
	if ipnSecret == "" || sigHeader == "" {
		return false
	}
	var obj map[string]any
	if err := json.Unmarshal(rawBody, &obj); err != nil {
		return false
	}
	keys := make([]string, 0, len(obj))
	for k := range obj {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	sortedMap := make(map[string]any, len(obj))
	for _, k := range keys {
		sortedMap[k] = obj[k]
	}
	canonical, err := json.Marshal(sortedMap)
	if err != nil {
		return false
	}
	mac := hmac.New(sha512.New, []byte(ipnSecret))
	mac.Write(canonical)
	expected := hex.EncodeToString(mac.Sum(nil))
	return hmac.Equal([]byte(strings.ToLower(sigHeader)), []byte(expected))
}
