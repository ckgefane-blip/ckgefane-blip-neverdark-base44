package main

// Landing pricing catalogue.
//
// One server-side source of the prices, currencies, billing periods and payment
// methods the landing page shows, and the single gate that decides whether a
// plan + period + method combination is actually wired (real price, real
// receiving details, tested order -> access path) or still "Coming Soon".
//
// Prices come from checkoutCatalog (the same values https://api.otsi.cc/#pricing
// serves). Nothing here converts one currency into another: a currency without a
// server price stays without a price and its plans are not orderable.

import (
	"strings"
)

type pricePlan struct {
	Code        string
	Name        string
	Devices     int
	Description string
	Highlight   bool
}

// Device tiers. Device counts are the plan definition; prices live in checkoutCatalog.
var landingPricePlans = []pricePlan{
	{Code: "solo", Name: "Solo", Devices: 1, Description: "Perfect for personal use."},
	{Code: "plus", Name: "Plus", Devices: 3, Description: "Ideal for power users and small teams."},
	{Code: "family", Name: "Family", Devices: 5, Description: "Cover the whole household. Not sure? Most people choose Family.", Highlight: true},
	{Code: "max", Name: "Max", Devices: 10, Description: "Lowest price per device, for large households or teams."},
}

type priceCurrency struct {
	Code        string `json:"code"`
	Label       string `json:"label"`
	Symbol      string `json:"symbol"`
	Suffix      string `json:"suffix"`
	Group       bool   `json:"group"`
	Decimals    int    `json:"decimals"`
	Method      string `json:"-"` // payWays code that collects this currency ("" = no method wired yet)
	MethodLabel string `json:"methodLabel"`
}

var landingCurrencies = []priceCurrency{
	{Code: "RUB", Label: "RUB", Suffix: " RUB", Decimals: 2, Method: "sbp", MethodLabel: "SBP"},
	{Code: "USD", Label: "USD", Symbol: "$", Decimals: 2, MethodLabel: "Card"},
	{Code: "NGN", Label: "NGN", Symbol: "₦", Group: true, Decimals: 2, Method: "ngn", MethodLabel: "Bank transfer"},
	{Code: "USDT", Label: "USDT", Suffix: " USDT", Decimals: 6, Method: "usdt", MethodLabel: "Bybit UID"},
}

type pricePeriod struct {
	Code        string `json:"code"`
	Label       string `json:"label"`
	Months      int    `json:"months"`
	Days        int    `json:"days"`
	DiscountPct int    `json:"discountPct"`
	Enabled     bool   `json:"enabled"`
}

// The period codes are the ones the payment engine and the app already sell
// (payPlanDays: 1m, 6m, 12m). All three are wired: a period's price is the
// monthly catalogue price for the device tier times its months, minus the
// period discount — the same formula the app's checkout uses (6m/12m: 10%/20%).
var landingPeriods = []pricePeriod{
	{Code: "1m", Label: "1 month", Months: 1, Days: 30, DiscountPct: 0, Enabled: true},
	{Code: "6m", Label: "6 months", Months: 6, Days: 180, DiscountPct: 10, Enabled: true},
	{Code: "12m", Label: "12 months", Months: 12, Days: 365, DiscountPct: 20, Enabled: true},
}

// periodPriceMinor is the total for one billing period from the monthly price:
// monthly * months * (100 - discount)% rounded down to the minor unit, never a
// converted currency.
func periodPriceMinor(monthly int64, per pricePeriod) int64 {
	if monthly <= 0 || per.Months <= 0 {
		return 0
	}
	return monthly * int64(per.Months) * int64(100-per.DiscountPct) / 100
}

var priceMethodLabels = map[string]string{
	"usdt": "USDT · Bybit UID",
	"sbp":  "RUB · SBP",
	"ngn":  "NGN · Bank transfer",
}

func landingPricePlan(code string) (pricePlan, bool) {
	for _, p := range landingPricePlans {
		if p.Code == code {
			return p, true
		}
	}
	return pricePlan{}, false
}

func landingCurrency(code string) (priceCurrency, bool) {
	for _, c := range landingCurrencies {
		if c.Code == code {
			return c, true
		}
	}
	return priceCurrency{}, false
}

// priceCurrencyForWay maps a payWays code to the currency it collects in.
func priceCurrencyForWay(way string) string {
	for _, c := range landingCurrencies {
		if c.Method == way {
			return c.Code
		}
	}
	return ""
}

// cataloguePrices returns the built-in prices for a device tier, keyed by currency.
func cataloguePrices(devices int) map[string]int64 {
	out := map[string]int64{}
	for _, tier := range checkoutCatalog {
		if tier.Devices != devices {
			continue
		}
		for cur, minor := range tier.Prices {
			if minor > 0 {
				out[cur] = minor
			}
		}
	}
	return out
}

// cataloguePricesFor returns the server prices for a device tier. Prices the owner
// set in the console (PaySettings.Prices[plan][CURRENCY]) win over the built-in
// catalogue, so a currency can be sold only once its real price is entered.
func cataloguePricesFor(st PaySettings, planCode string, devices int) map[string]int64 {
	out := cataloguePrices(devices)
	for cur, minor := range st.Prices[planCode] {
		if minor > 0 {
			out[cur] = minor
		}
	}
	return out
}

// priceMethodEnabled reports whether a way can actually receive money right now:
// switched on and with real receiving details configured.
func priceMethodEnabled(st PaySettings, way string) bool {
	if !st.WaysOn[way] {
		return false
	}
	switch way {
	case "usdt":
		return len(usdtNetworksReady(st.Details["usdt"])) > 0
	case "sbp":
		return strings.TrimSpace(st.Details["sbp"]["phone"]) != ""
	case "ngn":
		return strings.TrimSpace(st.Details["ngn"]["account_number"]) != ""
	}
	return false
}

// priceQuote is one plan + period + currency answer for the landing page and for
// order creation. Wired is true only when the price is real, the period is on,
// a payment method exists for the currency and its receiving details are set.
type priceQuote struct {
	Plan       string `json:"plan"`
	Period     string `json:"period"`
	Currency   string `json:"currency"`
	Method     string `json:"method"`
	PriceMinor int64  `json:"priceMinor"`
	Wired      bool   `json:"wired"`
	Reason     string `json:"reason,omitempty"` // coming_soon | no_price | no_method | details_missing
}

// priceQuoteFor answers for one combination. known is false when the plan,
// period or currency does not exist at all.
func priceQuoteFor(st PaySettings, plan, period, currency string) (q priceQuote, known bool) {
	pl, ok := landingPricePlan(plan)
	if !ok {
		return priceQuote{}, false
	}
	q = priceQuote{Plan: plan, Period: period, Currency: currency}
	per, ok := pricePeriodByCode(period)
	if !ok {
		return priceQuote{}, false
	}
	cur, ok := landingCurrency(currency)
	if !ok {
		return priceQuote{}, false
	}
	q.Method = cur.Method
	q.PriceMinor = periodPriceMinor(cataloguePricesFor(st, pl.Code, pl.Devices)[currency], per)
	switch {
	case !per.Enabled:
		q.Reason = "coming_soon"
	case q.PriceMinor <= 0:
		q.Reason = "no_price"
	case cur.Method == "":
		q.Reason = "no_method"
	case !priceMethodEnabled(st, cur.Method):
		q.Reason = "details_missing"
	default:
		q.Wired = true
	}
	return q, true
}

func pricePeriodByCode(code string) (pricePeriod, bool) {
	for _, p := range landingPeriods {
		if p.Code == code {
			return p, true
		}
	}
	return pricePeriod{}, false
}

type pricingPlanView struct {
	Code         string                       `json:"code"`
	Name         string                       `json:"name"`
	Devices      int                          `json:"devices"`
	Description  string                       `json:"description"`
	Highlight    bool                         `json:"highlight"`
	Prices       map[string]int64             `json:"prices"`       // monthly, per currency
	PeriodPrices map[string]map[string]int64  `json:"periodPrices"` // period -> currency -> total
	Wired        map[string]map[string]bool   `json:"wired"`        // period -> currency
}

type pricingMethodView struct {
	Code     string `json:"code"`
	Label    string `json:"label"`
	Short    string `json:"short"`
	Currency string `json:"currency"`
	Enabled  bool   `json:"enabled"`
}

type pricingCatalogue struct {
	Version    string              `json:"version"`
	Plans      []pricingPlanView   `json:"plans"`
	Currencies []priceCurrency     `json:"currencies"`
	Periods    []pricePeriod       `json:"periods"`
	Methods    []pricingMethodView `json:"methods"`
}

// pricingCatalogue builds the payload the landing page renders. Every plan,
// currency, period and method is listed whether or not it is wired: nothing is
// hidden, and the wired flags only decide what happens on click.
func (s *Server) pricingCatalogue() pricingCatalogue {
	st := PaySettings{WaysOn: map[string]bool{}}
	if s.paySvc != nil {
		st = s.paySvc.Settings()
	}
	out := pricingCatalogue{
		Version:    checkoutPriceVersion,
		Currencies: landingCurrencies,
		Periods:    landingPeriods,
		Plans:      make([]pricingPlanView, 0, len(landingPricePlans)),
		Methods:    make([]pricingMethodView, 0, len(landingCurrencies)),
	}
	for _, p := range landingPricePlans {
		monthly := cataloguePricesFor(st, p.Code, p.Devices)
		view := pricingPlanView{
			Code:         p.Code,
			Name:         p.Name,
			Devices:      p.Devices,
			Description:  p.Description,
			Highlight:    p.Highlight,
			Prices:       monthly,
			PeriodPrices: map[string]map[string]int64{},
			Wired:        map[string]map[string]bool{},
		}
		for _, per := range landingPeriods {
			prices := map[string]int64{}
			wired := map[string]bool{}
			for _, c := range landingCurrencies {
				prices[c.Code] = periodPriceMinor(monthly[c.Code], per)
				q, _ := priceQuoteFor(st, p.Code, per.Code, c.Code)
				wired[c.Code] = q.Wired
			}
			view.PeriodPrices[per.Code] = prices
			view.Wired[per.Code] = wired
		}
		out.Plans = append(out.Plans, view)
	}
	for _, c := range landingCurrencies {
		m := pricingMethodView{Code: c.Method, Short: c.MethodLabel, Currency: c.Code}
		if c.Method != "" {
			m.Label = priceMethodLabels[c.Method]
			m.Enabled = priceMethodEnabled(st, c.Method)
		}
		out.Methods = append(out.Methods, m)
	}
	return out
}
