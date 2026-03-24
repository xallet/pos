package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"math/rand"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/akive/xallet/backend/internal/config"
	"github.com/akive/xallet/backend/internal/data"
	"github.com/akive/xallet/backend/internal/storage"
	"github.com/jackc/pgx/v5/pgxpool"
)

func main() {
	rand.Seed(time.Now().UnixNano())

	cfg := config.Load()
	if cfg.DatabaseURL == "" {
		log.Fatal("DATABASE_URL is required")
	}

	ctx := context.Background()
	pool, err := pgxpool.New(ctx, cfg.DatabaseURL)
	if err != nil {
		log.Fatalf("failed to connect to database: %v", err)
	}
	defer pool.Close()

	store := data.NewStore(pool)

	var storeS3 *storage.Storage
	if cfg.S3Endpoint != "" {
		var err error
		storeS3, err = storage.NewStorage(cfg)
		if err != nil {
			log.Fatalf("failed to connect to S3: %v", err)
		}
	}

	log.Printf("Compass service listening on :%s\n", cfg.Port)

	mux := http.NewServeMux()
	mux.HandleFunc("/healthz", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		w.Write([]byte("ok"))
	})

	// Serve uploaded files (fallback for local)
	fileServer := http.FileServer(http.Dir("uploads"))
	mux.Handle("/uploads/", http.StripPrefix("/uploads/", fileServer))

	// Step 1: Just Pin (POST /api/pins)
	// Step 2: Upload Video (POST /api/pins/{id}/upload)
	mux.HandleFunc("/api/pins", func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost {
			handleUpsertPin(w, r, store)
			return
		}
		if r.Method == http.MethodGet {
			handleListRecentPins(w, r, store)
			return
		}
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
	})

	mux.HandleFunc("/api/pins/", func(w http.ResponseWriter, r *http.Request) {
		parts := strings.Split(r.URL.Path, "/")
		// Match /api/pins/pending
		if len(parts) == 4 && parts[3] == "pending" {
			handleListPendingPins(w, r, store)
			return
		}
		if len(parts) < 5 || parts[4] != "upload" {
			http.Error(w, "not found", http.StatusNotFound)
			return
		}
		pinID := parts[3]
		handleUploadVideo(w, r, store, storeS3, pinID)
	})

	if err := http.ListenAndServe(":"+cfg.Port, mux); err != nil {
		log.Fatalf("server error: %v", err)
	}
}

func handleUpsertPin(w http.ResponseWriter, r *http.Request, store *data.Store) {
	var p data.Pin
	if err := json.NewDecoder(r.Body).Decode(&p); err != nil {
		http.Error(w, "invalid payload", http.StatusBadRequest)
		return
	}

	if p.Type == "" {
		p.Type = "location"
	}

	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()

	id, err := store.UpsertPin(ctx, p)
	if err != nil {
		http.Error(w, "could not upsert pin", http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	json.NewEncoder(w).Encode(map[string]any{
		"id":         id,
		"status":     "completed",
		"type":       p.Type,
		"created_at": time.Now().Format(time.RFC3339),
	})
}

func handleListRecentPins(w http.ResponseWriter, r *http.Request, store *data.Store) {
	limitStr := r.URL.Query().Get("limit")
	limit := 20
	if l, err := strconv.Atoi(limitStr); err == nil && l > 0 {
		limit = l
	}

	showPrivate := r.URL.Query().Get("show_private") == "true"

	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()

	pins, err := store.ListRecentPins(ctx, limit, showPrivate)
	if err != nil {
		http.Error(w, "could not fetch recent pins", http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(pins)
}

func handleListPendingPins(w http.ResponseWriter, r *http.Request, store *data.Store) {
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()

	pins, err := store.ListPendingPins(ctx)
	if err != nil {
		http.Error(w, "could not fetch pending pins", http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(pins)
}

func handleUploadVideo(w http.ResponseWriter, r *http.Request, store *data.Store, storeS3 *storage.Storage, pinID string) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}

	// Limit upload size (50MB)
	if err := r.ParseMultipartForm(50 << 20); err != nil {
		http.Error(w, "file too large", http.StatusRequestEntityTooLarge)
		return
	}

	file, header, err := r.FormFile("video")
	if err != nil {
		http.Error(w, "video file required", http.StatusBadRequest)
		return
	}
	defer file.Close()

	ctx, cancel := context.WithTimeout(r.Context(), 60*time.Second)
	defer cancel()

	var videoURL string

	if storeS3 != nil {
		// Upload to S3
		filename := fmt.Sprintf("pins/%s/%d_%s", pinID, time.Now().Unix(), header.Filename)
		contentType := header.Header.Get("Content-Type")
		if contentType == "" {
			contentType = "video/mp4"
		}

		url, err := storeS3.Upload(ctx, filename, file, header.Size, contentType)
		if err != nil {
			log.Printf("S3 upload error: %v\n", err)
			http.Error(w, "storage error", http.StatusInternalServerError)
			return
		}
		videoURL = url
	} else {
		// Fallback to local storage
		os.MkdirAll("uploads", os.ModePerm)
		filename := fmt.Sprintf("%d_%s", time.Now().UnixNano(), header.Filename)
		savePath := filepath.Join("uploads", filename)

		dst, err := os.Create(savePath)
		if err != nil {
			http.Error(w, "storage error", http.StatusInternalServerError)
			return
		}
		defer dst.Close()
		io.Copy(dst, file)
		videoURL = savePath
	}

	err = store.AddPinVideo(ctx, pinID, videoURL)
	if err != nil {
		log.Printf("DB update error: %v\n", err)
		http.Error(w, "expired or invalid pin", http.StatusGone)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]string{
		"status":    "completed",
		"video_url": videoURL,
	})
}
