package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"math/rand"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

type coordinate struct {
	Lat float64 `json:"lat"`
	Lng float64 `json:"lng"`
}

type asset struct {
	ID          string       `json:"id"`
	Name        string       `json:"name"`
	Description string       `json:"description,omitempty"`
	Coordinates []coordinate `json:"coordinates,omitempty"`
}

type config struct {
	Port               string
	TelegramBotBaseURL string
	WhatsAppBotBaseURL string
	DefaultRadius      float64
	DatabaseURL        string
}

type locationMessage struct {
	MessageID    string     `json:"messageId"`
	Code         string     `json:"code"`
	ProviderUser string     `json:"providerUser"` // Telegram username or WhatsApp phone number
	Location     coordinate `json:"location"`
}

type server struct {
	db            *pgxpool.Pool
	defaultRadius float64
}

func main() {
	rand.Seed(time.Now().UnixNano())
	cfg := loadConfig()
	if cfg.DatabaseURL == "" {
		log.Fatal("DATABASE_URL is required")
	}

	ctx := context.Background()
	pool, err := pgxpool.New(ctx, cfg.DatabaseURL)
	if err != nil {
		log.Fatalf("failed to connect to database: %v", err)
	}
	defer pool.Close()

	s := &server{
		db:            pool,
		defaultRadius: cfg.DefaultRadius,
	}

	mux := http.NewServeMux()
	mux.HandleFunc("/healthz", s.handleHealth)
	mux.HandleFunc("/api/auth/login", s.handleLogin)
	mux.HandleFunc("/api/auth/request-code", s.handleRequestCode)
	mux.HandleFunc("/api/auth/verify-code", s.handleVerifyCode)
	mux.HandleFunc("/api/assets", s.handleAssets)
	mux.HandleFunc("/webhooks/whatsapp", func(w http.ResponseWriter, r *http.Request) {
		s.handleLocationWebhook(w, r, "whatsapp")
	})
	mux.HandleFunc("/webhooks/telegram", func(w http.ResponseWriter, r *http.Request) {
		s.handleLocationWebhook(w, r, "telegram")
	})

	log.Printf("API listening on :%s\n", cfg.Port)
	if err := http.ListenAndServe(":"+cfg.Port, mux); err != nil {
		log.Fatalf("server error: %v", err)
	}
}

func (s *server) handleHealth(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
	defer cancel()
	if err := s.db.Ping(ctx); err != nil {
		http.Error(w, "db unavailable", http.StatusServiceUnavailable)
		return
	}
	w.WriteHeader(http.StatusOK)
	w.Write([]byte("ok"))
}

func (s *server) handleLogin(w http.ResponseWriter, r *http.Request) {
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
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()

	userID, err := s.ensureUser(ctx, body.Username)
	if err != nil {
		http.Error(w, "could not create user", http.StatusInternalServerError)
		return
	}
	code, err := s.issueCode(ctx, userID)
	if err != nil {
		http.Error(w, "could not issue code", http.StatusInternalServerError)
		return
	}
	writeJSON(w, map[string]string{"code": code}, http.StatusOK)
}

func (s *server) handleRequestCode(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	var body struct {
		Username string `json:"username"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil || strings.TrimSpace(body.Username) == "" {
		http.Error(w, "username is required", http.StatusBadRequest)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()

	userID, err := s.ensureUser(ctx, body.Username)
	if err != nil {
		http.Error(w, "could not create user", http.StatusInternalServerError)
		return
	}
	code, err := s.issueCode(ctx, userID)
	if err != nil {
		http.Error(w, "could not issue code", http.StatusInternalServerError)
		return
	}
	writeJSON(w, map[string]string{"code": code}, http.StatusOK)
}

func (s *server) handleVerifyCode(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	var body struct {
		Username string `json:"username"`
		Code     string `json:"code"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil || strings.TrimSpace(body.Username) == "" || strings.TrimSpace(body.Code) == "" {
		http.Error(w, "username and code are required", http.StatusBadRequest)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()

	userID, err := s.lookupUser(ctx, body.Username)
	if err != nil {
		http.Error(w, "user not found", http.StatusUnauthorized)
		return
	}
	ok, err := s.verifyCode(ctx, userID, body.Code)
	if err != nil {
		http.Error(w, "could not verify code", http.StatusInternalServerError)
		return
	}
	if !ok {
		http.Error(w, "invalid or expired code", http.StatusUnauthorized)
		return
	}
	writeJSON(w, map[string]string{"status": "linked"}, http.StatusOK)
}

func (s *server) handleAssets(w http.ResponseWriter, r *http.Request) {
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
		ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
		defer cancel()
		created, err := s.createAsset(ctx, payload)
		if err != nil {
			http.Error(w, "could not create asset", http.StatusInternalServerError)
			return
		}
		writeJSON(w, created, http.StatusCreated)
	case http.MethodGet:
		lat, lng, err := parseLatLng(r)
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		radius := parseRadius(r, s.defaultRadius)
		ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
		defer cancel()
		results, err := s.listNearby(ctx, lat, lng, radius)
		if err != nil {
			http.Error(w, "could not fetch assets", http.StatusInternalServerError)
			return
		}
		writeJSON(w, results, http.StatusOK)
	default:
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
	}
}

func (s *server) handleLocationWebhook(w http.ResponseWriter, r *http.Request, provider string) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	var msg locationMessage
	if err := json.NewDecoder(r.Body).Decode(&msg); err != nil {
		http.Error(w, "invalid JSON body", http.StatusBadRequest)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()

	code := strings.TrimSpace(msg.Code)
	handle := strings.TrimSpace(msg.ProviderUser)
	var userID string

	if code != "" {
		uid, status, err := s.resolveCode(ctx, code)
		if err != nil {
			http.Error(w, "invalid code", http.StatusUnauthorized)
			return
		}
		userID = uid
		if status == "pending" {
			_, _ = s.verifyCode(ctx, uid, code)
		}
		if handle != "" {
			_ = s.linkIdentifier(ctx, provider, handle, userID)
		}
	} else if handle != "" {
		uid, err := s.lookupIdentifier(ctx, provider, handle)
		if err != nil {
			http.Error(w, "unknown sender; send your code first", http.StatusUnauthorized)
			return
		}
		userID = uid
	} else {
		http.Error(w, "code or providerUser required", http.StatusBadRequest)
		return
	}

	if userID == "" {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}

	radius := parseRadius(r, s.defaultRadius)
	results, err := s.listNearby(ctx, msg.Location.Lat, msg.Location.Lng, radius)
	if err != nil {
		http.Error(w, "could not fetch assets", http.StatusInternalServerError)
		return
	}
	log.Printf("[%s] user_id=%s code=%s location lat=%f lng=%f radius=%.2fm results=%d\n", provider, userID, msg.Code, msg.Location.Lat, msg.Location.Lng, radius, len(results))
	writeJSON(w, results, http.StatusOK)
}

func (s *server) ensureUser(ctx context.Context, username string) (string, error) {
	var id string
	err := s.db.QueryRow(ctx, `select id from app_users where username=$1`, username).Scan(&id)
	if err == nil {
		return id, nil
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return "", err
	}
	err = s.db.QueryRow(ctx, `insert into app_users (username) values ($1) returning id`, username).Scan(&id)
	return id, err
}

func (s *server) lookupUser(ctx context.Context, username string) (string, error) {
	var id string
	err := s.db.QueryRow(ctx, `select id from app_users where username=$1`, username).Scan(&id)
	return id, err
}

func (s *server) issueCode(ctx context.Context, userID string) (string, error) {
	const maxAttempts = 5
	for i := 0; i < maxAttempts; i++ {
		code := fmt.Sprintf("%06d", rand.Intn(1000000))
		_, err := s.db.Exec(ctx, `
			insert into link_codes (code, user_id, status, expires_at)
			values ($1, $2, 'pending', now() + interval '15 minutes')
		`, code, userID)
		if err != nil {
			var pgErr *pgconn.PgError
			if errors.As(err, &pgErr) && pgErr.Code == "23505" {
				continue
			}
			return "", err
		}
		return code, nil
	}
	return "", fmt.Errorf("could not generate unique code")
}

func (s *server) verifyCode(ctx context.Context, userID, code string) (bool, error) {
	var updated string
	err := s.db.QueryRow(ctx, `
		update link_codes
		set status='verified'
		where code=$1 and user_id=$2 and expires_at > now()
		returning code
	`, code, userID).Scan(&updated)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return true, nil
}

func (s *server) resolveCode(ctx context.Context, code string) (string, string, error) {
	var userID, status string
	err := s.db.QueryRow(ctx, `
		select user_id, status
		from link_codes
		where code=$1 and expires_at > now()
	`, code).Scan(&userID, &status)
	if err != nil {
		return "", "", err
	}
	return userID, status, nil
}

func (s *server) linkIdentifier(ctx context.Context, provider, handle, userID string) error {
	_, err := s.db.Exec(ctx, `
		insert into provider_identifiers (provider, identifier, user_id, linked_at)
		values ($1, $2, $3, now())
		on conflict (provider, identifier)
		do update set user_id=excluded.user_id, linked_at=now()
	`, provider, handle, userID)
	return err
}

func (s *server) lookupIdentifier(ctx context.Context, provider, handle string) (string, error) {
	var userID string
	err := s.db.QueryRow(ctx, `
		select user_id from provider_identifiers
		where provider=$1 and identifier=$2
	`, provider, handle).Scan(&userID)
	return userID, err
}

func (s *server) createAsset(ctx context.Context, a asset) (asset, error) {
	err := s.db.QueryRow(ctx, `
		insert into assets (name, description)
		values ($1, $2)
		returning id
	`, a.Name, a.Description).Scan(&a.ID)
	if err != nil {
		return a, err
	}
	for _, c := range a.Coordinates {
		_, err := s.db.Exec(ctx, `
			insert into asset_locations (asset_id, lat, lng, radius_meters)
			values ($1, $2, $3, $4)
		`, a.ID, c.Lat, c.Lng, int(s.defaultRadius))
		if err != nil {
			return a, err
		}
	}
	return a, nil
}

func (s *server) listNearby(ctx context.Context, lat, lng, radius float64) ([]asset, error) {
	rows, err := s.db.Query(ctx, `
		select asset_id, name, description, lat, lng, radius_meters
		from nearby_assets($1, $2, $3)
	`, lat, lng, int(radius))
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var assetsMap = make(map[string]asset)
	var coordsMap = make(map[string][]coordinate)

	for rows.Next() {
		var (
			id          string
			name        string
			description *string
			clat        float64
			clng        float64
			_           int
		)
		if err := rows.Scan(&id, &name, &description, &clat, &clng, new(int)); err != nil {
			return nil, err
		}
		if _, ok := assetsMap[id]; !ok {
			assetsMap[id] = asset{
				ID:          id,
				Name:        name,
				Description: coalesceString(description),
			}
		}
		coordsMap[id] = append(coordsMap[id], coordinate{Lat: clat, Lng: clng})
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}

	var results []asset
	for id, a := range assetsMap {
		a.Coordinates = coordsMap[id]
		results = append(results, a)
	}
	return results, nil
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
		DatabaseURL:        envOr("DATABASE_URL", ""),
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

func coalesceString(v *string) string {
	if v == nil {
		return ""
	}
	return *v
}
