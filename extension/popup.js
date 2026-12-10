const LOCAL_API = "http://127.0.0.1:4242";
const $ = (id) => document.getElementById(id);

function shortName(name) {
  return String(name || "").replace(/\s*\(\$\d+[^)]*\)\s*$/, "").trim();
}

function iconHTML(providerOrDomain) {
  const s = String(providerOrDomain || "").toLowerCase();
  if (s.includes("higgsfield")) return `<div class="ico higgsfield">H</div>`;
  if (s.includes("claude")) {
    return `<div class="ico claude"><svg width="12" height="12" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2.2" stroke-linecap="round"><path d="M12 3v18M3 12h18M5.6 5.6l12.8 12.8M18.4 5.6 5.6 18.4"/></svg></div>`;
  }
  if (s.includes("runway")) return `<div class="ico">R</div>`;
  if (s.includes("kling")) return `<div class="ico">K</div>`;
  if (s.includes("cursor")) return `<div class="ico">C</div>`;
  if (s.includes("chatgpt") || s.includes("openai")) return `<div class="ico">O</div>`;
  return `<div class="ico">${(s[0] || "A").toUpperCase()}</div>`;
}

async function fetchDaemonOverview() {
  try {
    const res = await fetch(`${LOCAL_API}/api/overview`);
    if (res.ok) {
      $("daemonDot").classList.add("on");
      return await res.json();
    }
  } catch {}
  return null;
}

function renderCard(item) {
  const pct = Math.min(100, Math.max(0, Math.round(item.pct)));
  const isGood = pct >= 50;
  const isBad = pct > 0 && pct < 35;
  const fillCls = isGood ? "good" : isBad ? "bad" : "";
  const pctCls = isBad ? "bad" : "";

  return `
  <div class="sub-card">
    <div class="sub-top">
      ${iconHTML(item.iconKey)}
      <div class="sub-name">${shortName(item.name)}</div>
      <div class="sub-meta">
        <span>$${Math.round(item.monthlyUsd)}</span>
        <span class="p ${pctCls}">${pct}%</span>
      </div>
    </div>
    <div class="track"><div class="fill ${fillCls}" style="width:${pct}%"></div></div>
  </div>`;
}

async function render() {
  const daemon = await fetchDaemonOverview();

  if (daemon?.summary && Array.isArray(daemon.subscriptions)) {
    $("heroExtracted").textContent = `$${daemon.summary.total_extracted_usd.toFixed(2)}`;
    $("heroBurned").textContent = `$${daemon.summary.total_wasted_usd.toFixed(2)}`;
    $("heroPct").textContent = `${daemon.summary.waste_pct}%`;

    const top3 = daemon.subscriptions.slice(0, 3).map((s) => ({
      iconKey: s.provider || s.name,
      name: s.name,
      monthlyUsd: s.monthly_usd,
      pct: s.utilization_pct,
    }));
    $("subsList").innerHTML = top3.map(renderCard).join("");
    return;
  }

  // Standalone fallback when local Go daemon is not running
  const data = await chrome.storage.local.get(["subs", "activity"]);
  const subs = data.subs || [
    { id: "higgsfield", domain: "higgsfield.ai", name: "Higgsfield", monthlyUsd: 59, monthlyCredits: 600, renewalDay: 15 },
    { id: "claude", domain: "claude.ai", name: "Claude Max", monthlyUsd: 200, monthlyCredits: 0, renewalDay: 1 },
    { id: "runway", domain: "app.runwayml.com", name: "Runway Pro", monthlyUsd: 35, monthlyCredits: 2250, renewalDay: 15 },
  ];
  const activity = data.activity || {};

  let total = 0;
  let extracted = 0;
  const rows = subs.map((s) => {
    total += s.monthlyUsd;
    const act = activity[s.domain] || {};
    let used = ((act.activeSec30d || 0) / 3600) * 2.5;
    if (act.detectedCredits != null && s.monthlyCredits > 0) {
      used = Math.max(0, s.monthlyUsd * ((s.monthlyCredits - act.detectedCredits) / s.monthlyCredits));
    }
    extracted += Math.min(s.monthlyUsd, used);
    const pct = s.monthlyUsd > 0 ? Math.min(100, Math.round((used / s.monthlyUsd) * 100)) : 0;
    return { iconKey: s.domain, name: s.name, monthlyUsd: s.monthlyUsd, pct };
  });

  const burned = Math.max(0, total - extracted);
  const wastePct = total > 0 ? Math.round((burned / total) * 100) : 0;
  $("heroExtracted").textContent = `$${extracted.toFixed(2)}`;
  $("heroBurned").textContent = `$${burned.toFixed(2)}`;
  $("heroPct").textContent = `${wastePct}%`;
  $("subsList").innerHTML = rows.slice(0, 3).map(renderCard).join("");
}

$("showAddBtn").addEventListener("click", () => {
  $("mainView").classList.add("hidden");
  $("addView").classList.remove("hidden");
});
$("cancelAddBtn").addEventListener("click", () => {
  $("addView").classList.add("hidden");
  $("mainView").classList.remove("hidden");
});
$("openDashBtn").addEventListener("click", () => chrome.tabs.create({ url: LOCAL_API }));
$("syncBtn").addEventListener("click", async () => {
  const btn = $("syncBtn");
  btn.style.opacity = "0.4";
  fetch(`${LOCAL_API}/api/discover/rescan`, { method: "POST" }).catch(() => {});
  chrome.runtime.sendMessage({ type: "UNBURN_SYNC_ALL" }, () => {
    btn.style.opacity = "1";
    render();
  });
});

$("saveSubBtn").addEventListener("click", async () => {
  const [domain, name, price, credits, manageUrl] = $("presetSel").value.split("|");
  const renewalDay = parseInt($("dayInput").value || "1", 10);
  const data = await chrome.storage.local.get(["subs"]);
  const subs = data.subs || [];
  subs.push({ id: "sub_" + Date.now(), domain, name, monthlyUsd: Number(price), monthlyCredits: Number(credits), renewalDay, manageUrl });
  await chrome.storage.local.set({ subs });

  fetch(`${LOCAL_API}/api/subscriptions`, {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify({ name, domain, monthly_usd: Number(price), monthly_credits: Number(credits), renewal_day: renewalDay, manage_url: manageUrl }),
  }).catch(() => {});

  $("addView").classList.add("hidden");
  $("mainView").classList.remove("hidden");
  render();
});

render();
