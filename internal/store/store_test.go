package store

import (
	"testing"
	"time"

	"github.com/ArturInspector/unburn/internal/scanner"
)

func TestHiggsfieldCreditTelemetryAndPreRenewalAlert(t *testing.T) {
	st, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}

	// Simulate extension reporting 480 credits left out of 600 on Higgsfield ($59/mo) -> 20% used -> OVERPAYING
	rem := 480.0
	if _, err := st.RecordWebPing(PingInput{
		Domain:             "higgsfield.ai",
		ActiveSeconds:      120,
		DetectedCredits:    &rem,
		DetectedCreditsRaw: "480 credits",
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
		t.Fatal("default higgsfield subscription missing")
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
}

func TestAutoBurnQueueExecutesWhenWindowNearReset(t *testing.T) {
	st, err := Open(t.TempDir())
	if err != nil {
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
