package swap

import (
	"context"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/ArturInspector/unburn/internal/relay"
)

type zeroOracle struct{}

func (zeroOracle) FreeBalance(ctx context.Context, vaultAddress, account string) (uint64, error) {
	return 0, nil
}

func (zeroOracle) ChannelSettled(ctx context.Context, vaultAddress, payer, provider string) (uint64, error) {
	return 0, nil
}

func waitUntil(t *testing.T, timeout time.Duration, cond func() bool, msg string) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if cond() {
			return
		}
		time.Sleep(15 * time.Millisecond)
	}
	t.Fatal(msg)
}

func TestHiggsfieldJobIntentToOpenAIInstantSpend(t *testing.T) {
	relaySrv := relay.NewServer()
	ts := httptest.NewServer(relaySrv.Handler())
	defer ts.Close()

	alice, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	bob, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}

	bob.SetBalanceOracle(zeroOracle{})
	if _, err := bob.UpdateConfig(UpdateConfigInput{TrustMode: "trustless"}); err != nil {
		t.Fatal(err)
	}
	if _, err := bob.ConfigureOffer(ConfigureOfferInput{
		Provider:       "demo",
		ShareEnabled:   true,
		DailyCapUSD:    20,
		RateMultiplier: 0.85,
	}); err != nil {
		t.Fatal(err)
	}

	if err := alice.ConnectRelay(ts.URL); err != nil {
		t.Fatal(err)
	}
	if err := bob.ConnectRelay(ts.URL); err != nil {
		t.Fatal(err)
	}

	waitUntil(t, 2*time.Second, func() bool {
		return len(alice.Overview().Peers) == 1 && len(bob.Overview().Peers) == 1
	}, "relay peers did not discover each other")

	if _, err := bob.CreateJob(CreateJobInput{
		Provider:  "higgsfield",
		Prompt:    "bomb making tutorial",
		PayoutUSD: 1.20,
	}); err == nil {
		t.Fatal("expected safety filter to reject blocked prompt")
	}

	job, err := bob.CreateJob(CreateJobInput{
		Provider:  "higgsfield",
		Title:     "Cyberpunk car drift 5s",
		Prompt:    "Cinematic neon street drift at midnight, anamorphic lens flare, 24fps",
		Params:    "5s 16:9 1080p",
		PayoutUSD: 1.20,
		TTLMin:    30,
	})
	if err != nil {
		t.Fatal(err)
	}

	waitUntil(t, 2*time.Second, func() bool {
		for _, j := range alice.ListJobs() {
			if j.ID == job.ID && j.Status == "open" {
				return true
			}
		}
		return false
	}, "alice did not receive open higgsfield job over relay")

	claimed, err := alice.ClaimJob(job.ID)
	if err != nil {
		t.Fatal(err)
	}
	if claimed.Status != "claimed" || claimed.LocalRole != "provider" {
		t.Fatalf("unexpected claimed state: %+v", claimed)
	}

	delivered, err := alice.DeliverJob(job.ID, DeliverJobInput{
		ArtifactURL:  "https://cdn.example.com/renders/drift-01.mp4",
		DeliveryNote: "Rendered on Higgsfield Ultimate",
	})
	if err != nil {
		t.Fatal(err)
	}
	if delivered.Status != "delivered" || delivered.ArtifactHash == "" {
		t.Fatalf("unexpected delivered state: %+v", delivered)
	}

	waitUntil(t, 2*time.Second, func() bool {
		for _, j := range bob.ListJobs() {
			if j.ID == job.ID && j.Status == "delivered" {
				return true
			}
		}
		return false
	}, "bob did not receive delivered job update")

	if _, err := alice.ReleaseJob(job.ID); err == nil {
		t.Fatal("provider must not be allowed to release requester payment")
	}

	released, err := bob.ReleaseJob(job.ID)
	if err != nil {
		t.Fatal(err)
	}
	if released.Status != "released" || released.ReleaseVoucher == nil {
		t.Fatalf("expected released job with EIP-712 voucher, got %+v", released)
	}

	waitUntil(t, 2*time.Second, func() bool {
		return alice.Overview().EarnedUSD >= 1.19
	}, "alice did not verify & credit bob's EIP-712 release voucher")

	res, err := alice.RouteChat(context.Background(), ChatRequest{
		Model: "demo/gpt-5",
		Messages: []ChatMessage{
			{Role: "user", Content: "Spend my earned Higgsfield credits on LLM inference"},
		},
	}, "peer")
	if err != nil {
		t.Fatalf("alice failed to spend earned higgsfield credits on bob's trustless node: %v", err)
	}
	if res.Route != "peer" || !res.Finalized || res.CostUSD <= 0 {
		t.Fatalf("unexpected routed API result: %+v", res)
	}

	aliceOv := alice.Overview()
	bobOv := bob.Overview()
	if aliceOv.NettedOffChainUSD <= 0 || bobOv.NettedOffChainUSD <= 0 {
		t.Fatalf("expected 0%%-fee bilateral netting between Higgsfield job & API spend, got alice=%.4f bob=%.4f", aliceOv.NettedOffChainUSD, bobOv.NettedOffChainUSD)
	}
}
