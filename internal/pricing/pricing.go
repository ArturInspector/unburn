package pricing

import "strings"

// ModelRate holds API pricing in USD per 1M tokens.
type ModelRate struct {
	Match      string
	Input      float64
	Output     float64
	CacheRead  float64
	CacheWrite float64
}

// Preset describes a known AI subscription for quick 1-click onboarding.
type Preset struct {
	ID                       string   `json:"id"`
	Name                     string   `json:"name"`
	Provider                 string   `json:"provider"`
	Category                 string   `json:"category"` // coding | chat | video | image | audio | search
	MonthlyUSD               float64  `json:"monthly_usd"`
	CLISource                string   `json:"cli_source,omitempty"`
	Domains                  []string `json:"domains"`
	ManageURL                string   `json:"manage_url"`
	EstimatedWindowBudgetUSD float64  `json:"estimated_window_budget_usd"`
	MonthlyCredits           float64  `json:"monthly_credits,omitempty"`
}

var modelRates = []ModelRate{
	{Match: "claude-opus-4", Input: 15.0, Output: 75.0, CacheRead: 1.5, CacheWrite: 18.75},
	{Match: "claude-opus", Input: 5.0, Output: 25.0, CacheRead: 0.5, CacheWrite: 6.25},
	{Match: "claude-sonnet", Input: 3.0, Output: 15.0, CacheRead: 0.3, CacheWrite: 3.75},
	{Match: "claude-fable", Input: 3.0, Output: 15.0, CacheRead: 0.3, CacheWrite: 3.75},
	{Match: "claude-3-7-sonnet", Input: 3.0, Output: 15.0, CacheRead: 0.3, CacheWrite: 3.75},
	{Match: "claude-3-5-sonnet", Input: 3.0, Output: 15.0, CacheRead: 0.3, CacheWrite: 3.75},
	{Match: "claude-haiku", Input: 0.8, Output: 4.0, CacheRead: 0.08, CacheWrite: 1.0},
	// OpenAI / Codex
	{Match: "gpt-5", Input: 1.25, Output: 10.0, CacheRead: 0.125, CacheWrite: 1.25},
	{Match: "o3", Input: 2.0, Output: 8.0, CacheRead: 0.5, CacheWrite: 2.0},
	{Match: "o4-mini", Input: 1.1, Output: 4.4, CacheRead: 0.275, CacheWrite: 1.1},
	{Match: "gpt-4o-mini", Input: 0.15, Output: 0.6, CacheRead: 0.075, CacheWrite: 0.15},
	{Match: "gpt-4o", Input: 2.5, Output: 10.0, CacheRead: 1.25, CacheWrite: 2.5},
	{Match: "codex", Input: 1.5, Output: 6.0, CacheRead: 0.375, CacheWrite: 1.5},
	// Google Gemini
	{Match: "gemini-2.5-pro", Input: 1.25, Output: 10.0, CacheRead: 0.31, CacheWrite: 1.25},
	{Match: "gemini-2.5-flash", Input: 0.15, Output: 0.6, CacheRead: 0.0375, CacheWrite: 0.15},
	{Match: "gemini-4", Input: 1.5, Output: 10.0, CacheRead: 0.35, CacheWrite: 1.5},
	{Match: "gemini-3", Input: 1.5, Output: 10.0, CacheRead: 0.35, CacheWrite: 1.5},
	{Match: "gemini", Input: 1.25, Output: 5.0, CacheRead: 0.25, CacheWrite: 1.25},
}

var fallbackRate = ModelRate{Input: 2.5, Output: 10.0, CacheRead: 0.3, CacheWrite: 3.0}

// RateForModel returns approximate API pricing for the given model name.
func RateForModel(model string) ModelRate {
	lower := strings.ToLower(model)
	for _, r := range modelRates {
		if strings.Contains(lower, r.Match) {
			return r
		}
	}
	return fallbackRate
}

// EstimateCostUSD calculates API-equivalent USD cost for a single usage record.
func EstimateCostUSD(model string, input, output, cacheRead, cacheWrite int64) float64 {
	r := RateForModel(model)
	return (float64(input)*r.Input +
		float64(output)*r.Output +
		float64(cacheRead)*r.CacheRead +
		float64(cacheWrite)*r.CacheWrite) / 1_000_000.0
}

// EstimateCacheSavingsUSD computes how much money prompt caching saved compared to uncached input.
func EstimateCacheSavingsUSD(model string, cacheRead int64) float64 {
	if cacheRead <= 0 {
		return 0
	}
	r := RateForModel(model)
	diff := r.Input - r.CacheRead
	if diff <= 0 {
		return 0
	}
	return (float64(cacheRead) * diff) / 1_000_000.0
}

// Presets lists major AI subscriptions supported out of the box (CLI + Web).
var Presets = []Preset{
	{
		ID: "higgsfield-plus", Name: "Higgsfield Plus ($59)", Provider: "higgsfield", Category: "video",
		MonthlyUSD: 59, Domains: []string{"higgsfield.ai"}, ManageURL: "https://higgsfield.ai/pricing",
		EstimatedWindowBudgetUSD: 59, MonthlyCredits: 600,
	},
	{
		ID: "higgsfield-pro", Name: "Higgsfield Pro ($149)", Provider: "higgsfield", Category: "video",
		MonthlyUSD: 149, Domains: []string{"higgsfield.ai"}, ManageURL: "https://higgsfield.ai/pricing",
		EstimatedWindowBudgetUSD: 149, MonthlyCredits: 1800,
	},
	{
		ID: "claude-max-200", Name: "Claude Max ($200)", Provider: "claude", Category: "coding",
		MonthlyUSD: 200, CLISource: "claude", Domains: []string{"claude.ai"}, ManageURL: "https://claude.ai/settings/billing",
		EstimatedWindowBudgetUSD: 35,
	},
	{
		ID: "claude-max-100", Name: "Claude Max ($100)", Provider: "claude", Category: "coding",
		MonthlyUSD: 100, CLISource: "claude", Domains: []string{"claude.ai"}, ManageURL: "https://claude.ai/settings/billing",
		EstimatedWindowBudgetUSD: 18,
	},
	{
		ID: "claude-pro", Name: "Claude Pro ($20)", Provider: "claude", Category: "coding",
		MonthlyUSD: 20, CLISource: "claude", Domains: []string{"claude.ai"}, ManageURL: "https://claude.ai/settings/billing",
		EstimatedWindowBudgetUSD: 5,
	},
	{
		ID: "chatgpt-pro", Name: "ChatGPT Pro ($200)", Provider: "openai", Category: "chat",
		MonthlyUSD: 200, CLISource: "codex", Domains: []string{"chatgpt.com"}, ManageURL: "https://chatgpt.com/#settings/Subscription",
		EstimatedWindowBudgetUSD: 35,
	},
	{
		ID: "chatgpt-plus", Name: "ChatGPT Plus ($20)", Provider: "openai", Category: "chat",
		MonthlyUSD: 20, CLISource: "codex", Domains: []string{"chatgpt.com"}, ManageURL: "https://chatgpt.com/#settings/Subscription",
		EstimatedWindowBudgetUSD: 5,
	},
	{
		ID: "chatgpt-go", Name: "ChatGPT Go ($8)", Provider: "openai", Category: "chat",
		MonthlyUSD: 8, CLISource: "codex", Domains: []string{"chatgpt.com"}, ManageURL: "https://chatgpt.com/#settings/Subscription",
		EstimatedWindowBudgetUSD: 3,
	},
	{
		ID: "chatgpt-free", Name: "Codex Free ($0)", Provider: "openai", Category: "chat",
		MonthlyUSD: 0, CLISource: "codex", Domains: []string{"chatgpt.com"}, ManageURL: "https://chatgpt.com/#settings/Subscription",
		EstimatedWindowBudgetUSD: 2,
	},
	{
		ID: "gemini-ai-pro", Name: "Google AI Pro ($20)", Provider: "gemini", Category: "coding",
		MonthlyUSD: 20, CLISource: "gemini", Domains: []string{"gemini.google.com"}, ManageURL: "https://one.google.com/settings",
		EstimatedWindowBudgetUSD: 10,
	},
	{
		ID: "antigravity", Name: "Antigravity", Provider: "antigravity", Category: "coding",
		MonthlyUSD: 0, CLISource: "antigravity", Domains: []string{"antigravity.google"}, ManageURL: "https://one.google.com/settings",
		EstimatedWindowBudgetUSD: 20,
	},
	{
		ID: "cursor-pro", Name: "Cursor Pro ($20)", Provider: "cursor", Category: "coding",
		MonthlyUSD: 20, Domains: []string{"cursor.com"}, ManageURL: "https://www.cursor.com/settings",
		EstimatedWindowBudgetUSD: 20,
	},
	{
		ID: "runway-pro", Name: "Runway Pro ($35)", Provider: "runway", Category: "video",
		MonthlyUSD: 35, Domains: []string{"runwayml.com", "app.runwayml.com"}, ManageURL: "https://app.runwayml.com/settings/billing",
		EstimatedWindowBudgetUSD: 35, MonthlyCredits: 2250,
	},
	{
		ID: "kling-pro", Name: "Kling AI Pro ($37)", Provider: "kling", Category: "video",
		MonthlyUSD: 37, Domains: []string{"klingai.com", "app.klingai.com"}, ManageURL: "https://app.klingai.com/global/membership/membership-plan",
		EstimatedWindowBudgetUSD: 37, MonthlyCredits: 3000,
	},
	{
		ID: "midjourney-std", Name: "Midjourney Standard ($30)", Provider: "midjourney", Category: "image",
		MonthlyUSD: 30, Domains: []string{"midjourney.com"}, ManageURL: "https://www.midjourney.com/account",
		EstimatedWindowBudgetUSD: 30, MonthlyCredits: 15,
	},
	{
		ID: "elevenlabs-creator", Name: "ElevenLabs Creator ($22)", Provider: "elevenlabs", Category: "audio",
		MonthlyUSD: 22, Domains: []string{"elevenlabs.io"}, ManageURL: "https://elevenlabs.io/app/subscription",
		EstimatedWindowBudgetUSD: 22, MonthlyCredits: 100000,
	},
	{
		ID: "perplexity-pro", Name: "Perplexity Pro ($20)", Provider: "perplexity", Category: "search",
		MonthlyUSD: 20, Domains: []string{"perplexity.ai"}, ManageURL: "https://www.perplexity.ai/settings/account",
		EstimatedWindowBudgetUSD: 20,
	},
	{
		ID: "suno-pro", Name: "Suno Pro ($10)", Provider: "suno", Category: "audio",
		MonthlyUSD: 10, Domains: []string{"suno.com"}, ManageURL: "https://suno.com/account",
		EstimatedWindowBudgetUSD: 10, MonthlyCredits: 2500,
	},
	{
		ID: "windsurf-pro", Name: "Windsurf Pro ($15)", Provider: "windsurf", Category: "coding",
		MonthlyUSD: 15, Domains: []string{"windsurf.com", "codeium.com"}, ManageURL: "https://windsurf.com/subscription",
		EstimatedWindowBudgetUSD: 15, MonthlyCredits: 500,
	},
	{
		ID: "github-copilot", Name: "GitHub Copilot ($10)", Provider: "copilot", Category: "coding",
		MonthlyUSD: 10, Domains: []string{"github.com"}, ManageURL: "https://github.com/settings/copilot",
		EstimatedWindowBudgetUSD: 10,
	},
	{
		ID: "openrouter-credits", Name: "OpenRouter Credits", Provider: "openrouter", Category: "api",
		MonthlyUSD: 0, Domains: []string{"openrouter.ai"}, ManageURL: "https://openrouter.ai/settings/credits",
		EstimatedWindowBudgetUSD: 25,
	},
	{
		ID: "grok-super", Name: "Grok / xAI ($30)", Provider: "grok", Category: "chat",
		MonthlyUSD: 30, Domains: []string{"grok.com", "x.ai"}, ManageURL: "https://accounts.x.ai/billing",
		EstimatedWindowBudgetUSD: 30,
	},
	{
		ID: "deepseek-api", Name: "DeepSeek API", Provider: "deepseek", Category: "api",
		MonthlyUSD: 0, Domains: []string{"deepseek.com", "platform.deepseek.com"}, ManageURL: "https://platform.deepseek.com/top_up",
		EstimatedWindowBudgetUSD: 20,
	},
	{
		ID: "fal-credits", Name: "Fal.ai Credits", Provider: "fal", Category: "video",
		MonthlyUSD: 0, Domains: []string{"fal.ai"}, ManageURL: "https://fal.ai/dashboard/billing",
		EstimatedWindowBudgetUSD: 25,
	},
	{
		ID: "replicate-credits", Name: "Replicate API", Provider: "replicate", Category: "api",
		MonthlyUSD: 0, Domains: []string{"replicate.com"}, ManageURL: "https://replicate.com/account/billing",
		EstimatedWindowBudgetUSD: 25,
	},
}

// FindPreset looks up a preset by ID.
func FindPreset(id string) (Preset, bool) {
	for _, p := range Presets {
		if p.ID == id {
			return p, true
		}
	}
	return Preset{}, false
}

// MatchPresetByDomainAndPlan picks the best matching preset for a discovered web domain + optional plan badge text.
func MatchPresetByDomainAndPlan(domain, planLabel string) (Preset, bool) {
	dom := strings.ToLower(strings.TrimPrefix(strings.TrimSpace(domain), "www."))
	plan := strings.ToLower(strings.TrimSpace(planLabel))
	if dom == "" {
		return Preset{}, false
	}

	var candidates []Preset
	for _, p := range Presets {
		for _, pd := range p.Domains {
			pdLow := strings.ToLower(pd)
			if dom == pdLow || strings.HasSuffix(dom, "."+pdLow) {
				candidates = append(candidates, p)
				break
			}
		}
	}
	if len(candidates) == 0 {
		return Preset{}, false
	}
	if len(candidates) == 1 || plan == "" {
		return candidates[0], true
	}

	// Pick best tier match based on detected plan text (e.g. "max", "pro", "plus", "ultra", "$200", "$100")
	for _, p := range candidates {
		nameLow := strings.ToLower(p.Name)
		idLow := strings.ToLower(p.ID)
		if strings.Contains(plan, "200") && strings.Contains(idLow, "200") {
			return p, true
		}
		if strings.Contains(plan, "100") && strings.Contains(idLow, "100") {
			return p, true
		}
		if strings.Contains(plan, "max") && strings.Contains(idLow, "max") {
			return p, true
		}
		if strings.Contains(plan, "pro") && strings.Contains(idLow, "pro") {
			return p, true
		}
		if strings.Contains(plan, "plus") && strings.Contains(idLow, "plus") {
			return p, true
		}
		if strings.Contains(nameLow, plan) {
			return p, true
		}
	}
	return candidates[0], true
}
