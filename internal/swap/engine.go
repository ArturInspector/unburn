package swap

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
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
	RateMultiplier float64 `json:"rate_multiplier"` // e.g. 0.75 = 25% discount on expiring credits, 1.0 = par
	ServedTodayUSD float64 `json:"served_today_usd"`
	LastDayKey     string  `json:"last_day_key,omitempty"`
	HasKey         bool    `json:"has_key"`
	KeyHint        string  `json:"key_hint,omitempty"`
}

type Peer struct {
	ID               string             `json:"id"`
	Name             string             `json:"name"`
	Endpoint         string             `json:"endpoint"`
	Address          string             `json:"address"`
	OfferedProviders []string           `json:"offered_providers"`
	ProviderRates    map[string]float64 `json:"provider_rates,omitempty"`
	TrustMode        string             `json:"trust_mode,omitempty"`
	ViaRelay         bool               `json:"via_relay,omitempty"`
	LastSeenUnix     int64              `json:"last_seen_unix"`
}

// LedgerEntry logs an individual cryptographically signed P2P swap call with exact status.
type LedgerEntry struct {
	RequestID      string  `json:"request_id,omitempty"`
	TimestampUnix  int64   `json:"timestamp_unix"`
	Direction      string  `json:"direction"` // earned | spent | local
	Status         string  `json:"status"`    // preauth | finalized | local
	PeerAddress    string  `json:"peer_address,omitempty"`
	PeerEndpoint   string  `json:"peer_endpoint,omitempty"`
	Provider       string  `json:"provider"`
	Model          string  `json:"model"`
	RateMultiplier float64 `json:"rate_multiplier,omitempty"`
	CostMicroUSDC  uint64  `json:"cost_micro_usdc"`
	CostUSD        float64 `json:"cost_usd"`
	Cumulative     uint64  `json:"cumulative_amount,omitempty"`
	VoucherR       string  `json:"voucher_r,omitempty"`
}

type SwapState struct {
	ChainID                uint64                   `json:"chain_id"`
	VaultAddress           string                   `json:"vault_address"`
	TrustMode              string                   `json:"trust_mode"`
	BaseRPCURL             string                   `json:"base_rpc_url,omitempty"`
	RelayURL               string                   `json:"relay_url,omitempty"`
	MaxUnsettledPerPeerUSD float64                  `json:"max_unsettled_per_peer_usd"`
	Offers                 map[string]ProviderOffer `json:"offers"`
	Peers                  []Peer                   `json:"peers"`
	OutboundChannels       map[string]Voucher       `json:"outbound_channels"`
	InboundChannels        map[string]Voucher       `json:"inbound_channels"`
	SettledInbound         map[string]uint64        `json:"settled_inbound"`
	Ledger                 []LedgerEntry            `json:"ledger"`
	Jobs                   map[string]JobIntent     `json:"jobs,omitempty"`
}

// NodeInfo is publicly advertised at GET /api/swap/info so peers can discover rates & clearing mode.
type NodeInfo struct {
	Address                string             `json:"address"`
	ChainID                uint64             `json:"chain_id"`
	VaultAddress           string             `json:"vault_address"`
	TrustMode              string             `json:"trust_mode"`
	OfferedProviders       []string           `json:"offered_providers"`
	ProviderRates          map[string]float64 `json:"provider_rates"`
	MaxUnsettledPerPeerUSD float64            `json:"max_unsettled_per_peer_usd"`
}

type Overview struct {
	Address                string          `json:"address"`
	ChainID                uint64          `json:"chain_id"`
	VaultAddress           string          `json:"vault_address"`
	TrustMode              string          `json:"trust_mode"`
	BaseRPCURL             string          `json:"base_rpc_url"`
	RelayURL               string          `json:"relay_url,omitempty"`
	RelayConnected         bool            `json:"relay_connected"`
	MaxUnsettledPerPeerUSD float64         `json:"max_unsettled_per_peer_usd"`
	Offers                 []ProviderOffer `json:"offers"`
	Peers                  []Peer          `json:"peers"`
	EarnedMicroUSDC        uint64          `json:"earned_micro_usdc"`
	SpentMicroUSDC         uint64          `json:"spent_micro_usdc"`
	NettedOffChainMicro    uint64          `json:"netted_off_chain_micro"`
	EarnedUSD              float64         `json:"earned_usd"`
	SpentUSD               float64         `json:"spent_usd"`
	NettedOffChainUSD      float64         `json:"netted_off_chain_usd"`
	FeeSavedByNettingUSD   float64         `json:"fee_saved_by_netting_usd"`
	NetUSD                 float64         `json:"net_usd"`
	UnsettledVouchersCount int             `json:"unsettled_vouchers_count"`
	OpenJobsCount          int             `json:"open_jobs_count"`
	Ledger                 []LedgerEntry   `json:"ledger"`
}

// PeerExecRequest is Phase 1 (Pre-Auth + Execute) sent to POST /api/swap/execute.
type PeerExecRequest struct {
	RequestID string      `json:"request_id"`
	Request   ChatRequest `json:"request"`
	Voucher   Voucher     `json:"voucher"` // Phase-1 Pre-Auth voucher (ceiling)
}

// PeerExecResponse returns exact metered token usage so payer can sign Phase-2 exact FinalVoucher.
type PeerExecResponse struct {
	RequestID           string       `json:"request_id"`
	Response            ChatResponse `json:"response"`
	ProviderAddress     string       `json:"provider_address"`
	RateMultiplier      float64      `json:"rate_multiplier"`
	ActualCostMicroUSDC uint64       `json:"actual_cost_micro_usdc"`
	BaseCumulative      uint64       `json:"base_cumulative"`
	FinalizeRequired    bool         `json:"finalize_required"`
	VoucherAccepted     bool         `json:"voucher_accepted"`
}

// PeerFinalizeRequest is Phase 2 sent to POST /api/swap/finalize with exact metered EIP-712 voucher.
type PeerFinalizeRequest struct {
	RequestID    string  `json:"request_id"`
	FinalVoucher Voucher `json:"final_voucher"`
}

// PeerFinalizeResponse acknowledges exact metered channel commit.
type PeerFinalizeResponse struct {
	OK                  bool   `json:"ok"`
	RequestID           string `json:"request_id"`
	FinalizedCumulative uint64 `json:"finalized_cumulative"`
}

// RouteResult bundles the OpenAI-compatible response with routing/voucher metadata.
type RouteResult struct {
	RequestID      string       `json:"request_id,omitempty"`
	Response       ChatResponse `json:"response"`
	Route          string       `json:"route"` // local | peer
	Provider       string       `json:"provider"`
	PeerAddress    string       `json:"peer_address,omitempty"`
	PeerEndpoint   string       `json:"peer_endpoint,omitempty"`
	RateMultiplier float64      `json:"rate_multiplier,omitempty"`
	CostUSD        float64      `json:"cost_usd"`
	CostMicroUSDC  uint64       `json:"cost_micro_usdc"`
	Finalized      bool         `json:"finalized"`
	Voucher        *Voucher     `json:"voucher,omitempty"`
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

// BilateralNetPair matches UnburnVault.sol's netSettle() parameters for 0%-fee opposing debt cancellation.
type BilateralNetPair struct {
	Counterparty    string  `json:"counterparty"`
	CancelledMicro  uint64  `json:"cancelled_micro_usdc"`
	CancelledUSD    float64 `json:"cancelled_usd"`
	ResidualMicro   uint64  `json:"residual_micro_usdc"`
	ResidualUSD     float64 `json:"residual_usd"`
	InboundVoucher  Voucher `json:"inbound_voucher"`  // counterparty -> us
	OutboundVoucher Voucher `json:"outbound_voucher"` // us -> counterparty
}

// SettlementExport bundles single-direction and bilateral netting proofs for Base L2.
type SettlementExport struct {
	Contract          string                `json:"contract"`
	ChainID           uint64                `json:"chain_id"`
	Vault             string                `json:"vault"`
	Provider          string                `json:"provider"`
	SingleItems       []SettlementBatchItem `json:"items"`
	BilateralNetPairs []BilateralNetPair    `json:"bilateral_net_pairs"`
}

type pendingFinalization struct {
	RequestID      string
	Payer          string
	Provider       string
	Model          string
	RateMultiplier float64
	BaseCumulative uint64
	ExactCostMicro uint64
	PreAuthVoucher Voucher
	CachedResp     PeerExecResponse
	CreatedAt      time.Time
}

type Engine struct {
	mu         sync.Mutex
	dataDir    string
	statePath  string
	keysPath   string
	wallet     *Wallet
	oracle     BalanceOracle
	state      SwapState
	keys       map[string]string
	pending    map[string]pendingFinalization
	completed  map[string]PeerExecResponse
	relayMu    sync.Mutex
	relayConn  *relayClient
	relayPeers []Peer
}

// Open initializes the local swap wallet, clearing ledger, Base RPC oracle, and private key store.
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
		pending:   make(map[string]pendingFinalization),
		completed: make(map[string]PeerExecResponse),
	}
	if err := e.load(); err != nil {
		return nil, err
	}
	e.oracle = NewBaseRPCOracle(e.state.BaseRPCURL)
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
	if e.state.TrustMode == "" {
		e.state.TrustMode = "mutual_credit"
	}
	if e.state.BaseRPCURL == "" {
		e.state.BaseRPCURL = DefaultBaseRPCURL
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
	if e.state.Jobs == nil {
		e.state.Jobs = make(map[string]JobIntent)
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

// SetBalanceOracle overrides the Base L2 balance verifier (primarily for tests or custom RPCs).
func (e *Engine) SetBalanceOracle(o BalanceOracle) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.oracle = o
}

// UpdateConfigInput updates trust mode (mutual_credit vs trustless) and Base L2 RPC/Vault settings.
type UpdateConfigInput struct {
	TrustMode              string  `json:"trust_mode,omitempty"`
	BaseRPCURL             string  `json:"base_rpc_url,omitempty"`
	VaultAddress           string  `json:"vault_address,omitempty"`
	MaxUnsettledPerPeerUSD float64 `json:"max_unsettled_per_peer_usd,omitempty"`
}

func (e *Engine) UpdateConfig(in UpdateConfigInput) (Overview, error) {
	e.mu.Lock()
	if in.TrustMode == "mutual_credit" || in.TrustMode == "trustless" {
		e.state.TrustMode = in.TrustMode
	}
	if strings.TrimSpace(in.BaseRPCURL) != "" {
		e.state.BaseRPCURL = strings.TrimSpace(in.BaseRPCURL)
		e.oracle = NewBaseRPCOracle(e.state.BaseRPCURL)
	}
	if strings.TrimSpace(in.VaultAddress) != "" {
		e.state.VaultAddress = normalizeAddress(in.VaultAddress)
	}
	if in.MaxUnsettledPerPeerUSD > 0 {
		e.state.MaxUnsettledPerPeerUSD = in.MaxUnsettledPerPeerUSD
	}
	err := e.saveStateLocked()
	e.mu.Unlock()
	if err != nil {
		return Overview{}, err
	}
	_ = e.publishRelayRegister()
	return e.Overview(), nil
}

// Info returns public peer handshake metadata including per-provider market rates.
func (e *Engine) Info() NodeInfo {
	e.mu.Lock()
	defer e.mu.Unlock()
	var offered []string
	rates := make(map[string]float64)
	for name, o := range e.state.Offers {
		if o.ShareEnabled && (name == "demo" || e.keys[name] != "") {
			offered = append(offered, name)
			rates[name] = clampRate(o.RateMultiplier)
		}
	}
	return NodeInfo{
		Address:                e.wallet.Address,
		ChainID:                e.state.ChainID,
		VaultAddress:           e.state.VaultAddress,
		TrustMode:              e.state.TrustMode,
		OfferedProviders:       offered,
		ProviderRates:          rates,
		MaxUnsettledPerPeerUSD: e.state.MaxUnsettledPerPeerUSD,
	}
}

// Overview returns sanitized local swap desk stats with bilateral netting metrics.
func (e *Engine) Overview() Overview {
	e.mu.Lock()
	defer e.mu.Unlock()

	offers := make([]ProviderOffer, 0, len(e.state.Offers))
	for _, o := range e.state.Offers {
		o.HasKey = o.Provider == "demo" || e.keys[o.Provider] != ""
		o.RateMultiplier = clampRate(o.RateMultiplier)
		offers = append(offers, o)
	}

	var earnedMicro, spentMicro, nettedMicro uint64
	unsettledCount := 0
	for payer, inV := range e.state.InboundChannels {
		earnedMicro += inV.CumulativeAmount
		inUnsettled := uint64(0)
		if inV.CumulativeAmount > e.state.SettledInbound[payer] {
			inUnsettled = inV.CumulativeAmount - e.state.SettledInbound[payer]
			unsettledCount++
		}
		if outV, ok := e.state.OutboundChannels[payer]; ok && outV.CumulativeAmount > 0 && inUnsettled > 0 {
			if inUnsettled < outV.CumulativeAmount {
				nettedMicro += inUnsettled
			} else {
				nettedMicro += outV.CumulativeAmount
			}
		}
	}
	for _, outV := range e.state.OutboundChannels {
		spentMicro += outV.CumulativeAmount
	}

	earnedUSD := round4(float64(earnedMicro) / 1_000_000.0)
	spentUSD := round4(float64(spentMicro) / 1_000_000.0)
	nettedUSD := round4(float64(nettedMicro) / 1_000_000.0)

	ledger := e.state.Ledger
	if len(ledger) > 30 {
		ledger = ledger[len(ledger)-30:]
	}
	rev := make([]LedgerEntry, len(ledger))
	for i := range ledger {
		rev[i] = ledger[len(ledger)-1-i]
	}

	e.relayMu.Lock()
	relayConnected := e.relayConn != nil
	rPeers := append([]Peer(nil), e.relayPeers...)
	e.relayMu.Unlock()

	allPeers := append([]Peer(nil), e.state.Peers...)
	seen := make(map[string]bool, len(allPeers))
	for _, p := range allPeers {
		seen[p.Address] = true
	}
	for _, rp := range rPeers {
		if !seen[rp.Address] {
			allPeers = append(allPeers, rp)
		}
	}

	e.refreshJobExpiriesLocked(time.Now().Unix())
	openJobs := 0
	for _, j := range e.state.Jobs {
		if j.Status == "open" || j.Status == "claimed" || j.Status == "delivered" {
			openJobs++
		}
	}

	return Overview{
		Address:                e.wallet.Address,
		ChainID:                e.state.ChainID,
		VaultAddress:           e.state.VaultAddress,
		TrustMode:              e.state.TrustMode,
		BaseRPCURL:             e.state.BaseRPCURL,
		RelayURL:               e.state.RelayURL,
		RelayConnected:         relayConnected,
		MaxUnsettledPerPeerUSD: e.state.MaxUnsettledPerPeerUSD,
		Offers:                 offers,
		Peers:                  allPeers,
		EarnedMicroUSDC:        earnedMicro,
		SpentMicroUSDC:         spentMicro,
		NettedOffChainMicro:    nettedMicro,
		EarnedUSD:              earnedUSD,
		SpentUSD:               spentUSD,
		NettedOffChainUSD:      nettedUSD,
		FeeSavedByNettingUSD:   round4(nettedUSD * 0.01),
		NetUSD:                 round4(earnedUSD - spentUSD),
		UnsettledVouchersCount: unsettledCount,
		OpenJobsCount:          openJobs,
		Ledger:                 rev,
	}
}

// ConfigureOfferInput sets a local provider API key (strictly local), daily cap, and market rate multiplier.
type ConfigureOfferInput struct {
	Provider       string  `json:"provider"`
	APIKey         string  `json:"api_key,omitempty"`
	ShareEnabled   bool    `json:"share_enabled"`
	DailyCapUSD    float64 `json:"daily_cap_usd"`
	RateMultiplier float64 `json:"rate_multiplier"`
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
	cur.RateMultiplier = clampRate(in.RateMultiplier)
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
	go func() { _ = e.publishRelayRegister() }()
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
			cur.RateMultiplier = clampRate(cur.RateMultiplier)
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

// ConnectPeer fetches GET <endpoint>/api/swap/info and registers the peer + its offered market rates.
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
		ProviderRates:    info.ProviderRates,
		TrustMode:        info.TrustMode,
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

// ExecuteAsProvider handles Phase 1: verifies EIP-712 Pre-Auth + on-chain balance (in trustless mode),
// executes locally, and returns exact metered token cost for Phase-2 finalization.
func (e *Engine) ExecuteAsProvider(ctx context.Context, req PeerExecRequest) (PeerExecResponse, error) {
	now := time.Now()
	if req.RequestID == "" {
		req.RequestID = "req_" + randHex(6)
	}

	// Idempotency check: duplicate request_id returns cached result without double-billing
	e.mu.Lock()
	if done, ok := e.completed[req.RequestID]; ok {
		e.mu.Unlock()
		return done, nil
	}
	if pend, ok := e.pending[req.RequestID]; ok {
		e.mu.Unlock()
		return pend.CachedResp, nil
	}
	e.mu.Unlock()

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
	trustMode := e.state.TrustMode
	vaultAddr := e.state.VaultAddress
	oracle := e.oracle
	if !ok || !offer.ShareEnabled || (prov != "demo" && apiKey == "") {
		e.mu.Unlock()
		return PeerExecResponse{}, fmt.Errorf("provider %s is not shared on this node", prov)
	}
	rate := clampRate(offer.RateMultiplier)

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
	settledOnChain := e.state.SettledInbound[recovered]
	unsettledMicro := req.Voucher.CumulativeAmount - settledOnChain
	bilateralCreditMicro := e.state.OutboundChannels[recovered].CumulativeAmount
	maxUnsettledMicro := uint64(e.state.MaxUnsettledPerPeerUSD * 1_000_000)
	e.mu.Unlock()

	netExposureMicro := uint64(0)
	if unsettledMicro > bilateralCreditMicro {
		netExposureMicro = unsettledMicro - bilateralCreditMicro
	}

	if trustMode == "trustless" {
		if netExposureMicro > 0 {
			if oracle == nil {
				return PeerExecResponse{}, errors.New("trustless mode requires Base L2 RPC balance oracle")
			}
			freeBal, err := oracle.FreeBalance(ctx, vaultAddr, recovered)
			if err != nil {
				return PeerExecResponse{}, fmt.Errorf("failed to verify on-chain freeBalance: %w", err)
			}
			if onChainSettled, err := oracle.ChannelSettled(ctx, vaultAddr, recovered, e.wallet.Address); err == nil && onChainSettled > settledOnChain {
				settledOnChain = onChainSettled
				if req.Voucher.CumulativeAmount > settledOnChain {
					unsettledMicro = req.Voucher.CumulativeAmount - settledOnChain
				} else {
					unsettledMicro = 0
				}
				if unsettledMicro > bilateralCreditMicro {
					netExposureMicro = unsettledMicro - bilateralCreditMicro
				} else {
					netExposureMicro = 0
				}
			}
			if netExposureMicro > freeBal {
				return PeerExecResponse{}, fmt.Errorf(
					"insufficient on-chain freeBalance: need %d microUSDC, payer has %d in UnburnVault",
					netExposureMicro, freeBal,
				)
			}
		}
	} else if maxUnsettledMicro > 0 && netExposureMicro > maxUnsettledMicro {
		return PeerExecResponse{}, fmt.Errorf("unsettled mutual-credit limit ($%.2f) exceeded — settle on UnburnVault first", e.state.MaxUnsettledPerPeerUSD)
	}

	// Execute upstream LLM call locally (API key never leaves this process)
	chatResp, err := executeUpstream(ctx, prov, apiKey, req.Request)
	if err != nil {
		return PeerExecResponse{}, err
	}
	actualMicro := ActualCostMicroUSDC(req.Request.Model, chatResp.Usage, rate)
	preAuthDelta := req.Voucher.CumulativeAmount - prev.CumulativeAmount

	execResp := PeerExecResponse{
		RequestID:           req.RequestID,
		Response:            chatResp,
		ProviderAddress:     e.wallet.Address,
		RateMultiplier:      rate,
		ActualCostMicroUSDC: actualMicro,
		BaseCumulative:      prev.CumulativeAmount,
		FinalizeRequired:    true,
		VoucherAccepted:     true,
	}

	// Store Pre-Auth voucher provisionally as anti-ghost collateral; Phase-2 FinalizeAsProvider replaces it with exact cost
	e.mu.Lock()
	defer e.mu.Unlock()
	e.state.SettledInbound[recovered] = settledOnChain
	e.state.InboundChannels[recovered] = req.Voucher
	curOffer := e.state.Offers[prov]
	if curOffer.LastDayKey != todayKey {
		curOffer.LastDayKey = todayKey
		curOffer.ServedTodayUSD = 0
	}
	curOffer.ServedTodayUSD = round4(curOffer.ServedTodayUSD + float64(preAuthDelta)/1_000_000.0)
	e.state.Offers[prov] = curOffer
	e.state.Ledger = append(e.state.Ledger, LedgerEntry{
		RequestID:      req.RequestID,
		TimestampUnix:  now.Unix(),
		Direction:      "earned",
		Status:         "preauth",
		PeerAddress:    recovered,
		Provider:       prov,
		Model:          req.Request.Model,
		RateMultiplier: rate,
		CostMicroUSDC:  actualMicro,
		CostUSD:        round4(float64(actualMicro) / 1_000_000.0),
		Cumulative:     req.Voucher.CumulativeAmount,
		VoucherR:       req.Voucher.R,
	})
	e.pending[req.RequestID] = pendingFinalization{
		RequestID:      req.RequestID,
		Payer:          recovered,
		Provider:       prov,
		Model:          req.Request.Model,
		RateMultiplier: rate,
		BaseCumulative: prev.CumulativeAmount,
		ExactCostMicro: actualMicro,
		PreAuthVoucher: req.Voucher,
		CachedResp:     execResp,
		CreatedAt:      now,
	}
	_ = e.saveStateLocked()
	return execResp, nil
}

// FinalizeAsProvider handles Phase 2: verifies payer's exact metered EIP-712 voucher and releases excess Pre-Auth hold.
func (e *Engine) FinalizeAsProvider(req PeerFinalizeRequest) (PeerFinalizeResponse, error) {
	if req.RequestID == "" {
		return PeerFinalizeResponse{}, errors.New("request_id is required")
	}

	e.mu.Lock()
	pend, ok := e.pending[req.RequestID]
	if !ok {
		if done, wasDone := e.completed[req.RequestID]; wasDone {
			cum := e.state.InboundChannels[normalizeAddress(req.FinalVoucher.Payer)].CumulativeAmount
			e.mu.Unlock()
			return PeerFinalizeResponse{OK: true, RequestID: done.RequestID, FinalizedCumulative: cum}, nil
		}
		e.mu.Unlock()
		return PeerFinalizeResponse{}, errors.New("unknown or already finalized request_id")
	}
	e.mu.Unlock()

	recovered, err := VerifyVoucher(req.FinalVoucher, time.Now())
	if err != nil {
		return PeerFinalizeResponse{}, fmt.Errorf("invalid final voucher: %w", err)
	}
	if !strings.EqualFold(recovered, pend.Payer) || !strings.EqualFold(req.FinalVoucher.Provider, e.wallet.Address) {
		return PeerFinalizeResponse{}, errors.New("final voucher party mismatch")
	}
	minExpected := pend.BaseCumulative + pend.ExactCostMicro
	if req.FinalVoucher.CumulativeAmount < minExpected {
		return PeerFinalizeResponse{}, fmt.Errorf("final voucher underpays exact metered cost: got %d, need >= %d", req.FinalVoucher.CumulativeAmount, minExpected)
	}

	e.mu.Lock()
	defer e.mu.Unlock()
	// Replace provisional Pre-Auth voucher with the exact metered FinalVoucher
	e.state.InboundChannels[recovered] = req.FinalVoucher

	// Adjust daily served counter from provisional pre-auth delta to exact metered delta
	preAuthDelta := pend.PreAuthVoucher.CumulativeAmount - pend.BaseCumulative
	exactDelta := req.FinalVoucher.CumulativeAmount - pend.BaseCumulative
	if o, exists := e.state.Offers[pend.Provider]; exists {
		adj := float64(int64(exactDelta)-int64(preAuthDelta)) / 1_000_000.0
		o.ServedTodayUSD = round4(math.Max(0, o.ServedTodayUSD+adj))
		e.state.Offers[pend.Provider] = o
	}

	for i := len(e.state.Ledger) - 1; i >= 0; i-- {
		if e.state.Ledger[i].RequestID == req.RequestID && e.state.Ledger[i].Direction == "earned" {
			e.state.Ledger[i].Status = "finalized"
			e.state.Ledger[i].CostMicroUSDC = exactDelta
			e.state.Ledger[i].CostUSD = round4(float64(exactDelta) / 1_000_000.0)
			e.state.Ledger[i].Cumulative = req.FinalVoucher.CumulativeAmount
			e.state.Ledger[i].VoucherR = req.FinalVoucher.R
			break
		}
	}

	e.completed[req.RequestID] = pend.CachedResp
	delete(e.pending, req.RequestID)
	_ = e.saveStateLocked()

	return PeerFinalizeResponse{
		OK:                  true,
		RequestID:           req.RequestID,
		FinalizedCumulative: req.FinalVoucher.CumulativeAmount,
	}, nil
}

// RouteChat serves POST /v1/chat/completions locally or via the cheapest connected P2P peer using 2-Phase Exact Metering.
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
		costMicro := ActualCostMicroUSDC(req.Model, resp.Usage, 1.0)
		costUSD := round4(float64(costMicro) / 1_000_000.0)
		e.mu.Lock()
		e.state.Ledger = append(e.state.Ledger, LedgerEntry{
			TimestampUnix:  time.Now().Unix(),
			Direction:      "local",
			Status:         "local",
			Provider:       prov,
			Model:          req.Model,
			RateMultiplier: 1.0,
			CostMicroUSDC:  costMicro,
			CostUSD:        costUSD,
		})
		_ = e.saveStateLocked()
		e.mu.Unlock()
		return RouteResult{Response: resp, Route: "local", Provider: prov, RateMultiplier: 1.0, CostUSD: costUSD, CostMicroUSDC: costMicro, Finalized: true}, nil
	}

	// Pick the cheapest connected P2P peer offering `prov`
	peer, peerRate, ok := e.findCheapestPeerForProvider(prov)
	if !ok {
		return RouteResult{}, fmt.Errorf("no local API key and no connected node offering %q (open EXCHANGE to connect)", prov)
	}

	reqID := "req_" + randHex(6)
	preAuthMicro := EstimatePreAuthMicroUSDC(req, peerRate)

	e.mu.Lock()
	prev := e.state.OutboundChannels[peer.Address]
	baseCum := prev.CumulativeAmount
	chainID := e.state.ChainID
	vaultAddr := e.state.VaultAddress
	e.mu.Unlock()

	expiry := uint64(time.Now().Add(24 * time.Hour).Unix())
	preAuthVoucher, err := e.wallet.SignVoucher(peer.Address, baseCum+preAuthMicro, expiry, chainID, vaultAddr)
	if err != nil {
		return RouteResult{}, fmt.Errorf("sign pre-auth voucher: %w", err)
	}

	var execResp PeerExecResponse
	execPayload := PeerExecRequest{RequestID: reqID, Request: req, Voucher: preAuthVoucher}
	viaRelay := strings.HasPrefix(peer.Endpoint, "relay://")
	client := &http.Client{Timeout: 65 * time.Second}

	if viaRelay {
		if err := e.callRelayRPC(ctx, peer.Address, "execute", execPayload, &execResp); err != nil {
			return RouteResult{}, fmt.Errorf("peer rejected swap via relay: %w", err)
		}
	} else {
		body, _ := json.Marshal(execPayload)
		httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, peer.Endpoint+"/api/swap/execute", bytes.NewReader(body))
		if err != nil {
			return RouteResult{}, err
		}
		httpReq.Header.Set("Content-Type", "application/json")
		httpResp, err := client.Do(httpReq)
		if err != nil {
			return RouteResult{}, fmt.Errorf("peer request failed: %w", err)
		}
		defer httpResp.Body.Close()
		raw, _ := io.ReadAll(io.LimitReader(httpResp.Body, 4<<20))
		if httpResp.StatusCode != http.StatusOK {
			return RouteResult{}, fmt.Errorf("peer rejected swap (%d): %s", httpResp.StatusCode, strings.TrimSpace(string(raw)))
		}
		if err := json.Unmarshal(raw, &execResp); err != nil {
			return RouteResult{}, fmt.Errorf("invalid peer response: %w", err)
		}
	}

	expectedMicro := ActualCostMicroUSDC(req.Model, execResp.Response.Usage, peerRate)
	billedMicro := execResp.ActualCostMicroUSDC
	if billedMicro == 0 {
		billedMicro = expectedMicro
	}
	if billedMicro > expectedMicro+200 {
		return RouteResult{}, fmt.Errorf("provider overcharge rejected: billed %d microUSDC, expected %d", billedMicro, expectedMicro)
	}

	finalVoucher := preAuthVoucher
	finalized := false
	committedMicro := preAuthMicro

	if execResp.FinalizeRequired {
		exactVoucher, signErr := e.wallet.SignVoucher(peer.Address, baseCum+billedMicro, expiry, chainID, vaultAddr)
		if signErr == nil {
			finPayload := PeerFinalizeRequest{RequestID: reqID, FinalVoucher: exactVoucher}
			if viaRelay {
				var finAck PeerFinalizeResponse
				if err := e.callRelayRPC(ctx, peer.Address, "finalize", finPayload, &finAck); err == nil && finAck.OK {
					finalVoucher = exactVoucher
					committedMicro = billedMicro
					finalized = true
				}
			} else {
				finBody, _ := json.Marshal(finPayload)
				finReq, _ := http.NewRequestWithContext(ctx, http.MethodPost, peer.Endpoint+"/api/swap/finalize", bytes.NewReader(finBody))
				finReq.Header.Set("Content-Type", "application/json")
				if finResp, fErr := client.Do(finReq); fErr == nil {
					_, _ = io.Copy(io.Discard, finResp.Body)
					finResp.Body.Close()
					if finResp.StatusCode == http.StatusOK {
						finalVoucher = exactVoucher
						committedMicro = billedMicro
						finalized = true
					}
				}
			}
		}
	}

	costUSD := round4(float64(committedMicro) / 1_000_000.0)
	status := "preauth"
	if finalized {
		status = "finalized"
	}

	e.mu.Lock()
	e.state.OutboundChannels[peer.Address] = finalVoucher
	e.state.Ledger = append(e.state.Ledger, LedgerEntry{
		RequestID:      reqID,
		TimestampUnix:  time.Now().Unix(),
		Direction:      "spent",
		Status:         status,
		PeerAddress:    peer.Address,
		PeerEndpoint:   peer.Endpoint,
		Provider:       prov,
		Model:          req.Model,
		RateMultiplier: peerRate,
		CostMicroUSDC:  committedMicro,
		CostUSD:        costUSD,
		Cumulative:     finalVoucher.CumulativeAmount,
		VoucherR:       finalVoucher.R,
	})
	_ = e.saveStateLocked()
	e.mu.Unlock()

	return RouteResult{
		RequestID:      reqID,
		Response:       execResp.Response,
		Route:          "peer",
		Provider:       prov,
		PeerAddress:    peer.Address,
		PeerEndpoint:   peer.Endpoint,
		RateMultiplier: peerRate,
		CostUSD:        costUSD,
		CostMicroUSDC:  committedMicro,
		Finalized:      finalized,
		Voucher:        &finalVoucher,
	}, nil
}

// ExportSettlement returns both single-direction batchSettle() items and bilateral netSettle() pairs.
func (e *Engine) ExportSettlement() SettlementExport {
	e.mu.Lock()
	defer e.mu.Unlock()

	items := make([]SettlementBatchItem, 0, len(e.state.InboundChannels))
	pairs := make([]BilateralNetPair, 0)

	for payer, inV := range e.state.InboundChannels {
		settled := e.state.SettledInbound[payer]
		if inV.CumulativeAmount <= settled {
			continue
		}
		delta := inV.CumulativeAmount - settled
		items = append(items, SettlementBatchItem{
			Payer:            inV.Payer,
			CumulativeAmount: inV.CumulativeAmount,
			DeltaMicroUSDC:   delta,
			DeltaUSD:         round4(float64(delta) / 1_000_000.0),
			Expiry:           inV.Expiry,
			V:                inV.V,
			R:                inV.R,
			S:                inV.S,
		})

		if outV, hasReverse := e.state.OutboundChannels[payer]; hasReverse && outV.CumulativeAmount > 0 {
			cancelled := delta
			if outV.CumulativeAmount < cancelled {
				cancelled = outV.CumulativeAmount
			}
			var residual uint64
			if delta > outV.CumulativeAmount {
				residual = delta - outV.CumulativeAmount
			} else {
				residual = outV.CumulativeAmount - delta
			}
			pairs = append(pairs, BilateralNetPair{
				Counterparty:    payer,
				CancelledMicro:  cancelled,
				CancelledUSD:    round4(float64(cancelled) / 1_000_000.0),
				ResidualMicro:   residual,
				ResidualUSD:     round4(float64(residual) / 1_000_000.0),
				InboundVoucher:  inV,
				OutboundVoucher: outV,
			})
		}
	}

	return SettlementExport{
		Contract:          "UnburnVault",
		ChainID:           e.state.ChainID,
		Vault:             e.state.VaultAddress,
		Provider:          e.wallet.Address,
		SingleItems:       items,
		BilateralNetPairs: pairs,
	}
}

func (e *Engine) findCheapestPeerForProvider(prov string) (Peer, float64, bool) {
	e.mu.Lock()
	directPeers := append([]Peer(nil), e.state.Peers...)
	e.mu.Unlock()

	e.relayMu.Lock()
	relayPeers := append([]Peer(nil), e.relayPeers...)
	e.relayMu.Unlock()

	all := append(directPeers, relayPeers...)
	var best Peer
	bestRate := math.MaxFloat64
	found := false

	for _, p := range all {
		for _, offered := range p.OfferedProviders {
			if strings.EqualFold(offered, prov) {
				rate := 1.0
				if p.ProviderRates != nil && p.ProviderRates[offered] > 0 {
					rate = clampRate(p.ProviderRates[offered])
				}
				if !found || rate < bestRate {
					best = p
					bestRate = rate
					found = true
				}
			}
		}
	}
	return best, bestRate, found
}

func maskKey(k string) string {
	if len(k) <= 8 {
		return "****"
	}
	return k[:4] + "…" + k[len(k)-4:]
}

func randHex(n int) string {
	b := make([]byte, n)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

func round4(v float64) float64 { return math.Round(v*10000) / 10000 }
