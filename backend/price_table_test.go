package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
)

func TestPriceTableIsTheOnlyPriceSource(t *testing.T) {
	want := map[int]int64{1: 14999, 3: 35999, 5: 52499, 10: 89999}
	tiers := priceCatalogTiers()
	if len(tiers) != len(want) {
		t.Fatalf("tiers = %d, want %d", len(tiers), len(want))
	}
	for _, tier := range tiers {
		if got := tier.Prices[priceCurrency]; got != want[tier.Devices] {
			t.Errorf("devices %d: %d kopecks, want %d", tier.Devices, got, want[tier.Devices])
		}
		if len(tier.Prices) != 1 {
			t.Errorf("devices %d: currencies %v, want RUB only", tier.Devices, tier.Prices)
		}
	}
	if len(checkoutCatalog) != len(tiers) {
		t.Fatalf("checkoutCatalog is out of sync with the table")
	}
}

func TestNewOrdersOnlyOneMonthSBPAndKnownTiers(t *testing.T) {
	for _, devices := range []int{1, 3, 5, 10} {
		if err := validateNewOrder("1m", "sbp", devices); err != nil {
			t.Errorf("1m sbp %d: %v", devices, err)
		}
	}
	for _, c := range []struct {
		plan, way string
		devices   int
		want      error
	}{
		{"3m", "sbp", 1, ErrPricePeriodNotSold},
		{"12m", "sbp", 1, ErrPricePeriodNotSold},
		{"1m", "usdt", 1, ErrPriceWayNotSold},
		{"1m", "ngn", 1, ErrPriceWayNotSold},
		{"1m", "sbp", 2, ErrPriceTierNotSold},
		{"1m", "sbp", 0, ErrPriceTierNotSold},
	} {
		if err := validateNewOrder(c.plan, c.way, c.devices); err != c.want {
			t.Errorf("%s %s %d: %v, want %v", c.plan, c.way, c.devices, err, c.want)
		}
	}
}

func TestCatalogOffersSBPOnlyWithRealDetails(t *testing.T) {
	store, err := NewStore(filepath.Join(t.TempDir(), "state.json"))
	if err != nil {
		t.Fatal(err)
	}
	srv := NewServer(store)
	if srv.paySvc == nil {
		t.Fatal("pay service did not start")
	}
	methods := func() []string {
		w := httptest.NewRecorder()
		srv.handleCheckoutCatalog(w, httptest.NewRequest(http.MethodGet, "/v3/checkout/catalog", nil))
		var body struct {
			EnabledMethods []string       `json:"enabledMethods"`
			Tiers          []checkoutTier `json:"tiers"`
		}
		if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
			t.Fatal(err)
		}
		if len(body.Tiers) != len(priceTiers) {
			t.Fatalf("catalog tiers = %d", len(body.Tiers))
		}
		return body.EnabledMethods
	}
	if got := methods(); len(got) != 0 {
		t.Fatalf("methods without details = %v, want none", got)
	}
	// Switching SBP on is not enough: it stays hidden until details are real.
	srv.paySvc.st.Settings.Prices["1m"]["sbp"] = 14999
	srv.paySvc.st.Settings.WaysOn["sbp"] = true
	if got := methods(); len(got) != 0 {
		t.Fatalf("methods without details = %v, want none", got)
	}
	srv.paySvc.st.Settings.Details["sbp"] = map[string]string{"phone": "+70000000001", "bank": "Test", "recipient": "Test"}
	got := methods()
	if len(got) != 1 || got[0] != priceWay {
		t.Fatalf("methods with details = %v, want [sbp]", got)
	}
}
