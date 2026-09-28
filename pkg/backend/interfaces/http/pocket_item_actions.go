package httpinterface

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
)

type PocketItemActionRequest struct {
	PocketID   string
	ItemID     string
	Action     string          `json:"action"`
	Use        string          `json:"use,omitempty"`
	Target     json.RawMessage `json:"target,omitempty"`
	Capability string          `json:"capability,omitempty"`
	Payload    json.RawMessage `json:"payload,omitempty"`
}

type PocketItemOrganizerRequest struct {
	PocketID string
	ItemID   string
	Decision string
}

type PocketItemActionSource interface {
	ApplyPocketItemAction(context.Context, PocketItemActionRequest) (InterfaceResponse, error)
	GetPocketItemOrganizer(context.Context, PocketSubresourceRequest) (InterfaceResponse, error)
	DecidePocketItemOrganizer(context.Context, PocketItemOrganizerRequest) (InterfaceResponse, error)
}

func NewPocketItemActionHandler(source PocketItemActionSource, action string) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if source == nil {
			http.Error(w, "Pocket Item source unavailable", http.StatusServiceUnavailable)
			return
		}
		pocketID := r.PathValue("pocketID")
		itemID := r.PathValue("itemID")
		if pocketID == "" || itemID == "" {
			pocketID, itemID = pocketItemIDsFromPath(r.URL.Path)
		}
		if pocketID == "" || itemID == "" || strings.Contains(pocketID, "/") || strings.Contains(itemID, "/") {
			http.NotFound(w, r)
			return
		}
		switch action {
		case "actions":
			if r.Method != http.MethodPost {
				http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
				return
			}
			body, ok := readInterfaceBody(w, r)
			if !ok {
				return
			}
			var input PocketItemActionRequest
			if err := decodeInterfaceJSON(body, &input); err != nil {
				http.Error(w, "invalid request: "+err.Error(), http.StatusBadRequest)
				return
			}
			input.PocketID, input.ItemID = pocketID, itemID
			response, err := source.ApplyPocketItemAction(r.Context(), input)
			writeInterfaceResponse(w, r, response, err)
		case "organizer":
			if r.Method != http.MethodGet {
				http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
				return
			}
			response, err := source.GetPocketItemOrganizer(r.Context(), PocketSubresourceRequest{PocketID: pocketID, ItemID: itemID})
			writeInterfaceResponse(w, r, response, err)
		case "organizer-decision":
			if r.Method != http.MethodPost {
				http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
				return
			}
			decision := strings.Trim(strings.TrimPrefix(r.URL.Path, "/api/pockets/"), "/")
			parts := strings.Split(decision, "/")
			if len(parts) != 5 || parts[3] != "organizer" || (parts[4] != "approve" && parts[4] != "reject") {
				http.NotFound(w, r)
				return
			}
			response, err := source.DecidePocketItemOrganizer(r.Context(), PocketItemOrganizerRequest{PocketID: pocketID, ItemID: itemID, Decision: parts[4]})
			writeInterfaceResponse(w, r, response, err)
		default:
			http.NotFound(w, r)
		}
	})
}

func pocketItemIDsFromPath(path string) (string, string) {
	parts := strings.Split(strings.Trim(strings.TrimPrefix(path, "/api/pockets/"), "/"), "/")
	if len(parts) >= 3 && parts[0] != "" && parts[1] == "items" && parts[2] != "" {
		return parts[0], parts[2]
	}
	return "", ""
}

func decodeInterfaceJSON(body []byte, value any) error {
	decoder := json.NewDecoder(strings.NewReader(string(body)))
	decoder.DisallowUnknownFields()
	return decoder.Decode(value)
}
