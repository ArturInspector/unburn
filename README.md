# UNBURN

**Real-time AI Quota Monitor + Polymarket-Style Credit Exchange.**

Stop burning 70% of your monthly Claude, ChatGPT, Antigravity, Higgsfield, Runway, Kling, and Suno subscriptions to zero at the end of every cycle. UNBURN monitors your live 5-hour & 7-day windows locally from your OS top bar and lets you convert expiring AI credits into liquid OpenAI / Claude / Video balance with zero credential custody.

---

## Architecture

```text
+-------------------------------------------------------------------------+
|  LOCAL DESKTOP DAEMON  (http://127.0.0.1:4242)                          |
|  - Zero-config log parser: Claude Code, Codex CLI, Antigravity, Gemini  |
|  - Native OS Popovers: macOS Menu Bar | Windows Tray | Linux GNOME      |
|  - Local /v1/chat/completions router (Cursor, Claude Code, Aider, curl) |
|  - Chrome MV3 Extension: credit detection + explicit 1-click Claim&Fill |
+-----------------------------------+-------------------------------------+
                                    | Blind WebSocket Relay (ws://.../ws)
                                    v
+-------------------------------------------------------------------------+
|  UNBURN MARKET  (http://127.0.0.1:4243 | 1-click Fly.io / Docker)       |
|  - Polymarket-style Web Credit Exchange (Buy / Sell discount orderbook) |
|  - Track A: Instant /v1 API Clearing (2-Phase metered EIP-712 vouchers) |
|  - Track B: Creative Job-Intent Escrow (Higgsfield/Runway <-> OpenAI)   |
|  - Bilateral Credit Offset: 0%-fee netting, $0 USDC cold-start          |
+-----------------------------------+-------------------------------------+
                                    | Optional batchSettle / netSettle
                                    v
+-------------------------------------------------------------------------+
|  UnburnVault.sol (Base L2)                                              |
|  - 15m withdrawal cooldown + freeBalance() Sybil check + JobEscrow      |
+-------------------------------------------------------------------------+
```

---

## Quick Install (Desktop Monitor + Top Bar)

### Option 1 — `npx` (macOS / Linux / Windows)
```bash
npx github:ArturInspector/unburn
```

### Option 2 — One-line installer
**macOS / Linux:**
```bash
curl -fsSL https://raw.githubusercontent.com/ArturInspector/unburn/main/install.sh | sh
```
**Windows (PowerShell):**
```powershell
irm https://raw.githubusercontent.com/ArturInspector/unburn/main/install.ps1 | iex
```

### Option 3 — Run the Polymarket-Style Web Credit Exchange Locally or on Fly.io
```bash
# Run full-stack Web Credit Exchange + Blind Relay locally on http://127.0.0.1:4243
go run ./cmd/unburn-relay

# Or deploy your own public market to Fly.io in one command
fly deploy
```

---

## Core Capabilities

- **Exact Local Telemetry (`~28 MB` RAM, 0ms cloud overhead)**:
  - **Claude Code**: Deduplicated streaming chunks + discrete 5h rolling blocks + 7d quota.
  - **Codex CLI**: Cumulative token deltas + live OpenAI `rate_limits.primary` & plan-type detection.
  - **Antigravity**: Exact `PLANNER_RESPONSE` token parsing across `transcript.jsonl` (5h active block + 7d quota + reset countdown).
  - **Web Subscriptions (`extension/`)**: Passive local sync for Higgsfield, Runway, Kling, Midjourney, Suno, ElevenLabs, Cursor, and Windsurf.
- **Polymarket-Style Web Exchange (`http://127.0.0.1:4243`)**:
  - 6 live AI credit markets (`Higgsfield`, `Claude`, `Runway`, `OpenAI`, `Kling`, `Suno`) with split `BUY` / `SELL` cents pricing, sticky Trade Slip, Live Orderbook, Recent Trades tape, and automatic Local Daemon Bridge.
- **Zero-Collateral Cold Start**:
  - Fulfill a `$1.20` Higgsfield video job from your expiring credits -> requester signs an EIP-712 cumulative voucher -> your node immediately spends up to `$1.20` on the requester's OpenAI / Claude `/v1` API with `0%` bilateral netting fee even in strict `trustless` mode with `$0` on-chain USDC.
- **Explicit User-Consented Browser Extension (`dist/unburn-chrome-extension.zip`)**:
  - Load unpacked from `~/.unburn/extension` in `chrome://extensions`.
  - Shows matching open Credit Market jobs when browsing Higgsfield/Runway/Kling/Suno with full prompt preview and 1-click **Claim & Fill Prompt** (never reads cookies, never auto-submits, never bypasses CAPTCHAs).

---

## CLI Commands

```bash
unburn install     # Install background daemon + OS top-bar popover + extension bundle
unburn uninstall   # Remove daemon & top-bar integration
unburn audit       # Print auto-discovered AI subscription audit
unburn start       # Run local daemon + web dashboard on http://127.0.0.1:4242
```

## License

MIT
