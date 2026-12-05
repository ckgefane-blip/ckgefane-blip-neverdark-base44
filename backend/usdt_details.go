package main

import "regexp"

// USDT is received only by Bybit UID transfer. TRC20 was removed on 2026-12-03
// (the owner has no TRC20 wallet); a stored trc20_address is ignored.

// Known dummy values from an old local test setup. They were found live on
// 2026-12-03; an order must never send a customer's money to them.
var usdtPlaceholderValues = map[string]bool{
	"123456789":                          true,
	"T9yD14Nj9j7xAB4dbGeiX9h8unkKHxuWwb": true,
}

var (
	bybitUIDPattern = regexp.MustCompile(`^[0-9]{6,12}$`)
)

// usdtNetworkReady reports whether the owner has set real receiving details
// for this USDT network. Missing, malformed or placeholder details mean the
// network is not offered and orders for it are refused.
func usdtNetworkReady(details map[string]string, network string) bool {
	switch network {
	case "bybit_uid":
		v := details["bybit_uid"]
		return bybitUIDPattern.MatchString(v) && !usdtPlaceholderValues[v]
	}
	return false
}

// usdtNetworksReady lists the USDT networks customers can use.
func usdtNetworksReady(details map[string]string) []string {
	if usdtNetworkReady(details, "bybit_uid") {
		return []string{"bybit_uid"}
	}
	return []string{}
}
