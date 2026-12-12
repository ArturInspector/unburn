package relay

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
)

func TestPolymarketWebExchangeOrderLifecycle(t *testing.T) {
	srv := NewServerWithDataPath(filepath.Join(t.TempDir(), "market.json"))
	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()

	resp, err := http.Get(ts.URL + "/")
	if err != nil {
		t.Fatal(err)
	}
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 on web UI root, got %d", resp.StatusCode)
	}
	_ = resp.Body.Close()

	mResp, err := http.Get(ts.URL + "/api/markets")
	if err != nil {
		t.Fatal(err)
	}
	var snap map[string]any
	if err := json.NewDecoder(mResp.Body).Decode(&snap); err != nil {
		t.Fatal(err)
	}
	_ = mResp.Body.Close()
	markets, ok := snap["markets"].([]any)
	if !ok || len(markets) < 6 {
		t.Fatalf("expected >=6 markets, got %v", len(markets))
	}

	createBody, _ := json.Marshal(CreateOrderInput{
		MarketID:   "higgsfield",
		Side:       "buy",
		AmountUSD:  2.40,
		PriceCents: 78,
		Title:      "Web Polymarket Video Order",
		Prompt:     "Neon Tokyo drift shot, 5s 1080p",
		Trader:     "web_alice",
	})
	postResp, err := http.Post(ts.URL+"/api/orders", "application/json", bytes.NewReader(createBody))
	if err != nil {
		t.Fatal(err)
	}
	if postResp.StatusCode != http.StatusCreated {
		t.Fatalf("expected 201 on order create, got %d", postResp.StatusCode)
	}
	var created MarketOrder
	if err := json.NewDecoder(postResp.Body).Decode(&created); err != nil {
		t.Fatal(err)
	}
	_ = postResp.Body.Close()

	claimBody, _ := json.Marshal(OrderActionInput{Trader: "web_bob"})
	cResp, err := http.Post(ts.URL+"/api/orders/"+created.ID+"/claim", "application/json", bytes.NewReader(claimBody))
	if err != nil || cResp.StatusCode != http.StatusOK {
		t.Fatalf("claim failed: %v", err)
	}
	_ = cResp.Body.Close()

	delBody, _ := json.Marshal(OrderActionInput{Trader: "web_bob", ArtifactURL: "https://cdn.example.com/v.mp4"})
	dResp, err := http.Post(ts.URL+"/api/orders/"+created.ID+"/deliver", "application/json", bytes.NewReader(delBody))
	if err != nil || dResp.StatusCode != http.StatusOK {
		t.Fatalf("deliver failed: %v", err)
	}
	_ = dResp.Body.Close()

	relBody, _ := json.Marshal(OrderActionInput{Trader: "web_alice"})
	rResp, err := http.Post(ts.URL+"/api/orders/"+created.ID+"/release", "application/json", bytes.NewReader(relBody))
	if err != nil || rResp.StatusCode != http.StatusOK {
		t.Fatalf("release failed: %v", err)
	}
	var settled MarketOrder
	if err := json.NewDecoder(rResp.Body).Decode(&settled); err != nil {
		t.Fatal(err)
	}
	_ = rResp.Body.Close()
	if settled.Status != "released" {
		t.Fatalf("expected released status, got %q", settled.Status)
	}

	accResp, err := http.Get(ts.URL + "/api/account?trader=web_bob")
	if err != nil || accResp.StatusCode != http.StatusOK {
		t.Fatalf("account fetch failed: %v", err)
	}
	var acc map[string]any
	if err := json.NewDecoder(accResp.Body).Decode(&acc); err != nil {
		t.Fatal(err)
	}
	_ = accResp.Body.Close()
	if earned, _ := acc["earned_usd"].(float64); earned < 2.39 {
		t.Fatalf("expected web_bob earned >= 2.40, got %v", acc["earned_usd"])
	}
}
