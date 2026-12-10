package swap

import (
	"bytes"
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"math/big"
	"net/http"
	"os"
	"strings"
	"sync"
	"time"
)

const DefaultBaseRPCURL = "https://mainnet.base.org"

// BalanceOracle checks a payer's live non-withdrawing collateral and settled channel state in UnburnVault.sol.
type BalanceOracle interface {
	FreeBalance(ctx context.Context, vaultAddr, payer string) (uint64, error)
	ChannelSettled(ctx context.Context, vaultAddr, payer, provider string) (uint64, error)
}

type cachedBalance struct {
	val       uint64
	expiresAt time.Time
}

// BaseRPCOracle queries UnburnVault.sol via raw eth_call JSON-RPC with a short TTL cache (zero heavy SDKs).
type BaseRPCOracle struct {
	RPCURL string
	TTL    time.Duration
	client *http.Client

	mu    sync.Mutex
	cache map[string]cachedBalance
}

func NewBaseRPCOracle(rpcURL string) *BaseRPCOracle {
	if strings.TrimSpace(rpcURL) == "" {
		rpcURL = strings.TrimSpace(os.Getenv("UNBURN_BASE_RPC"))
	}
	if rpcURL == "" {
		rpcURL = DefaultBaseRPCURL
	}
	return &BaseRPCOracle{
		RPCURL: rpcURL,
		TTL:    30 * time.Second,
		client: &http.Client{Timeout: 5 * time.Second},
		cache:  make(map[string]cachedBalance),
	}
}

func (o *BaseRPCOracle) FreeBalance(ctx context.Context, vaultAddr, payer string) (uint64, error) {
	payerWord, err := abiAddress(payer)
	if err != nil {
		return 0, err
	}
	sel := keccak256([]byte("freeBalance(address)"))[:4]
	data := "0x" + hex.EncodeToString(append(sel, payerWord...))
	return o.ethCallUint64(ctx, "free:"+normalizeAddress(vaultAddr)+":"+normalizeAddress(payer), vaultAddr, data)
}

func (o *BaseRPCOracle) ChannelSettled(ctx context.Context, vaultAddr, payer, provider string) (uint64, error) {
	payerWord, err := abiAddress(payer)
	if err != nil {
		return 0, err
	}
	provWord, err := abiAddress(provider)
	if err != nil {
		return 0, err
	}
	sel := keccak256([]byte("channelSettled(address,address)"))[:4]
	buf := append(append(sel, payerWord...), provWord...)
	data := "0x" + hex.EncodeToString(buf)
	return o.ethCallUint64(ctx, "settled:"+normalizeAddress(vaultAddr)+":"+normalizeAddress(payer)+":"+normalizeAddress(provider), vaultAddr, data)
}

func (o *BaseRPCOracle) ethCallUint64(ctx context.Context, cacheKey, to, data string) (uint64, error) {
	now := time.Now()
	o.mu.Lock()
	if c, ok := o.cache[cacheKey]; ok && now.Before(c.expiresAt) {
		o.mu.Unlock()
		return c.val, nil
	}
	o.mu.Unlock()

	payload := map[string]any{
		"jsonrpc": "2.0",
		"id":      1,
		"method":  "eth_call",
		"params": []any{
			map[string]string{
				"to":   normalizeAddress(to),
				"data": data,
			},
			"latest",
		},
	}
	body, _ := json.Marshal(payload)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, o.RPCURL, bytes.NewReader(body))
	if err != nil {
		return 0, err
	}
	req.Header.Set("Content-Type", "application/json")

	resp, err := o.client.Do(req)
	if err != nil {
		return 0, fmt.Errorf("base rpc call failed: %w", err)
	}
	defer resp.Body.Close()

	var rpcResp struct {
		Result string `json:"result"`
		Error  *struct {
			Code    int    `json:"code"`
			Message string `json:"message"`
		} `json:"error"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&rpcResp); err != nil {
		return 0, err
	}
	if rpcResp.Error != nil {
		return 0, fmt.Errorf("rpc error %d: %s", rpcResp.Error.Code, rpcResp.Error.Message)
	}
	val, err := decodeUint64Hex(rpcResp.Result)
	if err != nil {
		return 0, err
	}

	o.mu.Lock()
	o.cache[cacheKey] = cachedBalance{val: val, expiresAt: now.Add(o.TTL)}
	o.mu.Unlock()
	return val, nil
}

func decodeUint64Hex(raw string) (uint64, error) {
	clean := strings.TrimPrefix(strings.TrimSpace(raw), "0x")
	if clean == "" {
		return 0, nil
	}
	bi, ok := new(big.Int).SetString(clean, 16)
	if !ok {
		return 0, errors.New("invalid hex uint256 from rpc")
	}
	if !bi.IsUint64() {
		return ^uint64(0), nil
	}
	return bi.Uint64(), nil
}
