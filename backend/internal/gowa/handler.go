package gowa

import (
	"context"
	"encoding/json"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/akive/jangolova/backend/internal/data"
)

type webhookPayload struct {
	SenderID string `json:"sender_id"` // phone without domain
	ChatID   string `json:"chat_id"`
	From     string `json:"from"`
	PushName string `json:"pushname"`
	Message  struct {
		Text      string `json:"text"`
		ID        string `json:"id"`
		RepliedID string `json:"replied_id"`
		Quoted    string `json:"quoted_message"`
	} `json:"message"`
	Location *struct {
		DegreesLatitude  float64 `json:"degreesLatitude"`
		DegreesLongitude float64 `json:"degreesLongitude"`
		Name             string  `json:"name"`
		Address          string  `json:"address"`
	} `json:"location,omitempty"`
	Timestamp string `json:"timestamp"`
}

type Handler struct {
	store         *data.Store
	defaultRadius float64
	push          PushPublisher
}

type PushPublisher interface {
	Publish(ctx context.Context, session string, payload any) error
}

func NewHandler(store *data.Store, defaultRadius float64, push PushPublisher) *Handler {
	return &Handler{
		store:         store,
		defaultRadius: defaultRadius,
		push:          push,
	}
}

// ServeHTTP handles incoming webhooks from the GoWA service.
// - Text-only messages are treated as link-code submissions to bind a phone number.
// - Messages with a location payload use the linked user (or an inline code) to fetch nearby assets.
func (h *Handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}

	var payload webhookPayload
	if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
		http.Error(w, "invalid JSON body", http.StatusBadRequest)
		return
	}

	handle := strings.TrimSpace(payload.SenderID)
	code := extractCode(payload.Message.Text)

	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()

	// If a location is included, try to resolve user via code or known handle then return nearby assets.
	if payload.Location != nil {
		userID, err := h.resolveUser(ctx, code, handle)
		if err != nil {
			http.Error(w, err.Error(), http.StatusUnauthorized)
			return
		}

		radius := parseRadius(r, h.defaultRadius)
		results, err := h.store.ListNearby(ctx, payload.Location.DegreesLatitude, payload.Location.DegreesLongitude, radius)
		if err != nil {
			http.Error(w, "could not fetch assets", http.StatusInternalServerError)
			return
		}
		if h.push != nil {
			_ = h.push.Publish(ctx, userID, map[string]any{
				"type": "location",
				"lat":  payload.Location.DegreesLatitude,
				"lng":  payload.Location.DegreesLongitude,
			})
		}
		writeJSON(w, results, http.StatusOK)
		return
	}

	// Text-only: treat as link request with a code.
	if code == "" || handle == "" {
		http.Error(w, "code and sender_id required", http.StatusBadRequest)
		return
	}

	if _, err := h.resolveUser(ctx, code, handle); err != nil {
		http.Error(w, err.Error(), http.StatusUnauthorized)
		return
	}

	writeJSON(w, map[string]string{"status": "linked"}, http.StatusOK)
}

func (h *Handler) resolveUser(ctx context.Context, code, handle string) (string, error) {
	if code != "" {
		uid, status, err := h.store.ResolveCode(ctx, code)
		if err != nil {
			return "", err
		}
		if status == "pending" {
			_, _ = h.store.VerifyCode(ctx, uid, code)
		}
		if handle != "" {
			_ = h.store.LinkIdentifier(ctx, "whatsapp", handle, uid)
		}
		return uid, nil
	}
	if handle != "" {
		return h.store.LookupIdentifier(ctx, "whatsapp", handle)
	}
	return "", nil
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

func extractCode(text string) string {
	text = strings.TrimSpace(text)
	if text == "" {
		return ""
	}
	re := regexp.MustCompile(`\d{4,8}`)
	return re.FindString(text)
}
