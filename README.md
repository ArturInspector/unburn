# UNBURN

**Track, optimize, and never waste your AI subscription limits.**

Zero-config local AI subscription monitor that lives in your OS top bar (**macOS Menu Bar**, **Windows System Tray**, **Linux GNOME Top Bar**) + Chrome/Edge/Brave popup. 100% local, zero cloud telemetry, zero credential custody.

---

## Install (Pick Any Option)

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

### Option 3 — Paste into Codex / Claude Code / Cursor
```text
Install Unburn from https://github.com/ArturInspector/unburn on my OS: build & run `unburn install` (local daemon + native top-bar popover), copy `extension/` to `~/.unburn/extension`, and run `unburn audit`.
```

---

## What It Does Automatically
- **Local Disk Auto-Discovery**: Automatically detects `Claude Code`, `Codex CLI`, `Gemini CLI`, `Cursor`, `Windsurf`, and `GitHub Copilot` from local paths and JSONL logs — zero manual setup.
- **Browser Passive Discovery (`~/.unburn/extension`)**: Load unpacked in `chrome://extensions` → browse `Higgsfield`, `Runway`, `Kling`, `Midjourney`, `ElevenLabs`, `Suno`, `Claude`, `ChatGPT`, `Cursor`, `Windsurf`, or `Perplexity` normally. Plans, remaining credits, and renewal dates sync strictly locally to `127.0.0.1:4242`.
- **Native OS Popovers**:
  - **Linux GNOME 45–50+**: `desktop/gnome/unburn@unburn.app` (installed automatically by `unburn install`)
  - **macOS**: Native SwiftUI `MenuBarExtra` (`desktop/macos/build-app.sh`)
  - **Windows**: Native `.NET 8 WPF` System Tray flyout (`desktop/windows/UnburnTray.csproj`)

## CLI
```bash
unburn install     # Install background daemon + OS top-bar popover
unburn uninstall   # Remove daemon & top-bar integration
unburn audit       # Print auto-discovered AI subscription audit
unburn start       # Run local daemon + web dashboard on 127.0.0.1:4242
```

## License
MIT
