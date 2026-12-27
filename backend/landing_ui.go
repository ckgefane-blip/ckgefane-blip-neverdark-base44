package main

import (
	_ "embed"
	"net/http"
	"sort"
)

// landingPageHTML is the one landing page source. It is embedded from
// landing.html in this package and copied verbatim to deploy/landing.html by
// deploy/sync-landing.sh, so the page the backend serves and the page shipped
// to the edge cannot drift apart. TestLandingPageInSync enforces that.
//
//go:embed landing.html
var landingPageHTML string

type publicPlanInfo struct {
	Code       string            `json:"code"`
	Days       int               `json:"days"`
	USD        int64             `json:"usd"`
	Prices     map[string]int64  `json:"prices"`
	ShowDec    map[string]int    `json:"showDec"`
	Currencies map[string]string `json:"currencies"`
}

type publicNodeInfo struct {
	CountryCode string `json:"countryCode"`
	CountryName string `json:"countryName"`
	City        string `json:"city"`
	Status      string `json:"status"`
	LatencyMs   int    `json:"latencyMs"`
}

func (s *Server) handlePublicCatalog(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "method not allowed"})
		return
	}

	waysOn := map[string]bool{"usdt": true, "sbp": false, "ngn": false}
	var st PaySettings
	if s.paySvc != nil {
		st = s.paySvc.Settings()
		waysOn = st.WaysOn
	}

	planOrder := []string{"1m", "6m", "12m"}
	plans := make([]publicPlanInfo, 0, len(planOrder))
	for _, code := range planOrder {
		prices := map[string]int64{}
		showDec := map[string]int{}
		currencies := map[string]string{}
		for way, cfg := range payWays {
			showDec[way] = cfg.ShowDec
			currencies[way] = cfg.Currency
			if st.Prices != nil && st.Prices[code] != nil && st.Prices[code][way] > 0 {
				prices[way] = st.Prices[code][way]
			}
		}
		if prices["usdt"] == 0 {
			prices["usdt"] = payPlanUSD[code] * 1000000
		}
		plans = append(plans, publicPlanInfo{
			Code:       code,
			Days:       payPlanDays[code],
			USD:        payPlanUSD[code],
			Prices:     prices,
			ShowDec:    showDec,
			Currencies: currencies,
		})
	}

	rawNodes := s.store.ListNodes()
	nodes := make([]publicNodeInfo, 0, len(rawNodes))
	countrySet := map[string]bool{}
	for _, n := range rawNodes {
		cc := n.CountryCode
		if cc == "" {
			cc = "UN"
		}
		countrySet[cc] = true
		stNode := n.Status
		if stNode == "" {
			stNode = "Working"
		}
		nodes = append(nodes, publicNodeInfo{
			CountryCode: cc,
			CountryName: n.CountryName,
			City:        n.City,
			Status:      stNode,
			LatencyMs:   n.LatencyMs,
		})
	}
	sort.Slice(nodes, func(i, j int) bool {
		return nodes[i].CountryCode < nodes[j].CountryCode
	})

	writeJSON(w, http.StatusOK, map[string]any{
		"brand":     "NEVERDARK",
		"version":   androidAPKVersion,
		"waysOn":    waysOn,
		"plans":     plans,
		"pricing":   s.pricingCatalogue(),
		"nodes":     nodes,
		"nodeCount": len(nodes),
		"countries": len(countrySet),
		"downloads": map[string]any{
			"androidApk": androidAPKURL,
			"androidVer": androidAPKLabel,
			"iosStatus":  "coming_soon",
			"winStatus":  "coming_soon",
		},
	})
}

func (s *Server) handleLandingPage(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path != "/" && r.URL.Path != "/index.html" {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write([]byte(landingPageHTML))
}
