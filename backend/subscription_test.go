package main

import (
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

const testNodeURI = "vless://11111111-1111-4111-8111-111111111111@203.0.113.5:443?security=reality&sni=www.example.org&type=tcp&flow=xtls-rprx-vision#NEVERDARK-SG-R1\n" +
	"vless://11111111-1111-4111-8111-111111111111@edge.example.com:443?security=tls&type=xhttp&path=%2Fx#NEVERDARK-SG-R4\n" +
	"vless://11111111-1111-4111-8111-111111111111@w.example.workers.dev:443?security=tls&type=ws&path=%2Fy#NEVERDARK-CF-R5\n" +
	"trojan://secret@203.0.113.5:443#OTHER"

func subTestServer(t *testing.T) (*Store, *httptest.Server) {
	t.Helper()
	store, err := NewStore(filepath.Join(t.TempDir(), "state.json"))
	if err != nil {
		t.Fatal(err)
	}
	store.SetNodes([]ExitNode{{CountryCode: "SG", CountryName: "Singapore", City: "Singapore", URI: testNodeURI}})
	ts := httptest.NewServer(NewServer(store).Handler())
	t.Cleanup(ts.Close)
	return store, ts
}

// payingAccount makes an account with a paid order and days left.
func payingAccount(t *testing.T, store *Store, days int) string {
	t.Helper()
	acc := store.RegisterAccountWithTrial("dev-"+newSubToken()[:6], "Phone", "android", false)
	store.CreateOrder(&Order{ID: generateOrderID(), AccountKey: acc.Key, PlanCode: "M1", Days: days, Status: "waiting", CreatedAt: time.Now()})
	for _, o := range store.ListOrders() {
		if o.AccountKey == acc.Key {
			if _, _, err := store.CompleteOrder(o.ID); err != nil {
				t.Fatal(err)
			}
		}
	}
	return acc.Key
}

func getSubLink(t *testing.T, ts *httptest.Server, key string) (int, map[string]any) {
	t.Helper()
	req, _ := http.NewRequest(http.MethodGet, ts.URL+"/v1/accounts/subscription", nil)
	req.Header.Set("X-Account-Key", key)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var body map[string]any
	_ = json.NewDecoder(resp.Body).Decode(&body)
	return resp.StatusCode, body
}

func fetchSub(t *testing.T, ts *httptest.Server, link string) (*http.Response, []string) {
	t.Helper()
	u, _ := url.Parse(link)
	resp, err := http.Get(ts.URL + u.Path)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	dec, err := base64.StdEncoding.DecodeString(string(raw))
	if err != nil {
		t.Fatalf("body is not base64: %v", err)
	}
	if len(dec) == 0 {
		return resp, nil
	}
	return resp, strings.Split(string(dec), "\n")
}

func TestTrialAccountGetsNoSubscription(t *testing.T) {
	store, ts := subTestServer(t)
	acc := store.RegisterAccountWithTrial("dev-trial", "Phone", "android", true)
	if code, _ := getSubLink(t, ts, acc.Key); code != http.StatusPaymentRequired {
		t.Fatalf("trial account got status %d, want 402", code)
	}
}

func TestPayingCustomerGetsOwnKeyOnEveryRoute(t *testing.T) {
	store, ts := subTestServer(t)
	key := payingAccount(t, store, 30)
	code, body := getSubLink(t, ts, key)
	if code != http.StatusOK {
		t.Fatalf("status %d %v", code, body)
	}
	link, _ := body["url"].(string)
	if !strings.HasPrefix(link, "https://api.otsi.cc/sub/") {
		t.Fatalf("link %q", link)
	}
	// Same link on the next request.
	if _, again := getSubLink(t, ts, key); again["url"] != link {
		t.Fatal("link changed without rotate")
	}

	resp, lines := fetchSub(t, ts, link)
	if len(lines) != 3 {
		t.Fatalf("want 3 vless routes (trojan left out), got %d: %v", len(lines), lines)
	}
	var acc *Account
	for _, a := range store.state.Accounts {
		if a.Key == key {
			acc = a
		}
	}
	for _, l := range lines {
		if strings.Contains(l, "11111111-1111-4111-8111-111111111111") {
			t.Fatalf("shared key leaked: %s", l)
		}
		if !strings.HasPrefix(l, "vless://"+acc.SubUUID+"@") {
			t.Fatalf("route does not carry the customer key: %s", l)
		}
	}
	u, _ := url.Parse(lines[0])
	if u.Fragment != "🇸🇬 Singapore · R1" {
		t.Fatalf("name %q", u.Fragment)
	}
	if u.Query().Get("flow") != "xtls-rprx-vision" || u.Query().Get("sni") != "www.example.org" {
		t.Fatalf("route settings lost: %s", lines[0])
	}
	if u5, _ := url.Parse(lines[2]); !strings.HasSuffix(u5.Fragment, "R5 (backup)") {
		t.Fatalf("R5 name %q", u5.Fragment)
	}
	info := resp.Header.Get("subscription-userinfo")
	if !strings.Contains(info, "expire=") || resp.Header.Get("profile-title") == "" {
		t.Fatalf("headers missing: %v", resp.Header)
	}

	// Exit nodes see the customer's key.
	t.Setenv("NODE_SYNC_SECRET", "node-test")
	req, _ := http.NewRequest(http.MethodGet, ts.URL+"/v1/node/clients", nil)
	req.Header.Set("X-Node-Secret", "node-test")
	r2, _ := http.DefaultClient.Do(req)
	var cl struct{ UUIDs []string }
	_ = json.NewDecoder(r2.Body).Decode(&cl)
	r2.Body.Close()
	if len(cl.UUIDs) != 1 || cl.UUIDs[0] != acc.SubUUID {
		t.Fatalf("node clients %v", cl.UUIDs)
	}
}

func TestExpiredLinkHandsOutNothing(t *testing.T) {
	store, ts := subTestServer(t)
	key := payingAccount(t, store, 30)
	_, body := getSubLink(t, ts, key)
	link := body["url"].(string)
	store.mu.Lock()
	store.state.Accounts[key].ExpiresAt = time.Now().Add(-time.Hour)
	store.mu.Unlock()

	resp, lines := fetchSub(t, ts, link)
	if len(lines) != 0 {
		t.Fatalf("expired link still lists routes: %v", lines)
	}
	if resp.Header.Get("announce") == "" {
		t.Fatal("expired link should tell the customer to renew")
	}
	if got := store.ActiveSubUUIDs(time.Now()); len(got) != 0 {
		t.Fatalf("expired key still active on nodes: %v", got)
	}
}

func TestRotateCutsOffOldLink(t *testing.T) {
	store, ts := subTestServer(t)
	key := payingAccount(t, store, 30)
	_, body := getSubLink(t, ts, key)
	old := body["url"].(string)
	req, _ := http.NewRequest(http.MethodPost, ts.URL+"/v1/accounts/subscription?rotate=1", nil)
	req.Header.Set("X-Account-Key", key)
	resp, _ := http.DefaultClient.Do(req)
	var nb map[string]any
	_ = json.NewDecoder(resp.Body).Decode(&nb)
	resp.Body.Close()
	if nb["url"] == old || nb["url"] == nil {
		t.Fatal("rotate did not give a new link")
	}
	u, _ := url.Parse(old)
	r, _ := http.Get(ts.URL + u.Path)
	r.Body.Close()
	if r.StatusCode != http.StatusNotFound {
		t.Fatalf("old link status %d, want 404", r.StatusCode)
	}
}

func TestNodeClientsNeedsSecret(t *testing.T) {
	_, ts := subTestServer(t)
	t.Setenv("NODE_SYNC_SECRET", "")
	r, _ := http.Get(ts.URL + "/v1/node/clients")
	r.Body.Close()
	if r.StatusCode != http.StatusForbidden {
		t.Fatalf("no secret set: status %d", r.StatusCode)
	}
	t.Setenv("NODE_SYNC_SECRET", "node-test")
	req, _ := http.NewRequest(http.MethodGet, ts.URL+"/v1/node/clients", nil)
	req.Header.Set("X-Node-Secret", "wrong")
	r2, _ := http.DefaultClient.Do(req)
	r2.Body.Close()
	if r2.StatusCode != http.StatusForbidden {
		t.Fatalf("wrong secret: status %d", r2.StatusCode)
	}
}

func TestCountryFlag(t *testing.T) {
	if countryFlag("sg") != "🇸🇬" || countryFlag("") != "" || countryFlag("S1") != "" {
		t.Fatal("flag")
	}
}
