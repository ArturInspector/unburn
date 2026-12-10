# Chrome Web Store Submission Checklist

Upload file: `dist/unburn-chrome-extension.zip` (generated from `extension/`).

## Store Listing Fields
- **Name:** `UNBURN — AI Subscription & Limit Optimizer`
- **Short description (<=132 chars):** `Track AI subscriptions & expiring credits locally across Higgsfield, Claude, ChatGPT, Runway, Kling, Cursor, Midjourney & ElevenLabs.`
- **Category:** `Productivity`
- **Privacy Policy URL:** `https://github.com/ArturInspector/unburn/blob/main/PRIVACY.md`
- **Homepage URL:** `https://github.com/ArturInspector/unburn`

## Single Purpose Statement
Track active usage, remaining credits, and renewal dates of user-owned AI subscriptions locally so paid credits do not expire unused.

## Permission Justifications (Copy-Paste into Chrome Web Store Privacy Tab)
- **`storage`**: Stores the user's tracked AI subscription list, local active-time totals, and visible credit counters strictly in `chrome.storage.local`.
- **`alarms`**: Schedules periodic local checks (every 1 minute for active-tab time tracking on supported AI domains, and every 60 minutes to check if a subscription renews within 3 days).
- **`notifications`**: Sends local desktop alerts 3 days before an underused AI subscription renews so the user can review or pause it.
- **`tabs`**: Reads the hostname of the active tab on supported AI domains to log active usage minutes, opens the user's local dashboard (`http://127.0.0.1:4242`) on click, and supports the user-initiated "Sync" action to briefly open billing pages in inactive local tabs.
- **`host_permissions`**: Limited strictly to the supported AI web tool domains (to read visible credit/plan UI counters via read-only content scripts) and `http://127.0.0.1:4242/*` to sync with the user's optional local UNBURN desktop binary.
- **Remote code:** `No, I am not using remote code.`

## After Google Approves the Extension
Copy the 32-character Extension ID from the Chrome Web Store URL and set:
1. `ChromeWebStoreExtensionID = "<32-char-id>"` in `internal/installer/installer.go`
2. Rebuild & push — `unburn install` will automatically register Chrome's official `External Extensions` prompt on Linux, macOS, and Windows so users install the extension in 1 click without Developer Mode.
