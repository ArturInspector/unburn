# 🔥 UNBURN — AI Subscription & Expiring Limit Optimizer

**Stop burning 70% of your paid AI subscriptions.**
Cross-platform **Go binary (Windows, macOS, Linux)** + **Chrome / Edge / Brave Manifest V3 Extension** that connects in **2 minutes** with **zero cloud tracking** and **zero password/cookie custody**.

Works with **Higgsfield, Runway, Kling, Midjourney, ElevenLabs, Claude (Web & Claude Code), ChatGPT (Web & Codex), Cursor, Perplexity, and Suno**.

---

## Why Unburn?

1. **Subscription vs API Audit (Dollar Reality Check):**
   Scans your local CLI logs (`~/.claude/projects`, `~/.codex/sessions`) and browser studio activity to show real API-equivalent value extracted vs what you pay (*"Paid $200 for Claude Max, extracted $42 → downgrade to $20 Pro and save $158/mo"*).
2. **Works with Higgsfield & Web AI Studios (Manifest V3 Extension):**
   Reads visible remaining credit badges directly when you visit `higgsfield.ai`, `app.runwayml.com`, `app.klingai.com`, `midjourney.com`, `elevenlabs.io`, `claude.ai`, `chatgpt.com`, or `cursor.com` — **zero cookies read, zero credentials touched, 100% local**.
3. **Pre-Renewal Alerts (3 Days Before Charge):**
   Fires a native browser notification + dashboard warning before an idle or underused $20–$200 subscription auto-renews, with 1-click links to billing/pause pages.
4. **Auto-Burn Queue (Never Waste Expiring Quotas):**
   Queue your own local backlog tasks (tests, docs, refactoring, scripts). Before your 5-hour or weekly rolling quota resets, Unburn automatically executes your tasks locally on your own machine so 0% of your paid limit evaporates.

---

## Quick Start (2 Minutes — Windows, macOS, Linux)

### 1. Install the Chrome / Edge / Brave Extension (30 seconds — works standalone!)
1. Open `chrome://extensions` (or `brave://extensions` / `edge://extensions`).
2. Turn **Developer mode** ON.
3. Click **Load unpacked** → select the [`extension/`](./extension) folder.
4. Open `higgsfield.ai`, `claude.ai`, `chatgpt.com`, `runwayml.com`, or `klingai.com` — Unburn tracks active time and visible credit balances automatically.

### 2. Run the Cross-Platform Go Daemon (optional, unlocks CLI Audit + Auto-Burn Queue)
```bash
# Instant terminal Subscription vs API audit:
go run ./cmd/unburn audit

# Start local dashboard (http://127.0.0.1:4242) + extension bridge:
go run ./cmd/unburn start
```

Or compile a single standalone native binary (~7 MB, zero runtime dependencies):
```bash
# Linux / macOS
go build -o unburn ./cmd/unburn && ./unburn start

# Windows
GOOS=windows GOARCH=amd64 go build -o unburn.exe ./cmd/unburn
```

---

## Architecture

```text
extension/                   Chrome/Edge/Brave Manifest V3 (standalone + local sync)
  ├── manifest.json          Minimal host permissions (AI sites + 127.0.0.1:4242)
  ├── content.js             Read-only visible credit counter detector (Higgsfield, Runway, Kling...)
  ├── background.js          Active time tracker + pre-renewal notifications + daemon sync
  └── popup.html / popup.js  Instant audit, add subscriptions, copy X/Reddit burn receipt

cmd/unburn/                  Single cross-platform Go CLI & local daemon
internal/
  ├── pricing/               Model token rates & AI subscription catalog
  ├── scanner/               Local JSONL log scanner (Claude Code, Codex CLI, 5h/7d windows)
  ├── store/                 ~/.unburn/state.json persistence, verdicts, Auto-Burn scheduler
  ├── server/                Local HTTP API (127.0.0.1:4242)
  └── ui/                    Embedded dark dashboard (go:embed)
```

## Roadmap
- [x] **v0.1:** Cross-platform Go CLI/daemon (Win/Mac/Linux) + Manifest V3 extension + Higgsfield/Web AI credit adapters + Auto-Burn Queue
- [ ] **v0.2:** Native OS menu-bar/tray app (Wails v3) + automatic CSV/Gmail receipt import
- [ ] **v0.3:** Opt-in P2P API credit exchange directly inside the extension

## License
MIT
