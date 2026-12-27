package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// The landing pricing catalogue must list every plan, currency, period and method
// the page can click, and its prices must come from the server catalogue.
func TestPricingCatalogueListsEverythingUnhidden(t *testing.T) {
	srv := &Server{}
	cat := srv.pricingCatalogue()

	if len(cat.Plans) != 4 {
		t.Fatalf("plans = %d, want 4", len(cat.Plans))
	}
	wantDevices := []int{1, 3, 5, 10}
	wantCodes := []string{"solo", "plus", "family", "max"}
	for i, p := range cat.Plans {
		if p.Code != wantCodes[i] || p.Devices != wantDevices[i] {
			t.Fatalf("plan %d = %s/%d, want %s/%d", i, p.Code, p.Devices, wantCodes[i], wantDevices[i])
		}
		want := cataloguePrices(p.Devices)["RUB"]
		if want <= 0 || p.Prices["RUB"] != want {
			t.Fatalf("%s RUB price = %d, want server catalogue %d", p.Code, p.Prices["RUB"], want)
		}
	}
	if len(cat.Currencies) != 4 || len(cat.Methods) != 4 {
		t.Fatalf("currencies=%d methods=%d, want 4/4", len(cat.Currencies), len(cat.Methods))
	}
	if len(cat.Periods) != 3 {
		t.Fatalf("periods = %d, want 3", len(cat.Periods))
	}
	for _, p := range cat.Periods {
		if p.Code == "1m" && !p.Enabled {
			t.Fatal("1 month must be enabled")
		}
		if (p.Code == "6m" || p.Code == "12m") && p.Enabled {
			t.Fatalf("%s must not be enabled", p.Code)
		}
	}
}

// A device-tier order is refused when the combination is not fully wired, and no
// order is created. USDT has no server price for the device tiers, so it must not
// be priced by converting another currency.
func TestDevicePlanOrderRefusedWhenUnwired(t *testing.T) {
	r := newRig(t)
	before := len(r.svc.st.Orders)
	if _, err := r.svc.CreateOrder("acc1", "solo", "usdt", ""); err != ErrPayComingSoon {
		t.Fatalf("usdt without a price: got %v, want ErrPayComingSoon", err)
	}
	if len(r.svc.st.Orders) != before {
		t.Fatal("refused order was still stored")
	}

	// RUB has a server price but SBP has no receiving details in this state.
	r.svc.st.Settings.WaysOn["sbp"] = true
	if _, err := r.svc.CreateOrder("acc1", "solo", "sbp", ""); err != ErrPayComingSoon {
		t.Fatalf("sbp without details: got %v, want ErrPayComingSoon", err)
	}
	if len(r.svc.st.Orders) != before {
		t.Fatal("refused order was still stored")
	}
}

// Once a currency has a server price and the method has receiving details, the
// device tier is orderable at exactly the catalogue price for 30 days.
func TestDevicePlanOrderUsesCataloguePrice(t *testing.T) {
	r := newRig(t)
	r.svc.st.Settings.WaysOn["sbp"] = true
	r.svc.st.Settings.Details["sbp"] = map[string]string{"phone": "+79990001122", "bank": "T-Bank", "recipient": "OTSI"}

	o, err := r.svc.CreateOrder("acc1", "solo", "sbp", "")
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	if o.BaseMinor != 14999 || o.Currency != "RUB" || o.Days != 30 {
		t.Fatalf("order = base %d %s %d days, want 14999 RUB 30 days", o.BaseMinor, o.Currency, o.Days)
	}
	if o.TotalMinor <= o.BaseMinor {
		t.Fatalf("total %d must carry the unique offset above the base %d", o.TotalMinor, o.BaseMinor)
	}
}

// A price the owner enters in the console (device plan + currency) is what makes
// that currency sellable; nothing is converted from another currency.
func TestOwnerSetDevicePriceWiresCurrency(t *testing.T) {
	r := newRig(t)
	if _, err := r.svc.CreateOrder("acc1", "solo", "usdt", ""); err != ErrPayComingSoon {
		t.Fatalf("before price: got %v, want ErrPayComingSoon", err)
	}
	if err := r.svc.UpdateSettings("owner", func(p *PaySettings) {
		if p.Prices["solo"] == nil {
			p.Prices["solo"] = map[string]int64{}
		}
		p.Prices["solo"]["USDT"] = 8000000
	}); err != nil {
		t.Fatalf("owner price rejected: %v", err)
	}
	o, err := r.svc.CreateOrder("acc1", "solo", "usdt", "")
	if err != nil {
		t.Fatalf("after price: %v", err)
	}
	if o.BaseMinor != 8000000 || o.Currency != "USDT" || o.Days != 30 {
		t.Fatalf("order = base %d %s %d days, want 8000000 USDT 30 days", o.BaseMinor, o.Currency, o.Days)
	}
}

func TestOwnerSetDevicePriceRejectsUnknownCurrency(t *testing.T) {
	r := newRig(t)
	err := r.svc.UpdateSettings("owner", func(p *PaySettings) {
		p.Prices["solo"] = map[string]int64{"XAU": 100}
	})
	if err != ErrPayBadSettings {
		t.Fatalf("got %v, want ErrPayBadSettings", err)
	}
}

// The HTTP layer refuses an unwired billing period before any order exists.
func TestOrderHTTPRefusesUnwiredPeriod(t *testing.T) {
	r := newRig(t)
	h := &PayHTTP{
		Svc:     r.svc,
		Account: func(*http.Request) (string, bool) { return "acc1", true },
		Prefix:  "/v2",
	}
	mux := http.NewServeMux()
	h.Register(mux)

	body := strings.NewReader(`{"plan":"solo","period":"6m","way":"usdt"}`)
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/v2/orders", body))

	if rec.Code != http.StatusConflict {
		t.Fatalf("status = %d, want 409", rec.Code)
	}
	var got map[string]string
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatalf("body: %v", err)
	}
	if got["error"] != "coming_soon" {
		t.Fatalf("error = %q, want coming_soon", got["error"])
	}
	if len(r.svc.st.Orders) != 0 {
		t.Fatal("no order may be created for an unwired period")
	}
}
