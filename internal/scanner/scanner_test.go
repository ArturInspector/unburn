package scanner

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestClaudeDeduplicationAndDiscrete5hBlocks(t *testing.T) {
	tmp := t.TempDir()
	now := time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)

	claudeDir := filepath.Join(tmp, ".claude", "projects", "demo")
	if err := os.MkdirAll(claudeDir, 0o755); err != nil {
		t.Fatal(err)
	}

	// Old block (8h ago -> expired 3h ago, should NOT count in active 5h block, SHOULD count in 30d)
	tOld := now.Add(-8 * time.Hour).Format(time.RFC3339)
	// Current active block started 2h ago (3h = 180m remaining)
	tCur := now.Add(-2 * time.Hour).Format(time.RFC3339)

	// Streaming duplicate for same message.id + requestId: first chunk has 100k output, final has 1M output.
	// Must keep ONLY the final chunk ($18.30), NOT double-count both!
	lines := "" +
		`{"timestamp":"` + tOld + `","requestId":"req_old","message":{"id":"msg_old","model":"claude-sonnet-4","usage":{"input_tokens":1000000,"output_tokens":0}}}` + "\n" +
		`{"timestamp":"` + tCur + `","requestId":"req_1","message":{"id":"msg_1","model":"claude-sonnet-4","usage":{"input_tokens":1000000,"output_tokens":100000,"cache_read_input_tokens":1000000}}}` + "\n" +
		`{"timestamp":"` + tCur + `","requestId":"req_1","message":{"id":"msg_1","model":"claude-sonnet-4","usage":{"input_tokens":1000000,"output_tokens":1000000,"cache_read_input_tokens":1000000}}}` + "\n"

	if err := os.WriteFile(filepath.Join(claudeDir, "session.jsonl"), []byte(lines), 0o644); err != nil {
		t.Fatal(err)
	}

	res := ScanLocalLogs(Options{HomeDir: tmp, Now: now})
	cl := res.BySource["claude"]
	if cl.DeduplicatedSkipped != 1 {
		t.Fatalf("expected 1 deduplicated chunk skipped, got %d", cl.DeduplicatedSkipped)
	}
	// Active 5h block should have ONLY req_1 = $18.30, remaining 180m
	if cl.Window5h.CostUSD < 18.29 || cl.Window5h.CostUSD > 18.31 {
		t.Fatalf("expected active 5h block ~$18.30, got $%.4f", cl.Window5h.CostUSD)
	}
	if cl.Window5h.RemainingMin == nil || *cl.Window5h.RemainingMin != 180 {
		t.Fatalf("expected 180m remaining in active 5h block, got %v", cl.Window5h.RemainingMin)
	}
	// 30d total should be $3.00 (old) + $18.30 (cur) = $21.30
	if cl.Window30d.CostUSD < 21.29 || cl.Window30d.CostUSD > 21.31 {
		t.Fatalf("expected 30d total ~$21.30, got $%.4f", cl.Window30d.CostUSD)
	}
	// Cache savings on 1M sonnet cache read = ($3.00 - $0.30) = $2.70
	if res.TotalCacheSavings30d < 2.69 || res.TotalCacheSavings30d > 2.71 {
		t.Fatalf("expected ~$2.70 cache savings, got $%.4f", res.TotalCacheSavings30d)
	}
}

func TestCodexTurnContextAndCumulativeTokenCountDelta(t *testing.T) {
	tmp := t.TempDir()
	now := time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)

	codexDir := filepath.Join(tmp, ".codex", "sessions", "2026", "12", "10")
	if err := os.MkdirAll(codexDir, 0o755); err != nil {
		t.Fatal(err)
	}
	t1 := now.Add(-1 * time.Hour).Format(time.RFC3339)
	t2 := now.Add(-30 * time.Minute).Format(time.RFC3339)

	// gpt-5: input $1.25/M, output $10/M, cacheRead $0.125/M
	// Turn 1 cumulative: 1M input (0 cached), 0.5M output -> $1.25 + $5.00 = $6.25
	// Turn 2 cumulative: 2M input (1M cached), 1M output -> delta = 0 fresh input + 1M cached ($0.125) + 0.5M output ($5.00) = $5.125
	// Total = $11.375
	lines := "" +
		`{"timestamp":"` + t1 + `","type":"turn_context","payload":{"model":"gpt-5"}}` + "\n" +
		`{"timestamp":"` + t1 + `","type":"event_msg","payload":{"type":"token_count","info":{"total_token_usage":{"input_tokens":1000000,"cached_input_tokens":0,"output_tokens":500000}}}}` + "\n" +
		`{"timestamp":"` + t2 + `","type":"event_msg","payload":{"type":"token_count","info":{"total_token_usage":{"input_tokens":2000000,"cached_input_tokens":1000000,"output_tokens":1000000}}}}` + "\n"

	if err := os.WriteFile(filepath.Join(codexDir, "rollout-1.jsonl"), []byte(lines), 0o644); err != nil {
		t.Fatal(err)
	}

	res := ScanLocalLogs(Options{HomeDir: tmp, Now: now})
	cx := res.BySource["codex"]
	if cx.Window30d.CostUSD < 11.37 || cx.Window30d.CostUSD > 11.38 {
		t.Fatalf("expected Codex cumulative delta ~$11.375, got $%.4f", cx.Window30d.CostUSD)
	}
}

func TestGeminiCLIJSONLAndUpdateDeduplication(t *testing.T) {
	tmp := t.TempDir()
	now := time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)

	gemDir := filepath.Join(tmp, ".gemini", "tmp", "proj1", "chats")
	if err := os.MkdirAll(gemDir, 0o755); err != nil {
		t.Fatal(err)
	}
	ts := now.Add(-1 * time.Hour).Format(time.RFC3339)

	// gemini-2.5-pro: input $1.25/M, output $10/M. Second line updates msg_g1 -> must replace, not sum.
	lines := "" +
		`{"type":"session_metadata","timestamp":"` + ts + `"}` + "\n" +
		`{"type":"gemini","id":"msg_g1","timestamp":"` + ts + `","model":"gemini-2.5-pro","tokens":{"input":1000000,"output":100000}}` + "\n" +
		`{"type":"message_update","id":"msg_g1","timestamp":"` + ts + `","model":"gemini-2.5-pro","tokens":{"input":1000000,"output":500000}}` + "\n"

	if err := os.WriteFile(filepath.Join(gemDir, "session-2026.jsonl"), []byte(lines), 0o644); err != nil {
		t.Fatal(err)
	}

	res := ScanLocalLogs(Options{HomeDir: tmp, Now: now})
	gm := res.BySource["gemini"]
	// 1M input ($1.25) + 0.5M output ($5.00) = $6.25
	if gm.Window30d.CostUSD < 6.24 || gm.Window30d.CostUSD > 6.26 {
		t.Fatalf("expected Gemini cost ~$6.25, got $%.4f", gm.Window30d.CostUSD)
	}
	if gm.DeduplicatedSkipped != 1 {
		t.Fatalf("expected 1 message_update dedup, got %d", gm.DeduplicatedSkipped)
	}
}

func TestAntigravityTranscriptPlannerResponseParsing(t *testing.T) {
	tmp := t.TempDir()
	now := time.Date(2026, 12, 12, 14, 0, 0, 0, time.UTC)

	agDir := filepath.Join(tmp, ".gemini", "antigravity", "brain", "conv-1", ".system_generated", "logs")
	if err := os.MkdirAll(agDir, 0o755); err != nil {
		t.Fatal(err)
	}
	tCur := now.Add(-45 * time.Minute).Format(time.RFC3339)
	tOld := now.Add(-36 * time.Hour).Format(time.RFC3339)

	lines := "" +
		`{"type":"PLANNER_RESPONSE","created_at":"` + tOld + `","model":"gemini-4-neon-high","input_tokens":1000000,"cache_read_tokens":500000,"output_tokens":100000}` + "\n" +
		`{"type":"USER_INPUT","created_at":"` + tCur + `","text":"ignored"}` + "\n" +
		`{"type":"PLANNER_RESPONSE","created_at":"` + tCur + `","model":"gemini-4-neon-high","input_tokens":2000000,"cache_read_tokens":1000000,"output_tokens":200000}` + "\n"

	if err := os.WriteFile(filepath.Join(agDir, "transcript.jsonl"), []byte(lines), 0o644); err != nil {
		t.Fatal(err)
	}

	res := ScanLocalLogs(Options{HomeDir: tmp, Now: now})
	ag := res.BySource["antigravity"]
	if ag.Window5h.Requests != 1 {
		t.Fatalf("expected 1 request in 5h window, got %d", ag.Window5h.Requests)
	}
	if ag.Window7d.Requests != 2 {
		t.Fatalf("expected 2 requests in 7d window, got %d", ag.Window7d.Requests)
	}
	if ag.Window5h.CostUSD <= 0 || ag.Window7d.CostUSD <= ag.Window5h.CostUSD {
		t.Fatalf("unexpected antigravity cost: 5h=%.4f 7d=%.4f", ag.Window5h.CostUSD, ag.Window7d.CostUSD)
	}
}

func TestCodexParserSurvivesOversizedLineAndReadsGoPlan(t *testing.T) {
	home := t.TempDir()
	now := time.Date(2026, 12, 14, 12, 0, 0, 0, time.UTC)
	dir := filepath.Join(home, ".codex", "sessions", "2026", "12", "14")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	hugeLine := `{"type":"response_item","payload":"` + strings.Repeat("A", 5*1024*1024) + `"}`
	rlLine := `{"timestamp":"` + now.Add(-10*time.Minute).Format(time.RFC3339) + `","type":"event_msg","payload":{"type":"token_count","rate_limits":{"plan_type":"go","primary":{"used_percent":11.0,"window_minutes":43200,"resets_at":1799738400}}}}`
	fp := filepath.Join(dir, "rollout-huge.jsonl")
	if err := os.WriteFile(fp, []byte(hugeLine+"\n"+rlLine+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	res := ScanLocalLogs(Options{HomeDir: home, Now: now})
	cx := res.BySource["codex"]
	if cx.LiveQuota == nil {
		t.Fatalf("expected LiveQuota after 5MB oversized line, got nil")
	}
	if cx.LiveQuota.PlanType != "go" || cx.LiveQuota.UsedPercent != 11.0 {
		t.Fatalf("expected go/11%%, got %s/%.1f%%", cx.LiveQuota.PlanType, cx.LiveQuota.UsedPercent)
	}
}
