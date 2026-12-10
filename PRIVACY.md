# UNBURN Privacy Policy

Last updated: December 10, 2026

UNBURN is a 100% local, open-source AI subscription and expiring-credit monitor.

## Data Collection & Storage
- **Zero cloud collection:** UNBURN does **not** send, sell, or transmit any personal data, browsing history, prompts, chat messages, credentials, cookies, or API keys to any remote server operated by us or any third party.
- **Strictly local storage:** All tracked subscription plans, visible credit counts, and active-time counters are stored exclusively on your own device inside `chrome.storage.local` and optionally synced over localhost (`http://127.0.0.1:4242`) to your own local UNBURN desktop daemon if you choose to run it.
- **Read-only UI inspection:** On supported AI web applications (such as Higgsfield, Runway, Kling, Claude, ChatGPT, Cursor, Windsurf, Midjourney, ElevenLabs, Suno, and Perplexity), the content script reads only visible UI badges for plan tier, remaining credits, and billing renewal dates. It never reads chat content, prompts, passwords, or authentication cookies.

## Permissions Used
- `storage`: Saves your tracked subscriptions and local activity totals in `chrome.storage.local`.
- `alarms`: Runs a lightweight local timer to track active minutes on supported AI sites and check upcoming renewal alerts.
- `notifications`: Displays local browser notifications before an underused subscription renews.
- `tabs`: Detects when a supported AI website is active and supports the user-triggered local "Sync" action to refresh billing pages in your own browser session.
- `host_permissions`: Scoped strictly to supported AI service domains and `http://127.0.0.1:4242/*` (local daemon).

## Contact & Source Code
Full source code is publicly auditable at: https://github.com/ArturInspector/unburn
