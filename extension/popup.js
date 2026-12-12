const LOCAL_API = "http://127.0.0.1:4242";
const $ = (id) => document.getElementById(id);

const TAB_PROVIDER_MAP = [
  { match: "higgsfield", provider: "higgsfield" },
  { match: "runway", provider: "runway" },
  { match: "kling", provider: "kling" },
  { match: "midjourney", provider: "midjourney" },
  { match: "suno", provider: "suno" },
];

let activeTabId = null;
let activeTabProvider = "";

function cleanName(name) {
  return String(name || "PLAN").replace(/\s*\(\$\d+\)/, "").trim();
}

function sevCls(pct) {
  if (pct >= 85) return "crit";
  if (pct >= 60) return "warn";
  return "ok";
}

function esc(s) {
  return String(s || "").replace(/[&<>"']/g, (c) => ({ "&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;", "'": "&#39;" }[c]));
}

async function detectActiveTab() {
  try {
    const tabs = await chrome.tabs.query({ active: true, currentWindow: true });
    const tab = tabs && tabs[0];
    if (!tab || !tab.url) return;
    activeTabId = tab.id;
    const host = new URL(tab.url).hostname.toLowerCase();
    for (const item of TAB_PROVIDER_MAP) {
      if (host.includes(item.match)) {
        activeTabProvider = item.provider;
        $("tabTag").textContent = item.provider.toUpperCase() + " TAB";
        $("marketLbl").textContent = item.provider.toUpperCase() + " JOBS";
        return;
      }
    }
  } catch {}
}

function renderQuotas(items) {
  const top3 = (items || []).slice(0, 3);
  if (!top3.length) {
    $("subsList").innerHTML = `<div class="row" style="color:var(--muted);font-family:var(--mono);font-size:10px">No AI plans detected yet.</div>`;
    return;
  }
  $("subsList").innerHTML = top3.map((item) => {
    const pct = Math.max(0, Math.min(100, Math.round(item.pct || 0)));
    const sv = sevCls(pct);
    return `
      <div class="row">
        <div class="row-top">
          <span class="r-name">${esc(cleanName(item.name))}</span>
          <span class="r-pct ${sv}">${pct}%</span>
        </div>
        <div class="track"><div class="fill ${sv}" style="width:${pct}%"></div></div>
      </div>
    `;
  }).join("");
}

function renderJobs(jobs) {
  const relevant = (jobs || []).filter((j) => {
    if (j.status !== "open" && j.status !== "claimed") return false;
    if (activeTabProvider && j.provider !== activeTabProvider) return false;
    return true;
  });
  const list = relevant.length ? relevant : (jobs || []).filter((j) => j.status === "open" || j.status === "claimed");
  $("heroJobs").textContent = String((jobs || []).filter((j) => j.status === "open").length);

  if (!list.length) {
    $("jobsList").innerHTML = `<div class="row" style="color:var(--muted);font-family:var(--mono);font-size:10px">No open credit market jobs right now. Open Exchange to post or connect relay.</div>`;
    return;
  }

  $("jobsList").innerHTML = list.slice(0, 3).map((j) => {
    const canClaim = j.status === "open" && j.local_role === "market";
    const canDeliver = j.status === "claimed" && j.local_role === "provider";
    let actionBlock = `<div style="font-family:var(--mono);font-size:9.5px;color:var(--dim)">${esc(j.status.toUpperCase())} | ${esc((j.local_role || "").toUpperCase())}</div>`;
    if (canClaim) {
      actionBlock = `<button class="btn primary" data-claim="${esc(j.id)}" data-prompt="${esc(j.prompt)}">Claim &amp; Fill Prompt</button>`;
    } else if (canDeliver) {
      actionBlock = `
        <button class="btn" data-fill="${esc(j.prompt)}" style="margin-bottom:5px">Fill Prompt Into Page</button>
        <div class="deliver-row">
          <input id="u-${esc(j.id)}" placeholder="Paste render URL (https://...)" />
          <button class="btn primary" style="width:auto;padding:5px 9px" data-deliver="${esc(j.id)}">Submit</button>
        </div>
      `;
    }
    return `
      <div class="job-card">
        <div class="job-top">
          <span class="job-title">${esc((j.provider || "").toUpperCase())} | ${esc(j.title)}</span>
          <span class="job-pay">+$${Number(j.payout_usd || 0).toFixed(2)}</span>
        </div>
        <div class="job-prompt">${esc(j.prompt)}</div>
        ${actionBlock}
      </div>
    `;
  }).join("");

  $("jobsList").querySelectorAll("[data-claim]").forEach((btn) => {
    btn.addEventListener("click", async () => {
      const id = btn.getAttribute("data-claim");
      const prompt = btn.getAttribute("data-prompt");
      const r = await fetch(`${LOCAL_API}/api/exchange/jobs/${encodeURIComponent(id)}/claim`, { method: "POST" });
      if (!r.ok) {
        const e = await r.json().catch(() => ({}));
        $("statusNote").textContent = e.error || "Claim failed";
        return;
      }
      await fillPromptInActiveTab(prompt);
      $("statusNote").textContent = "Claimed & filled prompt. Review and click Generate yourself.";
      render();
    });
  });

  $("jobsList").querySelectorAll("[data-fill]").forEach((btn) => {
    btn.addEventListener("click", async () => {
      await fillPromptInActiveTab(btn.getAttribute("data-fill"));
      $("statusNote").textContent = "Prompt filled into page input.";
    });
  });

  $("jobsList").querySelectorAll("[data-deliver]").forEach((btn) => {
    btn.addEventListener("click", async () => {
      const id = btn.getAttribute("data-deliver");
      const input = document.getElementById("u-" + id);
      const artUrl = input ? input.value.trim() : "";
      const r = await fetch(`${LOCAL_API}/api/exchange/jobs/${encodeURIComponent(id)}/deliver`, {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ artifact_url: artUrl }),
      });
      if (!r.ok) {
        const e = await r.json().catch(() => ({}));
        $("statusNote").textContent = e.error || "Delivery failed";
        return;
      }
      $("statusNote").textContent = "Submitted render URL. Waiting for requester approval.";
      render();
    });
  });
}

async function fillPromptInActiveTab(promptText) {
  if (!activeTabId || !promptText) return;
  try {
    await chrome.tabs.sendMessage(activeTabId, { type: "UNBURN_FILL_PROMPT", prompt: promptText });
  } catch {}
}

async function fetchJSON(path) {
  try {
    const ctrl = new AbortController();
    const t = setTimeout(() => ctrl.abort(), 1100);
    const res = await fetch(`${LOCAL_API}${path}`, { signal: ctrl.signal });
    clearTimeout(t);
    if (!res.ok) return null;
    return await res.json();
  } catch {
    return null;
  }
}

async function render() {
  await detectActiveTab();
  const [daemon, jobsResp] = await Promise.all([
    fetchJSON("/api/overview"),
    fetchJSON("/api/exchange/jobs"),
  ]);
  $("daemonDot").classList.toggle("on", !!daemon);

  if (daemon) {
    const net = Number(daemon.swap?.net_usd || 0);
    $("heroCredits").textContent = (net >= 0 ? "+$" : "-$") + Math.abs(net).toFixed(2);
    renderQuotas(
      (daemon.subscriptions || []).map((s) => ({
        name: s.name,
        provider: s.provider,
        pct: s.utilization_pct,
      }))
    );
  } else {
    renderQuotas([]);
  }
  renderJobs(jobsResp?.jobs || []);
}

$("openExchangeBtn").addEventListener("click", () => chrome.tabs.create({ url: `${LOCAL_API}/#swap` }));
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
