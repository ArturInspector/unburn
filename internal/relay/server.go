package relay

import (
	"embed"
	"encoding/json"
	"net/http"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/gorilla/websocket"
)

//go:embed market.html
var marketHTML []byte

//go:embed logos/*
var logosFS embed.FS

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
	mu         sync.RWMutex
	clients    map[string]*clientConn
	webClients map[*clientConn]bool
	jobs       map[string]JobRecord
	orders     map[string]MarketOrder
	trades     []MarketTrade
	marketPath string
	upgrader   websocket.Upgrader
}

func NewServer() *Server {
	return NewServerWithDataPath("")
}

func NewServerWithDataPath(dataPath string) *Server {
	s := &Server{
		clients:    make(map[string]*clientConn),
		webClients: make(map[*clientConn]bool),
		jobs:       make(map[string]JobRecord),
		orders:     make(map[string]MarketOrder),
		upgrader: websocket.Upgrader{
			CheckOrigin: func(r *http.Request) bool { return true },
		},
	}
	s.initMarketStore(dataPath)
	return s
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

func (s *Server) JobBoard() []json.RawMessage {
	s.mu.RLock()
	defer s.mu.RUnlock()
	recs := make([]JobRecord, 0, len(s.jobs))
	for _, rec := range s.jobs {
		recs = append(recs, rec)
	}
	sort.Slice(recs, func(i, j int) bool {
		return recs[i].UpdatedAtUnix > recs[j].UpdatedAtUnix
	})
	out := make([]json.RawMessage, 0, len(recs))
	for _, rec := range recs {
		out = append(out, rec.Data)
	}
	return out
}

func (s *Server) broadcastFrame(frame Frame) {
	s.mu.RLock()
	conns := make([]*clientConn, 0, len(s.clients)+len(s.webClients))
	seen := make(map[*clientConn]bool)
	for _, c := range s.clients {
		seen[c] = true
		conns = append(conns, c)
	}
	for c := range s.webClients {
		if !seen[c] {
			conns = append(conns, c)
		}
	}
	s.mu.RUnlock()

	for _, c := range conns {
		_ = c.send(frame)
	}
}

func (s *Server) broadcastOrderbook() {
	list := s.Orderbook()
	raw, err := json.Marshal(list)
	if err != nil {
		return
	}
	s.broadcastFrame(Frame{Type: "orderbook", Payload: raw})
}

func (s *Server) broadcastJobBoard() {
	list := s.JobBoard()
	raw, err := json.Marshal(list)
	if err != nil {
		return
	}
	s.broadcastFrame(Frame{Type: "job_board", Payload: raw})
}

func (s *Server) pruneJobsLocked() {
	if len(s.jobs) <= 200 {
		return
	}
	recs := make([]JobRecord, 0, len(s.jobs))
	for _, rec := range s.jobs {
		recs = append(recs, rec)
	}
	sort.Slice(recs, func(i, j int) bool {
		return recs[i].UpdatedAtUnix < recs[j].UpdatedAtUnix
	})
	for i := 0; i < len(recs)-200; i++ {
		delete(s.jobs, recs[i].ID)
	}
}

func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	s.registerMarketRoutes(mux)
	mux.HandleFunc("/health", func(w http.ResponseWriter, r *http.Request) {
		s.mu.RLock()
		n := len(s.clients)
		j := len(s.jobs)
		o := len(s.orders)
		s.mu.RUnlock()
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "online_nodes": n, "active_jobs": j, "market_orders": o})
	})
	mux.HandleFunc("/api/orderbook", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, map[string]any{"nodes": s.Orderbook()})
	})
	mux.HandleFunc("/api/jobs", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, map[string]any{"jobs": s.JobBoard()})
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
	s.mu.Lock()
	s.webClients[conn] = true
	s.mu.Unlock()

	if rawSnap, err := json.Marshal(s.MarketsSnapshot()); err == nil {
		_ = conn.send(Frame{Type: "market_update", Payload: rawSnap})
	}

	defer func() {
		_ = ws.Close()
		s.mu.Lock()
		delete(s.webClients, conn)
		if conn.addr != "" {
			if cur, ok := s.clients[conn.addr]; ok && cur == conn {
				delete(s.clients, conn.addr)
			}
		}
		s.mu.Unlock()
		if conn.addr != "" {
			s.broadcastOrderbook()
			s.broadcastMarketSnapshot()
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
			s.broadcastMarketSnapshot()
			if rawJobs, err := json.Marshal(s.JobBoard()); err == nil {
				_ = conn.send(Frame{Type: "job_board", Payload: rawJobs})
			}
		case "job_upsert":
			if conn.addr == "" || len(f.Payload) == 0 || len(f.Payload) > 16384 {
				continue
			}
			var meta struct {
				ID            string `json:"id"`
				Version       int    `json:"version"`
				UpdatedAtUnix int64  `json:"updated_at_unix"`
			}
			if json.Unmarshal(f.Payload, &meta) != nil || strings.TrimSpace(meta.ID) == "" {
				continue
			}
			if meta.UpdatedAtUnix == 0 {
				meta.UpdatedAtUnix = time.Now().Unix()
			}
			s.mu.Lock()
			prev, exists := s.jobs[meta.ID]
			if !exists || meta.Version > prev.Version || (meta.Version == prev.Version && meta.UpdatedAtUnix >= prev.UpdatedAtUnix) {
				copied := make(json.RawMessage, len(f.Payload))
				copy(copied, f.Payload)
				s.jobs[meta.ID] = JobRecord{
					ID:            meta.ID,
					Version:       meta.Version,
					UpdatedAtUnix: meta.UpdatedAtUnix,
					Data:          copied,
				}
				s.pruneJobsLocked()
			}
			s.mu.Unlock()
			s.broadcastJobBoard()
			s.broadcastMarketSnapshot()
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
