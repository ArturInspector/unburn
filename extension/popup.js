const LOCAL_API = "http://127.0.0.1:4242";
const $ = (id) => document.getElementById(id);

function daysUntil(day) {
  const now = new Date();
  const d = Math.max(1, Math.min(28, Number(day) || 1));
  let next = new Date(now.getFullYear(), now.getMonth(), d, 23, 59, 59);
  if (next.getTime() < now.getTime()) next = new Date(now.getFullYear(), now.getMonth() + 1, d, 23, 59, 59);
  return Math.max(0, Math.ceil((next.getTime() - now.getTime()) / (24 * 60 * 60 * 1000)));
}

async function checkDaemon() {
  try {
    const res = await fetch(`${LOCAL_API}/api/overview`);
    if (res.ok) {
      $("daemonBadge").textContent = "Go Daemon Connected";
      $("daemonBadge").classList.add("ok");
      return await res.json();
    }
  } catch {}
  return null;
}

async function render() {
  const daemonData = await checkDaemon();
  const data = await chrome.storage.local.get(["subs", "activity"]);
  const subs = data.subs || [
    { id: "higgsfield", domain: "higgsfield.ai", name: "Higgsfield Plus ($59)", monthlyUsd: 59, monthlyCredits: 600, renewalDay: 15, manageUrl: "https://higgsfield.ai/pricing" },
    { id: "claude", domain: "claude.ai", name: "Claude Max ($200)", monthlyUsd: 200, monthlyCredits: 0, renewalDay: 1, manageUrl: "https://claude.ai/settings/billing" },
  ];
  const activity = data.activity || {};

  let total = 0;
  let waste = 0;

  $("list").innerHTML = subs
    .map((s) => {
      total += s.monthlyUsd;
      const act = activity[s.domain] || {};
      const mins = Math.round((act.activeSec30d || 0) / 60);
      const idleDays = act.lastSeenAt ? Math.floor((Date.now() - act.lastSeenAt) / (24 * 60 * 60 * 1000)) : null;

      let estUsedUsd = (mins / 60) * 2.5;
      if (act.detectedCredits !== null && act.detectedCredits !== undefined && s.monthlyCredits > 0) {
        estUsedUsd = Math.max(0, s.monthlyUsd * ((s.monthlyCredits - act.detectedCredits) / s.monthlyCredits));
      }
      const subWaste = Math.max(0, s.monthlyUsd - estUsedUsd);
      waste += subWaste;

      const dLeft = daysUntil(s.renewalDay);
      let burnDelta = "";
      if (act.dailyCredits && act.detectedCredits !== null && act.detectedCredits !== undefined) {
        const vals = Object.values(act.dailyCredits).filter((v) => typeof v === "number");
        const peak = vals.length ? Math.max(...vals) : 0;
        if (peak > act.detectedCredits) {
          burnDelta = ` (-${Math.round(peak - act.detectedCredits)} burned)`;
        }
      }
      const creditLabel = act.detectedCreditsRaw ? ` · Live: ${act.detectedCreditsRaw}${burnDelta}` : "";
      const idleLabel = idleDays === null ? "not visited yet" : idleDays === 0 ? "active today" : `${idleDays}d idle`;

      return `
      <div class="row">
        <div class="row-h">
          <span>${s.name}</span>
          <a href="${s.manageUrl}" target="_blank" rel="noreferrer">Manage →</a>
        </div>
        <div class="muted">
          Renews in ${dLeft}d · ${mins}m active · ${idleLabel}${creditLabel}
        </div>
      </div>`;
    })
    .join("");

  if (daemonData?.summary) {
    $("kpiTotal").textContent = `$${daemonData.summary.total_monthly_usd.toFixed(0)}`;
    $("kpiWaste").textContent = `$${daemonData.summary.total_wasted_usd.toFixed(0)}`;
  } else {
    $("kpiTotal").textContent = `$${total.toFixed(0)}`;
    $("kpiWaste").textContent = `$${waste.toFixed(0)}`;
  }
}

document.querySelectorAll(".tab").forEach((btn) => {
  btn.addEventListener("click", () => {
    document.querySelectorAll(".tab").forEach((b) => b.classList.remove("active"));
    btn.classList.add("active");
    const t = btn.dataset.t;
    ["audit", "add", "swap"].forEach((k) => $("p-" + k).classList.toggle("hidden", k !== t));
  });
});

$("saveSubBtn").addEventListener("click", async () => {
  const [domain, name, price, credits, manageUrl] = $("presetSel").value.split("|");
  const renewalDay = parseInt($("dayInput").value || "1", 10);
  const data = await chrome.storage.local.get(["subs"]);
  const subs = data.subs || [];
  subs.push({
    id: "sub_" + Date.now(),
    domain,
    name,
    monthlyUsd: Number(price),
    monthlyCredits: Number(credits),
    renewalDay,
    manageUrl,
  });
  await chrome.storage.local.set({ subs });

  // Also sync new subscription to local Go daemon if running
  fetch(`${LOCAL_API}/api/subscriptions`, {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify({ name, domain, monthly_usd: Number(price), monthly_credits: Number(credits), renewal_day: renewalDay, manage_url: manageUrl }),
  }).catch(() => {});

  document.querySelector('[data-t="audit"]').click();
  render();
});

$("openDashBtn").addEventListener("click", () => {
  chrome.tabs.create({ url: LOCAL_API });
});

$("copyAuditBtn").addEventListener("click", async () => {
  const txt = `My AI Subscription Audit (via Unburn):\n• Monthly plans: ${$("kpiTotal").textContent}/mo\n• At risk / burning: ${$("kpiWaste").textContent}\nStop burning paid AI quotas -> github.com/ArturInspector/unburn`;
  await navigator.clipboard.writeText(txt);
  $("copyAuditBtn").textContent = "✅ Copied!";
  setTimeout(() => ($("copyAuditBtn").textContent = "📋 Copy My Burn Receipt for X"), 1800);
});

render();
