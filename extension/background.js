/**
 * Unburn Manifest V3 Background Service Worker
 *
 * - Zero-config auto-discovery: automatically registers AI subscriptions as you browse
 *   Higgsfield, Claude, ChatGPT, Runway, Kling, Cursor, Windsurf, ElevenLabs, Suno, etc.
 * - Background Refresh (`UNBURN_SYNC_ALL`): quietly opens each discovered billing page in an
 *   inactive local tab inside your own browser session for 4.5s, reads visible badges, and closes it.
 * - Syncs strictly to your local Go daemon (http://127.0.0.1:4242) when running.
 */

const LOCAL_API = "http://127.0.0.1:4242";

const KNOWN_SITES = {
  "higgsfield.ai": { id: "higgsfield", name: "Higgsfield Plus", monthlyUsd: 59, monthlyCredits: 600, manageUrl: "https://higgsfield.ai/pricing" },
  "claude.ai": { id: "claude", name: "Claude Pro", monthlyUsd: 20, monthlyCredits: 0, manageUrl: "https://claude.ai/settings/billing" },
  "chatgpt.com": { id: "openai", name: "ChatGPT Plus", monthlyUsd: 20, monthlyCredits: 0, manageUrl: "https://chatgpt.com/#settings/Subscription" },
  "gemini.google.com": { id: "gemini", name: "Google AI Pro", monthlyUsd: 20, monthlyCredits: 0, manageUrl: "https://one.google.com/settings" },
  "cursor.com": { id: "cursor", name: "Cursor Pro", monthlyUsd: 20, monthlyCredits: 0, manageUrl: "https://www.cursor.com/settings" },
  "windsurf.com": { id: "windsurf", name: "Windsurf Pro", monthlyUsd: 15, monthlyCredits: 500, manageUrl: "https://windsurf.com/subscription" },
  "codeium.com": { id: "windsurf", name: "Windsurf Pro", monthlyUsd: 15, monthlyCredits: 500, manageUrl: "https://windsurf.com/subscription" },
  "app.runwayml.com": { id: "runway", name: "Runway Pro", monthlyUsd: 35, monthlyCredits: 2250, manageUrl: "https://app.runwayml.com/settings/billing" },
  "runwayml.com": { id: "runway", name: "Runway Pro", monthlyUsd: 35, monthlyCredits: 2250, manageUrl: "https://app.runwayml.com/settings/billing" },
  "app.klingai.com": { id: "kling", name: "Kling AI Pro", monthlyUsd: 37, monthlyCredits: 3000, manageUrl: "https://app.klingai.com/global/membership/membership-plan" },
  "klingai.com": { id: "kling", name: "Kling AI Pro", monthlyUsd: 37, monthlyCredits: 3000, manageUrl: "https://app.klingai.com/global/membership/membership-plan" },
  "midjourney.com": { id: "midjourney", name: "Midjourney Standard", monthlyUsd: 30, monthlyCredits: 15, manageUrl: "https://www.midjourney.com/account" },
  "elevenlabs.io": { id: "elevenlabs", name: "ElevenLabs Creator", monthlyUsd: 22, monthlyCredits: 100000, manageUrl: "https://elevenlabs.io/app/subscription" },
  "perplexity.ai": { id: "perplexity", name: "Perplexity Pro", monthlyUsd: 20, monthlyCredits: 0, manageUrl: "https://www.perplexity.ai/settings/account" },
  "suno.com": { id: "suno", name: "Suno Pro", monthlyUsd: 10, monthlyCredits: 2500, manageUrl: "https://suno.com/account" },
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
    subs: Array.isArray(data.subs) ? data.subs : [],
    activity: data.activity || {},
    lastAlertDay: data.lastAlertDay || "",
  };
}

async function postLocal(path, payload) {
  try {
    await fetch(`${LOCAL_API}${path}`, {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify(payload),
    });
  } catch {
    // Local Go daemon is optional — extension works standalone
  }
}

async function autoRegisterLocalSub(st, dom, info) {
  const planLow = (info.detectedPlan || "").toLowerCase();
  if (planLow === "free" || planLow === "free plan") return;
  const isPaidSignal = info.detectedCredits !== null || (planLow !== "") || info.monthlyUsd > 0 || info.loggedIn;
  if (!isPaidSignal) return;

  const meta = KNOWN_SITES[dom];
  if (!meta) return;

  const existing = st.subs.find((s) => s.domain === dom || s.id === meta.id);
  if (!existing) {
    st.subs.push({
      id: meta.id,
      domain: dom,
      name: info.detectedPlan ? `${meta.name.split(" ")[0]} ${info.detectedPlan}` : meta.name,
      monthlyUsd: info.monthlyUsd || meta.monthlyUsd,
      monthlyCredits: info.monthlyCredits || meta.monthlyCredits,
      renewalDay: info.renewalDay || 1,
      manageUrl: meta.manageUrl,
      autoDetected: true,
    });
  } else {
    if (info.monthlyUsd > 0 && existing.autoDetected) existing.monthlyUsd = info.monthlyUsd;
    if (info.monthlyCredits > 0 && existing.autoDetected) existing.monthlyCredits = info.monthlyCredits;
    if (info.renewalDay >= 1 && info.renewalDay <= 28) existing.renewalDay = info.renewalDay;
  }
  await chrome.storage.local.set({ subs: st.subs });
}

async function recordActivity(domain, activeSeconds, opts = {}) {
  const dom = normalizeDomain(domain);
  if (!dom) return;

  const st = await getStore();
  const cur = st.activity[dom] || { activeSec30d: 0, lastSeenAt: 0, detectedCredits: null, detectedCreditsRaw: "", dailyCredits: {} };
  cur.activeSec30d += activeSeconds;
  cur.lastSeenAt = Date.now();
  if (opts.detectedCredits !== null && opts.detectedCredits !== undefined) {
    cur.detectedCredits = opts.detectedCredits;
    cur.detectedCreditsRaw = opts.detectedCreditsRaw || "";
    if (!cur.dailyCredits) cur.dailyCredits = {};
    const dayKey = new Date().toISOString().slice(0, 10);
    cur.dailyCredits[dayKey] = opts.detectedCredits;
  }
  if (opts.detectedPlan) cur.detectedPlan = opts.detectedPlan;
  st.activity[dom] = cur;
  await chrome.storage.local.set({ activity: st.activity });

  await autoRegisterLocalSub(st, dom, {
    detectedCredits: opts.detectedCredits ?? null,
    detectedPlan: opts.detectedPlan || "",
    monthlyUsd: opts.monthlyUsd || 0,
    monthlyCredits: opts.monthlyCredits || 0,
    renewalDay: opts.renewalDay || 0,
    loggedIn: !!opts.loggedIn,
  });

  await postLocal("/api/telemetry/ping", {
    domain: dom,
    active_seconds: activeSeconds,
    detected_credits: opts.detectedCredits ?? null,
    detected_credits_raw: opts.detectedCreditsRaw || "",
    detected_plan: opts.detectedPlan || "",
    renewal_day: opts.renewalDay || 0,
    monthly_usd: opts.monthlyUsd || 0,
    monthly_credits: opts.monthlyCredits || 0,
    logged_in: !!opts.loggedIn,
  });

  if (opts.billingSnippet) {
    await postLocal("/api/discover", {
      domain: dom,
      detected_plan: opts.detectedPlan || "",
      monthly_usd: opts.monthlyUsd || 0,
      monthly_credits: opts.monthlyCredits || 0,
      renewal_day: opts.renewalDay || 0,
      billing_snippet: opts.billingSnippet,
      detection_source: "browser",
    });
  }
}

// Quietly refresh discovered billing pages inside user's own local browser session
async function syncDiscoveredBillingTabs() {
  let urls = [];
  try {
    const res = await fetch(`${LOCAL_API}/api/overview`);
    if (res.ok) {
      const ov = await res.json();
      urls = (ov.subscriptions || []).map((s) => s.manage_url).filter((u) => u && u.startsWith("https://"));
    }
  } catch {
    const st = await getStore();
    urls = st.subs.map((s) => s.manageUrl).filter((u) => u && u.startsWith("https://"));
  }

  const unique = [...new Set(urls)].slice(0, 6);
  for (const url of unique) {
    try {
      const tab = await chrome.tabs.create({ url, active: false });
      await new Promise((resolve) => setTimeout(resolve, 4500));
      if (tab?.id) {
        try { await chrome.tabs.remove(tab.id); } catch {}
      }
    } catch {}
  }
  return unique.length;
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
        title: `${sub.name} renews in ${daysLeft}d`,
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
    recordActivity(msg.domain, 15, msg)
      .then(() => sendResponse({ ok: true }))
      .catch(() => sendResponse({ ok: false }));
    return true;
  }
  if (msg?.type === "UNBURN_SYNC_ALL") {
    syncDiscoveredBillingTabs()
      .then((count) => sendResponse({ ok: true, count }))
      .catch(() => sendResponse({ ok: false, count: 0 }));
    return true;
  }
});
