package relay

import (
	"encoding/json"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/gorilla/websocket"
)

type clientConn struct {
	addr    string
	ws      *websocket.Conn
	writeMu sync.Mutex
	listing NodeListing
}

func (c *clientConn) send(f Frame) error {
	c.writeMu.Lock()
	defer c.writeMu.Unlock()
	_ = c.ws.SetWriteDeadline(time.Now().Add(10 * time.Second))
	return c.ws.WriteJSON(f)
}

type Server struct {
	mu       sync.RWMutex
	clients  map[string]*clientConn
	upgrader websocket.Upgrader
}

func NewServer() *Server {
	return &Server{
		clients: make(map[string]*clientConn),
		upgrader: websocket.Upgrader{
			CheckOrigin: func(r *http.Request) bool { return true },
		},
	}
}

func (s *Server) Orderbook() []NodeListing {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]NodeListing, 0, len(s.clients))
	for _, c := range s.clients {
		out = append(out, c.listing)
	}
	return out
}

func (s *Server) broadcastOrderbook() {
	list := s.Orderbook()
	raw, err := json.Marshal(list)
	if err != nil {
		return
	}
	frame := Frame{Type: "orderbook", Payload: raw}
	s.mu.RLock()
	conns := make([]*clientConn, 0, len(s.clients))
	for _, c := range s.clients {
		conns = append(conns, c)
	}
	s.mu.RUnlock()

	for _, c := range conns {
		_ = c.send(frame)
	}
}

func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("/health", func(w http.ResponseWriter, r *http.Request) {
		s.mu.RLock()
		n := len(s.clients)
		s.mu.RUnlock()
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "online_nodes": n})
	})
	mux.HandleFunc("/api/orderbook", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, map[string]any{"nodes": s.Orderbook()})
	})
	mux.HandleFunc("/ws", s.handleWS)
	return withCORS(mux)
}

func (s *Server) handleWS(w http.ResponseWriter, r *http.Request) {
	ws, err := s.upgrader.Upgrade(w, r, nil)
	if err != nil {
		return
	}
	conn := &clientConn{ws: ws}
	defer func() {
		_ = ws.Close()
		if conn.addr != "" {
			s.mu.Lock()
			if cur, ok := s.clients[conn.addr]; ok && cur == conn {
				delete(s.clients, conn.addr)
			}
			s.mu.Unlock()
			s.broadcastOrderbook()
		}
	}()

	for {
		var f Frame
		if err := ws.ReadJSON(&f); err != nil {
			return
		}
		switch f.Type {
		case "ping":
			_ = conn.send(Frame{Type: "pong", ID: f.ID})
		case "register":
			var listing NodeListing
			if json.Unmarshal(f.Payload, &listing) != nil || strings.TrimSpace(listing.Address) == "" {
				continue
			}
			addr := strings.ToLower(strings.TrimSpace(listing.Address))
			listing.Address = addr
			listing.OnlineSinceUnix = time.Now().Unix()

			s.mu.Lock()
			if conn.addr != "" && conn.addr != addr {
				delete(s.clients, conn.addr)
			}
			conn.addr = addr
			conn.listing = listing
			s.clients[addr] = conn
			s.mu.Unlock()
			s.broadcastOrderbook()
		case "rpc_req", "rpc_resp":
			if conn.addr == "" {
				continue
			}
			targetAddr := strings.ToLower(strings.TrimSpace(f.To))
			f.From = conn.addr
			s.mu.RLock()
			target, ok := s.clients[targetAddr]
			s.mu.RUnlock()
			if !ok {
				if f.Type == "rpc_req" {
					_ = conn.send(Frame{
						Type:  "rpc_resp",
						ID:    f.ID,
						From:  targetAddr,
						To:    conn.addr,
						Error: "target peer offline on relay",
					})
				}
				continue
			}
			if err := target.send(f); err != nil && f.Type == "rpc_req" {
				_ = conn.send(Frame{
					Type:  "rpc_resp",
					ID:    f.ID,
					From:  targetAddr,
					To:    conn.addr,
					Error: "failed to forward frame to peer",
				})
			}
		}
	}
}

func withCORS(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Access-Control-Allow-Origin", "*")
		w.Header().Set("Access-Control-Allow-Methods", "GET, POST, OPTIONS")
		w.Header().Set("Access-Control-Allow-Headers", "Content-Type")
		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}
