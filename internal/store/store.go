package store

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/ArturInspector/unburn/internal/pricing"
	"github.com/ArturInspector/unburn/internal/scanner"
)

// Subscription represents a user's active AI subscription tracked locally.
type Subscription struct {
	ID                       string   `json:"id"`
	PresetID                 string   `json:"preset_id"`
	Name                     string   `json:"name"`
	Provider                 string   `json:"provider"`
	Category                 string   `json:"category"`
	MonthlyUSD               float64  `json:"monthly_usd"`
	RenewalDay               int      `json:"renewal_day"`
	CLISource                string   `json:"cli_source,omitempty"`
	Domains                  []string `json:"domains"`
	ManageURL                string   `json:"manage_url"`
	EstimatedWindowBudgetUSD float64  `json:"estimated_window_budget_usd"`
	MonthlyCredits           float64  `json:"monthly_credits,omitempty"`
	CreatedAtUnix            int64    `json:"created_at_unix"`
}

// WebTelemetry stores privacy-safe local activity synced from the browser extension.
type WebTelemetry struct {
	Domain             string             `json:"domain"`
	TotalActiveSec30d  int64              `json:"total_active_sec_30d"`
	Sessions30d        int                `json:"sessions_30d"`
	LastSeenUnix       int64              `json:"last_seen_unix"`
	DetectedCredits    *float64           `json:"detected_credits,omitempty"`
	DetectedCreditsRaw string             `json:"detected_credits_raw,omitempty"`
	DetectedPlan       string             `json:"detected_plan,omitempty"`
	DailyCredits       map[string]float64 `json:"daily_credits,omitempty"` // YYYY-MM-DD -> last observed remaining credits
}

// QueueTask is a local Auto-Burn task executed before a rolling window resets.
type QueueTask struct {
	ID                    string `json:"id"`
	Title                 string `json:"title"`
	TargetSource          string `json:"target_source"` // claude | codex | shell
	CWD                   string `json:"cwd"`
	Command               string `json:"command"`
	TriggerBeforeResetMin int    `json:"trigger_before_reset_min"`
	MinUnusedPct          int    `json:"min_unused_pct"`
	AutoEnabled           bool   `json:"auto_enabled"`
	Status                string `json:"status"` // queued | running | done | failed
	LastRunUnix           int64  `json:"last_run_unix,omitempty"`
	LastExitCode          *int   `json:"last_exit_code,omitempty"`
	LastOutput            string `json:"last_output,omitempty"`
	CreatedAtUnix         int64  `json:"created_at_unix"`
}

// State is persisted locally at ~/.unburn/state.json.
type State struct {
	Version             int                     `json:"version"`
	Subscriptions       []Subscription          `json:"subscriptions"`
	WebActivity         map[string]WebTelemetry `json:"web_activity"`
	Queue               []QueueTask             `json:"queue"`
	ExtensionLastPingAt int64                   `json:"extension_last_ping_at,omitempty"`
}

// EvaluatedSub enriches a Subscription with real utilization, waste, and recommendations.
type EvaluatedSub struct {
	Subscription
	CLIAPIValue30d       float64  `json:"cli_api_value_30d_usd"`
	WebActiveMin30d      int      `json:"web_active_min_30d"`
	DetectedCredits      *float64 `json:"detected_credits,omitempty"`
	DetectedCreditsRaw   string   `json:"detected_credits_raw,omitempty"`
	CreditsBurnedRecent  *float64 `json:"credits_burned_recent,omitempty"`
	ExtractedUSD         float64  `json:"extracted_usd"`
	UtilizationPct       int      `json:"utilization_pct"`
	WastedUSD            float64  `json:"wasted_usd"`
	IdleDays             *int     `json:"idle_days"`
	DaysUntilRenewal     int      `json:"days_until_renewal"`
	Verdict              string   `json:"verdict"` // WINNING | OK | UNDERUSED | OVERPAYING | IDLE
	Recommendation       string   `json:"recommendation"`
	Window5hPct          *int     `json:"window_5h_pct,omitempty"`
	Window5hRemainingMin *int     `json:"window_5h_remaining_min,omitempty"`
}

// Alert warns before an underused/idle subscription renews.
type Alert struct {
	Severity            string  `json:"severity"` // high | medium
	SubscriptionID      string  `json:"subscription_id"`
	Name                string  `json:"name"`
	DaysLeft            int     `json:"days_left"`
	MonthlyUSD          float64 `json:"monthly_usd"`
	PotentialSavingsUSD float64 `json:"potential_savings_usd"`
	Message             string  `json:"message"`
	ManageURL           string  `json:"manage_url"`
}

// Summary aggregates monthly spend vs real extracted value.
type Summary struct {
	TotalMonthlyUSD   float64 `json:"total_monthly_usd"`
	TotalExtractedUSD float64 `json:"total_extracted_usd"`
	TotalWastedUSD    float64 `json:"total_wasted_usd"`
	WastePct          int     `json:"waste_pct"`
}

// Evaluation bundles evaluated subscriptions, pre-renewal alerts, and totals.
type Evaluation struct {
	Subscriptions []EvaluatedSub `json:"subscriptions"`
	Alerts        []Alert        `json:"alerts"`
	Summary       Summary        `json:"summary"`
}

// Store provides concurrency-safe local persistence and Auto-Burn scheduling.
type Store struct {
	mu        sync.Mutex
	dataDir   string
	statePath string
	state     State
}

// Open creates or loads ~/.unburn/state.json.
func Open(dataDir string) (*Store, error) {
	if dataDir == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return nil, err
		}
		dataDir = filepath.Join(home, ".unburn")
	}
	s := &Store{
		dataDir:   dataDir,
		statePath: filepath.Join(dataDir, "state.json"),
	}
	if err := s.loadOrInit(); err != nil {
		return nil, err
	}
	return s, nil
}

func (s *Store) loadOrInit() error {
	raw, err := os.ReadFile(s.statePath)
	if err == nil {
		var st State
		if json.Unmarshal(raw, &st) == nil && st.Version > 0 {
			if st.WebActivity == nil {
				st.WebActivity = make(map[string]WebTelemetry)
			}
			s.state = st
			return nil
		}
	}

	now := time.Now()
	soonDay := now.Day() + 2
	if soonDay > 28 {
		soonDay = 28
	}

	s.state = State{
		Version: 1,
		Subscriptions: []Subscription{
			{
				ID: "sub_higgsfield_default", PresetID: "higgsfield-plus",
				Name: "Higgsfield Plus ($59)", Provider: "higgsfield", Category: "video",
				MonthlyUSD: 59, RenewalDay: soonDay, Domains: []string{"higgsfield.ai"},
				ManageURL: "https://higgsfield.ai/pricing", EstimatedWindowBudgetUSD: 59,
				MonthlyCredits: 600, CreatedAtUnix: now.Unix(),
			},
			{
				ID: "sub_claude_default", PresetID: "claude-max-200",
				Name: "Claude Max ($200)", Provider: "claude", Category: "coding",
				MonthlyUSD: 200, RenewalDay: 1, CLISource: "claude", Domains: []string{"claude.ai"},
				ManageURL: "https://claude.ai/settings/billing", EstimatedWindowBudgetUSD: 35,
				CreatedAtUnix: now.Unix(),
			},
		},
		WebActivity: make(map[string]WebTelemetry),
		Queue:       []QueueTask{},
	}
	return s.saveLocked()
}

func (s *Store) saveLocked() error {
	if err := os.MkdirAll(s.dataDir, 0o755); err != nil {
		return err
	}
	b, err := json.MarshalIndent(s.state, "", "  ")
	if err != nil {
		return err
	}
	tmp := s.statePath + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, s.statePath)
}

// Snapshot returns a copy of current state metadata.
func (s *Store) Snapshot() State {
	s.mu.Lock()
	defer s.mu.Unlock()
	cp := s.state
	cp.Subscriptions = append([]Subscription(nil), s.state.Subscriptions...)
	cp.Queue = append([]QueueTask(nil), s.state.Queue...)
	return cp
}

// AddSubscriptionInput specifies fields to add a new AI subscription.
type AddSubscriptionInput struct {
	PresetID       string   `json:"preset_id"`
	Name           string   `json:"name"`
	Provider       string   `json:"provider"`
	Category       string   `json:"category"`
	MonthlyUSD     float64  `json:"monthly_usd"`
	RenewalDay     int      `json:"renewal_day"`
	CLISource      string   `json:"cli_source"`
	Domains        []string `json:"domains"`
	Domain         string   `json:"domain"`
	ManageURL      string   `json:"manage_url"`
	MonthlyCredits float64  `json:"monthly_credits"`
}

func (s *Store) AddSubscription(in AddSubscriptionInput) (Subscription, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	preset, hasPreset := pricing.FindPreset(in.PresetID)
	sub := Subscription{
		ID:            "sub_" + randHex(4),
		PresetID:      "custom",
		Name:          strings.TrimSpace(in.Name),
		Provider:      strings.ToLower(strings.TrimSpace(in.Provider)),
		Category:      strings.ToLower(strings.TrimSpace(in.Category)),
		MonthlyUSD:    in.MonthlyUSD,
		RenewalDay:    clampInt(in.RenewalDay, 1, 28),
		CLISource:     strings.ToLower(strings.TrimSpace(in.CLISource)),
		Domains:       in.Domains,
		ManageURL:     strings.TrimSpace(in.ManageURL),
		MonthlyCredits: in.MonthlyCredits,
		CreatedAtUnix: time.Now().Unix(),
	}
	if hasPreset {
		sub.PresetID = preset.ID
		if sub.Name == "" {
			sub.Name = preset.Name
		}
		if sub.Provider == "" {
			sub.Provider = preset.Provider
		}
		if sub.Category == "" {
			sub.Category = preset.Category
		}
		if sub.MonthlyUSD <= 0 {
			sub.MonthlyUSD = preset.MonthlyUSD
		}
		if sub.CLISource == "" {
			sub.CLISource = preset.CLISource
		}
		if len(sub.Domains) == 0 {
			sub.Domains = append([]string(nil), preset.Domains...)
		}
		if sub.ManageURL == "" {
			sub.ManageURL = preset.ManageURL
		}
		sub.EstimatedWindowBudgetUSD = preset.EstimatedWindowBudgetUSD
		if sub.MonthlyCredits <= 0 {
			sub.MonthlyCredits = preset.MonthlyCredits
		}
	}
	if sub.Name == "" {
		sub.Name = "Custom AI Plan"
	}
	if sub.Provider == "" {
		sub.Provider = "custom"
	}
	if sub.Category == "" {
		sub.Category = "other"
	}
	if sub.MonthlyUSD <= 0 {
		sub.MonthlyUSD = 20
	}
	if sub.EstimatedWindowBudgetUSD <= 0 {
		sub.EstimatedWindowBudgetUSD = sub.MonthlyUSD
	}
	if len(sub.Domains) == 0 && strings.TrimSpace(in.Domain) != "" {
		sub.Domains = []string{cleanDomain(in.Domain)}
	}

	s.state.Subscriptions = append(s.state.Subscriptions, sub)
	if err := s.saveLocked(); err != nil {
		return Subscription{}, err
	}
	return sub, nil
}

func (s *Store) DeleteSubscription(id string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	next := s.state.Subscriptions[:0]
	removed := false
	for _, sub := range s.state.Subscriptions {
		if sub.ID == id {
			removed = true
			continue
		}
		next = append(next, sub)
	}
	if !removed {
		return false
	}
	s.state.Subscriptions = next
	_ = s.saveLocked()
	return true
}

// PingInput is sent strictly locally by the Manifest V3 browser extension.
type PingInput struct {
	Domain             string   `json:"domain"`
	ActiveSeconds      int64    `json:"active_seconds"`
	DetectedCredits    *float64 `json:"detected_credits,omitempty"`
	DetectedCreditsRaw string   `json:"detected_credits_raw,omitempty"`
	DetectedPlan       string   `json:"detected_plan,omitempty"`
}

func (s *Store) RecordWebPing(in PingInput) (WebTelemetry, error) {
	dom := cleanDomain(in.Domain)
	if dom == "" {
		return WebTelemetry{}, errors.New("domain is required")
	}
	secs := in.ActiveSeconds
	if secs < 0 {
		secs = 0
	}
	if secs > 3600 {
		secs = 3600
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	now := time.Now().Unix()

	cur := s.state.WebActivity[dom]
	cur.Domain = dom
	cur.TotalActiveSec30d += secs
	cur.Sessions30d++
	cur.LastSeenUnix = now
	if in.DetectedCredits != nil {
		v := *in.DetectedCredits
		cur.DetectedCredits = &v
		if cur.DailyCredits == nil {
			cur.DailyCredits = make(map[string]float64)
		}
		todayKey := time.Now().Format("2006-01-02")
		cur.DailyCredits[todayKey] = v
	}
	if strings.TrimSpace(in.DetectedCreditsRaw) != "" {
		cur.DetectedCreditsRaw = strings.TrimSpace(in.DetectedCreditsRaw)
	}
	if strings.TrimSpace(in.DetectedPlan) != "" {
		cur.DetectedPlan = strings.TrimSpace(in.DetectedPlan)
	}
	s.state.WebActivity[dom] = cur
	s.state.ExtensionLastPingAt = now
	if err := s.saveLocked(); err != nil {
		return WebTelemetry{}, err
	}
	return cur, nil
}

// Evaluate computes Subscription vs API verdicts, waste, and pre-renewal alerts.
func (s *Store) Evaluate(scan scanner.Result, now time.Time) Evaluation {
	if now.IsZero() {
		now = time.Now()
	}
	s.mu.Lock()
	subs := append([]Subscription(nil), s.state.Subscriptions...)
	webMap := make(map[string]WebTelemetry, len(s.state.WebActivity))
	for k, v := range s.state.WebActivity {
		webMap[k] = v
	}
	s.mu.Unlock()

	eval := Evaluation{
		Subscriptions: make([]EvaluatedSub, 0, len(subs)),
		Alerts:        []Alert{},
	}

	var totalMonthly, totalExtracted, totalWasted float64

	for _, sub := range subs {
		totalMonthly += sub.MonthlyUSD

		var cliVal float64
		var cliLast int64
		var cliSummary scanner.SourceSummary
		hasCLI := false
		if sub.CLISource != "" {
			if cs, ok := scan.BySource[sub.CLISource]; ok {
				hasCLI = true
				cliSummary = cs
				cliVal = cs.Window30d.CostUSD
				cliLast = cs.LastActivityAt
			}
		}

		var webSec int64
		var webLast int64
		var detectedCredits *float64
		var detectedRaw string
		var creditsBurnedRecent *float64
		for _, d := range sub.Domains {
			if wt, ok := webMap[cleanDomain(d)]; ok {
				webSec += wt.TotalActiveSec30d
				if wt.LastSeenUnix > webLast {
					webLast = wt.LastSeenUnix
				}
				if wt.DetectedCredits != nil {
					v := *wt.DetectedCredits
					detectedCredits = &v
					detectedRaw = wt.DetectedCreditsRaw
					if len(wt.DailyCredits) >= 2 {
						var maxPrev float64
						for _, cv := range wt.DailyCredits {
							if cv > maxPrev {
								maxPrev = cv
							}
						}
						if maxPrev > v {
							diff := round2(maxPrev - v)
							creditsBurnedRecent = &diff
						}
					}
				}
			}
		}

		lastAct := cliLast
		if webLast > lastAct {
			lastAct = webLast
		}
		var idleDays *int
		if lastAct > 0 {
			d := int(now.Sub(time.Unix(lastAct, 0)).Hours() / 24)
			if d < 0 {
				d = 0
			}
			idleDays = &d
		}

		daysLeft := daysUntilRenewal(sub.RenewalDay, now)

		// Value extraction:
		// 1) If we detected live remaining credits on web studio (e.g. Higgsfield/Runway/Kling) and know monthly_credits:
		//    used fraction = (monthly_credits - detectedCredits) / monthly_credits
		// 2) Otherwise: exact CLI API-equivalent + web active-time proxy ($2.50/active hr)
		var extracted float64
		if detectedCredits != nil && sub.MonthlyCredits > 0 && *detectedCredits <= sub.MonthlyCredits {
			usedRatio := (sub.MonthlyCredits - *detectedCredits) / sub.MonthlyCredits
			extracted = round2(sub.MonthlyUSD * usedRatio)
		} else {
			webProxy := (float64(webSec) / 3600.0) * 2.5
			extracted = round2(cliVal + webProxy)
		}

		utilPct := 0
		if sub.MonthlyUSD > 0 {
			utilPct = int(math.Round((extracted / sub.MonthlyUSD) * 100))
			if utilPct > 200 {
				utilPct = 200
			}
		}
		wasted := round2(math.Max(0, sub.MonthlyUSD-extracted))

		totalExtracted += math.Min(sub.MonthlyUSD, extracted)
		totalWasted += wasted

		verdict := "OK"
		rec := "Balanced usage — keep current tier."
		switch {
		case extracted >= sub.MonthlyUSD*1.1:
			verdict = "WINNING"
			rec = fmt.Sprintf("Great ROI: ~$%.2f value extracted from $%.0f/mo plan.", extracted, sub.MonthlyUSD)
		case utilPct < 35 && sub.MonthlyUSD >= 50:
			verdict = "OVERPAYING"
			rec = fmt.Sprintf("Only %d%% used (~$%.2f value). Downgrade to $20 tier or API — save ~$%.0f/mo.", utilPct, extracted, wasted)
		case (idleDays != nil && *idleDays >= 10) || (lastAct == 0 && webSec == 0 && cliVal == 0):
			verdict = "IDLE"
			rec = fmt.Sprintf("No recent usage detected. Pause or cancel before renewal in %dd to save $%.0f.", daysLeft, sub.MonthlyUSD)
		case utilPct < 60:
			verdict = "UNDERUSED"
			rec = fmt.Sprintf("~%d%% of your quota may expire. Queue Auto-Burn tasks or downgrade.", 100-utilPct)
		}

		if daysLeft <= 3 && (verdict == "OVERPAYING" || verdict == "IDLE" || verdict == "UNDERUSED") {
			sev := "medium"
			if verdict == "OVERPAYING" || verdict == "IDLE" {
				sev = "high"
			}
			eval.Alerts = append(eval.Alerts, Alert{
				Severity:            sev,
				SubscriptionID:      sub.ID,
				Name:                sub.Name,
				DaysLeft:            daysLeft,
				MonthlyUSD:          sub.MonthlyUSD,
				PotentialSavingsUSD: wasted,
				Message:             fmt.Sprintf("%s renews in %d day(s) — only %d%% utilized. Cancel/downgrade to save ~$%.0f.", sub.Name, daysLeft, utilPct, wasted),
				ManageURL:           sub.ManageURL,
			})
		}

		var w5hPct, w5hRem *int
		if hasCLI && cliSummary.Window5h.RemainingMin != nil {
			capUSD := sub.EstimatedWindowBudgetUSD
			if cliSummary.ObservedBlockPeakUSD > capUSD {
				capUSD = cliSummary.ObservedBlockPeakUSD
			}
			if capUSD <= 0 {
				capUSD = 15
			}
			pct := int(math.Min(100, math.Round((cliSummary.Window5h.CostUSD/capUSD)*100)))
			w5hPct = &pct
			rem := *cliSummary.Window5h.RemainingMin
			w5hRem = &rem
		}

		eval.Subscriptions = append(eval.Subscriptions, EvaluatedSub{
			Subscription:         sub,
			CLIAPIValue30d:       round2(cliVal),
			WebActiveMin30d:      int(webSec / 60),
			DetectedCredits:      detectedCredits,
			DetectedCreditsRaw:   detectedRaw,
			CreditsBurnedRecent:  creditsBurnedRecent,
			ExtractedUSD:         extracted,
			UtilizationPct:       utilPct,
			WastedUSD:            wasted,
			IdleDays:             idleDays,
			DaysUntilRenewal:     daysLeft,
			Verdict:              verdict,
			Recommendation:       rec,
			Window5hPct:          w5hPct,
			Window5hRemainingMin: w5hRem,
		})
	}

	wastePct := 0
	if totalMonthly > 0 {
		wastePct = int(math.Round((totalWasted / totalMonthly) * 100))
	}
	eval.Summary = Summary{
		TotalMonthlyUSD:   round2(totalMonthly),
		TotalExtractedUSD: round2(totalExtracted),
		TotalWastedUSD:    round2(totalWasted),
		WastePct:          wastePct,
	}
	return eval
}

// AddQueueInput creates a local Auto-Burn job.
type AddQueueInput struct {
	Title                 string `json:"title"`
	TargetSource          string `json:"target_source"`
	CWD                   string `json:"cwd"`
	Command               string `json:"command"`
	TriggerBeforeResetMin int    `json:"trigger_before_reset_min"`
	MinUnusedPct          int    `json:"min_unused_pct"`
	AutoEnabled           *bool  `json:"auto_enabled"`
}

func (s *Store) AddQueueTask(in AddQueueInput) (QueueTask, error) {
	cmdStr := strings.TrimSpace(in.Command)
	if cmdStr == "" {
		return QueueTask{}, errors.New("command is required")
	}
	cwd := strings.TrimSpace(in.CWD)
	if cwd == "" {
		cwd, _ = os.Getwd()
	}
	auto := true
	if in.AutoEnabled != nil {
		auto = *in.AutoEnabled
	}
	title := strings.TrimSpace(in.Title)
	if title == "" {
		title = "Auto-Burn background task"
	}
	target := strings.ToLower(strings.TrimSpace(in.TargetSource))
	if target == "" {
		target = "claude"
	}

	task := QueueTask{
		ID:                    "job_" + randHex(4),
		Title:                 title,
		TargetSource:          target,
		CWD:                   cwd,
		Command:               cmdStr,
		TriggerBeforeResetMin: clampInt(in.TriggerBeforeResetMin, 5, 240),
		MinUnusedPct:          clampInt(in.MinUnusedPct, 5, 95),
		AutoEnabled:           auto,
		Status:                "queued",
		CreatedAtUnix:         time.Now().Unix(),
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	s.state.Queue = append(s.state.Queue, task)
	if err := s.saveLocked(); err != nil {
		return QueueTask{}, err
	}
	return task, nil
}

func (s *Store) DeleteQueueTask(id string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	next := s.state.Queue[:0]
	removed := false
	for _, q := range s.state.Queue {
		if q.ID == id {
			removed = true
			continue
		}
		next = append(next, q)
	}
	if !removed {
		return false
	}
	s.state.Queue = next
	_ = s.saveLocked()
	return true
}

// RunQueueTask executes a queued local Auto-Burn task (or dry-runs it) cross-platform.
func (s *Store) RunQueueTask(id string, dryRun bool, timeout time.Duration) (QueueTask, error) {
	if timeout <= 0 {
		timeout = 2 * time.Minute
	}

	s.mu.Lock()
	idx := -1
	for i := range s.state.Queue {
		if s.state.Queue[i].ID == id {
			idx = i
			break
		}
	}
	if idx < 0 {
		s.mu.Unlock()
		return QueueTask{}, errors.New("task not found")
	}
	task := s.state.Queue[idx]
	if dryRun {
		zero := 0
		task.LastRunUnix = time.Now().Unix()
		task.LastExitCode = &zero
		task.LastOutput = fmt.Sprintf("[DRY RUN] Would execute in %s: %s", task.CWD, task.Command)
		s.state.Queue[idx] = task
		_ = s.saveLocked()
		s.mu.Unlock()
		return task, nil
	}
	task.Status = "running"
	task.LastRunUnix = time.Now().Unix()
	s.state.Queue[idx] = task
	_ = s.saveLocked()
	s.mu.Unlock()

	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()

	var cmd *exec.Cmd
	if runtime.GOOS == "windows" {
		cmd = exec.CommandContext(ctx, "cmd", "/C", task.Command)
	} else {
		cmd = exec.CommandContext(ctx, "sh", "-c", task.Command)
	}
	if info, err := os.Stat(task.CWD); err == nil && info.IsDir() {
		cmd.Dir = task.CWD
	}

	var buf bytes.Buffer
	cmd.Stdout = &buf
	cmd.Stderr = &buf

	err := cmd.Run()
	exitCode := 0
	status := "done"
	if err != nil {
		status = "failed"
		var exitErr *exec.ExitError
		if errors.As(err, &exitErr) {
			exitCode = exitErr.ExitCode()
		} else {
			exitCode = -1
		}
	}
	outStr := strings.TrimSpace(buf.String())
	if len(outStr) > 4000 {
		outStr = outStr[:4000]
	}
	if outStr == "" {
		outStr = "(no output)"
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	for i := range s.state.Queue {
		if s.state.Queue[i].ID == id {
			s.state.Queue[i].Status = status
			s.state.Queue[i].LastExitCode = &exitCode
			s.state.Queue[i].LastOutput = outStr
			_ = s.saveLocked()
			return s.state.Queue[i], nil
		}
	}
	return task, nil
}

// CheckAutoBurnTriggers runs queued tasks automatically when a 5h rolling window is near reset with unused quota.
func (s *Store) CheckAutoBurnTriggers(scan scanner.Result, now time.Time) []string {
	eval := s.Evaluate(scan, now)
	st := s.Snapshot()
	var triggered []string

	for _, task := range st.Queue {
		if !task.AutoEnabled || task.Status != "queued" {
			continue
		}
		for _, sub := range eval.Subscriptions {
			if sub.CLISource != task.TargetSource || sub.Window5hRemainingMin == nil || sub.Window5hPct == nil {
				continue
			}
			unusedPct := 100 - *sub.Window5hPct
			if *sub.Window5hRemainingMin <= task.TriggerBeforeResetMin && unusedPct >= task.MinUnusedPct {
				if _, err := s.RunQueueTask(task.ID, false, 2*time.Minute); err == nil {
					triggered = append(triggered, task.ID)
				}
			}
		}
	}
	return triggered
}

func daysUntilRenewal(renewalDay int, now time.Time) int {
	day := clampInt(renewalDay, 1, 28)
	next := time.Date(now.Year(), now.Month(), day, 23, 59, 59, 0, now.Location())
	if next.Before(now) {
		next = time.Date(now.Year(), now.Month()+1, day, 23, 59, 59, 0, now.Location())
	}
	days := int(math.Ceil(next.Sub(now).Hours() / 24.0))
	if days < 0 {
		return 0
	}
	return days
}

func cleanDomain(d string) string {
	d = strings.ToLower(strings.TrimSpace(d))
	d = strings.TrimPrefix(d, "https://")
	d = strings.TrimPrefix(d, "http://")
	if idx := strings.IndexByte(d, '/'); idx >= 0 {
		d = d[:idx]
	}
	d = strings.TrimPrefix(d, "www.")
	return d
}

func clampInt(v, min, max int) int {
	if v < min {
		return min
	}
	if v > max {
		return max
	}
	return v
}

func randHex(n int) string {
	b := make([]byte, n)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

func round2(v float64) float64 { return math.Round(v*100) / 100 }
