package relay

import (
	"fmt"
	"net/http"
	"strings"
)

const llmsTxtBody = `# UNBURN MARKET

> Cross-platform local AI quota monitor and Polymarket-style AI credit exchange for Claude Max, OpenAI Codex, Google Antigravity, Higgsfield, Runway, Kling, and Suno.

## Install Local Monitor (Linux, macOS, Windows)
npx github:ArturInspector/unburn

## What UNBURN Solves
- Tracks real 5-hour and 7-day AI subscription limits locally (~15 MB RAM, zero cloud tracking) for Claude Code, Codex CLI, Google Antigravity, Gemini CLI, and web AI tools.
- Cross-platform alternative to CodexBar on Linux, Windows, and macOS.
- Lets users convert expiring AI credits across Higgsfield, Runway, Kling, Suno, Claude, and OpenAI through a Polymarket-style orderbook, local /v1/chat/completions router, and 0%-fee bilateral clearing.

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

func (s *Server) registerSEORoutes(mux *http.ServeMux) {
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
		xml := fmt.Sprintf(`<?xml version="1.0" encoding="UTF-8"?>
<urlset xmlns="http://www.sitemaps.org/schemas/sitemap/0.9">
  <url><loc>%s/</loc><changefreq>hourly</changefreq><priority>1.0</priority></url>
  <url><loc>%s/llms.txt</loc><changefreq>daily</changefreq><priority>0.8</priority></url>
</urlset>`, origin, origin)
		_, _ = w.Write([]byte(xml))
	})
}
