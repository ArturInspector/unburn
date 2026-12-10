# Install UNBURN via AI Coding Agent (Codex / Claude Code / Cursor / Antigravity)

Copy-paste this single prompt into your coding agent:

```text
Install Unburn from https://github.com/ArturInspector/unburn locally on my machine:
1. Clone the repo (or run `npx github:ArturInspector/unburn`), build the Go binary (`./cmd/unburn`), and run `unburn install` so the local daemon (127.0.0.1:4242) and native OS top-bar popover (GNOME Top Bar on Linux, SwiftUI MenuBarExtra on macOS, or WPF System Tray on Windows) are enabled.
2. Copy the `extension/` folder to `~/.unburn/extension` and tell me the exact path to load it in Chrome/Brave.
3. Run `unburn audit` and show me which AI subscriptions were auto-discovered and how much quota is being used vs wasted.
```
