package main

import (
	"context"
	"errors"
	"log"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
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
	if srv.payInitErr != nil {
		log.Fatalf("payment engine init failed (fail-closed): %v", srv.payInitErr)
	}
	stop := make(chan struct{})
	if srv.paySvc != nil {
		go srv.paySvc.RunExpiry(stop, time.Minute)
	}
	globalBybit = newBybitReconcilerFromEnv(srv.paySvc) // BYBIT_ENABLED default off
	globalBP = srv.bp()                                 // wires ManualActivator to manual owner confirm
	go globalBP.RunScheduler(stop, 0)                   // Tick no-ops unless PAYMENTS_V2_ENABLED
	StartTelegramBotWithPayService(store, srv.paySvc, stop)

	address := ":" + port
	if v := strings.TrimSpace(os.Getenv("LISTEN_ADDR")); v != "" {
		address = v
	} else if envBool("ND_CHECKOUT_SANDBOX") {
		address = "127.0.0.1:" + port
	}

	httpSrv := &http.Server{
		Addr:    address,
		Handler: srv.Handler(),
	}

	sigCtx, stopSignals := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stopSignals()

	errCh := make(chan error, 1)
	go func() {
		log.Printf("NEVERDARK Control Plane listening on %s (data=%s)", address, dataPath)
		if err := httpSrv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			errCh <- err
		}
		close(errCh)
	}()

	select {
	case err := <-errCh:
		close(stop)
		if err != nil {
			log.Fatalf("server failed: %v", err)
		}
	case <-sigCtx.Done():
		log.Printf("NEVERDARK Control Plane shutting down gracefully...")
		close(stop)
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if err := httpSrv.Shutdown(shutdownCtx); err != nil {
			log.Printf("graceful shutdown error: %v", err)
		}
		log.Printf("NEVERDARK Control Plane stopped")
	}
}
