package scanner

import (
	"bufio"
	"encoding/json"
	"io/fs"
	"math"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/ArturInspector/unburn/internal/pricing"
)

const (
	fiveHours  = 5 * time.Hour
	sevenDays  = 7 * 24 * time.Hour
	thirtyDays = 30 * 24 * time.Hour
)

// WindowStats summarizes token and USD metrics over a rolling window.
type WindowStats struct {
	CostUSD          float64 `json:"cost_usd"`
	InputTokens      int64   `json:"input_tokens"`
	OutputTokens     int64   `json:"output_tokens"`
	CacheReadTokens  int64   `json:"cache_read_tokens"`
	CacheWriteTokens int64   `json:"cache_write_tokens"`
	Requests         int     `json:"requests"`
	ResetAtUnix      int64   `json:"reset_at_unix,omitempty"`
	RemainingMin     *int    `json:"remaining_min,omitempty"`
	RemainingHours   *int    `json:"remaining_hours,omitempty"`
}

// SourceSummary summarizes local CLI usage for a single tool (claude or codex).
type SourceSummary struct {
	Source         string      `json:"source"`
	ScannedFiles   int         `json:"scanned_files"`
	LastActivityAt int64       `json:"last_activity_at,omitempty"`
	Window5h       WindowStats `json:"window_5h"`
	Window7d       WindowStats `json:"window_7d"`
	Window30d      WindowStats `json:"window_30d"`
}

// Result is the full output of a local CLI log scan.
type Result struct {
	ScannedAtUnix      int64                    `json:"scanned_at_unix"`
	BySource           map[string]SourceSummary `json:"by_source"`
	TotalAPIEquiv30d   float64                  `json:"total_api_equiv_30d_usd"`
}

// Options configures directories and clock for scanning (test-friendly).
type Options struct {
	HomeDir    string
	Now        time.Time
	ExtraDirs  map[string][]string
}

type usageRecord struct {
	source     string
	model      string
	ts         time.Time
	input      int64
	output     int64
	cacheRead  int64
	cacheWrite int64
	costUSD    float64
}

// ScanLocalLogs parses Claude Code and Codex CLI local JSONL logs without storing any prompt content.
func ScanLocalLogs(opts Options) Result {
	now := opts.Now
	if now.IsZero() {
		now = time.Now()
	}
	home := opts.HomeDir
	if home == "" {
		home, _ = os.UserHomeDir()
	}

	sourceDirs := map[string][]string{
		"claude": {
			filepath.Join(home, ".claude", "projects"),
			filepath.Join(home, ".config", "claude", "projects"),
		},
		"codex": {
			filepath.Join(home, ".codex", "sessions"),
		},
	}
	for k, v := range opts.ExtraDirs {
		sourceDirs[k] = v
	}

	cutoff30d := now.Add(-thirtyDays)
	res := Result{
		ScannedAtUnix: now.Unix(),
		BySource:      make(map[string]SourceSummary),
	}

	for _, source := range []string{"claude", "codex"} {
		var recs []usageRecord
		scannedFiles := 0

		for _, root := range sourceDirs[source] {
			files := collectJSONL(root)
			scannedFiles += len(files)
			for _, f := range files {
				recs = append(recs, parseJSONLFile(f, source, cutoff30d)...)
			}
		}

		sort.Slice(recs, func(i, j int) bool { return recs[i].ts.Before(recs[j].ts) })

		var w5h, w7d, w30d WindowStats
		var earliest5h, earliest7d, latest time.Time

		cut5h := now.Add(-fiveHours)
		cut7d := now.Add(-sevenDays)

		for _, r := range recs {
			if r.ts.After(latest) {
				latest = r.ts
			}
			addRec(&w30d, r)
			if !r.ts.Before(cut7d) {
				addRec(&w7d, r)
				if earliest7d.IsZero() {
					earliest7d = r.ts
				}
			}
			if !r.ts.Before(cut5h) {
				addRec(&w5h, r)
				if earliest5h.IsZero() {
					earliest5h = r.ts
				}
			}
		}

		w5h.CostUSD = round4(w5h.CostUSD)
		w7d.CostUSD = round4(w7d.CostUSD)
		w30d.CostUSD = round4(w30d.CostUSD)

		if !earliest5h.IsZero() {
			reset := earliest5h.Add(fiveHours)
			w5h.ResetAtUnix = reset.Unix()
			mins := int(math.Max(0, math.Round(reset.Sub(now).Minutes())))
			w5h.RemainingMin = &mins
		}
		if !earliest7d.IsZero() {
			reset := earliest7d.Add(sevenDays)
			w7d.ResetAtUnix = reset.Unix()
			hrs := int(math.Max(0, math.Round(reset.Sub(now).Hours())))
			w7d.RemainingHours = &hrs
		}

		summary := SourceSummary{
			Source:       source,
			ScannedFiles: scannedFiles,
			Window5h:     w5h,
			Window7d:     w7d,
			Window30d:    w30d,
		}
		if !latest.IsZero() {
			summary.LastActivityAt = latest.Unix()
		}
		res.BySource[source] = summary
		res.TotalAPIEquiv30d += w30d.CostUSD
	}

	res.TotalAPIEquiv30d = round2(res.TotalAPIEquiv30d)
	return res
}

func addRec(w *WindowStats, r usageRecord) {
	w.CostUSD += r.costUSD
	w.InputTokens += r.input
	w.OutputTokens += r.output
	w.CacheReadTokens += r.cacheRead
	w.CacheWriteTokens += r.cacheWrite
	w.Requests++
}

func collectJSONL(root string) []string {
	var files []string
	info, err := os.Stat(root)
	if err != nil || !info.IsDir() {
		return files
	}
	_ = filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if !d.IsDir() && strings.HasSuffix(d.Name(), ".jsonl") {
			files = append(files, p)
		}
		return nil
	})
	return files
}

func parseJSONLFile(path, source string, cutoff time.Time) []usageRecord {
	info, err := os.Stat(path)
	if err != nil || info.ModTime().Before(cutoff) {
		return nil
	}
	f, err := os.Open(path)
	if err != nil {
		return nil
	}
	defer f.Close()

	var out []usageRecord
	sc := bufio.NewScanner(f)
	// Support large JSONL lines (up to 4MB)
	sc.Buffer(make([]byte, 64*1024), 4*1024*1024)

	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if len(line) < 2 || line[0] != '{' {
			continue
		}
		var raw map[string]any
		if err := json.Unmarshal([]byte(line), &raw); err != nil {
			continue
		}
		rec, ok := extractUsage(raw, source, info.ModTime())
		if ok && !rec.ts.Before(cutoff) {
			out = append(out, rec)
		}
	}
	return out
}

func extractUsage(obj map[string]any, source string, fallback time.Time) (usageRecord, bool) {
	usage := findUsageMap(obj)
	if usage == nil {
		return usageRecord{}, false
	}

	inTok := firstInt64(usage, "input_tokens", "prompt_tokens")
	outTok := firstInt64(usage, "output_tokens", "completion_tokens")
	cacheRead := firstInt64(usage, "cache_read_input_tokens", "cached_input_tokens")
	cacheWrite := firstInt64(usage, "cache_creation_input_tokens")

	if inTok+outTok+cacheRead+cacheWrite <= 0 {
		return usageRecord{}, false
	}

	model := extractModel(obj, source)
	ts := extractTimestamp(obj, fallback)
	cost := pricing.EstimateCostUSD(model, inTok, outTok, cacheRead, cacheWrite)

	return usageRecord{
		source:     source,
		model:      model,
		ts:         ts,
		input:      inTok,
		output:     outTok,
		cacheRead:  cacheRead,
		cacheWrite: cacheWrite,
		costUSD:    cost,
	}, true
}

func findUsageMap(obj map[string]any) map[string]any {
	if msg, ok := obj["message"].(map[string]any); ok {
		if u, ok := msg["usage"].(map[string]any); ok {
			return u
		}
	}
	if u, ok := obj["usage"].(map[string]any); ok {
		return u
	}
	if payload, ok := obj["payload"].(map[string]any); ok {
		if info, ok := payload["info"].(map[string]any); ok {
			if u, ok := info["last_token_usage"].(map[string]any); ok {
				return u
			}
		}
	}
	return nil
}

func extractModel(obj map[string]any, source string) string {
	if msg, ok := obj["message"].(map[string]any); ok {
		if m, ok := msg["model"].(string); ok && m != "" {
			return m
		}
	}
	if m, ok := obj["model"].(string); ok && m != "" {
		return m
	}
	if payload, ok := obj["payload"].(map[string]any); ok {
		if m, ok := payload["model"].(string); ok && m != "" {
			return m
		}
	}
	if source == "claude" {
		return "claude-sonnet-4"
	}
	return "codex"
}

func extractTimestamp(obj map[string]any, fallback time.Time) time.Time {
	for _, key := range []string{"timestamp", "created_at", "ts"} {
		if v, ok := obj[key]; ok {
			if t, ok := parseAnyTime(v); ok {
				return t
			}
		}
	}
	if msg, ok := obj["message"].(map[string]any); ok {
		if v, ok := msg["timestamp"]; ok {
			if t, ok := parseAnyTime(v); ok {
				return t
			}
		}
	}
	return fallback
}

func parseAnyTime(v any) (time.Time, bool) {
	switch x := v.(type) {
	case string:
		for _, layout := range []string{time.RFC3339Nano, time.RFC3339} {
			if t, err := time.Parse(layout, x); err == nil {
				return t, true
			}
		}
	case float64:
		if x > 1e12 {
			return time.UnixMilli(int64(x)), true
		}
		if x > 1e9 {
			return time.Unix(int64(x), 0), true
		}
	}
	return time.Time{}, false
}

func firstInt64(m map[string]any, keys ...string) int64 {
	for _, k := range keys {
		if v, ok := m[k]; ok {
			if f, ok := v.(float64); ok && f > 0 {
				return int64(f)
			}
		}
	}
	return 0
}

func round2(v float64) float64 { return math.Round(v*100) / 100 }
func round4(v float64) float64 { return math.Round(v*10000) / 10000 }
