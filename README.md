# Unburn

**Zero-config local AI subscription & expiring-limit monitor for macOS, Windows, and Linux.**

Unburn lives in your OS top bar (macOS Menu Bar, Linux GNOME Top Bar, Windows System Tray), automatically discovers your local AI tools and web subscriptions, tracks real utilization vs. waste, and warns before unused credits burn.

100% local. Zero cloud telemetry. Zero credential or cookie custody.

---

## Core Features

1. **Native OS Top Bar / Menu Bar / System Tray Popovers**
   - **macOS (`desktop/macos/`)**: Native SwiftUI `MenuBarExtra` (`Unburn.app`, `LSUIElement=true`, no Dock icon, bundles local Go daemon).
   - **Linux GNOME (`desktop/gnome/`)**: Native GNOME Shell 45–50+ Top Bar popover embedded directly into the `unburn` binary (`unburn install`).
   - **Windows (`desktop/windows/`)**: Native `.NET 8 WPF` System Tray flyout (`UnburnTray.exe`) positioned cleanly above the taskbar.
2. **Zero-Config Local Auto-Discovery**
   - **Disk scan (`internal/discover/`)**: Automatically detects installed AI tools (`Claude Code`, `Codex CLI`, `Gemini CLI`, `Cursor`, `Windsurf`, `GitHub Copilot`) via read-only path checks and local JSONL usage logs.
   - **Browser passive discovery (`extension/`)**: Read-only Chrome / Edge / Brave Manifest V3 adapter detects logged-in plans, live remaining credits, and renewal dates on `Higgsfield`, `Runway`, `Kling`, `Midjourney`, `ElevenLabs`, `Suno`, `Claude`, `ChatGPT`, `Cursor`, `Windsurf`, and `Perplexity` as you browse—plus 1-click local `Sync`.
3. **Exact Local CLI Audit & Auto-Burn Queue**
   - Deduplicates Claude Code JSONL (`message.id:requestId`), tracks discrete 5-hour rolling windows, Codex CLI `total_token_usage` deltas, and Gemini CLI sessions.
   - Executes user-configured local Auto-Burn commands before rolling limits reset.

---

## Quick Start

### Linux (GNOME Top Bar + systemd daemon)
```bash
go build -o unburn ./cmd/unburn
./unburn install
```
Installs `~/.local/bin/unburn`, enables the background `systemd --user` daemon on `127.0.0.1:4242`, and installs the native GNOME Shell Top Bar extension to `~/.local/share/gnome-shell/extensions/unburn@unburn.app/`.

### macOS (Native SwiftUI Menu Bar)
```bash
go build -o dist/unburn-darwin-arm64 ./cmd/unburn
./desktop/macos/build-app.sh dist/Unburn.app
open dist/Unburn.app
```

### Windows (Native WPF System Tray)
```powershell
go build -o dist/unburn.exe ./cmd/unburn
dotnet publish desktop/windows/UnburnTray.csproj -c Release -r win-x64 -o dist/win
.\dist\win\UnburnTray.exe
```

### Chrome / Edge / Brave Extension
1. Open `chrome://extensions` → enable **Developer mode**
2. Click **Load unpacked** → select the `extension/` folder
3. Browse your AI tools normally — subscriptions and credits auto-sync locally to `127.0.0.1:4242`.

---

## CLI Commands
```bash
unburn install     # Install autostart daemon + native OS top-bar integration
unburn uninstall   # Remove autostart & top-bar integration
unburn audit       # Print terminal audit of auto-discovered AI subscriptions
unburn start       # Run local daemon + minimal web UI on 127.0.0.1:4242
```

## License
MIT
