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
	WhatsAppBotUser    string
	WhatsAppBotPass    string
	DefaultRadius      float64
	DatabaseURL        string
	RelayBaseURL       string
	OllamaHost         string
	OllamaModel        string
	FrontendBaseURL    string
	RedisURL           string
	S3Endpoint         string
	S3Region           string
	S3Bucket           string
	S3AccessKey        string
	S3SecretKey        string
	S3UseSSL           bool
	AIProvider         string // "ollama", "openai", "anthropic"
	AIBaseURL          string
	AIAPIKey           string
}

// Load reads environment variables and returns a Config with sensible defaults.
func Load() Config {
	defaultRadius := 250.0
	if val := os.Getenv("DEFAULT_RADIUS_METERS"); val != "" {
		if parsed, err := strconv.ParseFloat(val, 64); err == nil && parsed > 0 {
			defaultRadius = parsed
		}
	}

	useSSL, _ := strconv.ParseBool(envOr("S3_USE_SSL", "true"))

	return Config{
		Port:               envOr("PORT", "8080"),
		TelegramBotBaseURL: envOr("TELEGRAM_BOT_BASE_URL", "http://telegram-bot:8081"),
		WhatsAppBotBaseURL: envOr("WHATSAPP_BOT_BASE_URL", "http://whatsapp-bot:3000"),
		WhatsAppBotUser:    envOr("WHATSAPP_BOT_BASIC_USER", "admin"),
		WhatsAppBotPass:    envOr("WHATSAPP_BOT_BASIC_PASS", "admin"),
		DefaultRadius:      defaultRadius,
		DatabaseURL:        envOr("DATABASE_URL", ""),
		RelayBaseURL:       envOr("RELAY_BASE_URL", "http://relay:4000"),
		OllamaHost:         envOr("OLLAMA_HOST", "http://ollama:11434"),
		OllamaModel:        envOr("OLLAMA_MODEL", "qwen2.5:0.5b"),
		FrontendBaseURL:    envOr("FRONTEND_BASE_URL", "http://localhost:5173"),
		RedisURL:           envOr("REDIS_URL", "redis://redis:6379/0"),
		S3Endpoint:         envOr("S3_ENDPOINT", ""),
		S3Region:           envOr("S3_REGION", "us-east-1"),
		S3Bucket:           envOr("S3_BUCKET", ""),
		S3AccessKey:        envOr("S3_ACCESS_KEY", ""),
		S3SecretKey:        envOr("S3_SECRET_KEY", ""),
		S3UseSSL:           useSSL,
		AIProvider:         envOr("AI_PROVIDER", "ollama"),
		AIBaseURL:          envOr("AI_BASE_URL", ""),
		AIAPIKey:           envOr("AI_API_KEY", ""),
	}
}

func envOr(key, fallback string) string {
	if val := os.Getenv(key); val != "" {
		return val
	}
	return fallback
}
