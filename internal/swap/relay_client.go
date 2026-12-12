package swap

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/ArturInspector/unburn/internal/relay"
	"github.com/gorilla/websocket"
)

type relayClient struct {
	url       string
	ws        *websocket.Conn
	writeMu   sync.Mutex
	waitMu    sync.Mutex
	waiters   map[string]chan relay.Frame
	closed    chan struct{}
	closeOnce sync.Once
}

func (rc *relayClient) send(f relay.Frame) error {
	rc.writeMu.Lock()
	defer rc.writeMu.Unlock()
	_ = rc.ws.SetWriteDeadline(time.Now().Add(10 * time.Second))
	return rc.ws.WriteJSON(f)
}

func (rc *relayClient) close() {
	rc.closeOnce.Do(func() {
		close(rc.closed)
		_ = rc.ws.Close()
		rc.waitMu.Lock()
		for id, ch := range rc.waiters {
			close(ch)
			delete(rc.waiters, id)
		}
		rc.waitMu.Unlock()
	})
}

func normalizeRelayWSURL(raw string) string {
	u := strings.TrimSpace(raw)
	if u == "" {
		return ""
	}
	u = strings.TrimRight(u, "/")
	switch {
	case strings.HasPrefix(u, "https://"):
		u = "wss://" + strings.TrimPrefix(u, "https://")
	case strings.HasPrefix(u, "http://"):
		u = "ws://" + strings.TrimPrefix(u, "http://")
	case !strings.HasPrefix(u, "ws://") && !strings.HasPrefix(u, "wss://"):
		u = "ws://" + u
	}
	if !strings.HasSuffix(u, "/ws") {
		u += "/ws"
	}
	return u
}

func (e *Engine) ConnectRelay(relayURL string) error {
	trimmed := strings.TrimSpace(relayURL)
	e.mu.Lock()
	e.state.RelayURL = trimmed
	_ = e.saveStateLocked()
	e.mu.Unlock()

	e.relayMu.Lock()
	if e.relayConn != nil {
		e.relayConn.close()
		e.relayConn = nil
	}
	e.relayPeers = nil
	e.relayMu.Unlock()

	if trimmed == "" {
		return nil
	}

	wsURL := normalizeRelayWSURL(trimmed)
	dialer := websocket.Dialer{HandshakeTimeout: 8 * time.Second}
	ws, _, err := dialer.Dial(wsURL, nil)
	if err != nil {
		return fmt.Errorf("relay dial %s: %w", wsURL, err)
	}

	rc := &relayClient{
		url:     wsURL,
		ws:      ws,
		waiters: make(map[string]chan relay.Frame),
		closed:  make(chan struct{}),
	}

	e.relayMu.Lock()
	e.relayConn = rc
	e.relayMu.Unlock()

	if err := e.publishRelayRegister(); err != nil {
		rc.close()
		e.relayMu.Lock()
		if e.relayConn == rc {
			e.relayConn = nil
		}
		e.relayMu.Unlock()
		return err
	}

	go e.relayReadLoop(rc)
	go e.relayPingLoop(rc)
	go e.syncLocalJobsToRelay()
	return nil
}

func (e *Engine) AutoConnectRelay() {
	e.mu.Lock()
	u := e.state.RelayURL
	e.mu.Unlock()
	if u != "" {
		_ = e.ConnectRelay(u)
	}
}

func (e *Engine) publishRelayRegister() error {
	e.relayMu.Lock()
	rc := e.relayConn
	e.relayMu.Unlock()
	if rc == nil {
		return nil
	}
	info := e.Info()
	raw, err := json.Marshal(relay.NodeListing{
		Address:                info.Address,
		ChainID:                info.ChainID,
		VaultAddress:           info.VaultAddress,
		TrustMode:              info.TrustMode,
		OfferedProviders:       info.OfferedProviders,
		ProviderRates:          info.ProviderRates,
		MaxUnsettledPerPeerUSD: info.MaxUnsettledPerPeerUSD,
	})
	if err != nil {
		return err
	}
	return rc.send(relay.Frame{
		Type:    "register",
		From:    info.Address,
		Payload: raw,
	})
}

func (e *Engine) relayPingLoop(rc *relayClient) {
	ticker := time.NewTicker(25 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-rc.closed:
			return
		case <-ticker.C:
			if err := rc.send(relay.Frame{Type: "ping", ID: randHex(4)}); err != nil {
				rc.close()
				return
			}
		}
	}
}

func (e *Engine) relayReadLoop(rc *relayClient) {
	defer func() {
		rc.close()
		e.relayMu.Lock()
		if e.relayConn == rc {
			e.relayConn = nil
			e.relayPeers = nil
		}
		e.relayMu.Unlock()
	}()

	for {
		var f relay.Frame
		if err := rc.ws.ReadJSON(&f); err != nil {
			return
		}
		switch f.Type {
		case "orderbook":
			var nodes []relay.NodeListing
			if json.Unmarshal(f.Payload, &nodes) == nil {
				peers := make([]Peer, 0, len(nodes))
				for _, n := range nodes {
					addr := normalizeAddress(n.Address)
					if strings.EqualFold(addr, e.wallet.Address) {
						continue
					}
					peers = append(peers, Peer{
						ID:               addr,
						Name:             "Relay " + addr[:8],
						Endpoint:         "relay://" + addr,
						Address:          addr,
						OfferedProviders: n.OfferedProviders,
						ProviderRates:    n.ProviderRates,
						TrustMode:        n.TrustMode,
						ViaRelay:         true,
						LastSeenUnix:     time.Now().Unix(),
					})
				}
				e.relayMu.Lock()
				e.relayPeers = peers
				e.relayMu.Unlock()
			}
		case "job_board":
			var rawJobs []json.RawMessage
			if json.Unmarshal(f.Payload, &rawJobs) == nil {
				e.ingestRelayJobs(rawJobs)
			}
		case "rpc_req":
			go e.handleInboundRelayRPC(rc, f)
		case "rpc_resp":
			rc.waitMu.Lock()
			ch, ok := rc.waiters[f.ID]
			if ok {
				delete(rc.waiters, f.ID)
			}
			rc.waitMu.Unlock()
			if ok {
				select {
				case ch <- f:
				default:
				}
			}
		}
	}
}

func (e *Engine) handleInboundRelayRPC(rc *relayClient, f relay.Frame) {
	respFrame := relay.Frame{
		Type:   "rpc_resp",
		ID:     f.ID,
		From:   e.wallet.Address,
		To:     f.From,
		Method: f.Method,
	}

	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()

	switch f.Method {
	case "execute":
		var req PeerExecRequest
		if err := json.Unmarshal(f.Payload, &req); err != nil {
			respFrame.Error = "invalid execute payload"
		} else if res, err := e.ExecuteAsProvider(ctx, req); err != nil {
			respFrame.Error = err.Error()
		} else {
			b, _ := json.Marshal(res)
			respFrame.Payload = b
		}
	case "finalize":
		var req PeerFinalizeRequest
		if err := json.Unmarshal(f.Payload, &req); err != nil {
			respFrame.Error = "invalid finalize payload"
		} else if res, err := e.FinalizeAsProvider(req); err != nil {
			respFrame.Error = err.Error()
		} else {
			b, _ := json.Marshal(res)
			respFrame.Payload = b
		}
	default:
		respFrame.Error = "unsupported method"
	}

	_ = rc.send(respFrame)
}

func (e *Engine) callRelayRPC(ctx context.Context, targetAddr, method string, reqBody any, out any) error {
	e.relayMu.Lock()
	rc := e.relayConn
	e.relayMu.Unlock()
	if rc == nil {
		return errors.New("not connected to relay")
	}

	raw, err := json.Marshal(reqBody)
	if err != nil {
		return err
	}
	id := "rpc_" + randHex(6)
	ch := make(chan relay.Frame, 1)

	rc.waitMu.Lock()
	rc.waiters[id] = ch
	rc.waitMu.Unlock()

	err = rc.send(relay.Frame{
		Type:    "rpc_req",
		ID:      id,
		From:    e.wallet.Address,
		To:      normalizeAddress(targetAddr),
		Method:  method,
		Payload: raw,
	})
	if err != nil {
		rc.waitMu.Lock()
		delete(rc.waiters, id)
		rc.waitMu.Unlock()
		return err
	}

	select {
	case <-ctx.Done():
		rc.waitMu.Lock()
		delete(rc.waiters, id)
		rc.waitMu.Unlock()
		return ctx.Err()
	case <-rc.closed:
		return errors.New("relay connection closed")
	case resp, ok := <-ch:
		if !ok {
			return errors.New("relay closed while waiting for response")
		}
		if resp.Error != "" {
			return errors.New(resp.Error)
		}
		if out != nil && len(resp.Payload) > 0 {
			return json.Unmarshal(resp.Payload, out)
		}
		return nil
	}
}
