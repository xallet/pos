package config

import (
	"os"
	"strconv"
)

// Config holds runtime configuration loaded from environment variables.
type Config struct {
	Port               string
	TelegramBotBaseURL string
	WhatsAppBotBaseURL string
	DefaultRadius      float64
	DatabaseURL        string
	RelayBaseURL       string
}

// Load reads environment variables and returns a Config with sensible defaults.
func Load() Config {
	defaultRadius := 250.0
	if val := os.Getenv("DEFAULT_RADIUS_METERS"); val != "" {
		if parsed, err := strconv.ParseFloat(val, 64); err == nil && parsed > 0 {
			defaultRadius = parsed
		}
	}
	return Config{
		Port:               envOr("PORT", "8080"),
		TelegramBotBaseURL: envOr("TELEGRAM_BOT_BASE_URL", "http://telegram-bot:8081"),
		WhatsAppBotBaseURL: envOr("WHATSAPP_BOT_BASE_URL", "http://whatsapp-bot:3000"),
		DefaultRadius:      defaultRadius,
		DatabaseURL:        envOr("DATABASE_URL", ""),
		RelayBaseURL:       envOr("RELAY_BASE_URL", "http://relay:4000"),
	}
}

func envOr(key, fallback string) string {
	if val := os.Getenv(key); val != "" {
		return val
	}
	return fallback
}
