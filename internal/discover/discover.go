package discover

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/ArturInspector/unburn/internal/scanner"
)

// DetectedTool represents an AI tool/subscription discovered locally on disk.
type DetectedTool struct {
	PresetID     string `json:"preset_id"`
	Provider     string `json:"provider"`
	EvidencePath string `json:"evidence_path"`
	DetectedPlan string `json:"detected_plan,omitempty"`
}

// LocalDisk scans standard local config/app locations (read-only stat checks, zero secret reading)
// to auto-discover AI subscriptions installed on this machine.
func LocalDisk(homeDir string, scan scanner.Result) []DetectedTool {
	if homeDir == "" {
		var err error
		homeDir, err = os.UserHomeDir()
		if err != nil {
			return nil
		}
	}

	var found []DetectedTool
	seen := map[string]bool{}
	add := func(presetID, provider, path, plan string) {
		if seen[provider] {
			return
		}
		seen[provider] = true
		found = append(found, DetectedTool{
			PresetID:     presetID,
			Provider:     provider,
			EvidencePath: path,
			DetectedPlan: plan,
		})
	}

	// 1. Claude Code / Claude Desktop
	claudePaths := []string{
		filepath.Join(homeDir, ".claude"),
		filepath.Join(homeDir, ".config", "claude"),
		filepath.Join(homeDir, ".claude.json"),
		filepath.Join(homeDir, ".config", "Claude"),
		"/Applications/Claude.app",
	}
	if p := firstExisting(claudePaths); p != "" || hasSource(scan, "claude") {
		presetID := "claude-pro"
		plan := "Claude Pro"
		if cs, ok := scan.BySource["claude"]; ok {
			if cs.Window30d.CostUSD >= 40 || cs.ObservedBlockPeakUSD >= 20 {
				presetID = "claude-max-200"
				plan = "Claude Max"
			} else if cs.Window30d.CostUSD >= 18 || cs.ObservedBlockPeakUSD >= 10 {
				presetID = "claude-max-100"
				plan = "Claude Max"
			}
		} else if scan.ScannedAtUnix == 0 {
			presetID = ""
			plan = ""
		}
		if presetID != "" {
			if p == "" {
				p = "~/.claude/projects"
			}
			add(presetID, "claude", p, plan)
		}
	}

	// 2. OpenAI Codex CLI / ChatGPT Desktop
	codexPaths := []string{
		filepath.Join(homeDir, ".codex"),
		filepath.Join(homeDir, ".config", "codex"),
		"/Applications/ChatGPT.app",
	}
	if p := firstExisting(codexPaths); p != "" || hasSource(scan, "codex") {
		presetID := "chatgpt-plus"
		plan := "ChatGPT Plus"
		if cs, ok := scan.BySource["codex"]; ok {
			if cs.LiveQuota != nil && cs.LiveQuota.PlanType != "" {
				switch cs.LiveQuota.PlanType {
				case "free":
					presetID = "chatgpt-free"
					plan = "Codex Free"
				case "go":
					presetID = "chatgpt-go"
					plan = "ChatGPT Go"
				case "pro":
					presetID = "chatgpt-pro"
					plan = "ChatGPT Pro"
				case "plus":
					presetID = "chatgpt-plus"
					plan = "ChatGPT Plus"
				}
			} else if cs.Window30d.CostUSD >= 45 {
				presetID = "chatgpt-pro"
				plan = "ChatGPT Pro"
			}
		} else if scan.ScannedAtUnix == 0 {
			presetID = ""
			plan = ""
		}
		if presetID != "" {
			if p == "" {
				p = "~/.codex/sessions"
			}
			add(presetID, "openai", p, plan)
		}
	}

	// 3. Google Gemini CLI / Antigravity
	geminiPaths := []string{
		filepath.Join(homeDir, ".gemini", "tmp"),
		filepath.Join(homeDir, ".gemini", "settings.json"),
	}
	if p := firstExisting(geminiPaths); p != "" || hasSource(scan, "gemini") {
		if p == "" {
			p = "~/.gemini/tmp"
		}
		add("gemini-ai-pro", "gemini", p, "Google AI Pro")
	}

	agyPaths := []string{
		filepath.Join(homeDir, ".gemini", "antigravity", "conversations"),
		filepath.Join(homeDir, ".gemini", "antigravity", "brain"),
	}
	if p := firstExisting(agyPaths); p != "" || hasSource(scan, "antigravity") {
		if p == "" {
			p = "~/.gemini/antigravity"
		}
		add("antigravity", "antigravity", p, "Antigravity")
	}

	// 4. Cursor IDE
	cursorPaths := []string{
		filepath.Join(homeDir, ".cursor"),
		filepath.Join(homeDir, ".config", "Cursor"),
		filepath.Join(homeDir, "Library", "Application Support", "Cursor"),
		"/Applications/Cursor.app",
	}
	if appData := os.Getenv("APPDATA"); appData != "" {
		cursorPaths = append(cursorPaths, filepath.Join(appData, "Cursor"))
	}
	if p := firstExisting(cursorPaths); p != "" {
		add("cursor-pro", "cursor", p, "Cursor Pro")
	}

	// 5. Windsurf / Codeium
	windsurfPaths := []string{
		filepath.Join(homeDir, ".codeium"),
		filepath.Join(homeDir, ".windsurf"),
		filepath.Join(homeDir, ".config", "Windsurf"),
		filepath.Join(homeDir, "Library", "Application Support", "Windsurf"),
		"/Applications/Windsurf.app",
	}
	if appData := os.Getenv("APPDATA"); appData != "" {
		windsurfPaths = append(windsurfPaths, filepath.Join(appData, "Windsurf"))
	}
	if p := firstExisting(windsurfPaths); p != "" {
		add("windsurf-pro", "windsurf", p, "Windsurf Pro")
	}

	// 6. GitHub Copilot
	copilotPaths := []string{
		filepath.Join(homeDir, ".config", "github-copilot"),
	}
	if localApp := os.Getenv("LOCALAPPDATA"); localApp != "" {
		copilotPaths = append(copilotPaths, filepath.Join(localApp, "github-copilot"))
	}
	if p := firstExisting(copilotPaths); p != "" {
		add("github-copilot", "copilot", p, "GitHub Copilot")
	}

	for _, t := range scanLocalAPIKeys(homeDir) {
		add(t.PresetID, t.Provider, t.EvidencePath, t.DetectedPlan)
	}
	for _, t := range scanBrowserAIProfiles(homeDir) {
		add(t.PresetID, t.Provider, t.EvidencePath, t.DetectedPlan)
	}

	return found
}

func firstExisting(paths []string) string {
	for _, p := range paths {
		if p == "" {
			continue
		}
		if _, err := os.Stat(p); err == nil {
			return p
		}
	}
	return ""
}

func hasSource(scan scanner.Result, src string) bool {
	if scan.BySource == nil {
		return false
	}
	cs, ok := scan.BySource[src]
	return ok && (cs.Window30d.Requests > 0 || cs.ScannedFiles > 0)
}

// ParsedBilling holds normalized subscription details extracted from a sanitized billing text snippet.
type ParsedBilling struct {
	PlanName       string   `json:"plan_name,omitempty"`
	MonthlyUSD     float64  `json:"monthly_usd,omitempty"`
	CreditsLeft    *float64 `json:"credits_left,omitempty"`
	MonthlyCredits float64  `json:"monthly_credits,omitempty"`
	RenewalDay     int      `json:"renewal_day,omitempty"`
	ParserUsed     string   `json:"parser_used"` // heuristic | local-ai
}

var (
	reUSD       = regexp.MustCompile(`\$\s*(\d+(?:\.\d{1,2})?)\s*(?:/\s*(?:mo|month)|per\s+month)?`)
	reCredits   = regexp.MustCompile(`(?i)(\d[\d,]*(?:\.\d+)?)\s*(?:/\s*(\d[\d,]*(?:\.\d+)?)\s*)?(?:credits?|cr\b|fast\s*hours?)`)
	reRenewDate = regexp.MustCompile(`(?i)(?:renews?|resets?|next\s+billing|billing\s+date)[^\n]{0,30}?(?:(?:jan|feb|mar|apr|may|jun|jul|aug|sep|oct|nov|dec)[a-z]*\s+(\d{1,2})|(\d{1,2})(?:st|nd|rd|th)?)`)
	rePlanWord  = regexp.MustCompile(`(?i)\b(max\s*20x|max\s*5x|max|ultra|pro|plus|creator|standard|team|starter|enterprise|free)\b`)
)

// ParseBillingSnippet extracts subscription metadata strictly locally using heuristics,
// with optional local CLI/Ollama assist when allowLocalAI is true.
func ParseBillingSnippet(domain, snippet string, allowLocalAI bool) ParsedBilling {
	clean := strings.TrimSpace(snippet)
	if len(clean) > 3000 {
		clean = clean[:3000]
	}

	if allowLocalAI {
		if aiRes, ok := parseWithLocalAI(domain, clean); ok {
			return aiRes
		}
	}

	res := ParsedBilling{ParserUsed: "heuristic"}
	if m := rePlanWord.FindStringSubmatch(clean); len(m) > 1 {
		res.PlanName = strings.TrimSpace(m[1])
	}
	if m := reUSD.FindStringSubmatch(clean); len(m) > 1 {
		if v, err := strconv.ParseFloat(m[1], 64); err == nil && v > 0 && v <= 5000 {
			res.MonthlyUSD = v
		}
	}
	if m := reCredits.FindStringSubmatch(clean); len(m) > 1 {
		if v, err := strconv.ParseFloat(strings.ReplaceAll(m[1], ",", ""), 64); err == nil {
			res.CreditsLeft = &v
		}
		if len(m) > 2 && m[2] != "" {
			if tot, err := strconv.ParseFloat(strings.ReplaceAll(m[2], ",", ""), 64); err == nil && tot > 0 {
				res.MonthlyCredits = tot
			}
		}
	}
	if m := reRenewDate.FindStringSubmatch(clean); len(m) > 2 {
		dayStr := m[1]
		if dayStr == "" {
			dayStr = m[2]
		}
		if d, err := strconv.Atoi(dayStr); err == nil && d >= 1 && d <= 28 {
			res.RenewalDay = d
		}
	}
	return res
}

// parseWithLocalAI invokes a locally installed CLI (claude -p / ollama) if present, with a strict 8s timeout.
func parseWithLocalAI(domain, snippet string) (ParsedBilling, bool) {
	prompt := "Extract JSON only with keys plan_name (string), monthly_usd (number), credits_left (number or null), monthly_credits (number), renewal_day (1-28 integer or 0) from this billing page text for " + domain + ":\n\n" + snippet

	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()

	var out []byte
	var err error
	if claudeBin, lookupErr := exec.LookPath("claude"); lookupErr == nil && runtime.GOOS != "windows" {
		out, err = exec.CommandContext(ctx, claudeBin, "-p", prompt, "--output-format", "text").Output()
	} else if ollamaBin, lookupErr := exec.LookPath("ollama"); lookupErr == nil {
		out, err = exec.CommandContext(ctx, ollamaBin, "run", "llama3.2", prompt).Output()
	} else {
		return ParsedBilling{}, false
	}
	if err != nil || len(out) == 0 {
		return ParsedBilling{}, false
	}

	raw := string(out)
	start := strings.IndexByte(raw, '{')
	end := strings.LastIndexByte(raw, '}')
	if start < 0 || end <= start {
		return ParsedBilling{}, false
	}
	var parsed ParsedBilling
	if err := json.Unmarshal([]byte(raw[start:end+1]), &parsed); err != nil {
		return ParsedBilling{}, false
	}
	parsed.ParserUsed = "local-ai"
	return parsed, true
}
