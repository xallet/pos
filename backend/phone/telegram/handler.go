package telegram

import (
	"context"
	"encoding/json"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/akive/xallet/backend/internal/data"
)

type locationMessage struct {
	MessageID    string          `json:"messageId"`
	Code         string          `json:"code"`
	ProviderUser string          `json:"providerUser"` // Telegram username
	Location     data.Coordinate `json:"location"`
}

type PushPublisher interface {
	Publish(ctx context.Context, userID string, payload any) error
}

type Handler struct {
	store         *data.Store
	push          PushPublisher
	defaultRadius float64
}

func NewHandler(store *data.Store, defaultRadius float64, push PushPublisher) *Handler {
	return &Handler{
		store:         store,
		push:          push,
		defaultRadius: defaultRadius,
	}
}

func (h *Handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}

	provider := "telegram"
	driver := "telegram"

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
		uid, status, err := h.store.ResolveCode(ctx, code)
		if err != nil {
			http.Error(w, "invalid code", http.StatusUnauthorized)
			return
		}
		userID = uid
		if status == "pending" {
			_, _ = h.store.VerifyCode(ctx, uid, code)
		}
		if handle != "" {
			_ = h.store.LinkIdentifierWithDriver(ctx, provider, driver, handle, userID)
		}
	} else if handle != "" {
		uid, err := h.store.LookupIdentifierWithDriver(ctx, provider, driver, handle)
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

	radius := h.parseRadius(r)
	results, err := h.store.ListNearby(ctx, msg.Location.Lat, msg.Location.Lng, radius)
	if err != nil {
		http.Error(w, "could not fetch assets", http.StatusInternalServerError)
		return
	}

	if h.push != nil {
		_ = h.push.Publish(ctx, userID, map[string]any{
			"type": "location",
			"lat":  msg.Location.Lat,
			"lng":  msg.Location.Lng,
		})
	}

	h.writeJSON(w, results, http.StatusOK)
}

func (h *Handler) parseRadius(r *http.Request) float64 {
	radiusStr := r.URL.Query().Get("radius")
	if radiusStr == "" {
		return h.defaultRadius
	}
	val, err := strconv.ParseFloat(radiusStr, 64)
	if err != nil || val <= 0 {
		return h.defaultRadius
	}
	return val
}

func (h *Handler) writeJSON(w http.ResponseWriter, payload any, code int) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(payload)
}
