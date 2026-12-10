/**
 * Unburn Manifest V3 Background Service Worker
 *
 * Works 100% standalone in Chrome/Edge/Brave (local chrome.storage.local),
 * AND automatically syncs with the local Go daemon (http://127.0.0.1:4242) when running.
 */

const LOCAL_API = "http://127.0.0.1:4242";

const KNOWN_SITES = {
  "higgsfield.ai": { name: "Higgsfield Plus ($59)", monthlyUsd: 59, monthlyCredits: 600, manageUrl: "https://higgsfield.ai/pricing" },
  "claude.ai": { name: "Claude Pro/Max", monthlyUsd: 20, monthlyCredits: 0, manageUrl: "https://claude.ai/settings/billing" },
  "chatgpt.com": { name: "ChatGPT Plus/Pro", monthlyUsd: 20, monthlyCredits: 0, manageUrl: "https://chatgpt.com/#settings/Subscription" },
  "cursor.com": { name: "Cursor Pro ($20)", monthlyUsd: 20, monthlyCredits: 0, manageUrl: "https://www.cursor.com/settings" },
  "app.runwayml.com": { name: "Runway Pro ($35)", monthlyUsd: 35, monthlyCredits: 2250, manageUrl: "https://app.runwayml.com/settings/billing" },
  "runwayml.com": { name: "Runway Pro ($35)", monthlyUsd: 35, monthlyCredits: 2250, manageUrl: "https://app.runwayml.com/settings/billing" },
  "app.klingai.com": { name: "Kling AI ($37)", monthlyUsd: 37, monthlyCredits: 3000, manageUrl: "https://app.klingai.com/global/membership/membership-plan" },
  "klingai.com": { name: "Kling AI ($37)", monthlyUsd: 37, monthlyCredits: 3000, manageUrl: "https://app.klingai.com/global/membership/membership-plan" },
  "midjourney.com": { name: "Midjourney ($30)", monthlyUsd: 30, monthlyCredits: 15, manageUrl: "https://www.midjourney.com/account" },
  "elevenlabs.io": { name: "ElevenLabs ($22)", monthlyUsd: 22, monthlyCredits: 100000, manageUrl: "https://elevenlabs.io/app/subscription" },
  "perplexity.ai": { name: "Perplexity Pro ($20)", monthlyUsd: 20, monthlyCredits: 0, manageUrl: "https://www.perplexity.ai/settings/account" },
  "suno.com": { name: "Suno Pro ($10)", monthlyUsd: 10, monthlyCredits: 2500, manageUrl: "https://suno.com/account" },
};

function normalizeDomain(hostname) {
  const h = (hostname || "").replace(/^www\./, "").toLowerCase();
  for (const key of Object.keys(KNOWN_SITES)) {
    if (h === key || h.endsWith("." + key)) return key;
  }
  return null;
}

async function getStore() {
  const data = await chrome.storage.local.get(["subs", "activity", "lastAlertDay"]);
  return {
    subs: data.subs || [
      { id: "higgsfield", domain: "higgsfield.ai", name: "Higgsfield Plus ($59)", monthlyUsd: 59, monthlyCredits: 600, renewalDay: 15, manageUrl: "https://higgsfield.ai/pricing" },
      { id: "claude", domain: "claude.ai", name: "Claude Max ($200)", monthlyUsd: 200, monthlyCredits: 0, renewalDay: 1, manageUrl: "https://claude.ai/settings/billing" },
    ],
    activity: data.activity || {},
    lastAlertDay: data.lastAlertDay || "",
  };
}

async function syncToLocalDaemon(payload) {
  try {
    await fetch(`${LOCAL_API}/api/telemetry/ping`, {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify(payload),
    });
  } catch {
    // Local Go daemon is optional — extension works standalone
  }
}

async function recordActivity(domain, activeSeconds, detectedCredits = null, detectedCreditsRaw = "") {
  const dom = normalizeDomain(domain);
  if (!dom) return;

  const st = await getStore();
  const cur = st.activity[dom] || { activeSec30d: 0, lastSeenAt: 0, detectedCredits: null, detectedCreditsRaw: "", dailyCredits: {} };
  cur.activeSec30d += activeSeconds;
  cur.lastSeenAt = Date.now();
  if (detectedCredits !== null && detectedCredits !== undefined) {
    cur.detectedCredits = detectedCredits;
    cur.detectedCreditsRaw = detectedCreditsRaw;
    if (!cur.dailyCredits) cur.dailyCredits = {};
    const dayKey = new Date().toISOString().slice(0, 10);
    cur.dailyCredits[dayKey] = detectedCredits;
  }
  st.activity[dom] = cur;
  await chrome.storage.local.set({ activity: st.activity });

  await syncToLocalDaemon({
    domain: dom,
    active_seconds: activeSeconds,
    detected_credits: detectedCredits,
    detected_credits_raw: detectedCreditsRaw,
  });
}

function daysUntilRenewal(renewalDay) {
  const now = new Date();
  const day = Math.max(1, Math.min(28, Number(renewalDay) || 1));
  let next = new Date(now.getFullYear(), now.getMonth(), day, 23, 59, 59);
  if (next.getTime() < now.getTime()) {
    next = new Date(now.getFullYear(), now.getMonth() + 1, day, 23, 59, 59);
  }
  return Math.max(0, Math.ceil((next.getTime() - now.getTime()) / (24 * 60 * 60 * 1000)));
}

async function checkRenewalAlerts() {
  const st = await getStore();
  const todayKey = new Date().toISOString().slice(0, 10);
  if (st.lastAlertDay === todayKey) return;

  let fired = false;
  for (const sub of st.subs) {
    const daysLeft = daysUntilRenewal(sub.renewalDay);
    if (daysLeft > 3) continue;
    const act = st.activity[sub.domain];
    const idleDays = act?.lastSeenAt ? Math.floor((Date.now() - act.lastSeenAt) / (24 * 60 * 60 * 1000)) : 30;
    if (idleDays >= 7 || (act?.activeSec30d || 0) < 1800) {
      chrome.notifications.create(`unburn_${sub.id}_${todayKey}`, {
        type: "basic",
        iconUrl: "icon.png",
        title: `⚠️ ${sub.name} renews in ${daysLeft}d`,
        message: `Low recent activity detected. Review or pause before paying $${sub.monthlyUsd}.`,
      });
      fired = true;
    }
  }
  if (fired) {
    await chrome.storage.local.set({ lastAlertDay: todayKey });
  }
}

chrome.runtime.onInstalled.addListener(() => {
  chrome.alarms.create("unburn_tick", { periodInMinutes: 1 });
  chrome.alarms.create("unburn_alerts", { periodInMinutes: 60 });
});

chrome.alarms.onAlarm.addListener(async (alarm) => {
  if (alarm.name === "unburn_tick") {
    const [tab] = await chrome.tabs.query({ active: true, lastFocusedWindow: true });
    if (tab?.url) {
      try {
        const u = new URL(tab.url);
        await recordActivity(u.hostname, 60);
      } catch {}
    }
  } else if (alarm.name === "unburn_alerts") {
    await checkRenewalAlerts();
  }
});

chrome.runtime.onMessage.addListener((msg, _sender, sendResponse) => {
  if (msg?.type === "UNBURN_PAGE_PING") {
    recordActivity(msg.domain, 15, msg.detectedCredits, msg.detectedCreditsRaw)
      .then(() => sendResponse({ ok: true }))
      .catch(() => sendResponse({ ok: false }));
    return true;
  }
});
