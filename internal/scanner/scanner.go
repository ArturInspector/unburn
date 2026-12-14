package scanner

import (
	"bufio"
	"bytes"
	"encoding/json"
	"io"
	"io/fs"
	"math"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/ArturInspector/unburn/internal/pricing"
)

type cachedFileParse struct {
	modUnix int64
	size    int64
	records []usageRecord
	dedup   int
	rlHits  int
	liveQ   *LiveQuota
}

var (
	fileCacheMu sync.Mutex
	fileCache   = make(map[string]cachedFileParse)
)

const (
	fiveHours  = 5 * time.Hour
	sevenDays  = 7 * 24 * time.Hour
	thirtyDays = 30 * 24 * time.Hour
)

// WindowStats summarizes token and USD metrics over a discrete block or rolling window.
type WindowStats struct {
	CostUSD          float64 `json:"cost_usd"`
	CacheSavingsUSD  float64 `json:"cache_savings_usd"`
	InputTokens      int64   `json:"input_tokens"`
	OutputTokens     int64   `json:"output_tokens"`
	CacheReadTokens  int64   `json:"cache_read_tokens"`
	CacheWriteTokens int64   `json:"cache_write_tokens"`
	Requests         int     `json:"requests"`
	BlockStartUnix   int64   `json:"block_start_unix,omitempty"`
	ResetAtUnix      int64   `json:"reset_at_unix,omitempty"`
	RemainingMin     *int    `json:"remaining_min,omitempty"`
	RemainingHours   *int    `json:"remaining_hours,omitempty"`
}

// DailyPoint stores aggregated daily API-equivalent spend across sources.
type DailyPoint struct {
	Date            string  `json:"date"` // YYYY-MM-DD
	CostUSD         float64 `json:"cost_usd"`
	CacheSavingsUSD float64 `json:"cache_savings_usd"`
	Requests        int     `json:"requests"`
}

type LiveQuota struct {
	UsedPercent            float64  `json:"used_percent"`
	WindowMinutes          int      `json:"window_minutes,omitempty"`
	ResetsAtUnix           int64    `json:"resets_at_unix,omitempty"`
	SecondaryUsedPercent   *float64 `json:"secondary_used_percent,omitempty"`
	SecondaryWindowMinutes int      `json:"secondary_window_minutes,omitempty"`
	SecondaryResetsAtUnix  int64    `json:"secondary_resets_at_unix,omitempty"`
	CreditsBalance         string   `json:"credits_balance,omitempty"`
	PlanType               string   `json:"plan_type,omitempty"`
	ObservedAt             int64    `json:"observed_at_unix,omitempty"`
}

type SourceSummary struct {
	Source               string      `json:"source"`
	ScannedFiles         int         `json:"scanned_files"`
	DeduplicatedSkipped  int         `json:"deduplicated_skipped"`
	RateLimitHits30d     int         `json:"rate_limit_hits_30d"`
	ObservedBlockPeakUSD float64     `json:"observed_block_peak_usd"`
	LastActivityAt       int64       `json:"last_activity_at,omitempty"`
	LiveQuota            *LiveQuota  `json:"live_quota,omitempty"`
	Window5h             WindowStats `json:"window_5h"`
	Window7d             WindowStats `json:"window_7d"`
	Window30d            WindowStats `json:"window_30d"`
}

// Result is the full output of a local CLI log scan.
type Result struct {
	ScannedAtUnix          int64                    `json:"scanned_at_unix"`
	BySource               map[string]SourceSummary `json:"by_source"`
	Daily14d               []DailyPoint             `json:"daily_14d"`
	TotalAPIEquiv30d       float64                  `json:"total_api_equiv_30d_usd"`
	TotalCacheSavings30d   float64                  `json:"total_cache_savings_30d_usd"`
	TotalDeduplicatedLines int                      `json:"total_deduplicated_lines"`
}

// Options configures directories and clock for scanning (test-friendly).
type Options struct {
	HomeDir   string
	Now       time.Time
	ExtraDirs map[string][]string
}

type usageRecord struct {
	source          string
	model           string
	dedupKey        string
	ts              time.Time
	input           int64
	output          int64
	cacheRead       int64
	cacheWrite      int64
	costUSD         float64
	cacheSavingsUSD float64
}

type parseStats struct {
	records       []usageRecord
	dedupSkipped  int
	rateLimitHits int
	liveQuota     *LiveQuota
}

// ScanLocalLogs parses Claude Code, Codex CLI, and Gemini CLI local logs
// with strict deduplication, turn_context model resolution, and discrete 5-hour blocks.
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
		"gemini": {
			filepath.Join(home, ".gemini", "tmp"),
		},
		"antigravity": {
			filepath.Join(home, ".gemini", "antigravity", "brain"),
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

	dailyMap := make(map[string]*DailyPoint)
	for i := 13; i >= 0; i-- {
		day := now.AddDate(0, 0, -i).Format("2006-01-02")
		dailyMap[day] = &DailyPoint{Date: day}
	}

	for _, source := range []string{"claude", "codex", "gemini", "antigravity"} {
		var ps parseStats
		scannedFiles := 0
		seenClaude := make(map[string]int)

		for _, root := range sourceDirs[source] {
			switch source {
			case "claude":
				files := collectFiles(root, ".jsonl")
				scannedFiles += len(files)
				for _, f := range files {
					parseClaudeFile(f, cutoff30d, &ps, seenClaude)
				}
			case "codex":
				files := collectFiles(root, ".jsonl")
				scannedFiles += len(files)
				for _, f := range files {
					parseCodexFile(f, cutoff30d, &ps)
				}
			case "gemini":
				jsonlFiles := collectFiles(root, ".jsonl")
				jsonFiles := collectFiles(root, ".json")
				scannedFiles += len(jsonlFiles) + len(jsonFiles)
				for _, f := range jsonlFiles {
					parseGeminiJSONLFile(f, cutoff30d, &ps)
				}
				for _, f := range jsonFiles {
					if strings.Contains(filepath.Base(f), "session-") {
						parseGeminiLegacyJSONFile(f, cutoff30d, &ps)
					}
				}
			case "antigravity":
				scannedFiles += scanAntigravityDir(root, cutoff30d, &ps)
			}
		}

		recs := ps.records
		sort.Slice(recs, func(i, j int) bool { return recs[i].ts.Before(recs[j].ts) })

		// Build discrete 5-hour billing blocks (matching Anthropic/Codex real window resets)
		var activeBlock WindowStats
		var activeBlockStart time.Time
		var peakBlockUSD float64

		var curStart time.Time
		var curBlock WindowStats
		flushBlock := func() {
			if curStart.IsZero() {
				return
			}
			if curBlock.CostUSD > peakBlockUSD {
				peakBlockUSD = curBlock.CostUSD
			}
			blockEnd := curStart.Add(fiveHours)
			if !now.Before(curStart) && now.Before(blockEnd) {
				activeBlock = curBlock
				activeBlockStart = curStart
			}
		}

		var w7d, w30d WindowStats
		var earliest7d, latest time.Time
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

			// Daily 14d bucket
			dayKey := r.ts.In(now.Location()).Format("2006-01-02")
			if dp, ok := dailyMap[dayKey]; ok {
				dp.CostUSD += r.costUSD
				dp.CacheSavingsUSD += r.cacheSavingsUSD
				dp.Requests++
			}

			// Discrete 5h block grouping
			if curStart.IsZero() || !r.ts.Before(curStart.Add(fiveHours)) {
				flushBlock()
				curStart = r.ts
				curBlock = WindowStats{}
			}
			addRec(&curBlock, r)
		}
		flushBlock()

		if !activeBlockStart.IsZero() {
			reset := activeBlockStart.Add(fiveHours)
			activeBlock.BlockStartUnix = activeBlockStart.Unix()
			activeBlock.ResetAtUnix = reset.Unix()
			mins := int(math.Max(0, math.Round(reset.Sub(now).Minutes())))
			activeBlock.RemainingMin = &mins
		}

		activeBlock.CostUSD = round4(activeBlock.CostUSD)
		activeBlock.CacheSavingsUSD = round4(activeBlock.CacheSavingsUSD)
		w7d.CostUSD = round4(w7d.CostUSD)
		w7d.CacheSavingsUSD = round4(w7d.CacheSavingsUSD)
		w30d.CostUSD = round4(w30d.CostUSD)
		w30d.CacheSavingsUSD = round4(w30d.CacheSavingsUSD)

		if !earliest7d.IsZero() {
			reset := earliest7d.Add(sevenDays)
			w7d.ResetAtUnix = reset.Unix()
			hrs := int(math.Max(0, math.Round(reset.Sub(now).Hours())))
			w7d.RemainingHours = &hrs
		}

		var liveQ *LiveQuota
		if ps.liveQuota != nil {
			q := *ps.liveQuota
			if q.ResetsAtUnix > 0 && now.Unix() > q.ResetsAtUnix {
				q.UsedPercent = 0
			}
			liveQ = &q
		}
		summary := SourceSummary{
			Source:               source,
			ScannedFiles:         scannedFiles,
			DeduplicatedSkipped:  ps.dedupSkipped,
			RateLimitHits30d:     ps.rateLimitHits,
			ObservedBlockPeakUSD: round2(peakBlockUSD),
			LiveQuota:            liveQ,
			Window5h:             activeBlock,
			Window7d:             w7d,
			Window30d:            w30d,
		}
		if !latest.IsZero() {
			summary.LastActivityAt = latest.Unix()
		}
		res.BySource[source] = summary
		res.TotalAPIEquiv30d += w30d.CostUSD
		res.TotalCacheSavings30d += w30d.CacheSavingsUSD
		res.TotalDeduplicatedLines += ps.dedupSkipped
	}

	res.TotalAPIEquiv30d = round2(res.TotalAPIEquiv30d)
	res.TotalCacheSavings30d = round2(res.TotalCacheSavings30d)

	res.Daily14d = make([]DailyPoint, 0, 14)
	for i := 13; i >= 0; i-- {
		day := now.AddDate(0, 0, -i).Format("2006-01-02")
		dp := dailyMap[day]
		dp.CostUSD = round2(dp.CostUSD)
		dp.CacheSavingsUSD = round2(dp.CacheSavingsUSD)
		res.Daily14d = append(res.Daily14d, *dp)
	}
	return res
}

func parseClaudeFile(path string, cutoff time.Time, ps *parseStats, seen map[string]int) {
	info, err := os.Stat(path)
	if err != nil || info.ModTime().Before(cutoff) {
		return
	}

	fileCacheMu.Lock()
	cached, ok := fileCache[path]
	fileCacheMu.Unlock()
	if ok && cached.size == info.Size() && cached.modUnix == info.ModTime().UnixNano() {
		ps.dedupSkipped += cached.dedup
		ps.rateLimitHits += cached.rlHits
		for _, rec := range cached.records {
			if rec.ts.Before(cutoff) {
				continue
			}
			if rec.dedupKey != "" {
				if prevIdx, exists := seen[rec.dedupKey]; exists {
					ps.dedupSkipped++
					if rec.output > ps.records[prevIdx].output || rec.costUSD > ps.records[prevIdx].costUSD {
						ps.records[prevIdx] = rec
					}
					continue
				}
				seen[rec.dedupKey] = len(ps.records)
			}
			ps.records = append(ps.records, rec)
		}
		return
	}

	f, err := os.Open(path)
	if err != nil {
		return
	}
	defer f.Close()

	var localRecs []usageRecord
	localSeen := make(map[string]int)
	localDedup := 0
	localRL := 0

	sc := newLineScanner(f)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if len(line) < 2 || line[0] != '{' {
			continue
		}
		if strings.Contains(line, "rate_limit") || strings.Contains(line, "usage limit reached") {
			localRL++
		}
		if !strings.Contains(line, "\"usage\"") {
			continue
		}
		var obj map[string]any
		if json.Unmarshal([]byte(line), &obj) != nil {
			continue
		}
		msg, _ := obj["message"].(map[string]any)
		var usage map[string]any
		if msg != nil {
			usage, _ = msg["usage"].(map[string]any)
		}
		if usage == nil {
			usage, _ = obj["usage"].(map[string]any)
		}
		if usage == nil {
			continue
		}

		inTok := firstInt64(usage, "input_tokens", "prompt_tokens")
		outTok := firstInt64(usage, "output_tokens", "completion_tokens")
		cacheRead := firstInt64(usage, "cache_read_input_tokens")
		cacheWrite := firstInt64(usage, "cache_creation_input_tokens")
		if inTok+outTok+cacheRead+cacheWrite <= 0 {
			continue
		}

		ts := extractTimestamp(obj, info.ModTime())
		model := "claude-sonnet-4"
		if msg != nil {
			if m, ok := msg["model"].(string); ok && m != "" {
				model = m
			}
		} else if m, ok := obj["model"].(string); ok && m != "" {
			model = m
		}
		if strings.HasPrefix(model, "<") {
			continue
		}

		rec := usageRecord{
			source:          "claude",
			model:           model,
			ts:              ts,
			input:           inTok,
			output:          outTok,
			cacheRead:       cacheRead,
			cacheWrite:      cacheWrite,
			costUSD:         pricing.EstimateCostUSD(model, inTok, outTok, cacheRead, cacheWrite),
			cacheSavingsUSD: pricing.EstimateCacheSavingsUSD(model, cacheRead),
		}

		msgID := ""
		if msg != nil {
			msgID, _ = msg["id"].(string)
		}
		reqID, _ := obj["requestId"].(string)
		if reqID == "" {
			reqID, _ = obj["request_id"].(string)
		}

		if msgID != "" || reqID != "" {
			key := msgID + ":" + reqID
			rec.dedupKey = key
			if prevIdx, exists := localSeen[key]; exists {
				localDedup++
				if rec.output > localRecs[prevIdx].output || rec.costUSD > localRecs[prevIdx].costUSD {
					localRecs[prevIdx] = rec
				}
				continue
			}
			localSeen[key] = len(localRecs)
		}
		localRecs = append(localRecs, rec)
	}

	fileCacheMu.Lock()
	fileCache[path] = cachedFileParse{
		modUnix: info.ModTime().UnixNano(),
		size:    info.Size(),
		records: localRecs,
		dedup:   localDedup,
		rlHits:  localRL,
	}
	fileCacheMu.Unlock()

	ps.dedupSkipped += localDedup
	ps.rateLimitHits += localRL
	for _, rec := range localRecs {
		if rec.ts.Before(cutoff) {
			continue
		}
		if rec.dedupKey != "" {
			if prevIdx, exists := seen[rec.dedupKey]; exists {
				ps.dedupSkipped++
				if rec.output > ps.records[prevIdx].output || rec.costUSD > ps.records[prevIdx].costUSD {
					ps.records[prevIdx] = rec
				}
				continue
			}
			seen[rec.dedupKey] = len(ps.records)
		}
		ps.records = append(ps.records, rec)
	}
}

func parseCodexFile(path string, cutoff time.Time, ps *parseStats) {
	info, err := os.Stat(path)
	if err != nil || info.ModTime().Before(cutoff) {
		return
	}

	fileCacheMu.Lock()
	cached, ok := fileCache[path]
	fileCacheMu.Unlock()
	if ok && cached.size == info.Size() && cached.modUnix == info.ModTime().UnixNano() {
		if cached.liveQ != nil && (ps.liveQuota == nil || cached.liveQ.ObservedAt >= ps.liveQuota.ObservedAt) {
			q := *cached.liveQ
			ps.liveQuota = &q
		}
		for _, rec := range cached.records {
			if !rec.ts.Before(cutoff) {
				ps.records = append(ps.records, rec)
			}
		}
		return
	}

	f, err := os.Open(path)
	if err != nil {
		return
	}
	defer f.Close()

	currentModel := "codex"
	var prevCumIn, prevCumOut, prevCumCached int64
	var localRecs []usageRecord
	var localLQ *LiveQuota

	sc := newLineScanner(f)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if len(line) < 2 || line[0] != '{' {
			continue
		}
		if !strings.Contains(line, "token_count") && !strings.Contains(line, "turn_context") && !strings.Contains(line, "session_meta") && !strings.Contains(line, "\"usage\"") {
			continue
		}
		var obj map[string]any
		if json.Unmarshal([]byte(line), &obj) != nil {
			continue
		}

		evType, _ := obj["type"].(string)
		payload, _ := obj["payload"].(map[string]any)

		if evType == "turn_context" || evType == "session_meta" {
			if payload != nil {
				if m, ok := payload["model"].(string); ok && m != "" {
					currentModel = m
				}
			}
			if m, ok := obj["model"].(string); ok && m != "" {
				currentModel = m
			}
			continue
		}

		var inTok, outTok, cacheRead int64
		var found bool

		if evType == "event_msg" && payload != nil {
			if pt, _ := payload["type"].(string); pt == "token_count" {
				if rl, ok := payload["rate_limits"].(map[string]any); ok {
					tsRL := extractTimestamp(obj, info.ModTime()).Unix()
					if prim, ok := rl["primary"].(map[string]any); ok && prim != nil {
						usedPct := asFloat64(prim["used_percent"])
						winMin := int(asInt64(prim["window_minutes"]))
						resetsAt := asInt64(prim["resets_at"])
						planType, _ := rl["plan_type"].(string)
						if localLQ == nil || tsRL >= localLQ.ObservedAt {
							lq := &LiveQuota{
								UsedPercent:   usedPct,
								WindowMinutes: winMin,
								ResetsAtUnix:  resetsAt,
								PlanType:      strings.ToLower(strings.TrimSpace(planType)),
								ObservedAt:    tsRL,
							}
							if sec, ok := rl["secondary"].(map[string]any); ok && sec != nil {
								sp := asFloat64(sec["used_percent"])
								lq.SecondaryUsedPercent = &sp
								lq.SecondaryWindowMinutes = int(asInt64(sec["window_minutes"]))
								lq.SecondaryResetsAtUnix = asInt64(sec["resets_at"])
							}
							if cr, ok := rl["credits"].(map[string]any); ok && cr != nil {
								if bal, ok := cr["balance"].(string); ok && strings.TrimSpace(bal) != "" && bal != "0" {
									lq.CreditsBalance = strings.TrimSpace(bal)
								}
							}
							localLQ = lq
						}
					}
				}
				infoMap, _ := payload["info"].(map[string]any)
				if infoMap != nil {
					if tot, ok := infoMap["total_token_usage"].(map[string]any); ok {
						cumIn := firstInt64(tot, "input_tokens")
						cumOut := firstInt64(tot, "output_tokens")
						cumCached := firstInt64(tot, "cached_input_tokens", "cache_read_input_tokens")
						dIn := cumIn - prevCumIn
						dOut := cumOut - prevCumOut
						dCached := cumCached - prevCumCached
						if dIn > 0 || dOut > 0 || dCached > 0 {
							if dCached > 0 && dIn >= dCached {
								dIn -= dCached
							}
							inTok, outTok, cacheRead = max0(dIn), max0(dOut), max0(dCached)
							found = true
						}
						prevCumIn, prevCumOut, prevCumCached = cumIn, cumOut, cumCached
					} else if last, ok := infoMap["last_token_usage"].(map[string]any); ok {
						inTok = firstInt64(last, "input_tokens")
						outTok = firstInt64(last, "output_tokens")
						cacheRead = firstInt64(last, "cached_input_tokens", "cache_read_input_tokens")
						if cacheRead > 0 && inTok >= cacheRead {
							inTok -= cacheRead
						}
						found = inTok+outTok+cacheRead > 0
					}
				}
			}
		} else if u, ok := obj["usage"].(map[string]any); ok {
			inTok = firstInt64(u, "input_tokens", "prompt_tokens")
			outTok = firstInt64(u, "output_tokens", "completion_tokens")
			cacheRead = firstInt64(u, "cached_input_tokens", "cache_read_input_tokens")
			if m, ok := obj["model"].(string); ok && m != "" {
				currentModel = m
			}
			found = inTok+outTok+cacheRead > 0
		}

		if !found {
			continue
		}
		ts := extractTimestamp(obj, info.ModTime())
		localRecs = append(localRecs, usageRecord{
			source:          "codex",
			model:           currentModel,
			ts:              ts,
			input:           inTok,
			output:          outTok,
			cacheRead:       cacheRead,
			costUSD:         pricing.EstimateCostUSD(currentModel, inTok, outTok, cacheRead, 0),
			cacheSavingsUSD: pricing.EstimateCacheSavingsUSD(currentModel, cacheRead),
		})
	}

	fileCacheMu.Lock()
	fileCache[path] = cachedFileParse{
		modUnix: info.ModTime().UnixNano(),
		size:    info.Size(),
		records: localRecs,
		liveQ:   localLQ,
	}
	fileCacheMu.Unlock()

	if localLQ != nil && (ps.liveQuota == nil || localLQ.ObservedAt >= ps.liveQuota.ObservedAt) {
		q := *localLQ
		ps.liveQuota = &q
	}
	for _, rec := range localRecs {
		if !rec.ts.Before(cutoff) {
			ps.records = append(ps.records, rec)
		}
	}
}

// --- Gemini CLI Parser (supports both new JSONL streams & legacy monolithic JSON files) ---

func parseGeminiJSONLFile(path string, cutoff time.Time, ps *parseStats) {
	info, err := os.Stat(path)
	if err != nil || info.ModTime().Before(cutoff) {
		return
	}
	f, err := os.Open(path)
	if err != nil {
		return
	}
	defer f.Close()

	byMsgID := make(map[string]int)
	sc := newLineScanner(f)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if len(line) < 2 || line[0] != '{' {
			continue
		}
		var obj map[string]any
		if json.Unmarshal([]byte(line), &obj) != nil {
			continue
		}
		toks, _ := obj["tokens"].(map[string]any)
		if toks == nil {
			continue
		}
		inTok := firstInt64(toks, "input", "input_tokens")
		outTok := firstInt64(toks, "output", "output_tokens") + firstInt64(toks, "thoughts")
		cached := firstInt64(toks, "cached", "cache_read_input_tokens")
		if inTok+outTok+cached <= 0 {
			continue
		}
		ts := extractTimestamp(obj, info.ModTime())
		if ts.Before(cutoff) {
			continue
		}
		model, _ := obj["model"].(string)
		if model == "" {
			model = "gemini-2.5-pro"
		}
		rec := usageRecord{
			source:          "gemini",
			model:           model,
			ts:              ts,
			input:           inTok,
			output:          outTok,
			cacheRead:       cached,
			costUSD:         pricing.EstimateCostUSD(model, inTok, outTok, cached, 0),
			cacheSavingsUSD: pricing.EstimateCacheSavingsUSD(model, cached),
		}
		if id, _ := obj["id"].(string); id != "" {
			if idx, ok := byMsgID[id]; ok {
				ps.dedupSkipped++
				ps.records[idx] = rec
				continue
			}
			byMsgID[id] = len(ps.records)
		}
		ps.records = append(ps.records, rec)
	}
}

func parseGeminiLegacyJSONFile(path string, cutoff time.Time, ps *parseStats) {
	info, err := os.Stat(path)
	if err != nil || info.ModTime().Before(cutoff) || info.Size() > 25*1024*1024 {
		return
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return
	}
	var doc struct {
		Messages []map[string]any `json:"messages"`
	}
	if json.Unmarshal(raw, &doc) != nil {
		return
	}
	for _, m := range doc.Messages {
		toks, _ := m["tokens"].(map[string]any)
		if toks == nil {
			continue
		}
		inTok := firstInt64(toks, "input", "input_tokens")
		outTok := firstInt64(toks, "output", "output_tokens") + firstInt64(toks, "thoughts")
		cached := firstInt64(toks, "cached")
		if inTok+outTok+cached <= 0 {
			continue
		}
		ts := extractTimestamp(m, info.ModTime())
		if ts.Before(cutoff) {
			continue
		}
		model, _ := m["model"].(string)
		if model == "" {
			model = "gemini-2.5-pro"
		}
		ps.records = append(ps.records, usageRecord{
			source:          "gemini",
			model:           model,
			ts:              ts,
			input:           inTok,
			output:          outTok,
			cacheRead:       cached,
			costUSD:         pricing.EstimateCostUSD(model, inTok, outTok, cached, 0),
			cacheSavingsUSD: pricing.EstimateCacheSavingsUSD(model, cached),
		})
	}
}

// --- Shared helpers ---

type lineReader struct {
	r    *bufio.Reader
	text string
	buf  bytes.Buffer
}

func (lr *lineReader) Scan() bool {
	const maxLineBytes = 2 * 1024 * 1024
	for {
		lr.buf.Reset()
		oversized := false
		for {
			chunk, err := lr.r.ReadSlice('\n')
			if err == bufio.ErrBufferFull {
				if !oversized {
					if lr.buf.Len()+len(chunk) <= maxLineBytes {
						lr.buf.Write(chunk)
					} else {
						oversized = true
						lr.buf.Reset()
					}
				}
				continue
			}
			if !oversized && len(chunk) > 0 {
				if lr.buf.Len()+len(chunk) <= maxLineBytes {
					lr.buf.Write(chunk)
				} else {
					oversized = true
					lr.buf.Reset()
				}
			}
			if err == nil {
				if oversized {
					break
				}
				lr.text = lr.buf.String()
				return true
			}
			if err == io.EOF {
				if !oversized && lr.buf.Len() > 0 {
					lr.text = lr.buf.String()
					return true
				}
				return false
			}
			return false
		}
	}
}

func (lr *lineReader) Text() string { return lr.text }

func newLineScanner(f *os.File) *lineReader {
	return &lineReader{r: bufio.NewReaderSize(f, 256*1024)}
}

func addRec(w *WindowStats, r usageRecord) {
	w.CostUSD += r.costUSD
	w.CacheSavingsUSD += r.cacheSavingsUSD
	w.InputTokens += r.input
	w.OutputTokens += r.output
	w.CacheReadTokens += r.cacheRead
	w.CacheWriteTokens += r.cacheWrite
	w.Requests++
}

func collectFiles(root, suffix string) []string {
	var files []string
	info, err := os.Stat(root)
	if err != nil || !info.IsDir() {
		return files
	}
	_ = filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if !d.IsDir() && strings.HasSuffix(d.Name(), suffix) {
			files = append(files, p)
		}
		return nil
	})
	return files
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

func scanAntigravityDir(root string, cutoff time.Time, ps *parseStats) int {
	entries, err := os.ReadDir(root)
	if err != nil {
		return 0
	}
	count := 0
	for _, entry := range entries {
		if !entry.IsDir() || strings.HasPrefix(entry.Name(), ".") {
			continue
		}
		trPath := filepath.Join(root, entry.Name(), ".system_generated", "logs", "transcript.jsonl")
		info, err := os.Stat(trPath)
		if err != nil || info.ModTime().Before(cutoff) {
			continue
		}
		count++
		parseAntigravityTranscript(trPath, info, cutoff, ps)
	}
	return count
}

func parseAntigravityTranscript(path string, info os.FileInfo, cutoff time.Time, ps *parseStats) {
	fileCacheMu.Lock()
	cached, ok := fileCache[path]
	fileCacheMu.Unlock()
	if ok && cached.size == info.Size() && cached.modUnix == info.ModTime().UnixNano() {
		for _, rec := range cached.records {
			if !rec.ts.Before(cutoff) {
				ps.records = append(ps.records, rec)
			}
		}
		return
	}

	f, err := os.Open(path)
	if err != nil {
		return
	}
	defer f.Close()

	var localRecs []usageRecord
	sc := newLineScanner(f)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if len(line) < 2 || line[0] != '{' || !strings.Contains(line, "PLANNER_RESPONSE") {
			continue
		}
		var obj map[string]any
		if json.Unmarshal([]byte(line), &obj) != nil {
			continue
		}
		if t, _ := obj["type"].(string); t != "PLANNER_RESPONSE" {
			continue
		}
		inTok := firstInt64(obj, "input_tokens")
		outTok := firstInt64(obj, "output_tokens")
		cacheRead := firstInt64(obj, "cache_read_tokens")
		if inTok+outTok+cacheRead <= 0 {
			continue
		}
		uncachedIn := inTok
		if cacheRead > 0 && uncachedIn >= cacheRead {
			uncachedIn -= cacheRead
		}
		model, _ := obj["model"].(string)
		if model == "" {
			model = "gemini-4"
		}
		ts := extractTimestamp(obj, info.ModTime())
		localRecs = append(localRecs, usageRecord{
			source:          "antigravity",
			model:           model,
			ts:              ts,
			input:           uncachedIn,
			output:          outTok,
			cacheRead:       cacheRead,
			costUSD:         pricing.EstimateCostUSD(model, uncachedIn, outTok, cacheRead, 0),
			cacheSavingsUSD: pricing.EstimateCacheSavingsUSD(model, cacheRead),
		})
	}

	fileCacheMu.Lock()
	fileCache[path] = cachedFileParse{
		modUnix: info.ModTime().UnixNano(),
		size:    info.Size(),
		records: localRecs,
	}
	fileCacheMu.Unlock()

	for _, rec := range localRecs {
		if !rec.ts.Before(cutoff) {
			ps.records = append(ps.records, rec)
		}
	}
}

func max0(v int64) int64 {
	if v < 0 {
		return 0
	}
	return v
}

func asFloat64(v any) float64 {
	if f, ok := v.(float64); ok {
		return f
	}
	return 0
}

func asInt64(v any) int64 {
	if f, ok := v.(float64); ok {
		return int64(f)
	}
	return 0
}

func round2(v float64) float64 { return math.Round(v*100) / 100 }
func round4(v float64) float64 { return math.Round(v*10000) / 10000 }
