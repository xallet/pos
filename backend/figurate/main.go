package main

import (
	"encoding/json"
	"log"
	"net/http"
	"os"
	"time"
)

type response struct {
	Service string `json:"service"`
	OK      bool   `json:"ok"`
	Path    string `json:"path,omitempty"`
	Time    string `json:"time"`
}

func main() {
	port := os.Getenv("PORT")
	if port == "" {
		port = "3220"
	}

	mux := http.NewServeMux()
	mux.HandleFunc("/healthz", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, response{Service: "figurate", OK: true, Time: time.Now().UTC().Format(time.RFC3339)})
	})
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, response{
			Service: "figurate",
			OK:      true,
			Path:    r.URL.Path,
			Time:    time.Now().UTC().Format(time.RFC3339),
		})
	})

	log.Printf("Figurate service listening on :%s\n", port)
	if err := http.ListenAndServe(":"+port, mux); err != nil {
		log.Fatalf("figurate server error: %v", err)
	}
}

func writeJSON(w http.ResponseWriter, payload response) {
	w.Header().Set("Content-Type", "application/json")
	if err := json.NewEncoder(w).Encode(payload); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
	}
}
