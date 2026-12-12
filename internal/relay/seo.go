package relay

import (
	"fmt"
	"html"
	"net/http"
	"strings"
)

type seoPage struct {
	Slug        string
	Title       string
	H1          string
	Description string
	Lead        string
	Points      []string
	CTAURL      string
	CTALabel    string
}

var seoPages = []seoPage{
	{
		Slug:        "/codexbar-linux-alternative",
		Title:       "CodexBar Alternative for Linux & Windows — UNBURN",
		H1:          "CodexBar Alternative for Linux, Windows & macOS",
		Description: "Lightweight 15 MB Go tray monitor for Claude Max, OpenAI Codex, and Google Antigravity 5h/7d limits on Linux GNOME, Windows, and macOS.",
		Lead:        "CodexBar is macOS-only. UNBURN runs natively on Linux GNOME Top Bar, Windows System Tray, and macOS Menu Bar using ~15 MB RAM with zero cloud tracking.",
		Points: []string{
			"Parses local Claude Code, Codex CLI, Google Antigravity, and Gemini CLI logs directly from disk in ~30ms.",
			"Shows real 5-hour rolling block percentage, reset countdown, and 7-day rolling quota.",
			"Single Go binary installed in 10 seconds via npx github:ArturInspector/unburn.",
			"Includes optional local /v1/chat/completions router and AI credit exchange.",
		},
		CTAURL:   "https://github.com/ArturInspector/unburn",
		CTALabel: "Install UNBURN",
	},
	{
		Slug:        "/claude-max-5h-limit-tracker",
		Title:       "Claude Max 5-Hour Limit Tracker (Linux, macOS, Windows) — UNBURN",
		H1:          "Track Your Claude Max 5-Hour & 7-Day Limits Locally",
		Description: "Real-time local tracker for Claude Code and Claude Max 5-hour rolling blocks, streaming-deduplicated token spend, and reset countdowns.",
		Lead:        "Stop hitting surprise 5-hour Claude Max walls mid-session. UNBURN reads ~/.claude/projects JSONL files strictly on your machine and shows exact block usage and reset time.",
		Points: []string{
			"Streaming chunk deduplication prevents double-counting tokens.",
			"Discrete 5-hour block detection with live remaining minutes countdown.",
			"Calculates prompt cache-read savings and unused weekly quota percentage.",
			"100% local on 127.0.0.1:4242 — zero cloud telemetry and zero API key upload.",
		},
		CTAURL:   "https://github.com/ArturInspector/unburn",
		CTALabel: "Install Tracker",
	},
	{
		Slug:        "/antigravity-token-tracker",
		Title:       "Google Antigravity Token & Quota Monitor — UNBURN",
		H1:          "Google Antigravity 5H & 7D Token Quota Monitor",
		Description: "Parse real PLANNER_RESPONSE token records from local Google Antigravity transcript.jsonl logs with calibrated 5-hour and 7-day gauges.",
		Lead:        "UNBURN parses real PLANNER_RESPONSE input, cache-read, and output tokens from ~/.gemini/antigravity/brain/*/.system_generated/logs/transcript.jsonl with mtime caching.",
		Points: []string{
			"Exact turn counts, 5-hour active session block percentage, and reset timer.",
			"Calibrated 7-day rolling quota alongside Claude Max and Codex CLI in one view.",
			"~15 MB RAM steady footprint with 30ms warm rescans.",
			"Export a 1-click PNG telemetry receipt card for sharing weekly usage.",
		},
		CTAURL:   "https://github.com/ArturInspector/unburn",
		CTALabel: "Get UNBURN",
	},
	{
		Slug:        "/higgsfield-unused-credits",
		Title:       "Higgsfield Unused Credits — Stop Burning Monthly Video Quota | UNBURN",
		H1:          "Stop Losing Unused Higgsfield Monthly Credits",
		Description: "Monitor remaining Higgsfield credits locally with the UNBURN Chrome extension and convert unused monthly capacity into liquid OpenAI and Claude credits.",
		Lead:        "Higgsfield credits reset every billing cycle. UNBURN tracks your live credit balance locally and lets you fulfill creative job intents in your own tab to earn OpenAI and Claude balance.",
		Points: []string{
			"Read-only Chrome MV3 extension detects visible credits and renewal date locally.",
			"Explicit 1-click Claim & Fill workflow — zero cookie sharing and zero bot automation.",
			"Earned credits settle with 0% bilateral netting fee and spend instantly on /v1/chat/completions.",
			"Works alongside Runway Gen-4, Kling 2.0, Midjourney, and Suno.",
		},
		CTAURL:   "/",
		CTALabel: "Open Higgsfield Market",
	},
	{
		Slug:        "/runway-credits-rollover",
		Title:       "Runway Gen-4 Unused Credits & Rollover Alternative — UNBURN",
		H1:          "Turn Expiring Runway Credits Into Liquid AI Compute",
		Description: "Track expiring Runway monthly credits and exchange unused capacity for Claude Max, OpenAI GPT-5, or Higgsfield credits without sharing account credentials.",
		Lead:        "Standard Runway plans reset unused credits every month. UNBURN gives you pre-renewal alerts and a Polymarket-style orderbook to turn idle video credits into LLM compute.",
		Points: []string{
			"Local pre-renewal alerts before monthly credits vanish.",
			"Zero credential custody — every render runs in your own authenticated tab.",
			"Convert earned credits immediately into OpenAI or Anthropic /v1 API calls.",
			"Self-hostable open-source Go stack with optional Base L2 UnburnVault clearing.",
		},
		CTAURL:   "/",
		CTALabel: "Open Runway Market",
	},
	{
		Slug:        "/sell-unused-ai-credits",
		Title:       "Buy & Sell Unused AI Credits Without Account Handover — UNBURN",
		H1:          "Trade Unused AI Credits Without Handing Over Accounts",
		Description: "Open-source alternative to Credex and CreditGo. Exchange unused OpenAI, Claude, Higgsfield, Runway, Kling, and Suno capacity via metered EIP-712 clearing.",
		Lead:        "Unlike gray account-transfer brokers, UNBURN keeps API keys and logins strictly on your machine and clears metered usage through a blind WebSocket relay with 0% bilateral netting.",
		Points: []string{
			"Polymarket-style orderbook for Higgsfield, Claude Max, Runway, OpenAI, Kling, and Suno.",
			"Two-phase exact token metering with EIP-712 cumulative vouchers.",
			"Bilateral credit offset lets sellers spend earned credits with $0 USDC deposit.",
			"MIT-licensed Go binary (~2.2 MB RAM) deployable to Fly.io or Render in one command.",
		},
		CTAURL:   "/",
		CTALabel: "Open Live Market",
	},
	{
		Slug:        "/ai-limit-index",
		Title:       "Live AI Subscription Limit & Quota Reference — UNBURN",
		H1:          "AI Subscription 5-Hour & 7-Day Quota Reference",
		Description: "How Claude Max, OpenAI Codex CLI, Google Antigravity, Higgsfield, and Runway rate limits reset — and how to monitor all of them locally in one bar.",
		Lead:        "AI labs silently shift rolling 5-hour and 7-day caps. UNBURN calibrates real observed block peaks locally from your own logs so you see actual utilization instead of guesswork.",
		Points: []string{
			"Claude Max / Pro: discrete 5-hour rolling windows + 7-day utilization cap.",
			"OpenAI Codex CLI: live rate_limits.primary percentage + plan tier auto-detection.",
			"Google Antigravity: token-weighted 5-hour active block + 7-day rolling ceiling.",
			"Higgsfield / Runway / Kling / Suno: monthly hard-reset credit counters tracked via MV3 extension.",
		},
		CTAURL:   "https://github.com/ArturInspector/unburn",
		CTALabel: "Track Your Real Limits",
	},
}

const llmsTxtBody = `# UNBURN MARKET

> Cross-platform local AI quota monitor and Polymarket-style AI credit exchange for Claude Max, OpenAI Codex, Google Antigravity, Higgsfield, Runway, Kling, and Suno.

## Install Local Monitor (Linux, macOS, Windows)
npx github:ArturInspector/unburn

## Guides & Landing Pages
- /codexbar-linux-alternative : Cross-platform CodexBar alternative for Linux and Windows
- /claude-max-5h-limit-tracker : Local Claude Max 5-hour & 7-day limit tracker
- /antigravity-token-tracker : Google Antigravity PLANNER_RESPONSE token & quota monitor
- /higgsfield-unused-credits : Convert expiring Higgsfield monthly credits
- /runway-credits-rollover : Runway Gen-4 unused credits rollover alternative
- /sell-unused-ai-credits : Open-source Credex / CreditGo alternative without account transfer
- /ai-limit-index : AI subscription 5-hour and 7-day quota reference

## Public API
- GET /api/markets : Live AI credit market rates, orderbook, and recent trades
- GET /api/orders : Open and settled credit exchange orders
- GET /api/account?trader=<id> : Clearing balance summary
- GET /health : Service health, online nodes, and order count
- WS /ws : Live orderbook stream and blind NAT relay

## Source
https://github.com/ArturInspector/unburn
`

func baseOrigin(r *http.Request) string {
	scheme := "https"
	if proto := r.Header.Get("X-Forwarded-Proto"); proto != "" {
		scheme = strings.Split(proto, ",")[0]
	} else if r.TLS == nil && (strings.HasPrefix(r.Host, "127.0.0.1") || strings.HasPrefix(r.Host, "localhost")) {
		scheme = "http"
	}
	return scheme + "://" + r.Host
}

func renderSEOPageHTML(p seoPage, origin string) string {
	var items strings.Builder
	for _, pt := range p.Points {
		items.WriteString("<li>" + html.EscapeString(pt) + "</li>")
	}
	var links strings.Builder
	for _, other := range seoPages {
		if other.Slug == p.Slug {
			continue
		}
		links.WriteString(fmt.Sprintf(`<a href="%s">%s</a>`, other.Slug, html.EscapeString(other.H1)))
	}
	canon := origin + p.Slug
	return fmt.Sprintf(`<!DOCTYPE html>
<html lang="en">
<head>
  <meta charset="UTF-8" />
  <meta name="viewport" content="width=device-width, initial-scale=1.0" />
  <title>%s</title>
  <meta name="description" content="%s" />
  <link rel="canonical" href="%s" />
  <meta property="og:type" content="article" />
  <meta property="og:title" content="%s" />
  <meta property="og:description" content="%s" />
  <link rel="preconnect" href="https://fonts.googleapis.com" />
  <link rel="preconnect" href="https://fonts.gstatic.com" crossorigin />
  <link href="https://fonts.googleapis.com/css2?family=Bricolage+Grotesque:wght@600;700;800&family=IBM+Plex+Mono:wght@500;600&display=swap" rel="stylesheet" />
  <script type="application/ld+json">{"@context":"https://schema.org","@type":"SoftwareApplication","name":"UNBURN","applicationCategory":"DeveloperApplication","operatingSystem":"Linux, macOS, Windows","url":"%s","offers":{"@type":"Offer","price":"0","priceCurrency":"USD"},"description":"%s"}</script>
  <style>
    * { box-sizing: border-box; margin: 0; padding: 0; }
    body { background: #060608; color: #F4F5F7; font-family: "Bricolage Grotesque", sans-serif; line-height: 1.5; padding: 32px 20px 64px; }
    .wrap { max-width: 780px; margin: 0 auto; }
    .nav { display: flex; justify-content: space-between; align-items: center; padding-bottom: 18px; border-bottom: 1px solid #1E2029; margin-bottom: 34px; }
    .brand { color: #F4F5F7; text-decoration: none; font-weight: 800; font-size: 17px; letter-spacing: -0.02em; }
    .nav a.pill { font-family: "IBM Plex Mono", monospace; font-size: 11px; color: #050505; background: #FF6A00; padding: 8px 12px; text-decoration: none; font-weight: 700; text-transform: uppercase; }
    h1 { font-size: 38px; line-height: 1.1; letter-spacing: -0.03em; margin-bottom: 16px; }
    .lead { font-size: 17px; color: #A8B0C2; margin-bottom: 24px; }
    .cmd { font-family: "IBM Plex Mono", monospace; font-size: 13px; background: #0E0F13; border: 1px solid #2C303E; padding: 14px 16px; color: #D4FF00; margin-bottom: 24px; overflow-x: auto; }
    ul { list-style: none; border: 1px solid #1E2029; background: #0E0F13; margin-bottom: 28px; }
    li { padding: 14px 16px; border-bottom: 1px solid #1E2029; font-size: 15px; }
    li:last-child { border-bottom: none; }
    .actions { display: flex; gap: 12px; flex-wrap: wrap; margin-bottom: 42px; }
    .btn { font-family: "IBM Plex Mono", monospace; font-size: 12px; font-weight: 700; text-transform: uppercase; text-decoration: none; padding: 12px 18px; }
    .btn.pri { background: #22C55E; color: #050505; }
    .btn.sec { border: 1px solid #2C303E; color: #F4F5F7; background: #0E0F13; }
    .more-title { font-family: "IBM Plex Mono", monospace; font-size: 11px; color: #8B92A6; text-transform: uppercase; letter-spacing: 0.08em; margin-bottom: 12px; }
    .more { display: grid; grid-template-columns: 1fr 1fr; gap: 10px; }
    .more a { border: 1px solid #1E2029; background: #0E0F13; padding: 12px 14px; color: #F4F5F7; text-decoration: none; font-size: 13.5px; font-weight: 700; }
    .more a:hover { border-color: #FF6A00; }
    @media (max-width: 640px) { .more { grid-template-columns: 1fr; } h1 { font-size: 28px; } }
  </style>
</head>
<body>
  <div class="wrap">
    <div class="nav">
      <a class="brand" href="/">UNBURN</a>
      <a class="pill" href="/">Open Market ↗</a>
    </div>
    <h1>%s</h1>
    <p class="lead">%s</p>
    <div class="cmd">npx github:ArturInspector/unburn</div>
    <ul>%s</ul>
    <div class="actions">
      <a class="btn pri" href="%s">%s</a>
      <a class="btn sec" href="/">Open Live Exchange</a>
      <a class="btn sec" href="https://github.com/ArturInspector/unburn">GitHub Repo</a>
    </div>
    <div class="more-title">More Guides</div>
    <div class="more">%s</div>
  </div>
</body>
</html>`,
		html.EscapeString(p.Title),
		html.EscapeString(p.Description),
		html.EscapeString(canon),
		html.EscapeString(p.Title),
		html.EscapeString(p.Description),
		html.EscapeString(canon),
		html.EscapeString(p.Description),
		html.EscapeString(p.H1),
		html.EscapeString(p.Lead),
		items.String(),
		html.EscapeString(p.CTAURL),
		html.EscapeString(p.CTALabel),
		links.String(),
	)
}

func (s *Server) registerSEORoutes(mux *http.ServeMux) {
	for _, page := range seoPages {
		p := page
		mux.HandleFunc(p.Slug, func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			_, _ = w.Write([]byte(renderSEOPageHTML(p, baseOrigin(r))))
		})
	}
	mux.HandleFunc("/llms.txt", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		_, _ = w.Write([]byte(llmsTxtBody))
	})
	mux.HandleFunc("/robots.txt", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		body := fmt.Sprintf("User-agent: *\nAllow: /\nSitemap: %s/sitemap.xml\n", baseOrigin(r))
		_, _ = w.Write([]byte(body))
	})
	mux.HandleFunc("/sitemap.xml", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/xml; charset=utf-8")
		origin := baseOrigin(r)
		var urls strings.Builder
		urls.WriteString(fmt.Sprintf("  <url><loc>%s/</loc><changefreq>hourly</changefreq><priority>1.0</priority></url>\n", origin))
		urls.WriteString(fmt.Sprintf("  <url><loc>%s/llms.txt</loc><changefreq>daily</changefreq><priority>0.8</priority></url>\n", origin))
		for _, p := range seoPages {
			urls.WriteString(fmt.Sprintf("  <url><loc>%s%s</loc><changefreq>weekly</changefreq><priority>0.9</priority></url>\n", origin, p.Slug))
		}
		xml := fmt.Sprintf("<?xml version=\"1.0\" encoding=\"UTF-8\"?>\n<urlset xmlns=\"http://www.sitemaps.org/schemas/sitemap/0.9\">\n%s</urlset>", urls.String())
		_, _ = w.Write([]byte(xml))
	})
}
