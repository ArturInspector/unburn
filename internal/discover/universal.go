package discover

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"time"
)

type browserRule struct {
	presetID string
	provider string
	plan     string
	domains  []string
	minHits  int
}

var browserAIRules = []browserRule{
	{presetID: "higgsfield-plus", provider: "higgsfield", plan: "Higgsfield", domains: []string{"higgsfield.ai"}, minHits: 6},
	{presetID: "openrouter-credits", provider: "openrouter", plan: "OpenRouter", domains: []string{"openrouter.ai"}, minHits: 4},
	{presetID: "cursor-pro", provider: "cursor", plan: "Cursor", domains: []string{"cursor.com"}, minHits: 8},
	{presetID: "grok-super", provider: "grok", plan: "Grok / xAI", domains: []string{"grok.com", "x.ai"}, minHits: 6},
	{presetID: "runway-pro", provider: "runway", plan: "Runway", domains: []string{"app.runwayml.com", "runwayml.com"}, minHits: 6},
	{presetID: "kling-pro", provider: "kling", plan: "Kling AI", domains: []string{"klingai.com"}, minHits: 6},
	{presetID: "suno-pro", provider: "suno", plan: "Suno", domains: []string{"suno.com"}, minHits: 6},
	{presetID: "midjourney-std", provider: "midjourney", plan: "Midjourney", domains: []string{"midjourney.com"}, minHits: 6},
	{presetID: "elevenlabs-creator", provider: "elevenlabs", plan: "ElevenLabs", domains: []string{"elevenlabs.io"}, minHits: 6},
	{presetID: "perplexity-pro", provider: "perplexity", plan: "Perplexity", domains: []string{"perplexity.ai"}, minHits: 8},
	{presetID: "deepseek-api", provider: "deepseek", plan: "DeepSeek", domains: []string{"platform.deepseek.com", "chat.deepseek.com"}, minHits: 6},
	{presetID: "fal-credits", provider: "fal", plan: "Fal.ai", domains: []string{"fal.ai"}, minHits: 5},
	{presetID: "replicate-credits", provider: "replicate", plan: "Replicate", domains: []string{"replicate.com"}, minHits: 6},
	{presetID: "windsurf-pro", provider: "windsurf", plan: "Windsurf", domains: []string{"windsurf.com"}, minHits: 6},
}

func browserProfileRoots(homeDir string) []string {
	var bases []string
	switch runtime.GOOS {
	case "darwin":
		bases = []string{
			filepath.Join(homeDir, "Library", "Application Support", "Google", "Chrome"),
			filepath.Join(homeDir, "Library", "Application Support", "BraveSoftware", "Brave-Browser"),
			filepath.Join(homeDir, "Library", "Application Support", "Arc", "User Data"),
			filepath.Join(homeDir, "Library", "Application Support", "Microsoft Edge"),
			filepath.Join(homeDir, "Library", "Application Support", "Chromium"),
		}
	case "windows":
		localApp := os.Getenv("LOCALAPPDATA")
		if localApp != "" {
			bases = []string{
				filepath.Join(localApp, "Google", "Chrome", "User Data"),
				filepath.Join(localApp, "BraveSoftware", "Brave-Browser", "User Data"),
				filepath.Join(localApp, "Microsoft", "Edge", "User Data"),
				filepath.Join(localApp, "Chromium", "User Data"),
			}
		}
	default:
		bases = []string{
			filepath.Join(homeDir, ".config", "google-chrome"),
			filepath.Join(homeDir, ".config", "chromium"),
			filepath.Join(homeDir, ".config", "BraveSoftware", "Brave-Browser"),
			filepath.Join(homeDir, ".config", "microsoft-edge"),
		}
	}

	var profiles []string
	for _, base := range bases {
		entries, err := os.ReadDir(base)
		if err != nil {
			continue
		}
		for _, e := range entries {
			if !e.IsDir() {
				continue
			}
			nm := e.Name()
			if nm == "Default" || strings.HasPrefix(nm, "Profile ") {
				profiles = append(profiles, filepath.Join(base, nm))
			}
		}
	}
	return profiles
}

func scanBrowserAIProfiles(homeDir string) []DetectedTool {
	profiles := browserProfileRoots(homeDir)
	if len(profiles) == 0 {
		return nil
	}

	idbOrigins := map[string]bool{}
	historyHits := map[string]int{}

	for _, prof := range profiles {
		if entries, err := os.ReadDir(filepath.Join(prof, "IndexedDB")); err == nil {
			for _, e := range entries {
				low := strings.ToLower(e.Name())
				for _, rule := range browserAIRules {
					for _, d := range rule.domains {
						if strings.Contains(low, d) {
							idbOrigins[rule.provider] = true
						}
					}
				}
			}
		}

		histPath := filepath.Join(prof, "History")
		info, err := os.Stat(histPath)
		if err != nil || info.Size() == 0 || info.Size() > 96*1024*1024 {
			continue
		}
		f, err := os.Open(histPath)
		if err != nil {
			continue
		}
		buf := make([]byte, 512*1024)
		var tail []byte
		for {
			n, rerr := f.Read(buf)
			if n > 0 {
				chunk := bytes.ToLower(append(tail, buf[:n]...))
				for _, rule := range browserAIRules {
					for _, d := range rule.domains {
						needle := []byte("https://" + d)
						if c := bytes.Count(chunk, needle); c > 0 {
							historyHits[rule.provider] += c
						}
						needleWWW := []byte("https://www." + d)
						if c := bytes.Count(chunk, needleWWW); c > 0 {
							historyHits[rule.provider] += c
						}
					}
				}
				if len(chunk) > 64 {
					tail = append([]byte(nil), chunk[len(chunk)-64:]...)
				} else {
					tail = append([]byte(nil), chunk...)
				}
			}
			if rerr != nil {
				break
			}
		}
		_ = f.Close()
	}

	var out []DetectedTool
	for _, rule := range browserAIRules {
		hits := historyHits[rule.provider]
		if idbOrigins[rule.provider] || hits >= rule.minHits {
			out = append(out, DetectedTool{
				PresetID:     rule.presetID,
				Provider:     rule.provider,
				EvidencePath: "browser-profile",
				DetectedPlan: rule.plan,
			})
		}
	}
	return out
}

type apiKeyRule struct {
	envName  string
	presetID string
	provider string
	plan     string
	domain   string
}

var apiKeyRules = []apiKeyRule{
	{envName: "OPENROUTER_API_KEY", presetID: "openrouter-credits", provider: "openrouter", plan: "OpenRouter API", domain: "openrouter.ai"},
	{envName: "DEEPSEEK_API_KEY", presetID: "deepseek-api", provider: "deepseek", plan: "DeepSeek API", domain: "deepseek.com"},
	{envName: "ELEVENLABS_API_KEY", presetID: "elevenlabs-creator", provider: "elevenlabs", plan: "ElevenLabs API", domain: "elevenlabs.io"},
	{envName: "XAI_API_KEY", presetID: "grok-super", provider: "grok", plan: "xAI API", domain: "x.ai"},
	{envName: "FAL_KEY", presetID: "fal-credits", provider: "fal", plan: "Fal.ai API", domain: "fal.ai"},
	{envName: "REPLICATE_API_TOKEN", presetID: "replicate-credits", provider: "replicate", plan: "Replicate API", domain: "replicate.com"},
	{envName: "RUNWAYML_API_SECRET", presetID: "runway-pro", provider: "runway", plan: "Runway API", domain: "runwayml.com"},
}

var reShellExport = regexp.MustCompile(`(?m)^\s*(?:export\s+)?([A-Z0-9_]+)\s*=\s*["']?([^\s"'#]+)["']?`)

func collectLocalAPIKeys(homeDir string) map[string]string {
	keys := map[string]string{}
	wanted := map[string]bool{}
	for _, r := range apiKeyRules {
		wanted[r.envName] = true
		if v := strings.TrimSpace(os.Getenv(r.envName)); v != "" {
			keys[r.envName] = v
		}
	}

	if raw, err := os.ReadFile(filepath.Join(homeDir, ".unburn", "api_keys.json")); err == nil {
		var m map[string]string
		if json.Unmarshal(raw, &m) == nil {
			for k, v := range m {
				ku := strings.ToUpper(strings.TrimSpace(k))
				if wanted[ku] && strings.TrimSpace(v) != "" {
					keys[ku] = strings.TrimSpace(v)
				}
			}
		}
	}

	rcFiles := []string{
		filepath.Join(homeDir, ".bashrc"),
		filepath.Join(homeDir, ".zshrc"),
		filepath.Join(homeDir, ".profile"),
	}
	for _, rc := range rcFiles {
		raw, err := os.ReadFile(rc)
		if err != nil || len(raw) > 256*1024 {
			continue
		}
		for _, m := range reShellExport.FindAllStringSubmatch(string(raw), -1) {
			if len(m) == 3 && wanted[m[1]] && keys[m[1]] == "" && !strings.HasPrefix(m[2], "$") {
				keys[m[1]] = m[2]
			}
		}
	}
	return keys
}

func scanLocalAPIKeys(homeDir string) []DetectedTool {
	keys := collectLocalAPIKeys(homeDir)
	var out []DetectedTool
	for _, r := range apiKeyRules {
		if keys[r.envName] != "" {
			out = append(out, DetectedTool{
				PresetID:     r.presetID,
				Provider:     r.provider,
				EvidencePath: "env:" + r.envName,
				DetectedPlan: r.plan,
			})
		}
	}
	return out
}

type APIBalance struct {
	Domain         string
	Provider       string
	CreditsLeft    float64
	MonthlyCredits float64
	RawLabel       string
}

func FetchLiveAPIBalances(homeDir string) []APIBalance {
	if homeDir == "" {
		var err error
		homeDir, err = os.UserHomeDir()
		if err != nil {
			return nil
		}
	}
	keys := collectLocalAPIKeys(homeDir)
	if len(keys) == 0 {
		return nil
	}

	client := &http.Client{Timeout: 4 * time.Second}
	var res []APIBalance

	if key := keys["OPENROUTER_API_KEY"]; key != "" {
		req, _ := http.NewRequestWithContext(context.Background(), http.MethodGet, "https://openrouter.ai/api/v1/credits", nil)
		req.Header.Set("Authorization", "Bearer "+key)
		if resp, err := client.Do(req); err == nil {
			body, _ := io.ReadAll(io.LimitReader(resp.Body, 32*1024))
			_ = resp.Body.Close()
			if resp.StatusCode == http.StatusOK {
				var parsed struct {
					Data struct {
						TotalCredits float64 `json:"total_credits"`
						TotalUsage   float64 `json:"total_usage"`
					} `json:"data"`
				}
				if json.Unmarshal(body, &parsed) == nil && parsed.Data.TotalCredits > 0 {
					left := parsed.Data.TotalCredits - parsed.Data.TotalUsage
					if left < 0 {
						left = 0
					}
					res = append(res, APIBalance{
						Domain:         "openrouter.ai",
						Provider:       "openrouter",
						CreditsLeft:    left,
						MonthlyCredits: parsed.Data.TotalCredits,
						RawLabel:       fmt.Sprintf("$%.2f left", left),
					})
				}
			}
		}
	}

	if key := keys["DEEPSEEK_API_KEY"]; key != "" {
		req, _ := http.NewRequestWithContext(context.Background(), http.MethodGet, "https://api.deepseek.com/user/balance", nil)
		req.Header.Set("Authorization", "Bearer "+key)
		if resp, err := client.Do(req); err == nil {
			body, _ := io.ReadAll(io.LimitReader(resp.Body, 32*1024))
			_ = resp.Body.Close()
			if resp.StatusCode == http.StatusOK {
				var parsed struct {
					BalanceInfos []struct {
						TotalBalance string `json:"total_balance"`
					} `json:"balance_infos"`
				}
				if json.Unmarshal(body, &parsed) == nil && len(parsed.BalanceInfos) > 0 {
					var left float64
					_, _ = fmt.Sscanf(parsed.BalanceInfos[0].TotalBalance, "%f", &left)
					tot := left
					if tot < 20 {
						tot = 20
					}
					res = append(res, APIBalance{
						Domain:         "deepseek.com",
						Provider:       "deepseek",
						CreditsLeft:    left,
						MonthlyCredits: tot,
						RawLabel:       fmt.Sprintf("$%.2f left", left),
					})
				}
			}
		}
	}

	if key := keys["ELEVENLABS_API_KEY"]; key != "" {
		req, _ := http.NewRequestWithContext(context.Background(), http.MethodGet, "https://api.elevenlabs.io/v1/user/subscription", nil)
		req.Header.Set("xi-api-key", key)
		if resp, err := client.Do(req); err == nil {
			body, _ := io.ReadAll(io.LimitReader(resp.Body, 32*1024))
			_ = resp.Body.Close()
			if resp.StatusCode == http.StatusOK {
				var parsed struct {
					CharacterCount float64 `json:"character_count"`
					CharacterLimit float64 `json:"character_limit"`
				}
				if json.Unmarshal(body, &parsed) == nil && parsed.CharacterLimit > 0 {
					left := parsed.CharacterLimit - parsed.CharacterCount
					if left < 0 {
						left = 0
					}
					res = append(res, APIBalance{
						Domain:         "elevenlabs.io",
						Provider:       "elevenlabs",
						CreditsLeft:    left,
						MonthlyCredits: parsed.CharacterLimit,
						RawLabel:       fmt.Sprintf("%.0f chars left", left),
					})
				}
			}
		}
	}

	return res
}
