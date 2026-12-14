package server

import (
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/ArturInspector/unburn/internal/discover"
	"github.com/ArturInspector/unburn/internal/pricing"
	"github.com/ArturInspector/unburn/internal/scanner"
	"github.com/ArturInspector/unburn/internal/store"
	"github.com/ArturInspector/unburn/internal/swap"
	"github.com/ArturInspector/unburn/internal/ui"
)

// Server exposes the local dashboard, live SSE stream, P2P swap engine, and /v1 OpenAI router on 127.0.0.1:4242.
type Server struct {
	Store    *store.Store
	Swap     *swap.Engine
	ScanOpts scanner.Options

	mu       sync.RWMutex
	lastScan scanner.Result

	sseMu   sync.Mutex
	clients map[chan []byte]struct{}
}

// OverviewPayload is returned by GET /api/overview and pushed via SSE /api/events.
type OverviewPayload struct {
	Version             string               `json:"version"`
	Platform            string               `json:"platform"`
	Scan                scanner.Result       `json:"scan"`
	Subscriptions       []store.EvaluatedSub `json:"subscriptions"`
	Alerts              []store.Alert        `json:"alerts"`
	Summary             store.Summary        `json:"summary"`
	Queue               []store.QueueTask    `json:"queue"`
	Presets             []pricing.Preset     `json:"presets"`
	Swap                *swap.Overview       `json:"swap,omitempty"`
	ExtensionConnected  bool                 `json:"extension_connected"`
	ExtensionLastPingAt int64                `json:"extension_last_ping_at,omitempty"`
}

func (s *Server) scanCachePath() string {
	return filepath.Join(s.Store.DataDir(), "scan_cache.json")
}

func (s *Server) loadScanCache() {
	raw, err := os.ReadFile(s.scanCachePath())
	if err != nil {
		return
	}
	var cached scanner.Result
	if json.Unmarshal(raw, &cached) == nil && cached.ScannedAtUnix > 0 {
		if cached.BySource == nil {
			cached.BySource = map[string]scanner.SourceSummary{}
		}
		s.mu.Lock()
		s.lastScan = cached
		s.mu.Unlock()
	}
}

func (s *Server) saveScanCache(res scanner.Result) {
	if res.ScannedAtUnix == 0 {
		return
	}
	b, err := json.Marshal(res)
	if err != nil {
		return
	}
	p := s.scanCachePath()
	_ = os.MkdirAll(filepath.Dir(p), 0o755)
	tmp := p + ".tmp"
	if os.WriteFile(tmp, b, 0o600) == nil {
		_ = os.Rename(tmp, p)
	}
}

func New(st *store.Store, scanOpts scanner.Options) *Server {
	sw, _ := swap.Open(st.DataDir())
	srv := &Server{
		Store:    st,
		Swap:     sw,
		ScanOpts: scanOpts,
		clients:  make(map[chan []byte]struct{}),
		lastScan: scanner.Result{BySource: map[string]scanner.SourceSummary{}},
	}
	srv.loadScanCache()
	srv.RunLocalDiscovery()
	return srv
}

// RunLocalDiscovery scans standard local tool paths (read-only) and auto-registers installed AI subscriptions.
func (s *Server) RunLocalDiscovery() int {
	s.mu.RLock()
	scan := s.lastScan
	s.mu.RUnlock()

	browserStats := discover.ScanBrowserHistoryTelemetry(s.ScanOpts.HomeDir)
	syncEntries := make([]store.BrowserSyncEntry, 0, len(browserStats))
	for _, st := range browserStats {
		syncEntries = append(syncEntries, store.BrowserSyncEntry{
			Provider:     st.Provider,
			Domain:       st.Domain,
			Visits30d:    st.Visits30d,
			ActiveSec30d: st.ActiveSec30d,
			LastSeenUnix: st.LastSeenUnix,
		})
	}
	s.Store.SyncBrowserHistory(syncEntries)

	detected := discover.LocalDisk(s.ScanOpts.HomeDir, scan)
	added := 0
	for _, d := range detected {
		src := "disk"
		if d.EvidencePath == "browser-profile" {
			src = "history"
		}
		if _, created, err := s.Store.UpsertDiscovered(store.DiscoverInput{
			PresetID:        d.PresetID,
			Provider:        d.Provider,
			DetectedPlan:    d.DetectedPlan,
			DetectionSource: src,
		}); err == nil && created {
			added++
		}
	}
	for _, bal := range discover.FetchLiveAPIBalances(s.ScanOpts.HomeDir) {
		left := bal.CreditsLeft
		_, _ = s.Store.RecordWebPing(store.PingInput{
			Domain:             bal.Domain,
			DetectedCredits:    &left,
			DetectedCreditsRaw: bal.RawLabel,
			MonthlyCredits:     bal.MonthlyCredits,
			LoggedIn:           true,
		})
	}
	return added
}

func (s *Server) broadcastOverview() {
	b, err := json.Marshal(s.Overview())
	if err != nil {
		return
	}
	s.sseMu.Lock()
	defer s.sseMu.Unlock()
	for ch := range s.clients {
		select {
		case ch <- b:
		default:
		}
	}
}

func (s *Server) StartScheduler(stop <-chan struct{}) {
	go func() {
		runOnce := func() {
			res := scanner.ScanLocalLogs(s.ScanOpts)
			s.mu.Lock()
			s.lastScan = res
			s.mu.Unlock()
			s.saveScanCache(res)
			s.RunLocalDiscovery()
			s.Store.CheckAutoBurnTriggers(res, time.Now())
			s.broadcastOverview()
		}
		runOnce()
		if s.Swap != nil {
			go s.Swap.AutoConnectRelay()
		}

		ticker := time.NewTicker(3 * time.Minute)
		defer ticker.Stop()
		for {
			select {
			case <-stop:
				return
			case <-ticker.C:
				runOnce()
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

	var swapOv *swap.Overview
	if s.Swap != nil {
		ov := s.Swap.Overview()
		swapOv = &ov
	}

	return OverviewPayload{
		Version:             "0.5.0",
		Platform:            runtime.GOOS + "/" + runtime.GOARCH,
		Scan:                scan,
		Subscriptions:       eval.Subscriptions,
		Alerts:              eval.Alerts,
		Summary:             eval.Summary,
		Queue:               st.Queue,
		Presets:             pricing.Presets,
		Swap:                swapOv,
		ExtensionConnected:  connected,
		ExtensionLastPingAt: st.ExtensionLastPingAt,
	}
}

func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.Handle("/logos/", http.FileServer(http.FS(ui.LogosFS)))

	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/mini" {
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			_, _ = w.Write(ui.MiniHTML)
			return
		}
		if r.URL.Path != "/" {
			writeJSON(w, http.StatusNotFound, map[string]string{"error": "not found"})
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = w.Write(ui.IndexHTML)
	})

	// Live Server-Sent Events stream for instant dashboard updates without page refresh
	mux.HandleFunc("/api/events", func(w http.ResponseWriter, r *http.Request) {
		flusher, ok := w.(http.Flusher)
		if !ok {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "streaming unsupported"})
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		w.Header().Set("Cache-Control", "no-cache")
		w.Header().Set("Connection", "keep-alive")

		ch := make(chan []byte, 4)
		s.sseMu.Lock()
		s.clients[ch] = struct{}{}
		s.sseMu.Unlock()

		defer func() {
			s.sseMu.Lock()
			delete(s.clients, ch)
			s.sseMu.Unlock()
		}()

		// Send immediate initial snapshot
		if b, err := json.Marshal(s.Overview()); err == nil {
			fmt.Fprintf(w, "data: %s\n\n", b)
			flusher.Flush()
		}

		keepalive := time.NewTicker(25 * time.Second)
		defer keepalive.Stop()

		for {
			select {
			case <-r.Context().Done():
				return
			case msg := <-ch:
				fmt.Fprintf(w, "data: %s\n\n", msg)
				flusher.Flush()
			case <-keepalive.C:
				fmt.Fprint(w, ": ping\n\n")
				flusher.Flush()
			}
		}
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
		s.RunLocalDiscovery()
		s.broadcastOverview()
		writeJSON(w, http.StatusOK, s.Overview())
	})

	// Zero-config discovery endpoint for browser extension / local AI billing parser
	mux.HandleFunc("/api/discover", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "method not allowed"})
			return
		}
		var body struct {
			store.DiscoverInput
			BillingSnippet string `json:"billing_snippet,omitempty"`
			UseLocalAI     bool   `json:"use_local_ai,omitempty"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid json"})
			return
		}
		if strings.TrimSpace(body.BillingSnippet) != "" {
			parsed := discover.ParseBillingSnippet(body.Domain, body.BillingSnippet, body.UseLocalAI)
			if body.DetectedPlan == "" && parsed.PlanName != "" {
				body.DetectedPlan = parsed.PlanName
			}
			if body.MonthlyUSD <= 0 && parsed.MonthlyUSD > 0 {
				body.MonthlyUSD = parsed.MonthlyUSD
			}
			if body.MonthlyCredits <= 0 && parsed.MonthlyCredits > 0 {
				body.MonthlyCredits = parsed.MonthlyCredits
			}
			if body.RenewalDay == 0 && parsed.RenewalDay > 0 {
				body.RenewalDay = parsed.RenewalDay
			}
		}
		if body.DetectionSource == "" {
			body.DetectionSource = "browser"
		}
		sub, created, err := s.Store.UpsertDiscovered(body.DiscoverInput)
		if err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
			return
		}
		if created || sub.ID != "" {
			s.broadcastOverview()
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "created": created, "subscription": sub})
	})

	mux.HandleFunc("/api/discover/rescan", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "method not allowed"})
			return
		}
		added := s.RunLocalDiscovery()
		s.broadcastOverview()
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "added": added, "overview": s.Overview()})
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
		s.broadcastOverview()
		writeJSON(w, http.StatusCreated, sub)
	})

	mux.HandleFunc("/api/subscriptions/", func(w http.ResponseWriter, r *http.Request) {
		id := strings.TrimPrefix(r.URL.Path, "/api/subscriptions/")
		if r.Method == http.MethodPut || r.Method == http.MethodPatch {
			var in store.UpdateSubscriptionInput
			if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
				writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid json"})
				return
			}
			sub, found, err := s.Store.UpdateSubscription(id, in)
			if err != nil {
				writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
				return
			}
			if !found {
				writeJSON(w, http.StatusNotFound, map[string]string{"error": "subscription not found"})
				return
			}
			s.broadcastOverview()
			writeJSON(w, http.StatusOK, sub)
			return
		}
		if r.Method != http.MethodDelete {
			writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "method not allowed"})
			return
		}
		if !s.Store.DeleteSubscription(id) {
			writeJSON(w, http.StatusNotFound, map[string]string{"error": "subscription not found"})
			return
		}
		s.broadcastOverview()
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
		s.broadcastOverview()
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
		s.broadcastOverview()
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
			s.broadcastOverview()
			writeJSON(w, http.StatusOK, task)
			return
		}
		if r.Method == http.MethodDelete {
			if !s.Store.DeleteQueueTask(rest) {
				writeJSON(w, http.StatusNotFound, map[string]string{"error": "task not found"})
				return
			}
			s.broadcastOverview()
			writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
			return
		}
		writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "method not allowed"})
	})

	mux.HandleFunc("/api/share-card", func(w http.ResponseWriter, r *http.Request) {
		ov := s.Overview()
		text := fmt.Sprintf(
			"My AI Subscription Audit (via Unburn):\n• Monthly plans: $%.0f/mo across %d AI tools\n• Real extracted value: ~$%.2f (prompt cache saved $%.2f)\n• Burned / unused: $%.2f (%d%%)\nStop burning paid AI limits -> github.com/ArturInspector/unburn",
			ov.Summary.TotalMonthlyUSD,
			len(ov.Subscriptions),
			ov.Summary.TotalExtractedUSD,
			ov.Scan.TotalCacheSavings30d,
			ov.Summary.TotalWastedUSD,
			ov.Summary.WastePct,
		)
		writeJSON(w, http.StatusOK, map[string]any{"text": text, "summary": ov.Summary})
	})

	// --- P2P Swap Engine & OpenAI-Compatible Local Router (/v1/chat/completions) ---

	mux.HandleFunc("/api/swap/info", func(w http.ResponseWriter, r *http.Request) {
		if s.Swap == nil {
			writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "swap engine unavailable"})
			return
		}
		writeJSON(w, http.StatusOK, s.Swap.Info())
	})

	mux.HandleFunc("/api/swap/overview", func(w http.ResponseWriter, r *http.Request) {
		if s.Swap == nil {
			writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "swap engine unavailable"})
			return
		}
		writeJSON(w, http.StatusOK, s.Swap.Overview())
	})

	mux.HandleFunc("/api/swap/offers", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || s.Swap == nil {
			writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "method not allowed"})
			return
		}
		var in swap.ConfigureOfferInput
		if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid json"})
			return
		}
		offer, err := s.Swap.ConfigureOffer(in)
		if err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
			return
		}
		s.broadcastOverview()
		writeJSON(w, http.StatusOK, offer)
	})

	mux.HandleFunc("/api/swap/scan-env", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || s.Swap == nil {
			writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "method not allowed"})
			return
		}
		found := s.Swap.ScanEnvKeys()
		s.broadcastOverview()
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "found": found, "swap": s.Swap.Overview()})
	})

	mux.HandleFunc("/api/swap/peers", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || s.Swap == nil {
			writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "method not allowed"})
			return
		}
		var in struct {
			Endpoint string `json:"endpoint"`
			Name     string `json:"name"`
		}
		if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid json"})
			return
		}
		peer, err := s.Swap.ConnectPeer(r.Context(), in.Endpoint, in.Name)
		if err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
			return
		}
		s.broadcastOverview()
		writeJSON(w, http.StatusCreated, peer)
	})

	mux.HandleFunc("/api/swap/peers/", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodDelete || s.Swap == nil {
			writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "method not allowed"})
			return
		}
		id := strings.TrimPrefix(r.URL.Path, "/api/swap/peers/")
		if !s.Swap.RemovePeer(id) {
			writeJSON(w, http.StatusNotFound, map[string]string{"error": "peer not found"})
			return
		}
		s.broadcastOverview()
		writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
	})

	mux.HandleFunc("/api/swap/relay", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || s.Swap == nil {
			writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "method not allowed"})
			return
		}
		var in struct {
			RelayURL string `json:"relay_url"`
		}
		if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid json"})
			return
		}
		if err := s.Swap.ConnectRelay(in.RelayURL); err != nil {
			writeJSON(w, http.StatusBadGateway, map[string]string{"error": err.Error()})
			return
		}
		s.broadcastOverview()
		writeJSON(w, http.StatusOK, s.Swap.Overview())
	})

	mux.HandleFunc("/api/swap/config", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || s.Swap == nil {
			writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "method not allowed"})
			return
		}
		var in swap.UpdateConfigInput
		if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid json"})
			return
		}
		ov, err := s.Swap.UpdateConfig(in)
		if err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
			return
		}
		s.broadcastOverview()
		writeJSON(w, http.StatusOK, ov)
	})

	mux.HandleFunc("/api/swap/execute", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || s.Swap == nil {
			writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "method not allowed"})
			return
		}
		var in swap.PeerExecRequest
		if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid json"})
			return
		}
		resp, err := s.Swap.ExecuteAsProvider(r.Context(), in)
		if err != nil {
			writeJSON(w, http.StatusPaymentRequired, map[string]string{"error": err.Error()})
			return
		}
		s.broadcastOverview()
		writeJSON(w, http.StatusOK, resp)
	})

	mux.HandleFunc("/api/swap/finalize", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || s.Swap == nil {
			writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "method not allowed"})
			return
		}
		var in swap.PeerFinalizeRequest
		if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid json"})
			return
		}
		resp, err := s.Swap.FinalizeAsProvider(in)
		if err != nil {
			writeJSON(w, http.StatusPaymentRequired, map[string]string{"error": err.Error()})
			return
		}
		s.broadcastOverview()
		writeJSON(w, http.StatusOK, resp)
	})

	mux.HandleFunc("/api/swap/settlement", func(w http.ResponseWriter, r *http.Request) {
		if s.Swap == nil {
			writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "swap engine unavailable"})
			return
		}
		writeJSON(w, http.StatusOK, s.Swap.ExportSettlement())
	})

	mux.HandleFunc("/api/exchange/jobs", func(w http.ResponseWriter, r *http.Request) {
		if s.Swap == nil {
			writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "exchange engine unavailable"})
			return
		}
		switch r.Method {
		case http.MethodGet:
			writeJSON(w, http.StatusOK, map[string]any{
				"jobs":    s.Swap.ListJobs(),
				"address": s.Swap.Address(),
			})
		case http.MethodPost:
			var in swap.CreateJobInput
			if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
				writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid json"})
				return
			}
			job, err := s.Swap.CreateJob(in)
			if err != nil {
				writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
				return
			}
			s.broadcastOverview()
			writeJSON(w, http.StatusCreated, job)
		default:
			writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "method not allowed"})
		}
	})

	mux.HandleFunc("/api/exchange/jobs/", func(w http.ResponseWriter, r *http.Request) {
		if s.Swap == nil {
			writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "exchange engine unavailable"})
			return
		}
		if r.Method != http.MethodPost {
			writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "method not allowed"})
			return
		}
		rest := strings.TrimPrefix(r.URL.Path, "/api/exchange/jobs/")
		parts := strings.Split(strings.Trim(rest, "/"), "/")
		if len(parts) != 2 {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "expected /api/exchange/jobs/{id}/{action}"})
			return
		}
		id, action := parts[0], parts[1]
		var (
			job swap.JobIntent
			err error
		)
		switch action {
		case "claim":
			job, err = s.Swap.ClaimJob(id)
		case "deliver":
			var in swap.DeliverJobInput
			if decErr := json.NewDecoder(r.Body).Decode(&in); decErr != nil {
				writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid json"})
				return
			}
			job, err = s.Swap.DeliverJob(id, in)
		case "release":
			job, err = s.Swap.ReleaseJob(id)
		case "cancel":
			job, err = s.Swap.CancelJob(id)
		default:
			writeJSON(w, http.StatusNotFound, map[string]string{"error": "unknown job action"})
			return
		}
		if err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
			return
		}
		s.broadcastOverview()
		writeJSON(w, http.StatusOK, job)
	})

	// OpenAI-compatible local router: point Cursor / Cline / Aider / curl at http://127.0.0.1:4242/v1/chat/completions
	mux.HandleFunc("/v1/chat/completions", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || s.Swap == nil {
			writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "method not allowed"})
			return
		}
		var req swap.ChatRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid json"})
			return
		}
		mode := r.Header.Get("X-Unburn-Route")
		res, err := s.Swap.RouteChat(r.Context(), req, mode)
		if err != nil {
			writeJSON(w, http.StatusBadGateway, map[string]any{"error": map[string]string{"message": err.Error()}})
			return
		}
		w.Header().Set("X-Unburn-Route", res.Route)
		w.Header().Set("X-Unburn-Provider", res.Provider)
		w.Header().Set("X-Unburn-Cost-USD", fmt.Sprintf("%.4f", res.CostUSD))
		if res.PeerAddress != "" {
			w.Header().Set("X-Unburn-Peer", res.PeerAddress)
		}
		if res.Voucher != nil {
			w.Header().Set("X-Unburn-Voucher-R", res.Voucher.R)
		}
		s.broadcastOverview()
		writeJSON(w, http.StatusOK, res.Response)
	})

	return withCORS(mux)
}

func withCORS(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Access-Control-Allow-Origin", "*")
		w.Header().Set("Access-Control-Allow-Methods", "GET, POST, PUT, PATCH, DELETE, OPTIONS")
		w.Header().Set("Access-Control-Allow-Headers", "Content-Type, Authorization, X-Unburn-Route")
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
