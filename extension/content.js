(() => {
  const host = location.hostname.replace(/^www\./, "").toLowerCase();

  function parseCreditNumber(raw) {
    if (!raw) return null;
    const cleaned = raw.replace(/,/g, "").trim().toLowerCase();
    const match = cleaned.match(/(\d+(?:\.\d+)?)\s*(k|m)?/);
    if (!match) return null;
    let num = parseFloat(match[1]);
    if (match[2] === "k") num *= 1000;
    if (match[2] === "m") num *= 1_000_000;
    return Number.isFinite(num) ? num : null;
  }

  function isBillingPage() {
    const p = (location.pathname + " " + location.hash).toLowerCase();
    return /(billing|subscription|plan|pricing|account|settings|membership|credits|usage)/.test(p);
  }

  function detectLoggedIn() {
    const authButtons = document.querySelectorAll("header a, header button, nav a, nav button");
    let sawSignIn = false;
    let sawProfile = false;
    for (const el of authButtons) {
      const txt = (el.innerText || el.getAttribute("aria-label") || "").trim().toLowerCase();
      if (/^(sign in|log in|login|sign up|get started)$/.test(txt)) sawSignIn = true;
      if (/(account|profile|settings|billing|upgrade|credits|menu|avatar)/.test(txt)) sawProfile = true;
    }
    if (document.querySelector("header img[alt*='avatar' i], header [class*='avatar' i], nav [class*='avatar' i]")) {
      sawProfile = true;
    }
    return sawProfile && !sawSignIn;
  }

  function detectVisibleCredits() {
    const candidates = document.querySelectorAll(
      "header button, header a, header span, nav button, nav span, aside span, [class*='credit'], [class*='Credit'], [class*='balance'], [class*='quota'], [data-testid*='credit']"
    );
    const patterns = [
      /(\d[\d,.]*\s*[kKmM]?)\s*(?:\/\s*(\d[\d,.]*\s*[kKmM]?)\s*)?(?:credits?|cr\b|fast\s*hrs?|fast\s*hours?|tokens?\s*left|chars?\s*left|characters?\s*remaining)/i,
      /(?:credits?|balance|remaining)\s*[:\-]?\s*(\d[\d,.]*\s*[kKmM]?)/i,
    ];
    for (const el of candidates) {
      const txt = (el.innerText || el.textContent || "").trim();
      if (!txt || txt.length > 72) continue;
      for (const re of patterns) {
        const m = txt.match(re);
        if (m) {
          const val = parseCreditNumber(m[1]);
          const total = m[2] ? parseCreditNumber(m[2]) : null;
          if (val !== null) {
            return { value: val, total, raw: txt.slice(0, 56) };
          }
        }
      }
    }
    return null;
  }

  function detectPlanBadge() {
    const candidates = document.querySelectorAll(
      "header span, header a, header button, nav span, nav a, aside span, [class*='badge' i], [class*='plan' i], [class*='tier' i], [data-testid*='plan' i]"
    );
    const tierRe = /\b(max\s*20x|max\s*5x|max|ultra|pro|plus|creator|standard|team|enterprise|free\s*plan|free)\b/i;
    for (const el of candidates) {
      const txt = (el.innerText || el.textContent || "").trim();
      if (!txt || txt.length > 40) continue;
      if (/upgrade\s+to/i.test(txt)) continue;
      const m = txt.match(tierRe);
      if (m) return m[1].trim();
    }
    return "";
  }

  function detectBillingMeta() {
    if (!isBillingPage()) return { renewalDay: 0, monthlyUsd: 0, snippet: "" };
    const main = document.querySelector("main") || document.body;
    const text = (main?.innerText || "").replace(/\s+/g, " ").trim().slice(0, 2400);
    if (!text) return { renewalDay: 0, monthlyUsd: 0, snippet: "" };

    let monthlyUsd = 0;
    const priceMatch = text.match(/\$\s*(\d+(?:\.\d{1,2})?)\s*(?:\/\s*(?:mo|month)|per\s+month)/i);
    if (priceMatch) {
      const p = parseFloat(priceMatch[1]);
      if (Number.isFinite(p) && p > 0 && p <= 5000) monthlyUsd = p;
    }

    let renewalDay = 0;
    const renewMatch = text.match(
      /(?:renews?|resets?|next\s+billing|billing\s+date)[^.]{0,36}?(?:(?:jan|feb|mar|apr|may|jun|jul|aug|sep|oct|nov|dec)[a-z]*\s+(\d{1,2})|(\d{1,2})(?:st|nd|rd|th)?)/i
    );
    if (renewMatch) {
      const d = parseInt(renewMatch[1] || renewMatch[2], 10);
      if (d >= 1 && d <= 28) renewalDay = d;
    }

    return { renewalDay, monthlyUsd, snippet: text.slice(0, 1200) };
  }

  function fillPromptInput(promptText) {
    const selectors = [
      "textarea[placeholder*='prompt' i]",
      "textarea[placeholder*='describe' i]",
      "textarea:not([readonly]):not([disabled])",
      "[contenteditable='true'][role='textbox']",
      "[contenteditable='true']",
    ];
    for (const sel of selectors) {
      const nodes = document.querySelectorAll(sel);
      for (const el of nodes) {
        const rect = el.getBoundingClientRect();
        if (rect.width < 120 || rect.height < 24) continue;
        el.focus();
        if (el.tagName === "TEXTAREA" || el.tagName === "INPUT") {
          const proto = el.tagName === "TEXTAREA" ? HTMLTextAreaElement.prototype : HTMLInputElement.prototype;
          const setter = Object.getOwnPropertyDescriptor(proto, "value")?.set;
          if (setter) setter.call(el, promptText);
          else el.value = promptText;
          el.dispatchEvent(new Event("input", { bubbles: true }));
          el.dispatchEvent(new Event("change", { bubbles: true }));
        } else {
          el.textContent = promptText;
          el.dispatchEvent(new InputEvent("input", { bubbles: true, data: promptText }));
        }
        return true;
      }
    }
    return false;
  }

  chrome.runtime.onMessage.addListener((msg, _sender, sendResponse) => {
    if (msg && msg.type === "UNBURN_FILL_PROMPT" && typeof msg.prompt === "string") {
      const ok = fillPromptInput(msg.prompt);
      sendResponse({ ok });
      return true;
    }
    return false;
  });

  function reportSnapshot() {
    const credits = detectVisibleCredits();
    const plan = detectPlanBadge();
    const loggedIn = detectLoggedIn();
    const billing = detectBillingMeta();

    chrome.runtime.sendMessage({
      type: "UNBURN_PAGE_PING",
      domain: host,
      detectedCredits: credits ? credits.value : null,
      detectedCreditsRaw: credits ? credits.raw : "",
      monthlyCredits: credits?.total || 0,
      detectedPlan: plan,
      loggedIn,
      renewalDay: billing.renewalDay,
      monthlyUsd: billing.monthlyUsd,
      billingSnippet: billing.snippet,
    });
  }

  setTimeout(reportSnapshot, 2200);
  setInterval(() => {
    if (document.visibilityState === "visible") reportSnapshot();
  }, 60_000);
})();
