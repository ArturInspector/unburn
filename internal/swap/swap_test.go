package swap

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func newPeerHTTPServer(e *Engine) *httptest.Server {
	mux := http.NewServeMux()
	mux.HandleFunc("/api/swap/info", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(e.Info())
	})
	mux.HandleFunc("/api/swap/execute", func(w http.ResponseWriter, r *http.Request) {
		var req PeerExecRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		resp, err := e.ExecuteAsProvider(r.Context(), req)
		if err != nil {
			http.Error(w, err.Error(), http.StatusPaymentRequired)
			return
		}
		_ = json.NewEncoder(w).Encode(resp)
	})
	mux.HandleFunc("/api/swap/finalize", func(w http.ResponseWriter, r *http.Request) {
		var req PeerFinalizeRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		resp, err := e.FinalizeAsProvider(req)
		if err != nil {
			http.Error(w, err.Error(), http.StatusPaymentRequired)
			return
		}
		_ = json.NewEncoder(w).Encode(resp)
	})
	return httptest.NewServer(mux)
}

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

	tampered := v
	tampered.CumulativeAmount++
	if _, err := VerifyVoucher(tampered, time.Now()); err == nil {
		t.Fatal("expected tampered voucher to fail verification")
	}

	expired := v
	expired.Expiry = uint64(time.Now().Add(-time.Minute).Unix())
	if _, err := VerifyVoucher(expired, time.Now()); err == nil {
		t.Fatal("expected expired voucher to fail verification")
	}
}

func TestTwoPhaseExactMeteringCheapestPeerAndBilateralNetting(t *testing.T) {
	alice, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	bob, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	expensive, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}

	// Bob offers 25% discount (0.75x); Expensive peer offers 1.15x; Alice also offers 0.80x for reverse netting
	_, _ = bob.ConfigureOffer(ConfigureOfferInput{Provider: "demo", ShareEnabled: true, DailyCapUSD: 5, RateMultiplier: 0.75})
	_, _ = expensive.ConfigureOffer(ConfigureOfferInput{Provider: "demo", ShareEnabled: true, DailyCapUSD: 5, RateMultiplier: 1.15})
	_, _ = alice.ConfigureOffer(ConfigureOfferInput{Provider: "demo", ShareEnabled: true, DailyCapUSD: 5, RateMultiplier: 0.80})

	bobSrv := newPeerHTTPServer(bob)
	defer bobSrv.Close()
	expSrv := newPeerHTTPServer(expensive)
	defer expSrv.Close()
	aliceSrv := newPeerHTTPServer(alice)
	defer aliceSrv.Close()

	ctx := context.Background()
	if _, err := alice.ConnectPeer(ctx, expSrv.URL, "Expensive Peer"); err != nil {
		t.Fatal(err)
	}
	if _, err := alice.ConnectPeer(ctx, bobSrv.URL, "Bob Discount Node"); err != nil {
		t.Fatal(err)
	}
	if _, err := bob.ConnectPeer(ctx, aliceSrv.URL, "Alice Node"); err != nil {
		t.Fatal(err)
	}

	// 1. Alice routes via swap -> MUST pick cheapest peer (Bob @ 0.75x) and finalize down to exact token cost (< preAuth 5000)
	req := ChatRequest{Model: "demo/claude-sonnet", Messages: []ChatMessage{{Role: "user", Content: "Hi"}}}
	res1, err := alice.RouteChat(ctx, req, "swap")
	if err != nil {
		t.Fatalf("first swap failed: %v", err)
	}
	if res1.PeerAddress != bob.Address() {
		t.Fatalf("expected router to select cheapest peer Bob (%s), got %s", bob.Address(), res1.PeerAddress)
	}
	if !res1.Finalized {
		t.Fatal("expected 2-phase exact finalization to complete")
	}
	preAuth := EstimatePreAuthMicroUSDC(req, 0.75)
	if res1.CostMicroUSDC >= preAuth {
		t.Fatalf("expected finalized exact cost (%d) to be strictly less than conservative pre-auth (%d)", res1.CostMicroUSDC, preAuth)
	}

	// 2. Second call grows cumulative channel monotonically
	req.Messages[0].Content = "Second prompt with slightly more tokens for exact metering"
	res2, err := alice.RouteChat(ctx, req, "swap")
	if err != nil {
		t.Fatalf("second swap failed: %v", err)
	}
	if res2.Voucher.CumulativeAmount != res1.CostMicroUSDC+res2.CostMicroUSDC {
		t.Fatalf("expected exact cumulative %d, got %d", res1.CostMicroUSDC+res2.CostMicroUSDC, res2.Voucher.CumulativeAmount)
	}

	// 3. Reverse trade: Bob calls Alice -> creates bilateral opposing flow that nets at 0% fee!
	resRev, err := bob.RouteChat(ctx, ChatRequest{Model: "demo/claude-sonnet", Messages: []ChatMessage{{Role: "user", Content: "Reverse call"}}}, "swap")
	if err != nil {
		t.Fatalf("reverse swap failed: %v", err)
	}
	if !resRev.Finalized {
		t.Fatal("expected reverse swap to finalize")
	}

	bobOv := bob.Overview()
	if bobOv.NettedOffChainMicro == 0 {
		t.Fatalf("expected non-zero bilateral netting, got %+v", bobOv)
	}
	exp := bob.ExportSettlement()
	if len(exp.BilateralNetPairs) != 1 || exp.BilateralNetPairs[0].Counterparty != alice.Address() {
		t.Fatalf("expected 1 bilateral netSettle pair with Alice, got %+v", exp.BilateralNetPairs)
	}

	// 4. Replaying stale voucher v1 against Bob with a new request_id must be rejected
	if _, err := bob.ExecuteAsProvider(ctx, PeerExecRequest{RequestID: "req_replay_attack", Request: req, Voucher: *res1.Voucher}); err == nil {
		t.Fatal("expected stale voucher replay to be rejected")
	}
}

func TestTrustlessBaseL2RPCBalanceVerificationBlocksSybil(t *testing.T) {
	sybil, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	funded, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	bob, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}

	freeSel := hex.EncodeToString(keccak256([]byte("freeBalance(address)"))[:4])
	fundedHex := strings.TrimPrefix(funded.Address(), "0x")

	// Mock Base L2 JSON-RPC server: Funded has $5.00 (5_000_000), Sybil has $0
	rpcSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Params []json.RawMessage `json:"params"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		var callObj struct {
			Data string `json:"data"`
		}
		_ = json.Unmarshal(body.Params[0], &callObj)

		resHex := "0x0000000000000000000000000000000000000000000000000000000000000000"
		dataLow := strings.ToLower(strings.TrimPrefix(callObj.Data, "0x"))
		if strings.HasPrefix(dataLow, freeSel) && strings.Contains(dataLow, fundedHex) {
			resHex = fmt.Sprintf("0x%064x", uint64(5_000_000)) // $5.00 freeBalance
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"jsonrpc": "2.0", "id": 1, "result": resHex})
	}))
	defer rpcSrv.Close()

	_, _ = bob.ConfigureOffer(ConfigureOfferInput{Provider: "demo", ShareEnabled: true, DailyCapUSD: 10, RateMultiplier: 1.0})
	if _, err := bob.UpdateConfig(UpdateConfigInput{TrustMode: "trustless", BaseRPCURL: rpcSrv.URL}); err != nil {
		t.Fatal(err)
	}

	bobSrv := newPeerHTTPServer(bob)
	defer bobSrv.Close()

	ctx := context.Background()
	_, _ = sybil.ConnectPeer(ctx, bobSrv.URL, "Bob")
	_, _ = funded.ConnectPeer(ctx, bobSrv.URL, "Bob")

	req := ChatRequest{Model: "demo/claude-sonnet", Messages: []ChatMessage{{Role: "user", Content: "Try free ride"}}}

	// Sybil ($0 on Base L2) MUST be blocked
	if _, err := sybil.RouteChat(ctx, req, "swap"); err == nil || !strings.Contains(err.Error(), "freeBalance") {
		t.Fatalf("expected Sybil with $0 on-chain freeBalance to be rejected, got err=%v", err)
	}

	// Funded ($5 on Base L2) MUST succeed & finalize
	res, err := funded.RouteChat(ctx, req, "swap")
	if err != nil {
		t.Fatalf("expected funded user to succeed in trustless mode, got: %v", err)
	}
	if !res.Finalized {
		t.Fatal("expected funded trustless call to finalize")
	}
}
