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
	"strings"
	"time"

	"github.com/ArturInspector/unburn/internal/pricing"
)

// ChatMessage matches OpenAI /v1/chat/completions message format.
type ChatMessage struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

// ChatRequest matches OpenAI /v1/chat/completions request format.
type ChatRequest struct {
	Model       string        `json:"model"`
	Messages    []ChatMessage `json:"messages"`
	MaxTokens   int           `json:"max_tokens,omitempty"`
	Temperature *float64      `json:"temperature,omitempty"`
}

// ChatUsage reports exact token consumption returned by upstream LLM APIs.
type ChatUsage struct {
	PromptTokens     int64 `json:"prompt_tokens"`
	CompletionTokens int64 `json:"completion_tokens"`
	CacheReadTokens  int64 `json:"cache_read_tokens,omitempty"`
	TotalTokens      int64 `json:"total_tokens"`
}

// ChatChoice represents one assistant completion choice.
type ChatChoice struct {
	Index        int         `json:"index"`
	Message      ChatMessage `json:"message"`
	FinishReason string      `json:"finish_reason"`
}

// ChatResponse matches OpenAI /v1/chat/completions response format.
type ChatResponse struct {
	ID      string       `json:"id"`
	Object  string       `json:"object"`
	Created int64        `json:"created"`
	Model   string       `json:"model"`
	Choices []ChatChoice `json:"choices"`
	Usage   ChatUsage    `json:"usage"`
}

// ProviderForModel infers the upstream API provider from a model identifier.
func ProviderForModel(model string) string {
	m := strings.ToLower(strings.TrimSpace(model))
	switch {
	case strings.HasPrefix(m, "demo/") || strings.HasPrefix(m, "mock/"):
		return "demo"
	case strings.Contains(m, "/"):
		return "openrouter"
	case strings.Contains(m, "claude"):
		return "anthropic"
	case strings.Contains(m, "gemini"):
		return "gemini"
	case strings.HasPrefix(m, "gpt") || strings.HasPrefix(m, "o1") || strings.HasPrefix(m, "o3") || strings.HasPrefix(m, "o4") || strings.Contains(m, "codex"):
		return "openai"
	default:
		return "openai"
	}
}

func clampRate(rate float64) float64 {
	if rate <= 0 {
		return 1.0
	}
	if rate < 0.25 {
		return 0.25
	}
	if rate > 2.0 {
		return 2.0
	}
	return math.Round(rate*100) / 100
}

// EstimatePreAuthMicroUSDC calculates a conservative Phase-1 Pre-Auth ceiling ($1 = 1_000_000).
// Honest payers immediately finalize down to ActualCostMicroUSDC in Phase 2.
func EstimatePreAuthMicroUSDC(req ChatRequest, rateMultiplier float64) uint64 {
	rate := clampRate(rateMultiplier)
	var chars int
	for _, m := range req.Messages {
		chars += len(m.Content)
	}
	inTok := int64(chars/3) + 64
	outTok := int64(req.MaxTokens)
	if outTok <= 0 || outTok > 2048 {
		outTok = 768
	}
	usd := pricing.EstimateCostUSD(req.Model, inTok, outTok, 0, 0) * rate
	micro := uint64(math.Ceil(usd * 1_000_000))
	if micro < 5_000 { // minimum $0.005 pre-auth ceiling
		micro = 5_000
	}
	if micro > 250_000 { // cap single-call pre-auth at $0.25
		micro = 250_000
	}
	return micro
}

// ActualCostMicroUSDC calculates exact metered cost in micro-USDC from returned token usage * provider rate.
func ActualCostMicroUSDC(model string, usage ChatUsage, rateMultiplier float64) uint64 {
	rate := clampRate(rateMultiplier)
	uncachedIn := usage.PromptTokens - usage.CacheReadTokens
	if uncachedIn < 0 {
		uncachedIn = 0
	}
	usd := pricing.EstimateCostUSD(model, uncachedIn, usage.CompletionTokens, usage.CacheReadTokens, 0) * rate
	micro := uint64(math.Round(usd * 1_000_000))
	if micro < 100 { // minimum $0.0001 precision floor
		micro = 100
	}
	return micro
}

// executeUpstream runs the chat completion strictly locally using the host node's API key.
func executeUpstream(ctx context.Context, provider, apiKey string, req ChatRequest) (ChatResponse, error) {
	if provider == "demo" {
		lastUser := ""
		for i := len(req.Messages) - 1; i >= 0; i-- {
			if req.Messages[i].Role == "user" {
				lastUser = req.Messages[i].Content
				break
			}
		}
		reply := fmt.Sprintf("[UNBURN EXCHANGE | %s] Executed via peer node. Prompt: %q", req.Model, lastUser)
		inTok := int64(len(lastUser)/4 + 24)
		outTok := int64(len(reply)/4 + 16)
		return ChatResponse{
			ID:      fmt.Sprintf("chatcmpl-unburn-%d", time.Now().UnixNano()),
			Object:  "chat.completion",
			Created: time.Now().Unix(),
			Model:   req.Model,
			Choices: []ChatChoice{{
				Index:        0,
				Message:      ChatMessage{Role: "assistant", Content: reply},
				FinishReason: "stop",
			}},
			Usage: ChatUsage{PromptTokens: inTok, CompletionTokens: outTok, TotalTokens: inTok + outTok},
		}, nil
	}

	if strings.TrimSpace(apiKey) == "" {
		return ChatResponse{}, fmt.Errorf("missing local API key for provider %s", provider)
	}

	switch provider {
	case "openai":
		return callOpenAICompat(ctx, "https://api.openai.com/v1/chat/completions", apiKey, req, nil)
	case "openrouter":
		return callOpenAICompat(ctx, "https://openrouter.ai/api/v1/chat/completions", apiKey, req, map[string]string{
			"HTTP-Referer": "https://github.com/ArturInspector/unburn",
			"X-Title":      "Unburn P2P Router",
		})
	case "gemini":
		return callOpenAICompat(ctx, "https://generativelanguage.googleapis.com/v1beta/openai/chat/completions", apiKey, req, nil)
	case "anthropic":
		return callAnthropic(ctx, apiKey, req)
	default:
		return ChatResponse{}, fmt.Errorf("unsupported provider: %s", provider)
	}
}

func callOpenAICompat(ctx context.Context, endpoint, apiKey string, req ChatRequest, extraHeaders map[string]string) (ChatResponse, error) {
	body, err := json.Marshal(req)
	if err != nil {
		return ChatResponse{}, err
	}
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(body))
	if err != nil {
		return ChatResponse{}, err
	}
	httpReq.Header.Set("Content-Type", "application/json")
	httpReq.Header.Set("Authorization", "Bearer "+apiKey)
	for k, v := range extraHeaders {
		httpReq.Header.Set(k, v)
	}

	client := &http.Client{Timeout: 60 * time.Second}
	resp, err := client.Do(httpReq)
	if err != nil {
		return ChatResponse{}, err
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if resp.StatusCode >= 300 {
		return ChatResponse{}, fmt.Errorf("upstream %d: %s", resp.StatusCode, strings.TrimSpace(string(raw)))
	}

	var parsed struct {
		ID      string       `json:"id"`
		Object  string       `json:"object"`
		Created int64        `json:"created"`
		Model   string       `json:"model"`
		Choices []ChatChoice `json:"choices"`
		Usage   struct {
			PromptTokens        int64 `json:"prompt_tokens"`
			CompletionTokens    int64 `json:"completion_tokens"`
			TotalTokens         int64 `json:"total_tokens"`
			PromptTokensDetails *struct {
				CachedTokens int64 `json:"cached_tokens"`
			} `json:"prompt_tokens_details"`
		} `json:"usage"`
	}
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return ChatResponse{}, err
	}
	var cached int64
	if parsed.Usage.PromptTokensDetails != nil {
		cached = parsed.Usage.PromptTokensDetails.CachedTokens
	}
	return ChatResponse{
		ID:      parsed.ID,
		Object:  parsed.Object,
		Created: parsed.Created,
		Model:   parsed.Model,
		Choices: parsed.Choices,
		Usage: ChatUsage{
			PromptTokens:     parsed.Usage.PromptTokens,
			CompletionTokens: parsed.Usage.CompletionTokens,
			CacheReadTokens:  cached,
			TotalTokens:      parsed.Usage.TotalTokens,
		},
	}, nil
}

func callAnthropic(ctx context.Context, apiKey string, req ChatRequest) (ChatResponse, error) {
	maxTok := req.MaxTokens
	if maxTok <= 0 {
		maxTok = 1024
	}
	var sysParts []string
	var msgs []map[string]string
	for _, m := range req.Messages {
		if m.Role == "system" {
			sysParts = append(sysParts, m.Content)
		} else {
			role := m.Role
			if role != "user" && role != "assistant" {
				role = "user"
			}
			msgs = append(msgs, map[string]string{"role": role, "content": m.Content})
		}
	}
	if len(msgs) == 0 {
		return ChatResponse{}, errors.New("at least one user message is required")
	}

	payload := map[string]any{
		"model":      req.Model,
		"max_tokens": maxTok,
		"messages":   msgs,
	}
	if len(sysParts) > 0 {
		payload["system"] = strings.Join(sysParts, "\n")
	}
	body, _ := json.Marshal(payload)

	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, "https://api.anthropic.com/v1/messages", bytes.NewReader(body))
	if err != nil {
		return ChatResponse{}, err
	}
	httpReq.Header.Set("Content-Type", "application/json")
	httpReq.Header.Set("x-api-key", apiKey)
	httpReq.Header.Set("anthropic-version", "2023-06-01")

	client := &http.Client{Timeout: 60 * time.Second}
	resp, err := client.Do(httpReq)
	if err != nil {
		return ChatResponse{}, err
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if resp.StatusCode >= 300 {
		return ChatResponse{}, fmt.Errorf("anthropic %d: %s", resp.StatusCode, strings.TrimSpace(string(raw)))
	}

	var ant struct {
		ID      string `json:"id"`
		Model   string `json:"model"`
		Content []struct {
			Type string `json:"type"`
			Text string `json:"text"`
		} `json:"content"`
		Usage struct {
			InputTokens          int64 `json:"input_tokens"`
			OutputTokens         int64 `json:"output_tokens"`
			CacheReadInputTokens int64 `json:"cache_read_input_tokens"`
		} `json:"usage"`
	}
	if err := json.Unmarshal(raw, &ant); err != nil {
		return ChatResponse{}, err
	}
	var text strings.Builder
	for _, c := range ant.Content {
		if c.Type == "text" {
			text.WriteString(c.Text)
		}
	}
	totalIn := ant.Usage.InputTokens + ant.Usage.CacheReadInputTokens
	return ChatResponse{
		ID:      ant.ID,
		Object:  "chat.completion",
		Created: time.Now().Unix(),
		Model:   ant.Model,
		Choices: []ChatChoice{{
			Index:        0,
			Message:      ChatMessage{Role: "assistant", Content: text.String()},
			FinishReason: "stop",
		}},
		Usage: ChatUsage{
			PromptTokens:     totalIn,
			CompletionTokens: ant.Usage.OutputTokens,
			CacheReadTokens:  ant.Usage.CacheReadInputTokens,
			TotalTokens:      totalIn + ant.Usage.OutputTokens,
		},
	}, nil
}
