package gowa

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/akive/jangolova/backend/internal/ai"
	"github.com/akive/jangolova/backend/internal/assistant"
	"github.com/akive/jangolova/backend/internal/config"
	"github.com/akive/jangolova/backend/internal/data"
	"github.com/akive/jangolova/backend/internal/intent"
	"github.com/akive/jangolova/backend/internal/session"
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
	store           *data.Store
	defaultRadius   float64
	push            PushPublisher
	chat            *ai.OllamaClient
	sender          MessageSender
	frontendBaseURL string
	sessions        *session.Store
	classifier      *intent.Classifier
	assistant       *assistant.Store
}

const (
	providerWhatsApp = "whatsapp"
	driverGowa       = "gowa"
	// Idempotency key expiration for webhook message IDs
	messageIDLockTTL = 10 * time.Minute
)

var errLinkRequired = fmt.Errorf("link required")

type PushPublisher interface {
	Publish(ctx context.Context, session string, payload any) error
}

func NewHandler(store *data.Store, defaultRadius float64, push PushPublisher, sessions *session.Store, assist *assistant.Store, chat *ai.OllamaClient, cfg config.Config) *Handler {
	if sessions == nil {
		s, err := session.NewStore(cfg.RedisURL, 30*time.Minute)
		if err == nil {
			sessions = s
		}
	}
	if assist == nil {
		a, err := assistant.NewStore(cfg.RedisURL, 30*time.Minute, 20)
		if err == nil {
			assist = a
		}
	}
	if chat == nil {
		chat = ai.NewOllamaClient(cfg.OllamaHost, cfg.OllamaModel)
	}
	defaultRadius = cfg.DefaultRadius
	sender := NewSender(cfg.WhatsAppBotBaseURL, cfg.WhatsAppBotUser, cfg.WhatsAppBotPass)
	classifier := intent.NewClassifier(chat)
	return &Handler{
		store:           store,
		defaultRadius:   defaultRadius,
		push:            push,
		chat:            chat,
		sender:          sender,
		frontendBaseURL: cfg.FrontendBaseURL,
		sessions:        sessions,
		classifier:      classifier,
		assistant:       assist,
	}
}

// ServeHTTP handles incoming webhooks. It acknowledges the request immediately
// and then processes the payload in the background to avoid timeouts and retries.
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

	// Acknowledge immediately to prevent webhook provider from retrying.
	writeJSON(w, map[string]string{"status": "received"}, http.StatusOK)

	// Basic validation.
	if payload.Message.Text == "" && payload.Location == nil {
		log.Printf("[gowa] ignored: no message or location for handle %s", payload.SenderID)
		return
	}

	// Process the webhook in a separate goroutine.
	go h.processWebhook(payload)
}

// processWebhook contains the core logic for handling a webhook payload.
// It runs in the background, detached from the initial HTTP request.
func (h *Handler) processWebhook(payload webhookPayload) {
	if b, err := json.Marshal(payload); err == nil {
		log.Printf("[gowa] processing webhook for handle=%s payload=%s", payload.SenderID, string(b))
	} else {
		log.Printf("[gowa] processing webhook for handle=%s (could not marshal payload: %v)", payload.SenderID, err)
	}

	handle := strings.TrimSpace(payload.SenderID)
	if handle == "" {
		log.Printf("[gowa] ignored: empty handle")
		return
	}

	// Use a background context that won't be canceled by the original HTTP request.
	ctx := context.Background()

	// Idempotency check: prevent re-processing of the same message ID.
	if h.sessions != nil && payload.Message.ID != "" {
		isProcessing, err := h.sessions.IsAlreadyProcessing(ctx, payload.Message.ID, messageIDLockTTL)
		if err != nil {
			log.Printf("[gowa] error checking message idempotency for handle %s: %v", handle, err)
		}
		if isProcessing {
			log.Printf("[gowa] ignored: message %s for handle %s is already being processed", payload.Message.ID, handle)
			return
		}
	}

	// --- User & Intent Resolution ---
	var userID, username string
	var isNew, linkNeeded bool
	var intentRes intent.Result

	// 1. Check for existing session/linked handle
	st, _ := h.sessions.GetState(ctx, handle)
	userID = st.UserID
	if userID == "" {
		if uid, err := h.store.LookupIdentifierWithDriver(ctx, providerWhatsApp, driverGowa, handle); err == nil {
			userID = uid
		}
	}

	// 2. If handle is not linked, classify intent and resolve user
	if userID == "" {
		if h.classifier != nil {
			if res, err := h.classifier.Classify(ctx, payload.Message.Text); err == nil {
				intentRes = res
			} else {
				log.Printf("[gowa] classifier error for handle %s: %v", handle, err)
			}
		}
		log.Printf("[gowa] intent for handle %s: username=%q use_handle=%t", handle, intentRes.Username, intentRes.UseHandle)

		var err error
		userID, isNew, err = h.resolveOrCreateUser(ctx, providerWhatsApp, handle, driverGowa, intentRes, false)
		if err != nil {
			log.Printf("[gowa] could not resolve or create user for handle %s: %v", handle, err)
			linkNeeded = err == errLinkRequired
		}
	}

	// 3. Determine username for prompts
	if intentRes.Username != "" {
		username = intentRes.Username
	} else if userID != "" {
		// We have a user but no username from this message, so look it up.
		name, err := h.store.LookupUsernameByID(ctx, userID)
		if err == nil {
			username = name
		}
	}

	// 4. Update session state
	st.UserID = userID
	if payload.Location != nil {
		st.HasLocation = true
	}
	if h.sessions != nil {
		_ = h.sessions.SetState(ctx, handle, st)
	}

	// --- Action ---
	if payload.Location != nil {
		h.processLocation(ctx, handle, userID, username, &payload, st)
		return
	}

	if payload.Message.Text != "" {
		if h.chat != nil && h.sender != nil {
			isKnownUser := userID != ""
			msgs := h.buildMessages(ctx, handle, payload.Message.Text, username, isKnownUser, isNew, st.HasLocation, linkNeeded)
			h.sendChatReply(ctx, handle, payload.Message.Text, msgs, "[gowa] chat error")
		}
	}
}

func (h *Handler) processLocation(ctx context.Context, handle, userID, username string, payload *webhookPayload, st session.State) {
	if userID == "" {
		log.Printf("[gowa] cannot process location without linked user for handle %s", handle)
		isKnown := userID != ""
		msgs := h.buildMessages(ctx, handle, payload.Message.Text, username, isKnown, false, true, true)
		h.sendChatReply(ctx, handle, payload.Message.Text, msgs, "[gowa] location link prompt failed")
		return
	}

	// On first location share for this user, send a welcome message with the session link.
	if userID != "" && h.sender != nil {
		sessionURL := fmt.Sprintf("%s/home?session_id=%s", h.frontendBaseURL, userID)
		welcomeMsg := fmt.Sprintf("Welcome, %s! Your session is ready. Open this link to see your map: %s", username, sessionURL)
		if h.sender != nil {
			_ = h.sender.SendText(ctx, handle, welcomeMsg)
		}
	}

	radius := h.defaultRadius
	results, err := h.store.ListNearby(ctx, payload.Location.DegreesLatitude, payload.Location.DegreesLongitude, radius)
	if err != nil {
		log.Printf("[gowa] error listing nearby assets for user %s: %v", userID, err)
	} else {
		log.Printf("[gowa] found %d nearby assets for user %s", len(results), userID)
	}

	if h.push != nil {
		_ = h.push.Publish(ctx, userID, map[string]any{
			"type":   "location",
			"lat":    payload.Location.DegreesLatitude,
			"lng":    payload.Location.DegreesLongitude,
			"assets": results,
		})
	}
}

func (h *Handler) buildMessages(ctx context.Context, handle, message, username string, isKnownUser, isNew, hasLocation, linkNeeded bool) []ai.Message {
	system := fmt.Sprintf(`You are Jangolova, a friendly and efficient chat guide.

CONTEXT:
- User's chat handle: %s
- User's name (if known): %s
- We have seen this user's handle before: %t
- This is a new user account: %t
- User needs to link their account: %t
- User has already shared their location: %t

RULES:
1. If 'new user account' is true: Welcome them by their username (e.g., "Welcome, %s!"). Ask them to share their location to find nearby points of interest.
2. If 'new user account' is false, but 'location shared' is false: Give a "Welcome back, %s!" message and ask them to share their location.
3. If 'link needed' is true: The user's intent is unclear. Ask them if they want to use this chat handle or provide a different username to link their account. Keep it short.
4. If location is already shared: Do not ask for it again. Instead, help them with their query or ask what they'd like to do next.
5. Be concise and friendly. Get straight to the point.`, handle, username, isKnownUser, isNew, linkNeeded, hasLocation, username, username)

	log.Printf("[gowa] building messages for handle=%s known=%t new=%t hasLoc=%t linkNeeded=%t username=%q", handle, isKnownUser, isNew, hasLocation, linkNeeded, username)
	msgs := []ai.Message{{Role: "system", Content: system}}
	if h.assistant != nil {
		for _, m := range h.assistant.History(ctx, handle) {
			msgs = append(msgs, ai.Message{Role: m.Role, Content: m.Content})
		}
	}

	msgs = append(msgs, ai.Message{Role: "user", Content: message})
	return msgs
}

func (h *Handler) recordAssistant(ctx context.Context, handle, userMsg, botMsg string) {
	if h.assistant == nil {
		return
	}
	h.assistant.AddMessage(ctx, handle, assistant.Message{Role: "user", Content: userMsg})
	h.assistant.AddMessage(ctx, handle, assistant.Message{Role: "assistant", Content: botMsg})
}

// sendChatReply fires a chat completion and sends the reply.
func (h *Handler) sendChatReply(ctx context.Context, handle, userMsg string, msgs []ai.Message, logPrefix string) {
	if h.chat == nil || h.sender == nil {
		return
	}
	reply, err := h.chat.Chat(ctx, msgs)
	if err != nil {
		log.Printf("%s for handle=%s: %v", logPrefix, handle, err)
		return
	}
	if reply == "" {
		return
	}
	if err := h.sender.SendText(ctx, handle, reply); err != nil {
		log.Printf("%s (send) handle=%s: %v", logPrefix, handle, err)
		return
	}
	h.recordAssistant(ctx, handle, userMsg, reply)
	log.Printf("[gowa] reply sent to %s via sender", handle)
}

// resolveOrCreateUser finds a user by handle or username. It now correctly
// determines if the user was newly created in this transaction.
func (h *Handler) resolveOrCreateUser(ctx context.Context, provider, handle, driver string, intent intent.Result, allowGuest bool) (string, bool, error) {
	if handle == "" {
		return "", false, fmt.Errorf("cannot resolve user without a handle")
	}

	// If intent classification gave us a username, use it.
	if intent.Username != "" {
		uid, isNew, err := h.store.EnsureUser(ctx, intent.Username)
		if err != nil {
			return "", false, fmt.Errorf("could not ensure user: %w", err)
		}
		// Link the identifier regardless.
		if err := h.store.LinkIdentifierWithDriver(ctx, provider, driver, handle, uid); err != nil {
			return "", false, fmt.Errorf("could not link identifier: %w", err)
		}
		return uid, isNew, nil
	}

	// If no username from intent, check if the handle is already linked.
	uid, err := h.store.LookupIdentifierWithDriver(ctx, provider, driver, handle)
	if err == nil {
		return uid, false, nil // Found existing linked user, so they are not new.
	}

	// If we are not allowed to create a guest user, and we haven't found a user yet, we must stop.
	if !allowGuest {
		return "", false, errLinkRequired
	}

	// Create a new guest user. This is by definition a new user.
	guestUsername := fmt.Sprintf("guest_wa_%s", handle)
	uid, isNew, err := h.store.EnsureUser(ctx, guestUsername)
	if err != nil {
		return "", false, fmt.Errorf("could not ensure guest user: %w", err)
	}

	if err := h.store.LinkIdentifierWithDriver(ctx, provider, driver, handle, uid); err != nil {
		return "", false, fmt.Errorf("could not link guest identifier: %w", err)
	}
	return uid, isNew, nil
}

func (h *Handler) issueSession(ctx context.Context, userID string) (string, string) {
	if userID == "" {
		return "", ""
	}
	code, err := h.store.IssueCode(ctx, userID)
	if err != nil {
		return "", ""
	}
	link := h.frontendBaseURL
	if link != "" {
		link = fmt.Sprintf("%s/home?session_id=%s", strings.TrimRight(h.frontendBaseURL, "/"), userID)
	}
	return code, link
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
