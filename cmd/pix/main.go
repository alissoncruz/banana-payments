package main

import (
	"context"
	"log"
	"net/http"
	"os"
	"strconv"
	"time"

	"github.com/alissoncruz/banana-payments/internal/pix"
)

func main() {
	databaseURL := mustEnv("DATABASE_URL")
	secret := mustEnv("PIX_INTERNAL_SECRET")
	webhookSecret := mustEnv("MERCADOPAGO_WEBHOOK_SECRET")
	accessToken := mustEnv("MERCADOPAGO_ACCESS_TOKEN")
	notifyURL := os.Getenv("BACKEND_NOTIFY_URL")
	publicBase := os.Getenv("PUBLIC_BASE_URL")
	port := envOr("PORT", "8080")
	expiration := time.Duration(envInt("PIX_EXPIRATION_MINUTES", 30)) * time.Minute
	pollEvery := time.Duration(envInt("POLL_INTERVAL_SECONDS", 30)) * time.Second

	ctx := context.Background()
	store, err := pix.OpenPostgres(ctx, databaseURL)
	if err != nil {
		log.Fatal(err)
	}
	defer store.Close()

	service := pix.NewService(store, pix.NewMercadoPago(accessToken), pix.NewHTTPNotifier(notifyURL, secret), expiration, publicBase)
	api := pix.NewAPI(service, store, secret, webhookSecret)

	go func() {
		ticker := time.NewTicker(pollEvery)
		defer ticker.Stop()
		for range ticker.C {
			if err := service.Reconcile(); err != nil {
				log.Printf("reconcile: %v", err)
			}
		}
	}()

	server := &http.Server{
		Addr:              ":" + port,
		Handler:           api.Handler(),
		ReadHeaderTimeout: 5 * time.Second,
	}
	log.Printf("pix listening on %s", server.Addr)
	log.Fatal(server.ListenAndServe())
}

func mustEnv(name string) string {
	value := os.Getenv(name)
	if value == "" {
		log.Fatalf("%s is required", name)
	}
	return value
}

func envOr(name, fallback string) string {
	if value := os.Getenv(name); value != "" {
		return value
	}
	return fallback
}

func envInt(name string, fallback int) int {
	value := os.Getenv(name)
	if value == "" {
		return fallback
	}
	n, err := strconv.Atoi(value)
	if err != nil {
		return fallback
	}
	return n
}
