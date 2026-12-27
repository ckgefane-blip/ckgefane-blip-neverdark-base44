package main

import (
	"errors"
	"strings"
)

// The single authoritative price table for NEVERDARK.
//
// Owner decision (2026-12-27): one month only, RUB only, SBP only.
// Prices come from https://api.otsi.cc/v3/checkout/catalog and are never
// derived from an exchange rate, a repository example or a client request.
const (
	pricePlan     = "1m"
	priceDays     = 30
	priceCurrency = "RUB"
	priceWay      = "sbp"
)

// Solo (1 device) 149.99 · Plus (3) 359.99 · Family (5) 524.99 · Max (10) 899.99,
// in kopecks. 6 and 12 months are not sold.
var priceTiers = []priceTier{
	{Devices: 1, Minor: 14999},
	{Devices: 3, Minor: 35999},
	{Devices: 5, Minor: 52499},
	{Devices: 10, Minor: 89999},
}

type priceTier struct {
	Devices int
	Minor   int64
}

var (
	ErrPricePeriodNotSold = errors.New("only the 1 month plan is sold")
	ErrPriceWayNotSold    = errors.New("only SBP is accepted")
	ErrPriceTierNotSold   = errors.New("device count is not sold")
)

// priceCatalogTiers renders the table in the /v3/checkout/catalog shape.
func priceCatalogTiers() []checkoutTier {
	tiers := make([]checkoutTier, 0, len(priceTiers))
	for _, t := range priceTiers {
		tiers = append(tiers, checkoutTier{Devices: t.Devices, Prices: map[string]int64{priceCurrency: t.Minor}})
	}
	return tiers
}

// priceTierMinor returns the monthly RUB price in kopecks for a device count.
func priceTierMinor(devices int) (int64, bool) {
	for _, t := range priceTiers {
		if t.Devices == devices {
			return t.Minor, true
		}
	}
	return 0, false
}

// sbpDetailsReady reports whether real SBP receiving details are configured.
// SBP stays disabled until they are: there is no default recipient.
func sbpDetailsReady(details map[string]string) bool {
	return strings.TrimSpace(details["phone"]) != "" &&
		strings.TrimSpace(details["recipient"]) != ""
}

// validateNewOrder enforces the sale rules on every new order: 1 month, SBP
// and a known device tier. Existing orders, ledger rows, receipts and access
// are untouched.
func validateNewOrder(plan, way string, devices int) error {
	if plan != pricePlan {
		return ErrPricePeriodNotSold
	}
	if way != priceWay {
		return ErrPriceWayNotSold
	}
	if _, ok := priceTierMinor(devices); !ok {
		return ErrPriceTierNotSold
	}
	return nil
}
