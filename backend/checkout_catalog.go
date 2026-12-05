package main

import "net/http"

type checkoutTier struct {
	Devices int              `json:"devices"`
	Prices  map[string]int64 `json:"prices"`
}

const checkoutPriceVersion = "2026-12-04-v2"

var checkoutCatalog = []checkoutTier{
	{1, map[string]int64{"RUB": 14999}},
	{3, map[string]int64{"RUB": 35999}},
	{5, map[string]int64{"RUB": 52499}},
	{10, map[string]int64{"RUB": 89999}},
}

func (s *Server) handleCheckoutCatalog(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	methods := []string{}
	sandbox := s.checkoutSandbox(r)
	if sandbox {
		methods = []string{"RUB"}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"version":         checkoutPriceVersion,
		"tiers":           checkoutCatalog,
		"minorUnitDigits": map[string]int{"RUB": 2},
		"enabledMethods":  methods,
		"sandbox":         sandbox,
	})
}
