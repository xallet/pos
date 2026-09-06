package httpinterface

import (
	"context"
	"net/http"
	"strings"
)

type PocketSubresourceRequest struct {
	PocketID string
	ItemID   string
}

type PocketSubresourceSource interface {
	ListPocketLoads(context.Context, PocketSubresourceRequest) (InterfaceResponse, error)
	ListPocketItems(context.Context, PocketSubresourceRequest) (InterfaceResponse, error)
	GetPocketItem(context.Context, PocketSubresourceRequest) (InterfaceResponse, error)
}

func NewPocketSubresourceHandler(source PocketSubresourceSource, resource string) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if source == nil {
			http.Error(w, "Pocket source unavailable", http.StatusServiceUnavailable)
			return
		}
		if r.Method != http.MethodGet {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		pocketID := r.PathValue("pocketID")
		if pocketID == "" {
			pocketID = pocketIDFromPath(r.URL.Path)
		}
		if pocketID == "" || strings.Contains(pocketID, "/") {
			http.NotFound(w, r)
			return
		}
		request := PocketSubresourceRequest{PocketID: pocketID}
		var response InterfaceResponse
		var err error
		switch resource {
		case "loads":
			response, err = source.ListPocketLoads(r.Context(), request)
		case "items":
			response, err = source.ListPocketItems(r.Context(), request)
		case "item":
			request.ItemID = r.PathValue("itemID")
			if request.ItemID == "" {
				request.ItemID = itemIDFromPath(r.URL.Path)
			}
			if request.ItemID == "" || strings.Contains(request.ItemID, "/") {
				http.NotFound(w, r)
				return
			}
			response, err = source.GetPocketItem(r.Context(), request)
		default:
			http.NotFound(w, r)
			return
		}
		writeInterfaceResponse(w, r, response, err)
	})
}

func pocketIDFromPath(path string) string {
	prefix := "/api/pockets/"
	suffix := strings.Trim(strings.TrimPrefix(path, prefix), "/")
	parts := strings.Split(suffix, "/")
	if len(parts) >= 1 && parts[0] != "" {
		return parts[0]
	}
	return ""
}

func itemIDFromPath(path string) string {
	parts := strings.Split(strings.Trim(strings.TrimPrefix(path, "/api/pockets/"), "/"), "/")
	if len(parts) >= 3 && parts[1] == "items" {
		return parts[2]
	}
	return ""
}
