package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/akive/roadmap/backend/internal/config"
	"github.com/akive/roadmap/backend/internal/data"
	"github.com/akive/roadmap/backend/internal/gowa"
	"github.com/akive/roadmap/backend/internal/push"
	"github.com/akive/roadmap/backend/internal/session"
	"github.com/gin-gonic/gin"
)

type locationMessage struct {
	MessageID    string          `json:"messageId"`
	Code         string          `json:"code"`
	ProviderUser string          `json:"providerUser"` // Telegram username or WhatsApp phone number
	Location     data.Coordinate `json:"location"`
}

// Server wires HTTP handlers to underlying services.
// Domain logic is pushed into dedicated packages (gowa, intent, data, push, session, ai).
type Server struct {
	cfg           config.Config
	store         *data.Store
	push          *push.Broadcaster
	sessions      *session.Store
	defaultRadius float64
}

func NewServer(store *data.Store, defaultRadius float64, cfg config.Config, broadcaster *push.Broadcaster) *Server {
	sessions, err := session.NewStore(cfg.RedisURL, 30*time.Minute)
	if err != nil {
		log.Fatalf("failed to create session store: %v", err)
	}
	return &Server{
		store:         store,
		push:          broadcaster,
		cfg:           cfg,
		sessions:      sessions,
		defaultRadius: defaultRadius,
	}
}

func (s *Server) Routes() http.Handler {
	router := gin.New()
	router.Use(gin.Logger(), gin.Recovery())

	gowaHandler := gowa.NewHandler(s.store, s.defaultRadius, s.push, s.sessions, nil, nil, s.cfg)

	router.GET("/healthz", func(c *gin.Context) { s.handleHealth(c.Writer, c.Request) })
	router.POST("/api/auth/login", func(c *gin.Context) { s.handleLogin(c.Writer, c.Request) })
	router.POST("/api/auth/request-code", func(c *gin.Context) { s.handleRequestCode(c.Writer, c.Request) })
	router.POST("/api/auth/verify-code", func(c *gin.Context) { s.handleVerifyCode(c.Writer, c.Request) })
	router.POST("/api/assets", func(c *gin.Context) { s.handleAssets(c.Writer, c.Request) })
	router.GET("/api/assets", func(c *gin.Context) { s.handleAssets(c.Writer, c.Request) })
	router.GET("/api/discovery", func(c *gin.Context) { s.handleDiscovery(c.Writer, c.Request) })
	router.POST("/webhooks/whatsapp", func(c *gin.Context) { gowaHandler.ServeHTTP(c.Writer, c.Request) })
	router.POST("/webhooks/telegram", func(c *gin.Context) { s.handleLocationWebhook(c.Writer, c.Request, "telegram") })

	return router
}

func (s *Server) handleDiscovery(w http.ResponseWriter, r *http.Request) {
	lat, lng, err := parseLatLng(r)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	radius := parseRadius(r, s.defaultRadius)
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()

	assets, err := s.store.ListNearby(ctx, lat, lng, radius)
	if err != nil {
		http.Error(w, "could not fetch assets", http.StatusInternalServerError)
		return
	}

	showPrivate := r.URL.Query().Get("show_private") == "true"
	
	// Fetch pins - if radius is provided, we filter pins by distance too
	var pins []data.Pin
	var pinErr error
	
	if r.URL.Query().Get("radius") != "" {
		// Implement proximity-based pin fetching if needed in future
		// For now, let's keep it simple and just fetch global pins
		pins, pinErr = s.store.ListRecentPins(ctx, 20, showPrivate)
	} else {
		pins, pinErr = s.store.ListRecentPins(ctx, 20, showPrivate)
	}

	if pinErr != nil {
		log.Printf("error fetching recent pins: %v", pinErr)
		pins = []data.Pin{}
	}

	writeJSON(w, map[string]any{
		"assets": assets,
		"pins":   pins,
	}, http.StatusOK)
}

func (s *Server) handleHealth(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
	defer cancel()
	if err := s.store.Ping(ctx); err != nil {
		http.Error(w, "db unavailable", http.StatusServiceUnavailable)
		return
	}
	w.WriteHeader(http.StatusOK)
	w.Write([]byte("ok"))
}

func (s *Server) handleLogin(w http.ResponseWriter, r *http.Request) {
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

	userID, _, err := s.store.EnsureUser(ctx, body.Username)
	if err != nil {
		http.Error(w, "could not create user", http.StatusInternalServerError)
		return
	}
	code, err := s.store.IssueCode(ctx, userID)
	if err != nil {
		http.Error(w, "could not issue code", http.StatusInternalServerError)
		return
	}
	writeJSON(w, map[string]string{"code": code}, http.StatusOK)
}

func (s *Server) handleRequestCode(w http.ResponseWriter, r *http.Request) {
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

	userID, _, err := s.store.EnsureUser(ctx, body.Username)
	if err != nil {
		http.Error(w, "could not create user", http.StatusInternalServerError)
		return
	}
	code, err := s.store.IssueCode(ctx, userID)
	if err != nil {
		http.Error(w, "could not issue code", http.StatusInternalServerError)
		return
	}
	writeJSON(w, map[string]string{"code": code}, http.StatusOK)
}

func (s *Server) handleVerifyCode(w http.ResponseWriter, r *http.Request) {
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

	userID, err := s.store.LookupUser(ctx, body.Username)
	if err != nil {
		http.Error(w, "user not found", http.StatusUnauthorized)
		return
	}
	ok, err := s.store.VerifyCode(ctx, userID, body.Code)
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

func (s *Server) handleAssets(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodPost:
		var payload data.Asset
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
		created, err := s.store.CreateAsset(ctx, payload, s.defaultRadius)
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
		results, err := s.store.ListNearby(ctx, lat, lng, radius)
		if err != nil {
			http.Error(w, "could not fetch assets", http.StatusInternalServerError)
			return
		}
		writeJSON(w, results, http.StatusOK)
	default:
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
	}
}

func (s *Server) handleLocationWebhook(w http.ResponseWriter, r *http.Request, provider string) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	driver := provider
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
		uid, status, err := s.store.ResolveCode(ctx, code)
		if err != nil {
			http.Error(w, "invalid code", http.StatusUnauthorized)
			return
		}
		userID = uid
		if status == "pending" {
			_, _ = s.store.VerifyCode(ctx, uid, code)
		}
		if handle != "" {
			_ = s.store.LinkIdentifierWithDriver(ctx, provider, driver, handle, userID)
		}
	} else if handle != "" {
		uid, err := s.store.LookupIdentifierWithDriver(ctx, provider, driver, handle)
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
	results, err := s.store.ListNearby(ctx, msg.Location.Lat, msg.Location.Lng, radius)
	if err != nil {
		http.Error(w, "could not fetch assets", http.StatusInternalServerError)
		return
	}
	if s.push != nil {
		_ = s.push.Publish(ctx, userID, map[string]any{
			"type": "location",
			"lat":  msg.Location.Lat,
			"lng":  msg.Location.Lng,
		})
	}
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

func writeJSON(w http.ResponseWriter, payload any, code int) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(payload)
}
