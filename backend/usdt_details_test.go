package main

import (
	"strings"
	"testing"
)

func TestUSDTPlaceholderDetailsAreRefused(t *testing.T) {
	r := newRig(t)
	r.svc.st.Settings.Details["usdt"] = map[string]string{
		"bybit_uid":     "123456789",
		"trc20_address": "T9yD14Nj9j7xAB4dbGeiX9h8unkKHxuWwb",
	}
	for _, net := range []string{"bybit_uid", ""} {
		if _, err := r.svc.CreateOrder("acc1", "1m", "usdt", net); err != ErrPayNetworkNotSet {
			t.Fatalf("network %q with placeholder details: got %v, want ErrPayNetworkNotSet", net, err)
		}
	}
	if got := usdtNetworksReady(r.svc.st.Settings.Details["usdt"]); len(got) != 0 {
		t.Fatalf("placeholder details must not be offered: %v", got)
	}
}

func TestUSDTOnlyRealNetworkOffered(t *testing.T) {
	r := newRig(t)
	r.svc.st.Settings.Details["usdt"] = map[string]string{
		"bybit_uid":     "100200300",
		"trc20_address": "T9yD14Nj9j7xAB4dbGeiX9h8unkKHxuWwb",
	}
	got := usdtNetworksReady(r.svc.st.Settings.Details["usdt"])
	if strings.Join(got, ",") != "bybit_uid" {
		t.Fatalf("only Bybit should be offered: %v", got)
	}
	if _, err := r.svc.CreateOrder("acc1", "1m", "usdt", "bybit_uid"); err != nil {
		t.Fatalf("bybit order with real UID: %v", err)
	}
	if _, err := r.svc.CreateOrder("acc2", "1m", "usdt", "trc20"); err != ErrPayBadNetwork {
		t.Fatalf("trc20 must be refused: got %v", err)
	}
}
