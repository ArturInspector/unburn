package store

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/ArturInspector/unburn/internal/discover"
	"github.com/ArturInspector/unburn/internal/scanner"
)

func TestHiggsfieldAutoDiscoveryCreditTelemetryAndPreRenewalAlert(t *testing.T) {
	st, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}

	soonDay := time.Now().Day() + 2
	if soonDay > 28 {
		soonDay = 28
	}

	// Simulate extension passively discovering Higgsfield Plus with 480 credits left out of 600 -> 20% used -> OVERPAYING
	rem := 480.0
	if _, err := st.RecordWebPing(PingInput{
		Domain:             "higgsfield.ai",
		ActiveSeconds:      120,
		DetectedCredits:    &rem,
		DetectedCreditsRaw: "480 credits",
		DetectedPlan:       "Plus",
		RenewalDay:         soonDay,
		LoggedIn:           true,
	}); err != nil {
		t.Fatal(err)
	}

	eval := st.Evaluate(scanner.Result{BySource: map[string]scanner.SourceSummary{}}, time.Now())
	var hf *EvaluatedSub
	for i := range eval.Subscriptions {
		if eval.Subscriptions[i].Provider == "higgsfield" {
			hf = &eval.Subscriptions[i]
		}
	}
	if hf == nil {
		t.Fatal("higgsfield subscription was not auto-discovered from web telemetry")
	}
	if !hf.AutoDetected || hf.DetectionSource != "browser" {
		t.Fatalf("expected auto-detected browser source, got auto=%v src=%q", hf.AutoDetected, hf.DetectionSource)
	}
	if hf.UtilizationPct != 20 {
		t.Fatalf("expected 20%% utilization, got %d%%", hf.UtilizationPct)
	}
	if hf.Verdict != "OVERPAYING" {
		t.Fatalf("expected OVERPAYING verdict, got %s", hf.Verdict)
	}
	if len(eval.Alerts) == 0 {
		t.Fatalf("expected pre-renewal alert for underused Higgsfield subscription")
	}

	// Deleting an auto-detected subscription should dismiss it so passive discovery does not re-add it
	if !st.DeleteSubscription(hf.ID) {
		t.Fatal("failed to delete subscription")
	}
	if _, created, _ := st.UpsertDiscovered(DiscoverInput{Domain: "higgsfield.ai", DetectedPlan: "Plus"}); created {
		t.Fatal("dismissed auto-detected provider should not be re-added")
	}
}

func TestLocalDiskAutoDiscoveryAndBillingParser(t *testing.T) {
	fakeHome := t.TempDir()
	if err := os.MkdirAll(filepath.Join(fakeHome, ".claude"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(fakeHome, ".cursor"), 0o755); err != nil {
		t.Fatal(err)
	}

	tools := discover.LocalDisk(fakeHome, scanner.Result{
		BySource: map[string]scanner.SourceSummary{
			"claude": {
				Source:    "claude",
				Window30d: scanner.WindowStats{CostUSD: 65.0, Requests: 12},
			},
		},
	})
	if len(tools) != 2 {
		t.Fatalf("expected 2 discovered tools (claude + cursor), got %d: %+v", len(tools), tools)
	}
	if tools[0].PresetID != "claude-max-200" {
		t.Fatalf("expected claude-max-200 inferred from $65 spend, got %s", tools[0].PresetID)
	}

	parsed := discover.ParseBillingSnippet("higgsfield.ai", "Current plan: Plus $59/mo • 490 / 600 credits • Renews Dec 15", false)
	if parsed.MonthlyUSD != 59 || parsed.RenewalDay != 15 || parsed.CreditsLeft == nil || *parsed.CreditsLeft != 490 {
		t.Fatalf("unexpected billing parse result: %+v", parsed)
	}
}

func TestAutoBurnQueueExecutesWhenWindowNearReset(t *testing.T) {
	st, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := st.UpsertDiscovered(DiscoverInput{PresetID: "claude-max-200", DetectionSource: "disk"}); err != nil {
		t.Fatal(err)
	}

	task, err := st.AddQueueTask(AddQueueInput{
		Title:                 "Smoke echo job",
		TargetSource:          "claude",
		Command:               "echo auto-burn-ok",
		TriggerBeforeResetMin: 45,
		MinUnusedPct:          30,
	})
	if err != nil {
		t.Fatal(err)
	}

	remMin := 20
	scan := scanner.Result{
		BySource: map[string]scanner.SourceSummary{
			"claude": {
				Source: "claude",
				Window5h: scanner.WindowStats{
					CostUSD:      3.5, // 10% of $35 window -> 90% unused
					RemainingMin: &remMin,
				},
			},
		},
	}

	triggered := st.CheckAutoBurnTriggers(scan, time.Now())
	if len(triggered) != 1 || triggered[0] != task.ID {
		t.Fatalf("expected task %s to trigger, got %v", task.ID, triggered)
	}

	snap := st.Snapshot()
	if snap.Queue[0].Status != "done" || snap.Queue[0].LastOutput != "auto-burn-ok" {
		t.Fatalf("unexpected task result: status=%s output=%q", snap.Queue[0].Status, snap.Queue[0].LastOutput)
	}
}
