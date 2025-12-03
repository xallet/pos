package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"math"
	"math/rand"
	"net/http"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"
)

type coordinate struct {
	Lat float64 `json:"lat"`
	Lng float64 `json:"lng"`
}

type asset struct {
	ID          string       `json:"id"`
	Name        string       `json:"name"`
	Description string       `json:"description"`
	Coordinates []coordinate `json:"coordinates"`
}

type config struct {
	Port               string
	TelegramBotBaseURL string
	WhatsAppBotBaseURL string
	DefaultRadius      float64
}

type locationMessage struct {
	UserID    string     `json:"userId"`
	MessageID string     `json:"messageId"`
	Code      string     `json:"code"`
	Location  coordinate `json:"location"`
}

type store struct {
	mu     sync.RWMutex
	assets map[string]asset
}

type authStore struct {
	mu    sync.RWMutex
	codes map[string]string // code -> userID (or username)
}

func newStore() *store {
	return &store{assets: make(map[string]asset)}
}

func newAuthStore() *authStore {
	return &authStore{codes: make(map[string]string)}
}

func (a *authStore) issueCode(user string) string {
	a.mu.Lock()
	defer a.mu.Unlock()
	code := fmt.Sprintf("%06d", rand.Intn(1000000))
	a.codes[code] = user
	return code
}

func (a *authStore) resolve(code string) (string, bool) {
	a.mu.RLock()
	defer a.mu.RUnlock()
	user, ok := a.codes[code]
	return user, ok
}

func (s *store) add(a asset) asset {
	s.mu.Lock()
	defer s.mu.Unlock()
	if a.ID == "" {
		a.ID = fmt.Sprintf("asset-%d", time.Now().UnixNano())
	}
	s.assets[a.ID] = a
	return a
}

func (s *store) listNearby(lat, lng, radius float64) []asset {
	s.mu.RLock()
	defer s.mu.RUnlock()
	point := coordinate{Lat: lat, Lng: lng}
	var results []asset
	for _, a := range s.assets {
		if matchesAny(point, a.Coordinates, radius) {
			results = append(results, a)
		}
	}
	return results
}

func matchesAny(point coordinate, coords []coordinate, radius float64) bool {
	for _, c := range coords {
		if distanceMeters(point, c) <= radius {
			return true
		}
	}
	return false
}

// Haversine distance in meters.
func distanceMeters(a, b coordinate) float64 {
	const earthRadius = 6371000.0
	lat1 := a.Lat * math.Pi / 180
	lat2 := b.Lat * math.Pi / 180
	dLat := (b.Lat - a.Lat) * math.Pi / 180
	dLng := (b.Lng - a.Lng) * math.Pi / 180

	sinLat := math.Sin(dLat / 2)
	sinLng := math.Sin(dLng / 2)

	h := sinLat*sinLat + math.Cos(lat1)*math.Cos(lat2)*sinLng*sinLng
	c := 2 * math.Atan2(math.Sqrt(h), math.Sqrt(1-h))

	return earthRadius * c
}

func main() {
	cfg := loadConfig()
	mem := newStore()
	auth := newAuthStore()
	mux := http.NewServeMux()

	mux.HandleFunc("/healthz", func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
		w.Write([]byte("ok"))
	})

	// Issue a simple session code after "login" for bot linking.
	mux.HandleFunc("/api/auth/login", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		var body struct {
			Username string `json:"username"`
			Password string `json:"password"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil || strings.TrimSpace(body.Username) == "" {
			http.Error(w, "invalid credentials payload", http.StatusBadRequest)
			return
		}
		code := auth.issueCode(body.Username)
		writeJSON(w, map[string]string{"code": code}, http.StatusOK)
	})

	// Create asset with one or many coordinates.
	mux.HandleFunc("/api/assets", func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case http.MethodPost:
			var payload asset
			if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
				http.Error(w, "invalid JSON body", http.StatusBadRequest)
				return
			}
			if strings.TrimSpace(payload.Name) == "" || len(payload.Coordinates) == 0 {
				http.Error(w, "name and coordinates are required", http.StatusBadRequest)
				return
			}
			a := mem.add(payload)
			writeJSON(w, a, http.StatusCreated)
		case http.MethodGet:
			lat, lng, err := parseLatLng(r)
			if err != nil {
				http.Error(w, err.Error(), http.StatusBadRequest)
				return
			}
			radius := parseRadius(r, cfg.DefaultRadius)
			results := mem.listNearby(lat, lng, radius)
			writeJSON(w, results, http.StatusOK)
		default:
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		}
	})

	// Webhooks receive locations from bots and return nearby assets.
	mux.HandleFunc("/webhooks/whatsapp", func(w http.ResponseWriter, r *http.Request) {
		handleLocationWebhook(w, r, mem, auth, cfg.DefaultRadius, "whatsapp")
	})
	mux.HandleFunc("/webhooks/telegram", func(w http.ResponseWriter, r *http.Request) {
		handleLocationWebhook(w, r, mem, auth, cfg.DefaultRadius, "telegram")
	})

	log.Printf("API listening on :%s\n", cfg.Port)
	if err := http.ListenAndServe(":"+cfg.Port, mux); err != nil {
		log.Fatalf("server error: %v", err)
	}
}

func handleLocationWebhook(w http.ResponseWriter, r *http.Request, mem *store, auth *authStore, defaultRadius float64, provider string) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	var msg locationMessage
	if err := json.NewDecoder(r.Body).Decode(&msg); err != nil {
		http.Error(w, "invalid JSON body", http.StatusBadRequest)
		return
	}
	radius := parseRadius(r, defaultRadius)
	results := mem.listNearby(msg.Location.Lat, msg.Location.Lng, radius)
	user, _ := auth.resolve(msg.Code)
	log.Printf("[%s] user=%s code=%s location lat=%f lng=%f radius=%.2fm results=%d\n", provider, user, msg.Code, msg.Location.Lat, msg.Location.Lng, radius, len(results))
	writeJSON(w, results, http.StatusOK)
}

func parseLatLng(r *http.Request) (float64, float64, error) {
	latStr := r.URL.Query().Get("lat")
	lngStr := r.URL.Query().Get("lng")
	if latStr == "" || lngStr == "" {
		return 0, 0, errors.New("lat and lng are required query params")
	}
	lat, err := strconv.ParseFloat(latStr, 64)
	if err != nil {
		return 0, 0, errors.New("invalid lat")
	}
	lng, err := strconv.ParseFloat(lngStr, 64)
	if err != nil {
		return 0, 0, errors.New("invalid lng")
	}
	return lat, lng, nil
}

func parseRadius(r *http.Request, fallback float64) float64 {
	radiusStr := r.URL.Query().Get("radius")
	if radiusStr == "" {
		return fallback
	}
	val, err := strconv.ParseFloat(radiusStr, 64)
	if err != nil || val <= 0 {
		return fallback
	}
	return val
}

func loadConfig() config {
	defaultRadius := 250.0
	if val := os.Getenv("DEFAULT_RADIUS_METERS"); val != "" {
		if parsed, err := strconv.ParseFloat(val, 64); err == nil && parsed > 0 {
			defaultRadius = parsed
		}
	}
	return config{
		Port:               envOr("PORT", "8080"),
		TelegramBotBaseURL: envOr("TELEGRAM_BOT_BASE_URL", "http://telegram-bot:8081"),
		WhatsAppBotBaseURL: envOr("WHATSAPP_BOT_BASE_URL", "http://whatsapp-bot:3000"),
		DefaultRadius:      defaultRadius,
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
