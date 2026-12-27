package main

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

var apkMetaEnvKeys = []string{
	"APK_META_BYTES",
	"APK_META_VERSION",
	"APK_META_BUILD",
	"APK_META_APK_URL",
	"APK_META_TELEGRAM_URL",
}

func newAPKMetaTestServer(t *testing.T) *Server {
	t.Helper()
	st, err := NewStore(filepath.Join(t.TempDir(), "state.json"))
	if err != nil {
		t.Fatal(err)
	}
	return NewServer(st)
}

func setAPKMetaEnv(t *testing.T) {
	t.Helper()
	t.Setenv("APK_META_BYTES", "124271358")
	t.Setenv("APK_META_VERSION", "2.0.0")
	t.Setenv("APK_META_BUILD", "4073")
	t.Setenv("APK_META_APK_URL", "https://otsi.cc/downloads/neverdark-vpn/neverdark-vpn-release.apk")
	t.Setenv("APK_META_TELEGRAM_URL", "https://t.me/neverdark_vpn")
}

func getAPKMeta(t *testing.T, srv *Server) (int, string, http.Header) {
	t.Helper()
	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()
	resp, err := ts.Client().Get(ts.URL + "/apk-meta")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	return resp.StatusCode, strings.TrimSpace(string(raw)), resp.Header
}

// The live endpoint answers exactly these six keys and nothing else.
func TestAPKMetaConfiguredReturnsLiveShape(t *testing.T) {
	setAPKMetaEnv(t)

	status, body, header := getAPKMeta(t, newAPKMetaTestServer(t))
	t.Logf("GET /apk-meta -> %d %s", status, body)

	if status != http.StatusOK {
		t.Fatalf("status = %d, want 200 (body %s)", status, body)
	}
	if got := header.Get("Cache-Control"); got != "no-store" {
		t.Errorf("Cache-Control = %q, want no-store", got)
	}

	var got map[string]any
	if err := json.Unmarshal([]byte(body), &got); err != nil {
		t.Fatalf("decode %s: %v", body, err)
	}
	want := map[string]any{
		"bytes":       float64(124271358),
		"mb":          "124.3",
		"version":     "2.0.0",
		"build":       float64(4073),
		"apkUrl":      "https://otsi.cc/downloads/neverdark-vpn/neverdark-vpn-release.apk",
		"telegramUrl": "https://t.me/neverdark_vpn",
	}
	if len(got) != len(want) {
		t.Fatalf("keys = %v, want exactly %d keys", got, len(want))
	}
	for k := range want {
		if _, ok := got[k]; !ok {
			t.Errorf("missing key %q in %s", k, body)
		}
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("payload = %v, want %v", got, want)
	}
}

// No configured values means 503 and no invented numbers.
func TestAPKMetaMissingConfigIsUnavailable(t *testing.T) {
	for _, k := range apkMetaEnvKeys {
		t.Setenv(k, "")
	}

	status, body, header := getAPKMeta(t, newAPKMetaTestServer(t))
	t.Logf("GET /apk-meta (no config) -> %d %s", status, body)

	if status != http.StatusServiceUnavailable {
		t.Fatalf("status = %d, want 503 (body %s)", status, body)
	}
	if got := header.Get("Cache-Control"); got != "no-store" {
		t.Errorf("Cache-Control = %q, want no-store", got)
	}
	var payload map[string]any
	if err := json.Unmarshal([]byte(body), &payload); err != nil {
		t.Fatalf("decode %s: %v", body, err)
	}
	if !reflect.DeepEqual(payload, map[string]any{"error": "apk_meta_unavailable"}) {
		t.Errorf("payload = %v, want only apk_meta_unavailable", payload)
	}
}

// The landing page must not request /apk-meta while it is unconfigured: the
// endpoint answers 503 then, which a browser logs as a failed resource. Once
// every APK_META_* key is set the page loads it as before.
func TestLandingPageOnlyRequestsAPKMetaWhenConfigured(t *testing.T) {
	for _, k := range apkMetaEnvKeys {
		t.Setenv(k, "")
	}
	srv := newAPKMetaTestServer(t)
	render := func() string {
		rec := httptest.NewRecorder()
		srv.handleLandingPage(rec, httptest.NewRequest(http.MethodGet, "/", nil))
		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d, want 200", rec.Code)
		}
		return rec.Body.String()
	}

	unconfigured := render()
	if strings.Contains(unconfigured, landingAPKMetaCallMarker) {
		t.Error("apk-meta call marker was not replaced in the served page")
	}
	if strings.Contains(unconfigured, "loadAPKMeta();") {
		t.Error("page requests /apk-meta while it is unconfigured (browser sees a 503)")
	}

	setAPKMetaEnv(t)
	configured := render()
	if !strings.Contains(configured, "loadAPKMeta();") {
		t.Error("page does not request /apk-meta after every APK_META_* key is set")
	}
}

// Every required key is required: one missing key is still 503.
func TestAPKMetaEachRequiredKeyIsRequired(t *testing.T) {
	for _, missing := range apkMetaEnvKeys {
		t.Run(missing, func(t *testing.T) {
			setAPKMetaEnv(t)
			t.Setenv(missing, "")

			if _, ok := loadAPKMeta(); ok {
				t.Fatalf("loadAPKMeta reported configured while %s is empty", missing)
			}
			status, body, _ := getAPKMeta(t, newAPKMetaTestServer(t))
			if status != http.StatusServiceUnavailable {
				t.Fatalf("status = %d, want 503 (body %s)", status, body)
			}
		})
	}
}

// mb is decimal megabytes with one decimal, matching live (124271358 → "124.3").
func TestAPKMetaMegaByteRounding(t *testing.T) {
	cases := []struct {
		bytes string
		mb    string
	}{
		{"124271358", "124.3"},
		{"124300000", "124.3"},
		{"124349999", "124.3"},
		{"124360000", "124.4"},
		{"1", "0.0"},
		{"999999", "1.0"},
	}
	for _, c := range cases {
		setAPKMetaEnv(t)
		t.Setenv("APK_META_BYTES", c.bytes)
		m, ok := loadAPKMeta()
		if !ok {
			t.Fatalf("bytes %s: loadAPKMeta reported unconfigured", c.bytes)
		}
		if m.MB != c.mb {
			t.Errorf("bytes %s: mb = %q, want %q", c.bytes, m.MB, c.mb)
		}
	}

	setAPKMetaEnv(t)
	t.Setenv("APK_META_BYTES", "not-a-number")
	if _, ok := loadAPKMeta(); ok {
		t.Error("non-numeric APK_META_BYTES must not be served")
	}
	t.Setenv("APK_META_BYTES", "124271358")
	t.Setenv("APK_META_BUILD", "0")
	if _, ok := loadAPKMeta(); ok {
		t.Error("non-positive APK_META_BUILD must not be served")
	}
}

// The landing page must take its prices from priceTiers, never from a second
// table in the page, and must not offer USDT/NGN or 6/12-month checkout.
func TestLandingPageRendersPriceTable(t *testing.T) {
	for _, k := range apkMetaEnvKeys {
		t.Setenv(k, "")
	}
	srv := newAPKMetaTestServer(t)
	rec := httptest.NewRecorder()
	srv.handleLandingPage(rec, httptest.NewRequest(http.MethodGet, "/", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	page := rec.Body.String()

	if strings.Contains(page, landingPricingMarker) {
		t.Error("pricing marker was not replaced in the served page")
	}
	for _, amount := range []string{"149.99", "359.99", "524.99", "899.99"} {
		if !strings.Contains(page, amount) {
			t.Errorf("page is missing the %s RUB tier from priceTiers", amount)
		}
	}
	for _, want := range []string{"Solo", "Plus", "Family", "Max", "RUB · SBP", "coming soon"} {
		if !strings.Contains(page, want) {
			t.Errorf("page is missing %q", want)
		}
	}
	for _, banned := range []string{"USDT · Bybit UID", "NGN · Bank Transfer", "USDT Network", "Direct Crypto, SBP"} {
		if strings.Contains(page, banned) {
			t.Errorf("page still offers %q", banned)
		}
	}
	// One month only: the tiers are served with the plan code from price_table.go.
	if !strings.Contains(page, `"plan":"`+pricePlan+`"`) || !strings.Contains(page, `"currency":"`+priceCurrency+`"`) {
		t.Error("page payload does not carry the price_table.go plan and currency")
	}
	if !strings.Contains(page, `"sbpReady":false`) {
		t.Error("page must show SBP as unavailable while receiving details are missing")
	}

	// Once the owner configures real SBP receiving details the page enables SBP.
	if srv.paySvc == nil {
		t.Fatal("pay service unavailable in test environment")
	}
	if err := srv.paySvc.UpdateSettings("test", func(p *PaySettings) {
		if p.Prices[pricePlan] == nil {
			p.Prices[pricePlan] = map[string]int64{}
		}
		p.Prices[pricePlan][priceWay] = priceTiers[0].Minor
		p.WaysOn[priceWay] = true
		p.Details[priceWay] = map[string]string{"phone": "+70000000000", "recipient": "Test Recipient"}
	}); err != nil {
		t.Fatal(err)
	}
	ready := httptest.NewRecorder()
	srv.handleLandingPage(ready, httptest.NewRequest(http.MethodGet, "/", nil))
	if !strings.Contains(ready.Body.String(), `"sbpReady":true`) {
		t.Error("page keeps SBP unavailable after the owner configured receiving details")
	}
}
