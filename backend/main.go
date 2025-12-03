package main

import (
	"encoding/json"
	"log"
	"net/http"
	"os"
)

type asset struct {
	ID          string  `json:"id"`
	Name        string  `json:"name"`
	Description string  `json:"description"`
	Latitude    float64 `json:"latitude"`
	Longitude   float64 `json:"longitude"`
}

type config struct {
	Port                string
	TelegramBotBaseURL  string
	WhatsAppBotBaseURL  string
}

func main() {
	cfg := loadConfig()
	mux := http.NewServeMux()

	mux.HandleFunc("/healthz", func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
		w.Write([]byte("ok"))
	})

	// Placeholder asset lookup; replace with DB query or geospatial lookup.
	mux.HandleFunc("/api/assets", func(w http.ResponseWriter, r *http.Request) {
		lat := r.URL.Query().Get("lat")
		lng := r.URL.Query().Get("lng")
		log.Printf("Asset lookup at lat=%s lng=%s\n", lat, lng)

		payload := []asset{
			{ID: "asset-1", Name: "AR Relic", Description: "Collectible at your pin drop.", Latitude: 0, Longitude: 0},
			{ID: "asset-2", Name: "Mystery Drop", Description: "Unlock with next check-in.", Latitude: 0, Longitude: 0},
		}
		writeJSON(w, payload, http.StatusOK)
	})

	// Webhook stubs for bots.
	mux.HandleFunc("/webhooks/whatsapp", func(w http.ResponseWriter, r *http.Request) {
		log.Println("Received WhatsApp event (stub) from bot")
		w.WriteHeader(http.StatusNoContent)
	})
	mux.HandleFunc("/webhooks/telegram", func(w http.ResponseWriter, r *http.Request) {
		log.Println("Received Telegram event (stub) from bot")
		w.WriteHeader(http.StatusNoContent)
	})

	log.Printf("API listening on :%s\n", cfg.Port)
	if err := http.ListenAndServe(":"+cfg.Port, mux); err != nil {
		log.Fatalf("server error: %v", err)
	}
}

func loadConfig() config {
	return config{
		Port:               envOr("PORT", "8080"),
		TelegramBotBaseURL: envOr("TELEGRAM_BOT_BASE_URL", "http://telegram-bot:3002"),
		WhatsAppBotBaseURL: envOr("WHATSAPP_BOT_BASE_URL", "http://whatsapp-bot:3003"),
	}
}

func envOr(key, fallback string) string {
	if val := os.Getenv(key); val != "" {
		return val
	}
	return fallback
}

func writeJSON(w http.ResponseWriter, payload any, code int) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	if err := json.NewEncoder(w).Encode(payload); err != nil {
		log.Printf("failed to encode JSON: %v", err)
	}
}
