package relay

import "encoding/json"

type NodeListing struct {
	Address                string             `json:"address"`
	ChainID                uint64             `json:"chain_id"`
	VaultAddress           string             `json:"vault_address"`
	TrustMode              string             `json:"trust_mode"`
	OfferedProviders       []string           `json:"offered_providers"`
	ProviderRates          map[string]float64 `json:"provider_rates"`
	MaxUnsettledPerPeerUSD float64            `json:"max_unsettled_per_peer_usd"`
	OnlineSinceUnix        int64              `json:"online_since_unix"`
}

type JobRecord struct {
	ID            string          `json:"id"`
	Version       int             `json:"version"`
	UpdatedAtUnix int64           `json:"updated_at_unix"`
	Data          json.RawMessage `json:"data"`
}

type Frame struct {
	Type    string          `json:"type"`
	ID      string          `json:"id,omitempty"`
	From    string          `json:"from,omitempty"`
	To      string          `json:"to,omitempty"`
	Method  string          `json:"method,omitempty"`
	Payload json.RawMessage `json:"payload,omitempty"`
	Error   string          `json:"error,omitempty"`
}
