package httpinterface

import (
	"context"
	"net/http"
	"strings"
)

type DeliverySource interface {
	ListDeliveries(context.Context) (InterfaceResponse, error)
	GetDelivery(context.Context, string) (InterfaceResponse, error)
	ApproveDelivery(context.Context, string) (InterfaceResponse, error)
	RejectDelivery(context.Context, string) (InterfaceResponse, error)
	RetryDelivery(context.Context, string) (InterfaceResponse, error)
}

func NewDeliveriesHandler(source DeliverySource) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		path := strings.TrimPrefix(r.URL.Path, "/api/deliveries")
		if path != "" && path != "/" && !strings.HasPrefix(path, "/") {
			http.NotFound(w, r)
			return
		}
		if source == nil {
			http.Error(w, "delivery source unavailable", http.StatusServiceUnavailable)
			return
		}
		path = strings.Trim(path, "/")
		if path == "" {
			if r.Method != http.MethodGet {
				http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
				return
			}
			response, err := source.ListDeliveries(r.Context())
			writeInterfaceResponse(w, r, response, err)
			return
		}
		parts := strings.Split(path, "/")
		if len(parts) == 1 {
			if r.Method != http.MethodGet {
				http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
				return
			}
			response, err := source.GetDelivery(r.Context(), parts[0])
			writeInterfaceResponse(w, r, response, err)
			return
		}
		if len(parts) != 2 || r.Method != http.MethodPost || parts[0] == "" {
			http.NotFound(w, r)
			return
		}
		var response InterfaceResponse
		var err error
		switch parts[1] {
		case "approve":
			response, err = source.ApproveDelivery(r.Context(), parts[0])
		case "reject":
			response, err = source.RejectDelivery(r.Context(), parts[0])
		case "retry":
			response, err = source.RetryDelivery(r.Context(), parts[0])
		default:
			http.NotFound(w, r)
			return
		}
		writeInterfaceResponse(w, r, response, err)
	})
}

func writeInterfaceResponse(w http.ResponseWriter, _ *http.Request, response InterfaceResponse, err error) {
	if err != nil {
		http.Error(w, err.Error(), http.StatusServiceUnavailable)
		return
	}
	status := response.Status
	if status == 0 {
		status = http.StatusOK
	}
	for key, value := range response.Headers {
		w.Header().Set(key, value)
	}
	if response.ContentType != "" {
		w.Header().Set("Content-Type", response.ContentType)
		w.WriteHeader(status)
		_, _ = w.Write(response.Payload)
		return
	}
	writeRawJSON(w, response.Payload, status)
}
