package swap

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestEIP712VoucherSignVerifyAndTamperRejection(t *testing.T) {
	w, err := LoadOrCreateWallet(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(w.Address, "0x") || len(w.Address) != 42 {
		t.Fatalf("invalid ethereum address: %q", w.Address)
	}

	providerAddr := "0x1111111111111111111111111111111111111111"
	expiry := uint64(time.Now().Add(time.Hour).Unix())
	v, err := w.SignVoucher(providerAddr, 15_000, expiry, BaseMainnetChainID, DefaultVaultAddress)
	if err != nil {
		t.Fatal(err)
	}

	recovered, err := VerifyVoucher(v, time.Now())
	if err != nil {
		t.Fatalf("valid voucher failed verification: %v", err)
	}
	if recovered != w.Address {
		t.Fatalf("expected recovered=%s, got %s", w.Address, recovered)
	}

	// Tampered amount must fail ecrecover match
	tampered := v
	tampered.CumulativeAmount++
	if _, err := VerifyVoucher(tampered, time.Now()); err == nil {
		t.Fatal("expected tampered voucher to fail verification")
	}

	// Expired voucher must fail
	expired := v
	expired.Expiry = uint64(time.Now().Add(-time.Minute).Unix())
	if _, err := VerifyVoucher(expired, time.Now()); err == nil {
		t.Fatal("expected expired voucher to fail verification")
	}
}

func TestTwoNodeP2PSwapClearingAndMonotonicReplayProtection(t *testing.T) {
	alice, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	bob, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if alice.Address() == bob.Address() {
		t.Fatal("distinct nodes must have distinct wallet addresses")
	}

	// Bob enables sharing his demo provider (no external API cost)
	if _, err := bob.ConfigureOffer(ConfigureOfferInput{
		Provider:     "demo",
		ShareEnabled: true,
		DailyCapUSD:  5.0,
	}); err != nil {
		t.Fatal(err)
	}

	// Expose Bob's minimal P2P swap HTTP endpoints
	bobMux := http.NewServeMux()
	bobMux.HandleFunc("/api/swap/info", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(bob.Info())
	})
	bobMux.HandleFunc("/api/swap/execute", func(w http.ResponseWriter, r *http.Request) {
		var req PeerExecRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		resp, err := bob.ExecuteAsProvider(r.Context(), req)
		if err != nil {
			http.Error(w, err.Error(), http.StatusPaymentRequired)
			return
		}
		_ = json.NewEncoder(w).Encode(resp)
	})
	bobSrv := httptest.NewServer(bobMux)
	defer bobSrv.Close()

	// Alice connects to Bob
	ctx := context.Background()
	peer, err := alice.ConnectPeer(ctx, bobSrv.URL, "Bob Node")
	if err != nil {
		t.Fatalf("ConnectPeer failed: %v", err)
	}
	if peer.Address != bob.Address() {
		t.Fatalf("expected peer addr %s, got %s", bob.Address(), peer.Address)
	}

	// Alice sends two sequential OpenAI-compatible swap calls routed to Bob
	req := ChatRequest{
		Model:    "demo/claude-sonnet",
		Messages: []ChatMessage{{Role: "user", Content: "Swap test 1"}},
	}
	res1, err := alice.RouteChat(ctx, req, "swap")
	if err != nil {
		t.Fatalf("first swap call failed: %v", err)
	}
	if res1.Route != "peer" || res1.Voucher == nil || len(res1.Response.Choices) == 0 {
		t.Fatalf("unexpected first swap result: %+v", res1)
	}

	req.Messages[0].Content = "Swap test 2"
	res2, err := alice.RouteChat(ctx, req, "swap")
	if err != nil {
		t.Fatalf("second swap call failed: %v", err)
	}
	if res2.Voucher.CumulativeAmount <= res1.Voucher.CumulativeAmount {
		t.Fatalf("expected monotonic cumulative voucher, got %d <= %d", res2.Voucher.CumulativeAmount, res1.Voucher.CumulativeAmount)
	}

	// Bob should have exactly 1 batched settlement item for Alice matching res2's cumulative voucher
	batch := bob.ExportBatchSettlement()
	if len(batch) != 1 {
		t.Fatalf("expected 1 batch settlement item, got %d", len(batch))
	}
	if batch[0].Payer != alice.Address() || batch[0].CumulativeAmount != res2.Voucher.CumulativeAmount {
		t.Fatalf("unexpected batch settlement item: %+v", batch[0])
	}

	// Replaying Alice's older voucher v1 directly against Bob must be rejected
	if _, err := bob.ExecuteAsProvider(ctx, PeerExecRequest{Request: req, Voucher: *res1.Voucher}); err == nil {
		t.Fatal("expected replay of stale voucher v1 to be rejected")
	}
}
