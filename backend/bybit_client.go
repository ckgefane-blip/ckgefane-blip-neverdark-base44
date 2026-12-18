// bybit_client.go — Bybit v5 read-only internal-deposit client (integrated
// 2026-12-17). Verified payment only marks an order eligible for manual
// activation; this client never grants access.
package main

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// Deposit status values from Bybit internal-deposit records.
const (
	bybitDepositProcessing = 1
	bybitDepositSuccess    = 2
	bybitDepositFailed     = 3
)

// Deposit is one Bybit internal (UID-to-UID) deposit record, normalised.
// FromMemberID is the sender UID: keep it out of logs and handovers.
type bybitDeposit struct {
	ID           string
	TxID         string
	Coin         string
	AmountRaw    string
	AmountMinor  int64 // scale 6 (1 USDT = 1_000_000)
	Status       int
	FromMemberID string
	CreatedAt    time.Time
}

// Client talks to the Bybit v5 API with a read-only key. Credentials are
// passed in by the caller (from env) and are never logged or put in errors.
type bybitClient struct {
	BaseURL    string // default https://api.bybit.com
	APIKey     string
	APISecret  string
	HTTPClient *http.Client // substitutable in tests
	RecvWindow string       // default "5000"
	Now        func() time.Time
}

func (c *bybitClient) baseURL() string {
	if c.BaseURL != "" {
		return strings.TrimRight(c.BaseURL, "/")
	}
	return "https://api.bybit.com"
}

func (c *bybitClient) httpClient() *http.Client {
	if c.HTTPClient != nil {
		return c.HTTPClient
	}
	return &http.Client{Timeout: 15 * time.Second}
}

func (c *bybitClient) now() time.Time {
	if c.Now != nil {
		return c.Now()
	}
	return time.Now()
}

type internalRecordResponse struct {
	RetCode int    `json:"retCode"`
	RetMsg  string `json:"retMsg"`
	Result  struct {
		Rows []struct {
			ID           string `json:"id"`
			Type         int    `json:"type"`
			Coin         string `json:"coin"`
			Amount       string `json:"amount"`
			Status       int    `json:"status"`
			Address      string `json:"address"`
			CreatedTime  string `json:"createdTime"`
			FromMemberID string `json:"fromMemberId"`
			TxID         string `json:"txID"`
		} `json:"rows"`
		NextPageCursor string `json:"nextPageCursor"`
	} `json:"result"`
}

// ListInternalDeposits fetches UID-to-UID internal deposits for coin in
// [start, end], following cursor pagination (limit 50 per page).
// Endpoint: GET /v5/asset/deposit/query-internal-record (official docs,
// verified 2026-12-17). Signed: HMAC-SHA256 over
// timestamp+apiKey+recvWindow+queryString.
func (c *bybitClient) ListInternalDeposits(ctx context.Context, coin string, start, end time.Time) ([]bybitDeposit, error) {
	if c.APIKey == "" || c.APISecret == "" {
		return nil, fmt.Errorf("bybit: API key/secret not configured")
	}
	recvWindow := c.RecvWindow
	if recvWindow == "" {
		recvWindow = "5000"
	}
	var out []bybitDeposit
	cursor := ""
	for page := 0; page < 100; page++ {
		q := url.Values{}
		q.Set("coin", coin)
		q.Set("startTime", strconv.FormatInt(start.UnixMilli(), 10))
		q.Set("endTime", strconv.FormatInt(end.UnixMilli(), 10))
		q.Set("limit", "50")
		if cursor != "" {
			q.Set("cursor", cursor)
		}
		query := q.Encode() // sorted keys, as signed
		ts := strconv.FormatInt(c.now().UnixMilli(), 10)
		mac := hmac.New(sha256.New, []byte(c.APISecret))
		mac.Write([]byte(ts + c.APIKey + recvWindow + query))
		sign := hex.EncodeToString(mac.Sum(nil))

		req, err := http.NewRequestWithContext(ctx, http.MethodGet,
			c.baseURL()+"/v5/asset/deposit/query-internal-record?"+query, nil)
		if err != nil {
			return nil, fmt.Errorf("bybit: build request: %w", err)
		}
		req.Header.Set("X-BAPI-API-KEY", c.APIKey)
		req.Header.Set("X-BAPI-TIMESTAMP", ts)
		req.Header.Set("X-BAPI-RECV-WINDOW", recvWindow)
		req.Header.Set("X-BAPI-SIGN", sign)

		resp, err := c.httpClient().Do(req)
		if err != nil {
			return nil, fmt.Errorf("bybit: request failed: %w", err)
		}
		body, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
		resp.Body.Close()
		if err != nil {
			return nil, fmt.Errorf("bybit: read response: %w", err)
		}
		if resp.StatusCode != http.StatusOK {
			// Status only: never echo headers, query, or credentials.
			return nil, fmt.Errorf("bybit: http %d", resp.StatusCode)
		}
		var parsed internalRecordResponse
		if err := json.Unmarshal(body, &parsed); err != nil {
			return nil, fmt.Errorf("bybit: decode response: %w", err)
		}
		if parsed.RetCode != 0 {
			return nil, fmt.Errorf("bybit: retCode %d: %s", parsed.RetCode, parsed.RetMsg)
		}
		for _, r := range parsed.Result.Rows {
			minor, err := bybitParseAmountMinor(r.Amount)
			if err != nil {
				return nil, fmt.Errorf("bybit: deposit amount %q: %w", r.Amount, err)
			}
			ms, _ := strconv.ParseInt(r.CreatedTime, 10, 64)
			out = append(out, bybitDeposit{
				ID: r.ID, TxID: r.TxID, Coin: r.Coin,
				AmountRaw: r.Amount, AmountMinor: minor, Status: r.Status,
				FromMemberID: r.FromMemberID,
				CreatedAt:    time.UnixMilli(ms).UTC(),
			})
		}
		cursor = parsed.Result.NextPageCursor
		if cursor == "" {
			return out, nil
		}
	}
	return nil, fmt.Errorf("bybit: pagination exceeded 100 pages")
}

// bybitParseAmountMinor converts a decimal string to minor units at scale 6
// using exact integer arithmetic (no float). More than 6 decimal places,
// signs, and junk are rejected.
func bybitParseAmountMinor(s string) (int64, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return 0, fmt.Errorf("empty amount")
	}
	whole, frac, hasFrac := strings.Cut(s, ".")
	if whole == "" || !bybitIsDigits(whole) {
		return 0, fmt.Errorf("invalid amount")
	}
	if hasFrac && (frac == "" || !bybitIsDigits(frac) || len(frac) > 6) {
		return 0, fmt.Errorf("invalid fraction")
	}
	frac = (frac + "000000")[:6]
	w, err := strconv.ParseInt(whole, 10, 64)
	if err != nil {
		return 0, fmt.Errorf("amount out of range")
	}
	f, _ := strconv.ParseInt(frac, 10, 64)
	return w*1_000_000 + f, nil
}

// bybitFormatMinor renders minor units (scale 6) as a plain decimal string,
// trimming trailing zeros but keeping at least 2 decimal places.
func bybitFormatMinor(minor int64) string {
	whole := minor / 1_000_000
	frac := fmt.Sprintf("%06d", minor%1_000_000)
	frac = strings.TrimRight(frac, "0")
	for len(frac) < 2 {
		frac += "0"
	}
	return fmt.Sprintf("%d.%s", whole, frac)
}

func bybitIsDigits(s string) bool {
	for _, r := range s {
		if r < '0' || r > '9' {
			return false
		}
	}
	return len(s) > 0
}
