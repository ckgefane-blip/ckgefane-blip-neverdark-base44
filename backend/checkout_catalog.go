package main

import "net/http"

type checkoutTier struct {
	Devices int              `json:"devices"`
	Prices  map[string]int64 `json:"prices"`
}

const checkoutPriceVersion = "2026-12-04-v2"

// checkoutCatalog is the server-side price table rendered for clients
// (see price_table.go). Clients never compute prices.
var checkoutCatalog = priceCatalogTiers()

func (s *Server) handleCheckoutCatalog(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	methods := []string{}
	sandbox := s.checkoutSandbox(r)
	if sandbox {
		methods = []string{priceCurrency}
	} else if s.paySvc != nil {
		st := s.paySvc.Settings()
		if st.WaysOn[priceWay] && sbpDetailsReady(st.Details[priceWay]) {
			methods = append(methods, priceWay)
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"version":         checkoutPriceVersion,
		"tiers":           checkoutCatalog,
		"minorUnitDigits": map[string]int{priceCurrency: 2},
		"enabledMethods":  methods,
		"sandbox":         sandbox,
	})
}
