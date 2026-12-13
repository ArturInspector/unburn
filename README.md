# UNBURN

**Cross-platform local AI quota monitor (`15 MB` Go binary) + AI credit exchange for Claude Max, Codex, Antigravity, Higgsfield, Runway, Kling, and Suno.**

[![Go](https://img.shields.io/badge/Go-1.24+-00ADD8?style=flat-square&logo=go&logoColor=white)](https://go.dev)
[![Platforms](https://img.shields.io/badge/OS-Linux%20%7C%20macOS%20%7C%20Windows-111111?style=flat-square)](#install-in-10-seconds)
[![RAM](https://img.shields.io/badge/Daemon%20RAM-~15%20MB-22C55E?style=flat-square)](#architecture)
[![License](https://img.shields.io/badge/License-MIT-FF6A00?style=flat-square)](LICENSE)

Stop guessing when your 5-hour or 7-day AI quota resets and stop burning 50–70% of paid monthly AI subscriptions to `$0`. UNBURN parses local CLI/agent telemetry strictly on your machine (zero cloud tracking, zero credential custody), lives in your OS top bar (**macOS Menu Bar**, **Windows System Tray**, **Linux GNOME Top Bar**), and pairs with **UNBURN MARKET** — a Polymarket-style credit exchange and local `/v1/chat/completions` router.

<p align="center">
  <img src="docs/screenshots/navbar-demo.gif" alt="UNBURN rotating OS menu bar ticker cycling Claude Max, OpenAI Codex, Antigravity, and Higgsfield quotas every 4 seconds" width="100%" />
</p>

<p align="center">
  <img src="docs/screenshots/dashboard.png" alt="UNBURN Local AI Quota Monitor Dashboard showing Claude Max, Codex, and Antigravity 5h and 7d usage" width="100%" />
</p>

<p align="center">
  <img src="docs/screenshots/market.png" alt="UNBURN MARKET Polymarket-style AI Credit Exchange for Higgsfield, Claude Max, Runway, OpenAI, Kling, and Suno" width="100%" />
</p>

---

## Install in 10 Seconds

### macOS / Linux / Windows (`npx`)
```bash
npx github:ArturInspector/unburn
```

### One-line shell installer
**Linux / macOS:**
```bash
curl -fsSL https://raw.githubusercontent.com/ArturInspector/unburn/main/install.sh | sh
```

**Windows (PowerShell):**
```powershell
irm https://raw.githubusercontent.com/ArturInspector/unburn/main/install.ps1 | iex
```

### Run the Web Credit Exchange (`UNBURN MARKET`)
```bash
# Start full-stack Web Exchange + Blind WebSocket Relay on http://127.0.0.1:4243
go run ./cmd/unburn-relay

# Or deploy to Fly.io in one command (Docker + persistent volume)
./deploy.sh
```

---

## How UNBURN Compares

| Feature | UNBURN | CodexBar | Vapor (`vapor.town`) | OpenRouter | Credex / CreditGo |
| :--- | :---: | :---: | :---: | :---: | :---: |
| **Linux + macOS + Windows native tray** | Yes | macOS only | macOS + Linux | Web only | Web only |
| **Claude Code / Max 5h & 7d local parser** | Yes | Yes | Yes | No | No |
| **Codex CLI live rate-limit parser** | Yes | Yes | Yes | No | No |
| **Google Antigravity `transcript.jsonl` parser** | Yes | No | No | No | No |
| **Web AI tools (Higgsfield, Runway, Kling, Suno)** | Yes (MV3 Ext) | No | No | No | Manual B2B |
| **Memory footprint** | ~15 MB Go | Native Swift | Electron/Daemon | Cloud | Cloud |
| **Local `/v1/chat/completions` router** | Yes | No | Local rotation | Cloud API | No |
| **Cross-provider Credit Exchange (no account handover)** | Yes | No | No | Pay-as-you-go only | Account transfer |

---

## Supported AI Tools & Local Telemetry

- **Claude Code / Claude Max / Pro**: Streaming-deduplicated JSONL parser with discrete 5-hour rolling blocks, 7-day rolling quota, cache-read savings, and reset countdowns.
- **OpenAI Codex CLI / ChatGPT**: Cumulative token delta parser + live `rate_limits.primary` and plan-type detection (`free` / `plus` / `pro`).
- **Google Antigravity**: Exact `PLANNER_RESPONSE` token parsing from `~/.gemini/antigravity/brain/*/.system_generated/logs/transcript.jsonl` with calibrated 5-hour active block and 7-day rolling quota.
- **Gemini CLI**: Native session JSONL parsing with `message_update` deduplication.
- **Browser Extension (`~/.unburn/extension` or `dist/unburn-chrome-extension.zip`)**: Read-only passive local sync for **Higgsfield**, **Runway**, **Kling**, **Midjourney**, **Suno**, **ElevenLabs**, **Cursor**, **Windsurf**, and **Perplexity**. Never reads passwords, chat history, or auth cookies.

---

## Architecture

```text
+-------------------------------------------------------------------------+
|  LOCAL DESKTOP DAEMON  (http://127.0.0.1:4242 | ~15 MB RAM)             |
|  - Zero-config log parser: Claude Code, Codex CLI, Antigravity, Gemini  |
|  - Native OS Popovers: macOS Menu Bar | Windows Tray | Linux GNOME      |
|  - OpenAI-compatible /v1/chat/completions router (Cursor/Aider/curl)    |
|  - 1-click PNG Telemetry Card export for sharing usage stats            |
|  - Chrome MV3 Extension: credit telemetry + explicit 1-click Claim&Fill |
+-----------------------------------+-------------------------------------+
                                    | Blind WebSocket Relay (ws://.../ws)
                                    v
+-------------------------------------------------------------------------+
|  UNBURN MARKET  (http://127.0.0.1:4243 | ~2.2 MB RAM | Docker/Fly.io)   |
|  - Polymarket-style Web Credit Exchange (6 solid brand markets)         |
|  - Instant /v1 API Clearing (2-phase metered EIP-712 vouchers)          |
|  - Creative Job-Intent Escrow (Higgsfield / Runway / Kling <-> OpenAI)  |
|  - Bilateral Credit Offset (0% netting fee, $0 USDC cold start)         |
+-----------------------------------+-------------------------------------+
                                    | Optional batchSettle / netSettle
                                    v
+-------------------------------------------------------------------------+
|  UnburnVault.sol (Base L2)                                              |
|  - 15m withdrawal cooldown, freeBalance() Sybil check, JobEscrow        |
+-------------------------------------------------------------------------+
```

---

## CLI Reference

```bash
unburn install     # Install background daemon, OS top-bar popover & extension files
unburn uninstall   # Remove daemon & top-bar integration cleanly
unburn audit       # Print local auto-discovered AI quota & burn audit
unburn start       # Run local daemon & dashboard on http://127.0.0.1:4242
```

---

## FAQ

### How do I track my Claude Max 5-hour limit on Linux or Windows?
Run `npx github:ArturInspector/unburn`. UNBURN installs a lightweight Go background service (`~15 MB` RAM) that reads your local `~/.claude/projects` JSONL files directly — no API keys or cloud login required — and shows exact 5-hour block utilization and reset time in your GNOME top bar, Windows tray, or `http://127.0.0.1:4242`.

### Does UNBURN support Google Antigravity token and quota tracking?
Yes. UNBURN parses `PLANNER_RESPONSE` token records (`input_tokens`, `cache_read_tokens`, `output_tokens`) from local `~/.gemini/antigravity/brain/*/.system_generated/logs/transcript.jsonl` files using a file-mtime cache so warm scans finish in ~30ms.

### Does UNBURN steal cookies, bypass CAPTCHAs, or violate account security?
No. All telemetry stays strictly on `127.0.0.1`. API keys never leave your machine (`~/.unburn/keys.json` mode `0600`). For web-only platforms like Higgsfield or Runway, the Chrome extension only fills a prompt when you explicitly click **Claim & Fill** — you always review the prompt and click Generate yourself.

### How can I self-host UNBURN MARKET on my own domain?
Run `./deploy.sh` (Fly.io with `fly.toml` and `Dockerfile`) or connect this repository directly to Render using `render.yaml`.

---

## License

MIT
