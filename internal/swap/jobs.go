package swap

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"sort"
	"strings"
	"time"

	"github.com/ArturInspector/unburn/internal/relay"
)

type JobIntent struct {
	ID               string   `json:"id"`
	Provider         string   `json:"provider"`
	Title            string   `json:"title"`
	Prompt           string   `json:"prompt"`
	Params           string   `json:"params,omitempty"`
	PayoutUSD        float64  `json:"payout_usd"`
	PayoutMicroUSDC  uint64   `json:"payout_micro_usdc"`
	Status           string   `json:"status"`
	Requester        string   `json:"requester"`
	ProviderAddr     string   `json:"provider_addr,omitempty"`
	ArtifactURL      string   `json:"artifact_url,omitempty"`
	ArtifactHash     string   `json:"artifact_hash,omitempty"`
	DeliveryNote     string   `json:"delivery_note,omitempty"`
	CreatedAtUnix    int64    `json:"created_at_unix"`
	ClaimExpiresUnix int64    `json:"claim_expires_unix,omitempty"`
	ExpiresAtUnix    int64    `json:"expires_at_unix"`
	UpdatedAtUnix    int64    `json:"updated_at_unix"`
	Version          int      `json:"version"`
	ReleaseVoucher   *Voucher `json:"release_voucher,omitempty"`
	LocalRole        string   `json:"local_role,omitempty"`
}

type CreateJobInput struct {
	Provider  string  `json:"provider"`
	Title     string  `json:"title"`
	Prompt    string  `json:"prompt"`
	Params    string  `json:"params,omitempty"`
	PayoutUSD float64 `json:"payout_usd"`
	TTLMin    int     `json:"ttl_min,omitempty"`
}

type DeliverJobInput struct {
	ArtifactURL  string `json:"artifact_url"`
	ArtifactHash string `json:"artifact_hash,omitempty"`
	DeliveryNote string `json:"delivery_note,omitempty"`
}

var allowedJobProviders = map[string]bool{
	"higgsfield": true,
	"runway":     true,
	"kling":      true,
	"midjourney": true,
	"suno":       true,
}

var blockedPromptTerms = []string{
	"csam",
	"child porn",
	"deepfake nsfw",
	"non-consensual nude",
	"bomb making",
	"terrorist attack",
}

func validateJobPrompt(prompt string) error {
	low := strings.ToLower(strings.TrimSpace(prompt))
	if len(low) < 6 {
		return errors.New("prompt must be at least 6 characters")
	}
	if len(low) > 2000 {
		return errors.New("prompt exceeds 2000 characters")
	}
	for _, term := range blockedPromptTerms {
		if strings.Contains(low, term) {
			return errors.New("prompt rejected by safety policy")
		}
	}
	return nil
}

func normalizeJobProvider(raw string) (string, error) {
	p := strings.ToLower(strings.TrimSpace(raw))
	if !allowedJobProviders[p] {
		return "", fmt.Errorf("unsupported job provider %q (use higgsfield, runway, kling, midjourney, suno)", raw)
	}
	return p, nil
}

func (e *Engine) refreshJobExpiriesLocked(now int64) {
	if e.state.Jobs == nil {
		e.state.Jobs = make(map[string]JobIntent)
		return
	}
	for id, j := range e.state.Jobs {
		changed := false
		if j.Status == "claimed" && j.ClaimExpiresUnix > 0 && now > j.ClaimExpiresUnix {
			j.Status = "open"
			j.ProviderAddr = ""
			j.ClaimExpiresUnix = 0
			j.UpdatedAtUnix = now
			changed = true
		}
		if j.Status == "open" && j.ExpiresAtUnix > 0 && now > j.ExpiresAtUnix {
			j.Status = "expired"
			j.UpdatedAtUnix = now
			changed = true
		}
		if changed {
			e.state.Jobs[id] = j
		}
	}
}

func (e *Engine) annotateJobRole(j JobIntent) JobIntent {
	switch {
	case strings.EqualFold(j.Requester, e.wallet.Address):
		j.LocalRole = "requester"
	case j.ProviderAddr != "" && strings.EqualFold(j.ProviderAddr, e.wallet.Address):
		j.LocalRole = "provider"
	default:
		j.LocalRole = "market"
	}
	return j
}

func (e *Engine) ListJobs() []JobIntent {
	e.mu.Lock()
	now := time.Now().Unix()
	e.refreshJobExpiriesLocked(now)
	out := make([]JobIntent, 0, len(e.state.Jobs))
	for _, j := range e.state.Jobs {
		out = append(out, e.annotateJobRole(j))
	}
	e.mu.Unlock()

	sort.Slice(out, func(i, j int) bool {
		if out[i].Status == "open" && out[j].Status != "open" {
			return true
		}
		if out[i].Status != "open" && out[j].Status == "open" {
			return false
		}
		return out[i].UpdatedAtUnix > out[j].UpdatedAtUnix
	})
	return out
}

func (e *Engine) broadcastJob(j JobIntent) {
	e.relayMu.Lock()
	rc := e.relayConn
	e.relayMu.Unlock()
	if rc == nil {
		return
	}
	raw, err := json.Marshal(j)
	if err != nil {
		return
	}
	_ = rc.send(relay.Frame{
		Type:    "job_upsert",
		From:    e.wallet.Address,
		Payload: raw,
	})
}

func (e *Engine) syncLocalJobsToRelay() {
	e.mu.Lock()
	jobs := make([]JobIntent, 0, len(e.state.Jobs))
	for _, j := range e.state.Jobs {
		if j.Status == "open" || j.Status == "claimed" || j.Status == "delivered" || j.Status == "released" {
			jobs = append(jobs, j)
		}
	}
	e.mu.Unlock()
	for _, j := range jobs {
		e.broadcastJob(j)
	}
}

func (e *Engine) CreateJob(in CreateJobInput) (JobIntent, error) {
	prov, err := normalizeJobProvider(in.Provider)
	if err != nil {
		return JobIntent{}, err
	}
	if err := validateJobPrompt(in.Prompt); err != nil {
		return JobIntent{}, err
	}
	if in.PayoutUSD < 0.05 || in.PayoutUSD > 100.0 {
		return JobIntent{}, errors.New("payout_usd must be between 0.05 and 100.00")
	}
	ttlMin := in.TTLMin
	if ttlMin <= 0 {
		ttlMin = 60
	}
	if ttlMin > 1440 {
		ttlMin = 1440
	}
	title := strings.TrimSpace(in.Title)
	if title == "" {
		p := strings.TrimSpace(in.Prompt)
		if len(p) > 48 {
			title = p[:48] + "..."
		} else {
			title = p
		}
	}
	now := time.Now().Unix()
	micro := uint64(math.Round(in.PayoutUSD * 1_000_000))
	job := JobIntent{
		ID:              "job_" + randHex(6),
		Provider:        prov,
		Title:           title,
		Prompt:          strings.TrimSpace(in.Prompt),
		Params:          strings.TrimSpace(in.Params),
		PayoutUSD:       round4(float64(micro) / 1_000_000.0),
		PayoutMicroUSDC: micro,
		Status:          "open",
		Requester:       e.wallet.Address,
		CreatedAtUnix:   now,
		ExpiresAtUnix:   now + int64(ttlMin*60),
		UpdatedAtUnix:   now,
		Version:         1,
	}

	e.mu.Lock()
	if e.state.Jobs == nil {
		e.state.Jobs = make(map[string]JobIntent)
	}
	e.state.Jobs[job.ID] = job
	err = e.saveStateLocked()
	e.mu.Unlock()
	if err != nil {
		return JobIntent{}, err
	}
	e.broadcastJob(job)
	return e.annotateJobRole(job), nil
}

func (e *Engine) ClaimJob(jobID string) (JobIntent, error) {
	id := strings.TrimSpace(jobID)
	e.mu.Lock()
	now := time.Now().Unix()
	e.refreshJobExpiriesLocked(now)
	job, ok := e.state.Jobs[id]
	if !ok {
		e.mu.Unlock()
		return JobIntent{}, errors.New("job not found")
	}
	if job.Status != "open" {
		e.mu.Unlock()
		return JobIntent{}, fmt.Errorf("job cannot be claimed in status %q", job.Status)
	}
	if strings.EqualFold(job.Requester, e.wallet.Address) {
		e.mu.Unlock()
		return JobIntent{}, errors.New("cannot claim your own job")
	}
	job.Status = "claimed"
	job.ProviderAddr = e.wallet.Address
	job.ClaimExpiresUnix = now + 15*60
	job.UpdatedAtUnix = now
	job.Version++
	e.state.Jobs[id] = job
	err := e.saveStateLocked()
	e.mu.Unlock()
	if err != nil {
		return JobIntent{}, err
	}
	e.broadcastJob(job)
	return e.annotateJobRole(job), nil
}

func (e *Engine) DeliverJob(jobID string, in DeliverJobInput) (JobIntent, error) {
	id := strings.TrimSpace(jobID)
	artURL := strings.TrimSpace(in.ArtifactURL)
	if !strings.HasPrefix(artURL, "https://") && !strings.HasPrefix(artURL, "http://") {
		return JobIntent{}, errors.New("artifact_url must start with http:// or https://")
	}
	artHash := strings.TrimSpace(in.ArtifactHash)
	if artHash == "" {
		sum := sha256.Sum256([]byte(id + "|" + artURL))
		artHash = "sha256:" + hex.EncodeToString(sum[:])
	}

	e.mu.Lock()
	now := time.Now().Unix()
	e.refreshJobExpiriesLocked(now)
	job, ok := e.state.Jobs[id]
	if !ok {
		e.mu.Unlock()
		return JobIntent{}, errors.New("job not found")
	}
	if job.Status != "claimed" {
		e.mu.Unlock()
		return JobIntent{}, fmt.Errorf("job cannot be delivered in status %q", job.Status)
	}
	if !strings.EqualFold(job.ProviderAddr, e.wallet.Address) {
		e.mu.Unlock()
		return JobIntent{}, errors.New("only the claiming provider can deliver this job")
	}
	job.Status = "delivered"
	job.ArtifactURL = artURL
	job.ArtifactHash = artHash
	job.DeliveryNote = strings.TrimSpace(in.DeliveryNote)
	job.UpdatedAtUnix = now
	job.Version++
	e.state.Jobs[id] = job
	err := e.saveStateLocked()
	e.mu.Unlock()
	if err != nil {
		return JobIntent{}, err
	}
	e.broadcastJob(job)
	return e.annotateJobRole(job), nil
}

func (e *Engine) ReleaseJob(jobID string) (JobIntent, error) {
	id := strings.TrimSpace(jobID)
	e.mu.Lock()
	now := time.Now()
	e.refreshJobExpiriesLocked(now.Unix())
	job, ok := e.state.Jobs[id]
	if !ok {
		e.mu.Unlock()
		return JobIntent{}, errors.New("job not found")
	}
	if job.Status != "delivered" {
		e.mu.Unlock()
		return JobIntent{}, fmt.Errorf("job cannot be released in status %q", job.Status)
	}
	if !strings.EqualFold(job.Requester, e.wallet.Address) {
		e.mu.Unlock()
		return JobIntent{}, errors.New("only the job requester can release payment")
	}
	provAddr := normalizeAddress(job.ProviderAddr)
	if provAddr == "" {
		e.mu.Unlock()
		return JobIntent{}, errors.New("job has no provider address")
	}

	prevOut := e.state.OutboundChannels[provAddr]
	nextCum := prevOut.CumulativeAmount + job.PayoutMicroUSDC
	chainID := e.state.ChainID
	vaultAddr := e.state.VaultAddress
	e.mu.Unlock()

	voucher, err := e.wallet.SignVoucher(provAddr, nextCum, uint64(now.Add(30*24*time.Hour).Unix()), chainID, vaultAddr)
	if err != nil {
		return JobIntent{}, fmt.Errorf("sign release voucher: %w", err)
	}

	e.mu.Lock()
	job = e.state.Jobs[id]
	job.Status = "released"
	job.ReleaseVoucher = &voucher
	job.UpdatedAtUnix = now.Unix()
	job.Version++
	e.state.Jobs[id] = job
	e.state.OutboundChannels[provAddr] = voucher
	e.state.Ledger = append(e.state.Ledger, LedgerEntry{
		RequestID:     job.ID,
		TimestampUnix: now.Unix(),
		Direction:     "spent",
		Status:        "finalized",
		PeerAddress:   provAddr,
		Provider:      job.Provider,
		Model:         "credit-market:" + job.Provider,
		CostMicroUSDC: job.PayoutMicroUSDC,
		CostUSD:       job.PayoutUSD,
		Cumulative:    voucher.CumulativeAmount,
		VoucherR:      voucher.R,
	})
	err = e.saveStateLocked()
	e.mu.Unlock()
	if err != nil {
		return JobIntent{}, err
	}
	e.broadcastJob(job)
	return e.annotateJobRole(job), nil
}

func (e *Engine) CancelJob(jobID string) (JobIntent, error) {
	id := strings.TrimSpace(jobID)
	e.mu.Lock()
	now := time.Now().Unix()
	e.refreshJobExpiriesLocked(now)
	job, ok := e.state.Jobs[id]
	if !ok {
		e.mu.Unlock()
		return JobIntent{}, errors.New("job not found")
	}
	if !strings.EqualFold(job.Requester, e.wallet.Address) {
		e.mu.Unlock()
		return JobIntent{}, errors.New("only requester can cancel job")
	}
	if job.Status != "open" && job.Status != "expired" {
		e.mu.Unlock()
		return JobIntent{}, fmt.Errorf("cannot cancel job in status %q", job.Status)
	}
	job.Status = "cancelled"
	job.UpdatedAtUnix = now
	job.Version++
	e.state.Jobs[id] = job
	err := e.saveStateLocked()
	e.mu.Unlock()
	if err != nil {
		return JobIntent{}, err
	}
	e.broadcastJob(job)
	return e.annotateJobRole(job), nil
}

func (e *Engine) ingestRelayJobs(rawList []json.RawMessage) {
	now := time.Now()
	dirty := false
	e.mu.Lock()
	defer func() {
		if dirty {
			_ = e.saveStateLocked()
		}
		e.mu.Unlock()
	}()
	if e.state.Jobs == nil {
		e.state.Jobs = make(map[string]JobIntent)
	}
	for _, raw := range rawList {
		var incoming JobIntent
		if json.Unmarshal(raw, &incoming) != nil || incoming.ID == "" {
			continue
		}
		incoming.LocalRole = ""
		existing, exists := e.state.Jobs[incoming.ID]
		if exists && existing.Requester != "" && !strings.EqualFold(existing.Requester, incoming.Requester) {
			continue
		}
		if exists && incoming.Version < existing.Version {
			continue
		}
		if exists && incoming.Version == existing.Version && existing.UpdatedAtUnix > incoming.UpdatedAtUnix {
			continue
		}
		if exists && existing.Status == "released" && incoming.Status != "released" {
			continue
		}
		if incoming.Status == "released" && incoming.ReleaseVoucher != nil && strings.EqualFold(incoming.ProviderAddr, e.wallet.Address) {
			v := *incoming.ReleaseVoucher
			recovered, err := VerifyVoucher(v, now)
			if err != nil || !strings.EqualFold(recovered, incoming.Requester) || !strings.EqualFold(v.Provider, e.wallet.Address) {
				continue
			}
			prevIn := e.state.InboundChannels[recovered]
			if v.CumulativeAmount > prevIn.CumulativeAmount {
				e.state.InboundChannels[recovered] = v
				alreadyLogged := false
				for _, le := range e.state.Ledger {
					if le.RequestID == incoming.ID && le.Direction == "earned" {
						alreadyLogged = true
						break
					}
				}
				if !alreadyLogged {
					e.state.Ledger = append(e.state.Ledger, LedgerEntry{
						RequestID:     incoming.ID,
						TimestampUnix: now.Unix(),
						Direction:     "earned",
						Status:        "finalized",
						PeerAddress:   recovered,
						Provider:      incoming.Provider,
						Model:         "credit-market:" + incoming.Provider,
						CostMicroUSDC: incoming.PayoutMicroUSDC,
						CostUSD:       incoming.PayoutUSD,
						Cumulative:    v.CumulativeAmount,
						VoucherR:      v.R,
					})
				}
			}
		}
		e.state.Jobs[incoming.ID] = incoming
		dirty = true
	}
}
