package main

import (
	"encoding/json"
	"log"
	"net/http"
	"os"
	"sync"
	"time"

	"github.com/gorilla/websocket"
)

type hub struct {
	mu       sync.Mutex
	sessions map[string]map[*websocket.Conn]struct{}
}

type publishRequest struct {
	Session string          `json:"session"`
	Payload json.RawMessage `json:"payload"`
}

func newHub() *hub {
	return &hub{
		sessions: make(map[string]map[*websocket.Conn]struct{}),
	}
}

func (h *hub) add(session string, conn *websocket.Conn) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.sessions[session] == nil {
		h.sessions[session] = make(map[*websocket.Conn]struct{})
	}
	h.sessions[session][conn] = struct{}{}
}

func (h *hub) remove(session string, conn *websocket.Conn) {
	h.mu.Lock()
	defer h.mu.Unlock()
	delete(h.sessions[session], conn)
	if len(h.sessions[session]) == 0 {
		delete(h.sessions, session)
	}
}

func (h *hub) broadcast(session string, payload json.RawMessage) {
	h.mu.Lock()
	conns := h.sessions[session]
	h.mu.Unlock()

	for conn := range conns {
		if err := conn.WriteMessage(websocket.TextMessage, payload); err != nil {
			log.Printf("write error: %v", err)
		}
	}
}

func main() {
	h := newHub()

	upgrader := websocket.Upgrader{
		CheckOrigin: func(r *http.Request) bool { return true },
	}

	http.HandleFunc("/ws", func(w http.ResponseWriter, r *http.Request) {
		session := r.URL.Query().Get("session")
		if session == "" {
			http.Error(w, "session required", http.StatusBadRequest)
			return
		}
		conn, err := upgrader.Upgrade(w, r, nil)
		if err != nil {
			log.Printf("upgrade error: %v", err)
			return
		}
		h.add(session, conn)
		defer func() {
			h.remove(session, conn)
			conn.Close()
		}()
		conn.SetReadLimit(1024)
		conn.SetReadDeadline(time.Now().Add(60 * time.Second))
		conn.SetPongHandler(func(string) error {
			conn.SetReadDeadline(time.Now().Add(60 * time.Second))
			return nil
		})
		for {
			if _, _, err := conn.ReadMessage(); err != nil {
				break
			}
		}
	})

	http.HandleFunc("/publish", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		var req publishRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.Session == "" || len(req.Payload) == 0 {
			http.Error(w, "session and payload required", http.StatusBadRequest)
			return
		}
		h.broadcast(req.Session, req.Payload)
		w.WriteHeader(http.StatusAccepted)
	})

	port := os.Getenv("PORT")
	if port == "" {
		port = "4000"
	}
	log.Printf("ws-relay listening on :%s", port)
	log.Fatal(http.ListenAndServe(":"+port, nil))
}
