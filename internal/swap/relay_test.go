package swap

import (
	"context"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/ArturInspector/unburn/internal/relay"
)

func TestTwoNodeNATSwapThroughBlindWebSocketRelay(t *testing.T) {
	relaySrv := httptest.NewServer(relay.NewServer().Handler())
	defer relaySrv.Close()

	alice, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	bob, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}

	if _, err := bob.ConfigureOffer(ConfigureOfferInput{
		Provider:       "demo",
		ShareEnabled:   true,
		DailyCapUSD:    10,
		RateMultiplier: 0.70,
	}); err != nil {
		t.Fatal(err)
	}

	if err := bob.ConnectRelay(relaySrv.URL); err != nil {
		t.Fatalf("bob connect relay failed: %v", err)
	}
	if err := alice.ConnectRelay(relaySrv.URL); err != nil {
		t.Fatalf("alice connect relay failed: %v", err)
	}

	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if len(alice.Overview().Peers) > 0 {
			break
		}
		time.Sleep(30 * time.Millisecond)
	}
	if len(alice.Overview().Peers) == 0 {
		t.Fatal("alice did not receive bob from relay orderbook")
	}

	res, err := alice.RouteChat(context.Background(), ChatRequest{
		Model:    "demo/claude-sonnet",
		Messages: []ChatMessage{{Role: "user", Content: "NAT traversal swap"}},
	}, "swap")
	if err != nil {
		t.Fatalf("swap through blind relay failed: %v", err)
	}
	if res.PeerAddress != bob.Address() || !res.Finalized || res.RateMultiplier != 0.70 {
		t.Fatalf("unexpected relay swap result: %+v", res)
	}
	if bob.Overview().EarnedMicroUSDC != res.CostMicroUSDC {
		t.Fatalf("bob earned %d != alice finalized %d", bob.Overview().EarnedMicroUSDC, res.CostMicroUSDC)
	}
}
