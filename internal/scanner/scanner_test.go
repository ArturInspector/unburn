package scanner

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestScanLocalLogsComputesAPICostAnd5hWindow(t *testing.T) {
	tmp := t.TempDir()
	now := time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)

	claudeDir := filepath.Join(tmp, ".claude", "projects", "demo")
	if err := os.MkdirAll(claudeDir, 0o755); err != nil {
		t.Fatal(err)
	}

	// 1M input ($3) + 1M output ($15) + 1M cache_read ($0.30) = $18.30 on claude-sonnet-4
	ts := now.Add(-4 * time.Hour).Format(time.RFC3339)
	line := `{"timestamp":"` + ts + `","message":{"model":"claude-sonnet-4","usage":{"input_tokens":1000000,"output_tokens":1000000,"cache_read_input_tokens":1000000}}}` + "\n"
	if err := os.WriteFile(filepath.Join(claudeDir, "session.jsonl"), []byte(line), 0o644); err != nil {
		t.Fatal(err)
	}

	res := ScanLocalLogs(Options{HomeDir: tmp, Now: now})
	cl := res.BySource["claude"]
	if cl.ScannedFiles != 1 {
		t.Fatalf("expected 1 scanned file, got %d", cl.ScannedFiles)
	}
	if cl.Window30d.CostUSD < 18.29 || cl.Window30d.CostUSD > 18.31 {
		t.Fatalf("expected ~$18.30 API equiv cost, got $%.4f", cl.Window30d.CostUSD)
	}
	if cl.Window5h.RemainingMin == nil || *cl.Window5h.RemainingMin != 60 {
		t.Fatalf("expected 60m remaining in 5h window, got %v", cl.Window5h.RemainingMin)
	}
}
