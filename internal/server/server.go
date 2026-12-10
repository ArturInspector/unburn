package server

import (
	"encoding/json"
	"fmt"
	"net/http"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/ArturInspector/unburn/internal/pricing"
	"github.com/ArturInspector/unburn/internal/scanner"
	"github.com/ArturInspector/unburn/internal/store"
	"github.com/ArturInspector/unburn/internal/ui"
)

// Server exposes the local dashboard and Chrome Extension sync API on 127.0.0.1:4242.
type Server struct {
	Store    *store.Store
	ScanOpts scanner.Options

	mu       sync.RWMutex
	lastScan scanner.Result
}

// OverviewPayload is returned by GET /api/overview.
type OverviewPayload struct {
	Version             string            `json:"version"`
	Platform            string            `json:"platform"`
	Scan                scanner.Result    `json:"scan"`
	Subscriptions       []store.EvaluatedSub `json:"subscriptions"`
	Alerts              []store.Alert     `json:"alerts"`
	Summary             store.Summary     `json:"summary"`
	Queue               []store.QueueTask `json:"queue"`
	Presets             []pricing.Preset  `json:"presets"`
	ExtensionConnected  bool              `json:"extension_connected"`
	ExtensionLastPingAt int64             `json:"extension_last_ping_at,omitempty"`
}

func New(st *store.Store, scanOpts scanner.Options) *Server {
	srv := &Server{
		Store:    st,
		ScanOpts: scanOpts,
	}
	srv.lastScan = scanner.ScanLocalLogs(scanOpts)
	return srv
}

// StartScheduler runs a 60s background loop for rescanning CLI logs and firing Auto-Burn triggers.
func (s *Server) StartScheduler(stop <-chan struct{}) {
	go func() {
		ticker := time.NewTicker(60 * time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-stop:
				return
			case <-ticker.C:
				res := scanner.ScanLocalLogs(s.ScanOpts)
				s.mu.Lock()
				s.lastScan = res
				s.mu.Unlock()
				s.Store.CheckAutoBurnTriggers(res, time.Now())
			}
		}
	}()
}

func (s *Server) Overview() OverviewPayload {
	s.mu.RLock()
	scan := s.lastScan
	s.mu.RUnlock()

	eval := s.Store.Evaluate(scan, time.Now())
	st := s.Store.Snapshot()
	connected := st.ExtensionLastPingAt > 0 && time.Since(time.Unix(st.ExtensionLastPingAt, 0)) < 30*time.Minute

	return OverviewPayload{
		Version:             "0.1.0",
		Platform:            runtime.GOOS + "/" + runtime.GOARCH,
		Scan:                scan,
		Subscriptions:       eval.Subscriptions,
		Alerts:              eval.Alerts,
		Summary:             eval.Summary,
		Queue:               st.Queue,
		Presets:             pricing.Presets,
		ExtensionConnected:  connected,
		ExtensionLastPingAt: st.ExtensionLastPingAt,
	}
}

func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()

	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/" {
			writeJSON(w, http.StatusNotFound, map[string]string{"error": "not found"})
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = w.Write(ui.IndexHTML)
	})

	mux.HandleFunc("/api/overview", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "method not allowed"})
			return
		}
		writeJSON(w, http.StatusOK, s.Overview())
	})

	mux.HandleFunc("/api/scan", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "method not allowed"})
			return
		}
		res := scanner.ScanLocalLogs(s.ScanOpts)
		s.mu.Lock()
		s.lastScan = res
		s.mu.Unlock()
		writeJSON(w, http.StatusOK, s.Overview())
	})

	mux.HandleFunc("/api/subscriptions", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "method not allowed"})
			return
		}
		var in store.AddSubscriptionInput
		if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid json"})
			return
		}
		sub, err := s.Store.AddSubscription(in)
		if err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
			return
		}
		writeJSON(w, http.StatusCreated, sub)
	})

	mux.HandleFunc("/api/subscriptions/", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodDelete {
			writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "method not allowed"})
			return
		}
		id := strings.TrimPrefix(r.URL.Path, "/api/subscriptions/")
		if !s.Store.DeleteSubscription(id) {
			writeJSON(w, http.StatusNotFound, map[string]string{"error": "subscription not found"})
			return
		}
		writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
	})

	mux.HandleFunc("/api/telemetry/ping", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "method not allowed"})
			return
		}
		var in store.PingInput
		if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid json"})
			return
		}
		wt, err := s.Store.RecordWebPing(in)
		if err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "entry": wt})
	})

	mux.HandleFunc("/api/queue", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "method not allowed"})
			return
		}
		var in store.AddQueueInput
		if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid json"})
			return
		}
		task, err := s.Store.AddQueueTask(in)
		if err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
			return
		}
		writeJSON(w, http.StatusCreated, task)
	})

	mux.HandleFunc("/api/queue/", func(w http.ResponseWriter, r *http.Request) {
		rest := strings.TrimPrefix(r.URL.Path, "/api/queue/")
		if strings.HasSuffix(rest, "/run") && r.Method == http.MethodPost {
			id := strings.TrimSuffix(rest, "/run")
			var body struct {
				DryRun bool `json:"dry_run"`
			}
			_ = json.NewDecoder(r.Body).Decode(&body)
			task, err := s.Store.RunQueueTask(id, body.DryRun, 2*time.Minute)
			if err != nil {
				writeJSON(w, http.StatusNotFound, map[string]string{"error": err.Error()})
				return
			}
			writeJSON(w, http.StatusOK, task)
			return
		}
		if r.Method == http.MethodDelete {
			if !s.Store.DeleteQueueTask(rest) {
				writeJSON(w, http.StatusNotFound, map[string]string{"error": "task not found"})
				return
			}
			writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
			return
		}
		writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "method not allowed"})
	})

	mux.HandleFunc("/api/share-card", func(w http.ResponseWriter, r *http.Request) {
		ov := s.Overview()
		text := fmt.Sprintf(
			"My AI Subscription Audit (via Unburn):\n• Monthly plans: $%.0f/mo across %d AI tools\n• Real extracted value: ~$%.2f\n• Burned / unused: $%.2f (%d%%)\nStop burning paid AI limits -> github.com/ArturInspector/unburn",
			ov.Summary.TotalMonthlyUSD,
			len(ov.Subscriptions),
			ov.Summary.TotalExtractedUSD,
			ov.Summary.TotalWastedUSD,
			ov.Summary.WastePct,
		)
		writeJSON(w, http.StatusOK, map[string]any{"text": text, "summary": ov.Summary})
	})

	return withCORS(mux)
}

func withCORS(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Access-Control-Allow-Origin", "*")
		w.Header().Set("Access-Control-Allow-Methods", "GET, POST, DELETE, OPTIONS")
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
