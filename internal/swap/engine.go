package swap

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// ProviderOffer describes an API provider this node can serve (or share with peers).
// Raw API keys are stored separately in ~/.unburn/keys.json and NEVER exposed via HTTP.
type ProviderOffer struct {
	Provider       string  `json:"provider"` // openai | anthropic | gemini | openrouter | demo
	ShareEnabled   bool    `json:"share_enabled"`
	DailyCapUSD    float64 `json:"daily_cap_usd"`
	ServedTodayUSD float64 `json:"served_today_usd"`
	LastDayKey     string  `json:"last_day_key,omitempty"`
	HasKey         bool    `json:"has_key"`
	KeyHint        string  `json:"key_hint,omitempty"`
}

// Peer represents another Unburn node connected for P2P API credit clearing.
type Peer struct {
	ID               string   `json:"id"`
	Name             string   `json:"name"`
	Endpoint         string   `json:"endpoint"` // e.g. http://192.168.1.5:4242 or tunnel URL
	Address          string   `json:"address"`  // 0x... Ethereum address of peer
	OfferedProviders []string `json:"offered_providers"`
	LastSeenUnix     int64    `json:"last_seen_unix"`
}

// LedgerEntry logs an individual cryptographically signed P2P swap call.
type LedgerEntry struct {
	TimestampUnix int64   `json:"timestamp_unix"`
	Direction     string  `json:"direction"` // earned | spent | local
	PeerAddress   string  `json:"peer_address,omitempty"`
	PeerEndpoint  string  `json:"peer_endpoint,omitempty"`
	Provider      string  `json:"provider"`
	Model         string  `json:"model"`
	CostMicroUSDC uint64  `json:"cost_micro_usdc"`
	CostUSD       float64 `json:"cost_usd"`
	Cumulative    uint64  `json:"cumulative_amount,omitempty"`
	VoucherR      string  `json:"voucher_r,omitempty"`
}

// SwapState is persisted locally at ~/.unburn/swap.json (no secret keys inside).
type SwapState struct {
	ChainID                uint64                   `json:"chain_id"`
	VaultAddress           string                   `json:"vault_address"`
	MaxUnsettledPerPeerUSD float64                  `json:"max_unsettled_per_peer_usd"`
	Offers                 map[string]ProviderOffer `json:"offers"`
	Peers                  []Peer                   `json:"peers"`
	OutboundChannels       map[string]Voucher       `json:"outbound_channels"` // providerAddr -> latest voucher we signed
	InboundChannels        map[string]Voucher       `json:"inbound_channels"`  // payerAddr -> latest verified voucher received
	SettledInbound         map[string]uint64        `json:"settled_inbound"`   // payerAddr -> already settled on-chain
	Ledger                 []LedgerEntry            `json:"ledger"`
}

// NodeInfo is publicly advertised at GET /api/swap/info so peers can connect cleanly.
type NodeInfo struct {
	Address                string   `json:"address"`
	ChainID                uint64   `json:"chain_id"`
	VaultAddress           string   `json:"vault_address"`
	OfferedProviders       []string `json:"offered_providers"`
	MaxUnsettledPerPeerUSD float64  `json:"max_unsettled_per_peer_usd"`
}

// Overview summarizes the local P2P clearing desk for the Dashboard SWAP tab.
type Overview struct {
	Address                string          `json:"address"`
	ChainID                uint64          `json:"chain_id"`
	VaultAddress           string          `json:"vault_address"`
	MaxUnsettledPerPeerUSD float64         `json:"max_unsettled_per_peer_usd"`
	Offers                 []ProviderOffer `json:"offers"`
	Peers                  []Peer          `json:"peers"`
	EarnedMicroUSDC        uint64          `json:"earned_micro_usdc"`
	SpentMicroUSDC         uint64          `json:"spent_micro_usdc"`
	EarnedUSD              float64         `json:"earned_usd"`
	SpentUSD               float64         `json:"spent_usd"`
	NetUSD                 float64         `json:"net_usd"`
	UnsettledVouchersCount int             `json:"unsettled_vouchers_count"`
	Ledger                 []LedgerEntry   `json:"ledger"`
}

// PeerExecRequest is sent by a payer node to a provider node's POST /api/swap/execute.
type PeerExecRequest struct {
	Request ChatRequest `json:"request"`
	Voucher Voucher     `json:"voucher"`
}

// PeerExecResponse is returned by POST /api/swap/execute after local verification & upstream execution.
type PeerExecResponse struct {
	Response            ChatResponse `json:"response"`
	ProviderAddress     string       `json:"provider_address"`
	ActualCostMicroUSDC uint64       `json:"actual_cost_micro_usdc"`
	VoucherAccepted     bool         `json:"voucher_accepted"`
}

// RouteResult bundles the OpenAI-compatible response with routing/voucher metadata.
type RouteResult struct {
	Response        ChatResponse `json:"response"`
	Route           string       `json:"route"` // local | peer
	Provider        string       `json:"provider"`
	PeerAddress     string       `json:"peer_address,omitempty"`
	PeerEndpoint    string       `json:"peer_endpoint,omitempty"`
	CostUSD         float64      `json:"cost_usd"`
	Voucher         *Voucher     `json:"voucher,omitempty"`
}

// SettlementBatchItem matches UnburnVault.sol's Settlement struct for batchSettle().
type SettlementBatchItem struct {
	Payer            string  `json:"payer"`
	CumulativeAmount uint64  `json:"cumulative_amount"`
	DeltaMicroUSDC   uint64  `json:"delta_micro_usdc"`
	DeltaUSD         float64 `json:"delta_usd"`
	Expiry           uint64  `json:"expiry"`
	V                uint8   `json:"v"`
	R                string  `json:"r"`
	S                string  `json:"s"`
}

// Engine manages the local secp256k1 wallet, opt-in API pool, P2P peers, and EIP-712 clearing ledger.
type Engine struct {
	mu        sync.Mutex
	dataDir   string
	statePath string
	keysPath  string
	wallet    *Wallet
	state     SwapState
	keys      map[string]string // provider -> local API key (never serialized to swap.json or HTTP)
}

// Open initializes the local swap wallet, clearing ledger, and private key store.
func Open(dataDir string) (*Engine, error) {
	if dataDir == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return nil, err
		}
		dataDir = filepath.Join(home, ".unburn")
	}
	w, err := LoadOrCreateWallet(dataDir)
	if err != nil {
		return nil, err
	}

	e := &Engine{
		dataDir:   dataDir,
		statePath: filepath.Join(dataDir, "swap.json"),
		keysPath:  filepath.Join(dataDir, "keys.json"),
		wallet:    w,
		keys:      make(map[string]string),
	}
	if err := e.load(); err != nil {
		return nil, err
	}
	return e, nil
}

func (e *Engine) load() error {
	if raw, err := os.ReadFile(e.keysPath); err == nil {
		_ = json.Unmarshal(raw, &e.keys)
	}
	if raw, err := os.ReadFile(e.statePath); err == nil {
		_ = json.Unmarshal(raw, &e.state)
	}
	if e.state.ChainID == 0 {
		e.state.ChainID = BaseMainnetChainID
	}
	if e.state.VaultAddress == "" {
		e.state.VaultAddress = DefaultVaultAddress
	}
	if e.state.MaxUnsettledPerPeerUSD <= 0 {
		e.state.MaxUnsettledPerPeerUSD = 2.0
	}
	if e.state.Offers == nil {
		e.state.Offers = make(map[string]ProviderOffer)
	}
	if e.state.OutboundChannels == nil {
		e.state.OutboundChannels = make(map[string]Voucher)
	}
	if e.state.InboundChannels == nil {
		e.state.InboundChannels = make(map[string]Voucher)
	}
	if e.state.SettledInbound == nil {
		e.state.SettledInbound = make(map[string]uint64)
	}
	return e.saveStateLocked()
}

func (e *Engine) saveStateLocked() error {
	if err := os.MkdirAll(e.dataDir, 0o755); err != nil {
		return err
	}
	b, err := json.MarshalIndent(e.state, "", "  ")
	if err != nil {
		return err
	}
	tmp := e.statePath + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, e.statePath)
}

func (e *Engine) saveKeysLocked() error {
	if err := os.MkdirAll(e.dataDir, 0o755); err != nil {
		return err
	}
	b, err := json.MarshalIndent(e.keys, "", "  ")
	if err != nil {
		return err
	}
	tmp := e.keysPath + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, e.keysPath)
}

// Address returns this node's Ethereum address.
func (e *Engine) Address() string { return e.wallet.Address }

// Info returns public peer handshake metadata.
func (e *Engine) Info() NodeInfo {
	e.mu.Lock()
	defer e.mu.Unlock()
	var offered []string
	for name, o := range e.state.Offers {
		if o.ShareEnabled && (name == "demo" || e.keys[name] != "") {
			offered = append(offered, name)
		}
	}
	return NodeInfo{
		Address:                e.wallet.Address,
		ChainID:                e.state.ChainID,
		VaultAddress:           e.state.VaultAddress,
		OfferedProviders:       offered,
		MaxUnsettledPerPeerUSD: e.state.MaxUnsettledPerPeerUSD,
	}
}

// Overview returns sanitized local swap desk stats (zero API keys exposed).
func (e *Engine) Overview() Overview {
	e.mu.Lock()
	defer e.mu.Unlock()

	offers := make([]ProviderOffer, 0, len(e.state.Offers))
	for _, o := range e.state.Offers {
		o.HasKey = o.Provider == "demo" || e.keys[o.Provider] != ""
		offers = append(offers, o)
	}

	var earnedMicro, spentMicro uint64
	unsettledCount := 0
	for payer, v := range e.state.InboundChannels {
		earnedMicro += v.CumulativeAmount
		if v.CumulativeAmount > e.state.SettledInbound[payer] {
			unsettledCount++
		}
	}
	for _, v := range e.state.OutboundChannels {
		spentMicro += v.CumulativeAmount
	}

	earnedUSD := round4(float64(earnedMicro) / 1_000_000.0)
	spentUSD := round4(float64(spentMicro) / 1_000_000.0)

	// Return newest 30 ledger entries
	ledger := e.state.Ledger
	if len(ledger) > 30 {
		ledger = ledger[len(ledger)-30:]
	}
	rev := make([]LedgerEntry, len(ledger))
	for i := range ledger {
		rev[i] = ledger[len(ledger)-1-i]
	}

	return Overview{
		Address:                e.wallet.Address,
		ChainID:                e.state.ChainID,
		VaultAddress:           e.state.VaultAddress,
		MaxUnsettledPerPeerUSD: e.state.MaxUnsettledPerPeerUSD,
		Offers:                 offers,
		Peers:                  append([]Peer(nil), e.state.Peers...),
		EarnedMicroUSDC:        earnedMicro,
		SpentMicroUSDC:         spentMicro,
		EarnedUSD:              earnedUSD,
		SpentUSD:               spentUSD,
		NetUSD:                 round4(earnedUSD - spentUSD),
		UnsettledVouchersCount: unsettledCount,
		Ledger:                 rev,
	}
}

// ConfigureOfferInput sets a local provider API key (strictly local) and P2P share cap.
type ConfigureOfferInput struct {
	Provider     string  `json:"provider"`
	APIKey       string  `json:"api_key,omitempty"`
	ShareEnabled bool    `json:"share_enabled"`
	DailyCapUSD  float64 `json:"daily_cap_usd"`
}

func (e *Engine) ConfigureOffer(in ConfigureOfferInput) (ProviderOffer, error) {
	prov := strings.ToLower(strings.TrimSpace(in.Provider))
	if prov == "" {
		return ProviderOffer{}, errors.New("provider is required")
	}
	if in.DailyCapUSD <= 0 {
		in.DailyCapUSD = 10.0
	}

	e.mu.Lock()
	defer e.mu.Unlock()

	cur := e.state.Offers[prov]
	cur.Provider = prov
	cur.ShareEnabled = in.ShareEnabled
	cur.DailyCapUSD = in.DailyCapUSD
	if strings.TrimSpace(in.APIKey) != "" {
		k := strings.TrimSpace(in.APIKey)
		e.keys[prov] = k
		cur.KeyHint = maskKey(k)
		if err := e.saveKeysLocked(); err != nil {
			return ProviderOffer{}, err
		}
	}
	cur.HasKey = prov == "demo" || e.keys[prov] != ""
	e.state.Offers[prov] = cur
	if err := e.saveStateLocked(); err != nil {
		return ProviderOffer{}, err
	}
	return cur, nil
}

// ScanEnvKeys checks standard local environment variables (opt-in) without enabling sharing automatically.
func (e *Engine) ScanEnvKeys() []string {
	envMap := map[string]string{
		"openai":     "OPENAI_API_KEY",
		"anthropic":  "ANTHROPIC_API_KEY",
		"gemini":     "GEMINI_API_KEY",
		"openrouter": "OPENROUTER_API_KEY",
	}
	var found []string
	e.mu.Lock()
	defer e.mu.Unlock()
	for prov, envVar := range envMap {
		if val := strings.TrimSpace(os.Getenv(envVar)); val != "" {
			e.keys[prov] = val
			cur := e.state.Offers[prov]
			cur.Provider = prov
			if cur.DailyCapUSD <= 0 {
				cur.DailyCapUSD = 10.0
			}
			cur.HasKey = true
			cur.KeyHint = maskKey(val)
			e.state.Offers[prov] = cur
			found = append(found, prov)
		}
	}
	if len(found) > 0 {
		_ = e.saveKeysLocked()
		_ = e.saveStateLocked()
	}
	return found
}

// ConnectPeer fetches GET <endpoint>/api/swap/info and adds/updates the peer node.
func (e *Engine) ConnectPeer(ctx context.Context, endpoint, name string) (Peer, error) {
	ep := strings.TrimRight(strings.TrimSpace(endpoint), "/")
	if ep == "" {
		return Peer{}, errors.New("peer endpoint URL is required")
	}
	if !strings.HasPrefix(ep, "http://") && !strings.HasPrefix(ep, "https://") {
		ep = "http://" + ep
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, ep+"/api/swap/info", nil)
	if err != nil {
		return Peer{}, err
	}
	client := &http.Client{Timeout: 6 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return Peer{}, fmt.Errorf("failed to reach peer %s: %w", ep, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return Peer{}, fmt.Errorf("peer returned HTTP %d", resp.StatusCode)
	}
	var info NodeInfo
	if err := json.NewDecoder(resp.Body).Decode(&info); err != nil {
		return Peer{}, fmt.Errorf("invalid peer info: %w", err)
	}
	if strings.EqualFold(info.Address, e.wallet.Address) {
		return Peer{}, errors.New("cannot connect node to itself")
	}

	if strings.TrimSpace(name) == "" {
		name = "Peer " + info.Address[:8]
	}
	peer := Peer{
		ID:               normalizeAddress(info.Address),
		Name:             strings.TrimSpace(name),
		Endpoint:         ep,
		Address:          normalizeAddress(info.Address),
		OfferedProviders: info.OfferedProviders,
		LastSeenUnix:     time.Now().Unix(),
	}

	e.mu.Lock()
	defer e.mu.Unlock()
	replaced := false
	for i := range e.state.Peers {
		if e.state.Peers[i].Address == peer.Address || e.state.Peers[i].Endpoint == peer.Endpoint {
			e.state.Peers[i] = peer
			replaced = true
			break
		}
	}
	if !replaced {
		e.state.Peers = append(e.state.Peers, peer)
	}
	if err := e.saveStateLocked(); err != nil {
		return Peer{}, err
	}
	return peer, nil
}

// RemovePeer disconnects a peer by address or ID.
func (e *Engine) RemovePeer(id string) bool {
	e.mu.Lock()
	defer e.mu.Unlock()
	next := e.state.Peers[:0]
	removed := false
	for _, p := range e.state.Peers {
		if strings.EqualFold(p.ID, id) || strings.EqualFold(p.Address, id) {
			removed = true
			continue
		}
		next = append(next, p)
	}
	if removed {
		e.state.Peers = next
		_ = e.saveStateLocked()
	}
	return removed
}

// ExecuteAsProvider verifies a peer's EIP-712 cumulative voucher and runs the request using our local API key.
func (e *Engine) ExecuteAsProvider(ctx context.Context, req PeerExecRequest) (PeerExecResponse, error) {
	now := time.Now()
	recovered, err := VerifyVoucher(req.Voucher, now)
	if err != nil {
		return PeerExecResponse{}, fmt.Errorf("invalid voucher: %w", err)
	}
	if !strings.EqualFold(req.Voucher.Provider, e.wallet.Address) {
		return PeerExecResponse{}, errors.New("voucher provider does not match this node")
	}

	prov := ProviderForModel(req.Request.Model)

	e.mu.Lock()
	offer, ok := e.state.Offers[prov]
	apiKey := e.keys[prov]
	if !ok || !offer.ShareEnabled || (prov != "demo" && apiKey == "") {
		e.mu.Unlock()
		return PeerExecResponse{}, fmt.Errorf("provider %s is not shared on this node", prov)
	}

	// Reset daily served counter on new calendar day
	todayKey := now.Format("2006-01-02")
	if offer.LastDayKey != todayKey {
		offer.LastDayKey = todayKey
		offer.ServedTodayUSD = 0
	}
	if offer.ServedTodayUSD >= offer.DailyCapUSD {
		e.mu.Unlock()
		return PeerExecResponse{}, fmt.Errorf("daily cap ($%.2f) reached for %s", offer.DailyCapUSD, prov)
	}

	prev := e.state.InboundChannels[recovered]
	if req.Voucher.CumulativeAmount <= prev.CumulativeAmount {
		e.mu.Unlock()
		return PeerExecResponse{}, fmt.Errorf("non-monotonic voucher: %d <= %d", req.Voucher.CumulativeAmount, prev.CumulativeAmount)
	}
	deltaMicro := req.Voucher.CumulativeAmount - prev.CumulativeAmount
	unsettledMicro := req.Voucher.CumulativeAmount - e.state.SettledInbound[recovered]
	maxUnsettledMicro := uint64(e.state.MaxUnsettledPerPeerUSD * 1_000_000)
	if maxUnsettledMicro > 0 && unsettledMicro > maxUnsettledMicro {
		e.mu.Unlock()
		return PeerExecResponse{}, fmt.Errorf("unsettled channel limit ($%.2f) exceeded — settle on UnburnVault first", e.state.MaxUnsettledPerPeerUSD)
	}
	e.mu.Unlock()

	// Execute upstream LLM call locally (key never leaves this process)
	chatResp, err := executeUpstream(ctx, prov, apiKey, req.Request)
	if err != nil {
		return PeerExecResponse{}, err
	}
	actualMicro := ActualCostMicroUSDC(req.Request.Model, chatResp.Usage)

	e.mu.Lock()
	defer e.mu.Unlock()
	e.state.InboundChannels[recovered] = req.Voucher
	curOffer := e.state.Offers[prov]
	if curOffer.LastDayKey != todayKey {
		curOffer.LastDayKey = todayKey
		curOffer.ServedTodayUSD = 0
	}
	curOffer.ServedTodayUSD = round4(curOffer.ServedTodayUSD + float64(deltaMicro)/1_000_000.0)
	e.state.Offers[prov] = curOffer
	e.state.Ledger = append(e.state.Ledger, LedgerEntry{
		TimestampUnix: now.Unix(),
		Direction:     "earned",
		PeerAddress:   recovered,
		Provider:      prov,
		Model:         req.Request.Model,
		CostMicroUSDC: deltaMicro,
		CostUSD:       round4(float64(deltaMicro) / 1_000_000.0),
		Cumulative:    req.Voucher.CumulativeAmount,
		VoucherR:      req.Voucher.R,
	})
	_ = e.saveStateLocked()

	return PeerExecResponse{
		Response:            chatResp,
		ProviderAddress:     e.wallet.Address,
		ActualCostMicroUSDC: actualMicro,
		VoucherAccepted:     true,
	}, nil
}

// RouteChat serves POST /v1/chat/completions locally or by signing an EIP-712 voucher to a connected peer.
func (e *Engine) RouteChat(ctx context.Context, req ChatRequest, mode string) (RouteResult, error) {
	if strings.TrimSpace(req.Model) == "" {
		return RouteResult{}, errors.New("model is required")
	}
	prov := ProviderForModel(req.Model)
	mode = strings.ToLower(strings.TrimSpace(mode))
	if mode == "" {
		mode = "auto"
	}

	e.mu.Lock()
	localKey := e.keys[prov]
	hasLocal := localKey != "" || (prov == "demo" && mode == "local")
	e.mu.Unlock()

	if mode == "local" || (mode == "auto" && hasLocal) {
		resp, err := executeUpstream(ctx, prov, localKey, req)
		if err != nil {
			return RouteResult{}, err
		}
		costMicro := ActualCostMicroUSDC(req.Model, resp.Usage)
		costUSD := round4(float64(costMicro) / 1_000_000.0)
		e.mu.Lock()
		e.state.Ledger = append(e.state.Ledger, LedgerEntry{
			TimestampUnix: time.Now().Unix(),
			Direction:     "local",
			Provider:      prov,
			Model:         req.Model,
			CostMicroUSDC: costMicro,
			CostUSD:       costUSD,
		})
		_ = e.saveStateLocked()
		e.mu.Unlock()
		return RouteResult{Response: resp, Route: "local", Provider: prov, CostUSD: costUSD}, nil
	}

	// Route via a connected P2P peer offering `prov`
	peer, ok := e.findPeerForProvider(prov)
	if !ok {
		return RouteResult{}, fmt.Errorf("no local API key and no connected peer offering %q (add a peer in SWAP tab)", prov)
	}

	estMicro := EstimateRequestMicroUSDC(req)

	e.mu.Lock()
	prev := e.state.OutboundChannels[peer.Address]
	nextCum := prev.CumulativeAmount + estMicro
	chainID := e.state.ChainID
	vaultAddr := e.state.VaultAddress
	e.mu.Unlock()

	expiry := uint64(time.Now().Add(24 * time.Hour).Unix())
	voucher, err := e.wallet.SignVoucher(peer.Address, nextCum, expiry, chainID, vaultAddr)
	if err != nil {
		return RouteResult{}, fmt.Errorf("sign voucher: %w", err)
	}

	body, _ := json.Marshal(PeerExecRequest{Request: req, Voucher: voucher})
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, peer.Endpoint+"/api/swap/execute", bytes.NewReader(body))
	if err != nil {
		return RouteResult{}, err
	}
	httpReq.Header.Set("Content-Type", "application/json")

	client := &http.Client{Timeout: 65 * time.Second}
	httpResp, err := client.Do(httpReq)
	if err != nil {
		return RouteResult{}, fmt.Errorf("peer request failed: %w", err)
	}
	defer httpResp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(httpResp.Body, 4<<20))
	if httpResp.StatusCode != http.StatusOK {
		return RouteResult{}, fmt.Errorf("peer rejected swap (%d): %s", httpResp.StatusCode, strings.TrimSpace(string(raw)))
	}

	var execResp PeerExecResponse
	if err := json.Unmarshal(raw, &execResp); err != nil {
		return RouteResult{}, fmt.Errorf("invalid peer response: %w", err)
	}

	costUSD := round4(float64(estMicro) / 1_000_000.0)
	e.mu.Lock()
	e.state.OutboundChannels[peer.Address] = voucher
	e.state.Ledger = append(e.state.Ledger, LedgerEntry{
		TimestampUnix: time.Now().Unix(),
		Direction:     "spent",
		PeerAddress:   peer.Address,
		PeerEndpoint:  peer.Endpoint,
		Provider:      prov,
		Model:         req.Model,
		CostMicroUSDC: estMicro,
		CostUSD:       costUSD,
		Cumulative:    nextCum,
		VoucherR:      voucher.R,
	})
	_ = e.saveStateLocked()
	e.mu.Unlock()

	return RouteResult{
		Response:     execResp.Response,
		Route:        "peer",
		Provider:     prov,
		PeerAddress:  peer.Address,
		PeerEndpoint: peer.Endpoint,
		CostUSD:      costUSD,
		Voucher:      &voucher,
	}, nil
}

// ExportBatchSettlement returns verified EIP-712 settlement tuples ready for UnburnVault.batchSettle() on Base L2.
func (e *Engine) ExportBatchSettlement() []SettlementBatchItem {
	e.mu.Lock()
	defer e.mu.Unlock()
	items := make([]SettlementBatchItem, 0, len(e.state.InboundChannels))
	for payer, v := range e.state.InboundChannels {
		settled := e.state.SettledInbound[payer]
		if v.CumulativeAmount <= settled {
			continue
		}
		delta := v.CumulativeAmount - settled
		items = append(items, SettlementBatchItem{
			Payer:            v.Payer,
			CumulativeAmount: v.CumulativeAmount,
			DeltaMicroUSDC:   delta,
			DeltaUSD:         round4(float64(delta) / 1_000_000.0),
			Expiry:           v.Expiry,
			V:                v.V,
			R:                v.R,
			S:                v.S,
		})
	}
	return items
}

func (e *Engine) findPeerForProvider(prov string) (Peer, bool) {
	e.mu.Lock()
	defer e.mu.Unlock()
	for _, p := range e.state.Peers {
		for _, offered := range p.OfferedProviders {
			if strings.EqualFold(offered, prov) {
				return p, true
			}
		}
	}
	return Peer{}, false
}

func maskKey(k string) string {
	if len(k) <= 8 {
		return "****"
	}
	return k[:4] + "…" + k[len(k)-4:]
}

func round4(v float64) float64 { return math.Round(v*10000) / 10000 }
