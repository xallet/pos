package main

import (
	"encoding/json"
	"log"
	"net/http"

	"github.com/akive/xallet/backend/internal/config"
	"github.com/akive/xallet/backend/mirror/ai"
	"github.com/akive/xallet/backend/mirror/intent"
)

func main() {
	cfg := config.Load()
	
	chat := ai.NewOllamaClient(cfg.OllamaHost, cfg.OllamaModel)
	classifier := intent.NewClassifier(chat)

	mux := http.NewServeMux()
	mux.HandleFunc("/healthz", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		w.Write([]byte("ok"))
	})

	// POST /api/mirror/classify
	mux.HandleFunc("/api/mirror/classify", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}

		var body struct {
			Text string `json:"text"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			http.Error(w, "invalid body", http.StatusBadRequest)
			return
		}

		res, err := classifier.Classify(r.Context(), body.Text)
		if err != nil {
			http.Error(w, "classification error", http.StatusInternalServerError)
			return
		}

		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(res)
	})

	// POST /api/mirror/chat
	mux.HandleFunc("/api/mirror/chat", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}

		var body struct {
			Prompt string `json:"prompt"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			http.Error(w, "invalid body", http.StatusBadRequest)
			return
		}

		res, err := chat.Ask(r.Context(), body.Prompt)
		if err != nil {
			http.Error(w, "chat error", http.StatusInternalServerError)
			return
		}

		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]string{"reply": res})
	})

	log.Printf("Mirror service (AI Proxy) listening on :8086\n")
	if err := http.ListenAndServe(":8086", mux); err != nil {
		log.Fatalf("server error: %v", err)
	}
}
