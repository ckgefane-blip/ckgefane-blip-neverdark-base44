package main

import (
	"log"
	"net/http"
	"os"
	"strings"
	"time"
)

func main() {
	port := os.Getenv("PORT")
	if port == "" {
		port = "8080"
	}
	dataPath := os.Getenv("DATA_FILE")
	if dataPath == "" {
		dataPath = "data/state.json"
	}

	store, err := NewStore(dataPath)
	if err != nil {
		log.Fatalf("store init failed: %v", err)
	}

	srv := NewServer(store)
	stop := make(chan struct{})
	defer close(stop)
	if srv.paySvc != nil {
		go srv.paySvc.RunExpiry(stop, time.Minute)
	}
	globalBybit = newBybitReconcilerFromEnv(srv.paySvc) // BYBIT_ENABLED default off
	globalBP = srv.bp()                                 // wires ManualActivator to manual owner confirm
	go globalBP.RunScheduler(stop, 0)                   // Tick no-ops unless PAYMENTS_V2_ENABLED
	StartTelegramBotIfConfigured(store)
	log.Printf("NEVERDARK Control Plane listening on :%s (data=%s)", port, dataPath)
	address := ":" + port
	if v := strings.TrimSpace(os.Getenv("LISTEN_ADDR")); v != "" {
		address = v
	} else if envBool("ND_CHECKOUT_SANDBOX") {
		address = "127.0.0.1:" + port
	}
	log.Fatal(http.ListenAndServe(address, srv.Handler()))
}
