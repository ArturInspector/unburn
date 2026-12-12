package relay

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"math"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

type MarketSummary struct {
	ID             string  `json:"id"`
	Provider       string  `json:"provider"`
	Title          string  `json:"title"`
	Subtitle       string  `json:"subtitle"`
	Category       string  `json:"category"`
	Badge          string  `json:"badge"`
	BuyPriceCents  int     `json:"buy_price_cents"`
	SellPriceCents int     `json:"sell_price_cents"`
	DiscountPct    int     `json:"discount_pct"`
	Volume24hUSD   float64 `json:"volume_24h_usd"`
	LiquidityUSD   float64 `json:"liquidity_usd"`
	OpenOrders     int     `json:"open_orders"`
	OnlineNodes    int     `json:"online_nodes"`
	SettlementType string  `json:"settlement_type"`
}

type MarketOrder struct {
	ID            string  `json:"id"`
	MarketID      string  `json:"market_id"`
	Provider      string  `json:"provider"`
	Side          string  `json:"side"`
	Title         string  `json:"title"`
	Prompt        string  `json:"prompt,omitempty"`
	Params        string  `json:"params,omitempty"`
	AmountUSD     float64 `json:"amount_usd"`
	CreditValue   float64 `json:"credit_value_usd"`
	PriceCents    int     `json:"price_cents"`
	Status        string  `json:"status"`
	Maker         string  `json:"maker"`
	Taker         string  `json:"taker,omitempty"`
	ArtifactURL   string  `json:"artifact_url,omitempty"`
	Signature     string  `json:"signature,omitempty"`
	CreatedAtUnix int64   `json:"created_at_unix"`
	UpdatedAtUnix int64   `json:"updated_at_unix"`
	Source        string  `json:"source"`
}

type CreateOrderInput struct {
	MarketID   string  `json:"market_id"`
	Side       string  `json:"side"`
	AmountUSD  float64 `json:"amount_usd"`
	PriceCents int     `json:"price_cents"`
	Title      string  `json:"title,omitempty"`
	Prompt     string  `json:"prompt,omitempty"`
	Params     string  `json:"params,omitempty"`
	Trader     string  `json:"trader,omitempty"`
	Signature  string  `json:"signature,omitempty"`
}

type OrderActionInput struct {
	Trader      string `json:"trader,omitempty"`
	ArtifactURL string `json:"artifact_url,omitempty"`
}

type MarketTrade struct {
	ID            string  `json:"id"`
	MarketID      string  `json:"market_id"`
	Provider      string  `json:"provider"`
	Side          string  `json:"side"`
	AmountUSD     float64 `json:"amount_usd"`
	CreditValue   float64 `json:"credit_value_usd"`
	PriceCents    int     `json:"price_cents"`
	Maker         string  `json:"maker"`
	Taker         string  `json:"taker"`
	TimestampUnix int64   `json:"timestamp_unix"`
}

type marketPersisted struct {
	Orders []MarketOrder `json:"orders"`
	Trades []MarketTrade `json:"trades"`
}

var baseMarkets = []MarketSummary{
	{
		ID:             "higgsfield",
		Provider:       "higgsfield",
		Title:          "Higgsfield Video <-> OpenAI / Claude",
		Subtitle:       "Convert expiring video gen credits into liquid LLM API balance",
		Category:       "VIDEO",
		Badge:          "HF",
		BuyPriceCents:  78,
		SellPriceCents: 82,
		DiscountPct:    22,
		Volume24hUSD:   2480,
		LiquidityUSD:   940,
		SettlementType: "JOB ESCROW",
	},
	{
		ID:             "claude",
		Provider:       "claude",
		Title:          "Claude Max Quota <-> Higgsfield / GPT",
		Subtitle:       "Monetize unused 7-day Claude capacity at 0% bilateral netting fee",
		Category:       "CODE",
		Badge:          "CL",
		BuyPriceCents:  84,
		SellPriceCents: 88,
		DiscountPct:    16,
		Volume24hUSD:   4120,
		LiquidityUSD:   1850,
		SettlementType: "INSTANT /V1",
	},
	{
		ID:             "runway",
		Provider:       "runway",
		Title:          "Runway Gen-4 <-> Claude / GPT-5",
		Subtitle:       "Trade idle monthly video credits for coding and chat tokens",
		Category:       "VIDEO",
		Badge:          "RW",
		BuyPriceCents:  74,
		SellPriceCents: 79,
		DiscountPct:    26,
		Volume24hUSD:   1690,
		LiquidityUSD:   620,
		SettlementType: "JOB ESCROW",
	},
	{
		ID:             "openai",
		Provider:       "openai",
		Title:          "OpenAI / Codex API <-> Claude / Video",
		Subtitle:       "Instant metered /v1 clearing across GPT-5, o3, and Codex nodes",
		Category:       "API",
		Badge:          "OA",
		BuyPriceCents:  86,
		SellPriceCents: 90,
		DiscountPct:    14,
		Volume24hUSD:   3540,
		LiquidityUSD:   1420,
		SettlementType: "INSTANT /V1",
	},
	{
		ID:             "kling",
		Provider:       "kling",
		Title:          "Kling 2.0 Credits <-> OpenAI / Claude",
		Subtitle:       "Swap expiring Kling monthly renders into non-expiring Exchange credit",
		Category:       "VIDEO",
		Badge:          "KL",
		BuyPriceCents:  72,
		SellPriceCents: 77,
		DiscountPct:    28,
		Volume24hUSD:   980,
		LiquidityUSD:   410,
		SettlementType: "JOB ESCROW",
	},
	{
		ID:             "suno",
		Provider:       "suno",
		Title:          "Suno Audio <-> GPT-5 / Claude",
		Subtitle:       "Turn unused music generation quota into instant LLM balance",
		Category:       "AUDIO",
		Badge:          "SN",
		BuyPriceCents:  70,
		SellPriceCents: 75,
		DiscountPct:    30,
		Volume24hUSD:   640,
		LiquidityUSD:   290,
		SettlementType: "JOB ESCROW",
	},
}

func randomOrderHex(n int) string {
	b := make([]byte, n)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

func round2m(v float64) float64 {
	return math.Round(v*100) / 100
}

func (s *Server) initMarketStore(dataPath string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.marketPath = dataPath
	if s.orders == nil {
		s.orders = make(map[string]MarketOrder)
	}
	if dataPath != "" {
		if raw, err := os.ReadFile(dataPath); err == nil {
			var p marketPersisted
			if json.Unmarshal(raw, &p) == nil {
				for _, o := range p.Orders {
					s.orders[o.ID] = o
				}
				s.trades = p.Trades
			}
		}
	}
	if len(s.orders) == 0 {
		now := time.Now().Unix()
		seeds := []MarketOrder{
			{
				ID:            "ord_hf_01",
				MarketID:      "higgsfield",
				Provider:      "higgsfield",
				Side:          "buy",
				Title:         "5s anamorphic product reveal",
				Prompt:        "Matte black titanium earbuds rotating on wet basalt stone, warm rim light, 24fps",
				Params:        "5s 16:9 1080p",
				AmountUSD:     1.20,
				CreditValue:   1.54,
				PriceCents:    78,
				Status:        "open",
				Maker:         "0x7a1c...9f20",
				CreatedAtUnix: now - 420,
				UpdatedAtUnix: now - 420,
				Source:        "market",
			},
			{
				ID:            "ord_cl_01",
				MarketID:      "claude",
				Provider:      "claude",
				Side:          "sell",
				Title:         "Unused Claude Max 7D quota",
				Prompt:        "Instant /v1/chat/completions clearing via blind relay",
				AmountUSD:     12.60,
				CreditValue:   15.00,
				PriceCents:    84,
				Status:        "open",
				Maker:         "0x4e9b...31a4",
				CreatedAtUnix: now - 890,
				UpdatedAtUnix: now - 890,
				Source:        "market",
			},
			{
				ID:            "ord_rw_01",
				MarketID:      "runway",
				Provider:      "runway",
				Side:          "buy",
				Title:         "Gen-4 aerial fog sequence",
				Prompt:        "Slow drone glide above misty redwood canopy at dawn, golden volumetric rays",
				Params:        "10s 16:9",
				AmountUSD:     1.85,
				CreditValue:   2.50,
				PriceCents:    74,
				Status:        "open",
				Maker:         "0x92d0...11bc",
				CreatedAtUnix: now - 1250,
				UpdatedAtUnix: now - 1250,
				Source:        "market",
			},
			{
				ID:            "ord_oa_01",
				MarketID:      "openai",
				Provider:      "openai",
				Side:          "sell",
				Title:         "GPT-5 / o3 spare API tier",
				Prompt:        "Metered per-token EIP-712 clearing, 0% fee bilateral net",
				AmountUSD:     8.60,
				CreditValue:   10.00,
				PriceCents:    86,
				Status:        "open",
				Maker:         "0x3f88...c702",
				CreatedAtUnix: now - 1600,
				UpdatedAtUnix: now - 1600,
				Source:        "market",
			},
		}
		for _, o := range seeds {
			s.orders[o.ID] = o
		}
		s.trades = []MarketTrade{
			{
				ID:            "trd_01",
				MarketID:      "higgsfield",
				Provider:      "higgsfield",
				Side:          "buy",
				AmountUSD:     1.56,
				CreditValue:   2.00,
				PriceCents:    78,
				Maker:         "0x7a1c...9f20",
				Taker:         "0x2b14...e819",
				TimestampUnix: now - 180,
			},
			{
				ID:            "trd_02",
				MarketID:      "claude",
				Provider:      "claude",
				Side:          "sell",
				AmountUSD:     4.20,
				CreditValue:   5.00,
				PriceCents:    84,
				Maker:         "0x4e9b...31a4",
				Taker:         "0x9112...a5ce",
				TimestampUnix: now - 640,
			},
		}
		s.saveMarketLocked()
	}
}

func (s *Server) saveMarketLocked() {
	if s.marketPath == "" {
		return
	}
	_ = os.MkdirAll(filepath.Dir(s.marketPath), 0o755)
	orders := make([]MarketOrder, 0, len(s.orders))
	for _, o := range s.orders {
		orders = append(orders, o)
	}
	b, err := json.MarshalIndent(marketPersisted{Orders: orders, Trades: s.trades}, "", "  ")
	if err != nil {
		return
	}
	tmp := s.marketPath + ".tmp"
	if os.WriteFile(tmp, b, 0o600) == nil {
		_ = os.Rename(tmp, s.marketPath)
	}
}

func findBaseMarket(id string) (MarketSummary, bool) {
	k := strings.ToLower(strings.TrimSpace(id))
	for _, m := range baseMarkets {
		if m.ID == k || m.Provider == k {
			return m, true
		}
	}
	return MarketSummary{}, false
}

func (s *Server) MarketsSnapshot() map[string]any {
	s.mu.RLock()
	defer s.mu.RUnlock()

	markets := make([]MarketSummary, len(baseMarkets))
	copy(markets, baseMarkets)

	idx := make(map[string]int, len(markets))
	for i, m := range markets {
		idx[m.ID] = i
	}

	orders := make([]MarketOrder, 0, len(s.orders)+len(s.jobs))
	seen := make(map[string]bool)
	for _, o := range s.orders {
		seen[o.ID] = true
		orders = append(orders, o)
	}
	for _, rec := range s.jobs {
		var dj struct {
			ID            string  `json:"id"`
			Provider      string  `json:"provider"`
			Title         string  `json:"title"`
			Prompt        string  `json:"prompt"`
			Params        string  `json:"params"`
			PayoutUSD     float64 `json:"payout_usd"`
			Status        string  `json:"status"`
			Requester     string  `json:"requester"`
			ProviderAddr  string  `json:"provider_addr"`
			ArtifactURL   string  `json:"artifact_url"`
			CreatedAtUnix int64   `json:"created_at_unix"`
			UpdatedAtUnix int64   `json:"updated_at_unix"`
		}
		if json.Unmarshal(rec.Data, &dj) == nil && dj.ID != "" && !seen[dj.ID] {
			m, ok := findBaseMarket(dj.Provider)
			price := 80
			if ok {
				price = m.BuyPriceCents
			}
			orders = append(orders, MarketOrder{
				ID:            dj.ID,
				MarketID:      dj.Provider,
				Provider:      dj.Provider,
				Side:          "buy",
				Title:         dj.Title,
				Prompt:        dj.Prompt,
				Params:        dj.Params,
				AmountUSD:     dj.PayoutUSD,
				CreditValue:   round2m(dj.PayoutUSD / (float64(price) / 100.0)),
				PriceCents:    price,
				Status:        dj.Status,
				Maker:         dj.Requester,
				Taker:         dj.ProviderAddr,
				ArtifactURL:   dj.ArtifactURL,
				CreatedAtUnix: dj.CreatedAtUnix,
				UpdatedAtUnix: dj.UpdatedAtUnix,
				Source:        "daemon",
			})
		}
	}

	sort.Slice(orders, func(i, j int) bool {
		if orders[i].Status == "open" && orders[j].Status != "open" {
			return true
		}
		if orders[i].Status != "open" && orders[j].Status == "open" {
			return false
		}
		return orders[i].UpdatedAtUnix > orders[j].UpdatedAtUnix
	})

	bestBuy := make(map[string]int)
	bestSell := make(map[string]int)
	for _, o := range orders {
		if i, ok := idx[o.MarketID]; ok {
			if o.Status == "open" || o.Status == "claimed" || o.Status == "delivered" {
				markets[i].OpenOrders++
				markets[i].LiquidityUSD = round2m(markets[i].LiquidityUSD + o.AmountUSD)
				if o.Side == "buy" && o.PriceCents > 0 {
					if cur, seenBuy := bestBuy[o.MarketID]; !seenBuy || o.PriceCents > cur {
						bestBuy[o.MarketID] = o.PriceCents
					}
				}
				if o.Side == "sell" && o.PriceCents > 0 {
					if cur, seenSell := bestSell[o.MarketID]; !seenSell || o.PriceCents < cur {
						bestSell[o.MarketID] = o.PriceCents
					}
				}
			}
		}
	}
	for id, p := range bestBuy {
		if i, ok := idx[id]; ok {
			markets[i].BuyPriceCents = p
			markets[i].DiscountPct = 100 - p
		}
	}
	for id, p := range bestSell {
		if i, ok := idx[id]; ok {
			markets[i].SellPriceCents = p
		}
	}

	for _, c := range s.clients {
		for _, p := range c.listing.OfferedProviders {
			k := p
			if k == "anthropic" {
				k = "claude"
			}
			if i, ok := idx[k]; ok {
				markets[i].OnlineNodes++
			}
		}
	}

	for _, tr := range s.trades {
		if i, ok := idx[tr.MarketID]; ok {
			markets[i].Volume24hUSD = round2m(markets[i].Volume24hUSD + tr.AmountUSD)
		}
	}

	trades := append([]MarketTrade(nil), s.trades...)
	sort.Slice(trades, func(i, j int) bool {
		return trades[i].TimestampUnix > trades[j].TimestampUnix
	})
	if len(trades) > 25 {
		trades = trades[:25]
	}

	totalVol := 0.0
	totalOpen := 0
	for _, m := range markets {
		totalVol += m.Volume24hUSD
		totalOpen += m.OpenOrders
	}

	return map[string]any{
		"markets":      markets,
		"orders":       orders,
		"trades":       trades,
		"online_nodes": len(s.clients),
		"total_vol":    round2m(totalVol),
		"open_orders":  totalOpen,
	}
}

func (s *Server) broadcastMarketSnapshot() {
	raw, err := json.Marshal(s.MarketsSnapshot())
	if err != nil {
		return
	}
	s.broadcastFrame(Frame{Type: "market_update", Payload: raw})
}

func (s *Server) CreateOrder(in CreateOrderInput) (MarketOrder, error) {
	m, ok := findBaseMarket(in.MarketID)
	if !ok {
		return MarketOrder{}, errors.New("unknown market_id")
	}
	side := strings.ToLower(strings.TrimSpace(in.Side))
	if side != "buy" && side != "sell" {
		return MarketOrder{}, errors.New("side must be buy or sell")
	}
	if in.AmountUSD < 0.10 || in.AmountUSD > 5000 {
		return MarketOrder{}, errors.New("amount_usd must be between 0.10 and 5000")
	}
	price := in.PriceCents
	if price <= 0 {
		if side == "buy" {
			price = m.BuyPriceCents
		} else {
			price = m.SellPriceCents
		}
	}
	if price < 30 || price > 100 {
		return MarketOrder{}, errors.New("price_cents must be between 30 and 100")
	}
	trader := strings.TrimSpace(in.Trader)
	if trader == "" {
		trader = "web_" + randomOrderHex(3)
	}
	title := strings.TrimSpace(in.Title)
	if title == "" {
		if side == "buy" {
			title = "Buy " + strings.ToUpper(m.Provider) + " credits"
		} else {
			title = "Sell unused " + strings.ToUpper(m.Provider) + " quota"
		}
	}
	now := time.Now().Unix()
	order := MarketOrder{
		ID:            "ord_" + randomOrderHex(5),
		MarketID:      m.ID,
		Provider:      m.Provider,
		Side:          side,
		Title:         title,
		Prompt:        strings.TrimSpace(in.Prompt),
		Params:        strings.TrimSpace(in.Params),
		AmountUSD:     round2m(in.AmountUSD),
		CreditValue:   round2m(in.AmountUSD / (float64(price) / 100.0)),
		PriceCents:    price,
		Status:        "open",
		Maker:         trader,
		Signature:     strings.TrimSpace(in.Signature),
		CreatedAtUnix: now,
		UpdatedAtUnix: now,
		Source:        "web",
	}

	s.mu.Lock()
	s.orders[order.ID] = order
	if m.SettlementType == "JOB ESCROW" && side == "buy" {
		promptText := order.Prompt
		if promptText == "" {
			promptText = order.Title
		}
		if rawJob, err := json.Marshal(map[string]any{
			"id":                order.ID,
			"provider":          order.Provider,
			"title":             order.Title,
			"prompt":            promptText,
			"params":            order.Params,
			"payout_usd":        order.AmountUSD,
			"payout_micro_usdc": uint64(math.Round(order.AmountUSD * 1_000_000)),
			"status":            "open",
			"requester":         order.Maker,
			"created_at_unix":   now,
			"expires_at_unix":   now + 3600,
			"updated_at_unix":   now,
			"version":           1,
		}); err == nil {
			s.jobs[order.ID] = JobRecord{
				ID:            order.ID,
				Version:       1,
				UpdatedAtUnix: now,
				Data:          rawJob,
			}
		}
	}
	s.saveMarketLocked()
	s.mu.Unlock()

	s.broadcastMarketSnapshot()
	s.broadcastJobBoard()
	return order, nil
}

func (s *Server) HandleOrderAction(id, action string, in OrderActionInput) (MarketOrder, error) {
	trader := strings.TrimSpace(in.Trader)
	if trader == "" {
		trader = "web_" + randomOrderHex(3)
	}
	now := time.Now().Unix()

	s.mu.Lock()
	order, ok := s.orders[id]
	if !ok {
		if rec, hasJob := s.jobs[id]; hasJob {
			var dj struct {
				ID            string  `json:"id"`
				Provider      string  `json:"provider"`
				Title         string  `json:"title"`
				Prompt        string  `json:"prompt"`
				Params        string  `json:"params"`
				PayoutUSD     float64 `json:"payout_usd"`
				Status        string  `json:"status"`
				Requester     string  `json:"requester"`
				ProviderAddr  string  `json:"provider_addr"`
				ArtifactURL   string  `json:"artifact_url"`
				CreatedAtUnix int64   `json:"created_at_unix"`
				UpdatedAtUnix int64   `json:"updated_at_unix"`
			}
			if json.Unmarshal(rec.Data, &dj) == nil && dj.ID != "" {
				price := 80
				if m, okM := findBaseMarket(dj.Provider); okM {
					price = m.BuyPriceCents
				}
				order = MarketOrder{
					ID:            dj.ID,
					MarketID:      dj.Provider,
					Provider:      dj.Provider,
					Side:          "buy",
					Title:         dj.Title,
					Prompt:        dj.Prompt,
					Params:        dj.Params,
					AmountUSD:     dj.PayoutUSD,
					CreditValue:   round2m(dj.PayoutUSD / (float64(price) / 100.0)),
					PriceCents:    price,
					Status:        dj.Status,
					Maker:         dj.Requester,
					Taker:         dj.ProviderAddr,
					ArtifactURL:   dj.ArtifactURL,
					CreatedAtUnix: dj.CreatedAtUnix,
					UpdatedAtUnix: dj.UpdatedAtUnix,
					Source:        "daemon",
				}
				ok = true
			}
		}
	}
	if !ok {
		s.mu.Unlock()
		return MarketOrder{}, errors.New("order not found")
	}

	switch action {
	case "claim", "fill":
		if order.Status != "open" {
			s.mu.Unlock()
			return MarketOrder{}, errors.New("order is not open")
		}
		order.Taker = trader
		if order.Side == "sell" {
			order.Status = "released"
			s.trades = append(s.trades, MarketTrade{
				ID:            "trd_" + randomOrderHex(4),
				MarketID:      order.MarketID,
				Provider:      order.Provider,
				Side:          order.Side,
				AmountUSD:     order.AmountUSD,
				CreditValue:   order.CreditValue,
				PriceCents:    order.PriceCents,
				Maker:         order.Maker,
				Taker:         trader,
				TimestampUnix: now,
			})
		} else {
			order.Status = "claimed"
		}
	case "deliver":
		if order.Status != "claimed" {
			s.mu.Unlock()
			return MarketOrder{}, errors.New("order must be claimed first")
		}
		art := strings.TrimSpace(in.ArtifactURL)
		if !strings.HasPrefix(art, "http://") && !strings.HasPrefix(art, "https://") {
			s.mu.Unlock()
			return MarketOrder{}, errors.New("artifact_url must start with http:// or https://")
		}
		order.ArtifactURL = art
		order.Status = "delivered"
	case "release":
		if order.Status != "delivered" && order.Status != "claimed" {
			s.mu.Unlock()
			return MarketOrder{}, errors.New("order is not ready for settlement")
		}
		order.Status = "released"
		s.trades = append(s.trades, MarketTrade{
			ID:            "trd_" + randomOrderHex(4),
			MarketID:      order.MarketID,
			Provider:      order.Provider,
			Side:          order.Side,
			AmountUSD:     order.AmountUSD,
			CreditValue:   order.CreditValue,
			PriceCents:    order.PriceCents,
			Maker:         order.Maker,
			Taker:         order.Taker,
			TimestampUnix: now,
		})
	case "cancel":
		if order.Status != "open" {
			s.mu.Unlock()
			return MarketOrder{}, errors.New("only open orders can be cancelled")
		}
		order.Status = "cancelled"
	default:
		s.mu.Unlock()
		return MarketOrder{}, errors.New("unknown action")
	}

	order.UpdatedAtUnix = now
	s.orders[id] = order
	jobUpdated := false
	if rec, exists := s.jobs[id]; exists {
		var m map[string]any
		if json.Unmarshal(rec.Data, &m) == nil {
			m["status"] = order.Status
			m["provider_addr"] = order.Taker
			m["artifact_url"] = order.ArtifactURL
			m["updated_at_unix"] = now
			nextVer := rec.Version + 1
			m["version"] = nextVer
			if b, err := json.Marshal(m); err == nil {
				s.jobs[id] = JobRecord{
					ID:            id,
					Version:       nextVer,
					UpdatedAtUnix: now,
					Data:          b,
				}
				jobUpdated = true
			}
		}
	}
	s.saveMarketLocked()
	s.mu.Unlock()

	s.broadcastMarketSnapshot()
	if jobUpdated {
		s.broadcastJobBoard()
	}
	return order, nil
}

func (s *Server) AccountSummary(trader string) map[string]any {
	t := strings.ToLower(strings.TrimSpace(trader))
	s.mu.RLock()
	defer s.mu.RUnlock()

	var earned, spent, locked float64
	openCount := 0
	tradeCount := 0

	for _, tr := range s.trades {
		makerMatch := strings.EqualFold(tr.Maker, t)
		takerMatch := strings.EqualFold(tr.Taker, t)
		if !makerMatch && !takerMatch {
			continue
		}
		tradeCount++
		if tr.Side == "sell" {
			if makerMatch {
				earned += tr.AmountUSD
			} else {
				spent += tr.AmountUSD
			}
		} else {
			if takerMatch {
				earned += tr.AmountUSD
			} else {
				spent += tr.AmountUSD
			}
		}
	}
	for _, o := range s.orders {
		if (o.Status == "open" || o.Status == "claimed" || o.Status == "delivered") && strings.EqualFold(o.Maker, t) {
			openCount++
			if o.Side == "buy" {
				locked += o.AmountUSD
			}
		}
	}

	return map[string]any{
		"trader":       t,
		"earned_usd":   round2m(earned),
		"spent_usd":    round2m(spent),
		"locked_usd":   round2m(locked),
		"balance_usd":  round2m(earned - spent),
		"open_orders":  openCount,
		"trades_count": tradeCount,
	}
}

func (s *Server) registerMarketRoutes(mux *http.ServeMux) {
	mux.Handle("/logos/", http.FileServer(http.FS(logosFS)))
	s.registerSEORoutes(mux)
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = w.Write(marketHTML)
	})
	mux.HandleFunc("/api/markets", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, s.MarketsSnapshot())
	})
	mux.HandleFunc("/api/account", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, s.AccountSummary(r.URL.Query().Get("trader")))
	})
	mux.HandleFunc("/api/orders", func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case http.MethodGet:
			snap := s.MarketsSnapshot()
			writeJSON(w, http.StatusOK, map[string]any{"orders": snap["orders"], "trades": snap["trades"]})
		case http.MethodPost:
			var in CreateOrderInput
			if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
				writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid json"})
				return
			}
			order, err := s.CreateOrder(in)
			if err != nil {
				writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
				return
			}
			writeJSON(w, http.StatusCreated, order)
		default:
			writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "method not allowed"})
		}
	})
	mux.HandleFunc("/api/orders/", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "method not allowed"})
			return
		}
		rest := strings.TrimPrefix(r.URL.Path, "/api/orders/")
		parts := strings.Split(strings.Trim(rest, "/"), "/")
		if len(parts) != 2 {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "expected /api/orders/{id}/{action}"})
			return
		}
		var in OrderActionInput
		_ = json.NewDecoder(r.Body).Decode(&in)
		order, err := s.HandleOrderAction(parts[0], parts[1], in)
		if err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
			return
		}
		writeJSON(w, http.StatusOK, order)
	})
}
