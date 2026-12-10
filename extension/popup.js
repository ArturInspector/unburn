const LOCAL_API = "http://127.0.0.1:4242";
const $ = (id) => document.getElementById(id);

function iconFor(name, provider) {
  const key = (provider || name || "").toLowerCase();
  if (key.includes("claude")) {
    return `<div class="ico claude"><svg width="13" height="13" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2.2" stroke-linecap="round"><path d="M12 3v18M3 12h18M5.6 5.6l12.8 12.8M18.4 5.6 5.6 18.4"/></svg></div>`;
  }
  if (key.includes("higgsfield")) return `<div class="ico higgsfield">H</div>`;
  if (key.includes("runway")) return `<div class="ico">R</div>`;
  return `<div class="ico">${(name || "?").trim().charAt(0).toUpperCase()}</div>`;
}

function cleanName(name) {
  return String(name || "PLAN").replace(/\s*\(\$\d+\)/, "").trim();
}

function renderCards(items) {
  const top3 = (items || []).slice(0, 3);
  if (!top3.length) {
    $("subsList").innerHTML = `<div style="padding:14px 4px;text-align:center;color:var(--muted);font-size:11px;letter-spacing:0.05em;text-transform:uppercase">Visit an AI tool or click Sync</div>`;
    return;
  }
  $("subsList").innerHTML = top3.map((item) => {
    const pct = Math.max(0, Math.min(100, Math.round(item.pct || 0)));
    return `
      <div class="sub-card">
        <div class="sub-top">
          ${iconFor(item.name, item.provider)}
          <div class="sub-name">${cleanName(item.name)}</div>
          <div class="sub-pct">${pct}%</div>
        </div>
        <div class="track"><div class="fill" style="width:${pct}%"></div></div>
      </div>
    `;
  }).join("");
}

async function fetchDaemonOverview() {
  try {
    const ctrl = new AbortController();
    const t = setTimeout(() => ctrl.abort(), 900);
    const res = await fetch(`${LOCAL_API}/api/overview`, { signal: ctrl.signal });
    clearTimeout(t);
    if (!res.ok) return null;
    return await res.json();
  } catch {
    return null;
  }
}

async function render() {
  const daemon = await fetchDaemonOverview();
  $("daemonDot").classList.toggle("on", !!daemon);

  if (daemon) {
    $("heroUsed").textContent = `$${Number(daemon.summary.total_extracted_usd || 0).toFixed(2)}`;
    $("heroPct").textContent = `${Math.round(daemon.summary.waste_pct || 0)}%`;
    renderCards(
      (daemon.subscriptions || []).map((s) => ({
        name: s.name,
        provider: s.provider,
        pct: s.utilization_pct,
      }))
    );
    return;
  }

  const data = await chrome.storage.local.get(["subs", "activity"]);
  const subs = Array.isArray(data.subs) ? data.subs : [];
  const activity = data.activity || {};
  let totalMonthly = 0;
  let totalExtracted = 0;

  const cards = subs.map((sub) => {
    totalMonthly += Number(sub.monthlyUsd || 0);
    const act = activity[sub.domain];
    let extracted = 0;
    if (act?.detectedCredits != null && sub.monthlyCredits > 0 && act.detectedCredits <= sub.monthlyCredits) {
      extracted = sub.monthlyUsd * ((sub.monthlyCredits - act.detectedCredits) / sub.monthlyCredits);
    } else if (act?.activeSec30d) {
      extracted = Math.min(sub.monthlyUsd, (act.activeSec30d / 3600) * 2.5);
    }
    totalExtracted += Math.min(sub.monthlyUsd, extracted);
    const pct = sub.monthlyUsd > 0 ? Math.round((extracted / sub.monthlyUsd) * 100) : 0;
    return { name: sub.name, provider: sub.id || sub.name, pct };
  });

  const wasted = Math.max(0, totalMonthly - totalExtracted);
  const wastePct = totalMonthly > 0 ? Math.round((wasted / totalMonthly) * 100) : 0;
  $("heroUsed").textContent = `$${totalExtracted.toFixed(2)}`;
  $("heroPct").textContent = `${wastePct}%`;
  renderCards(cards);
}

$("openDashBtn").addEventListener("click", () => chrome.tabs.create({ url: LOCAL_API }));
$("settingsBtn").addEventListener("click", () => chrome.tabs.create({ url: LOCAL_API }));
$("syncBtn").addEventListener("click", () => {
  const btn = $("syncBtn");
  btn.style.opacity = "0.4";
  fetch(`${LOCAL_API}/api/discover/rescan`, { method: "POST" }).catch(() => {});
  chrome.runtime.sendMessage({ type: "UNBURN_SYNC_ALL" }, () => {
    btn.style.opacity = "1";
    render();
  });
});

render();
