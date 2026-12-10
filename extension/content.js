/**
 * Unburn Read-Only Page Adapter (Manifest V3 Content Script)
 *
 * Privacy guarantee:
 *  - NEVER reads prompts, chat messages, passwords, or auth cookies.
 *  - Only inspects compact header/badge/billing UI counters (e.g. "420 credits")
 *    on the currently open AI website tab and sends them strictly to your local extension/daemon.
 */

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

  /**
   * Site-specific + heuristic read-only badge scanners.
   * Targets small UI pills/nav buttons where AI studios display remaining credits.
   */
  function detectVisibleCredits() {
    const candidates = document.querySelectorAll(
      "header button, header a, header span, nav button, nav span, [class*='credit'], [class*='Credit'], [class*='balance'], [class*='quota'], [data-testid*='credit']"
    );

    const patterns = [
      /(\d[\d,.]*\s*[kKmM]?)\s*(?:credits?|cr\b|fast\s*hrs?|fast\s*hours?|tokens?\s*left|chars?\s*left|characters?\s*remaining)/i,
      /(?:credits?|balance|remaining)\s*[:\-]?\s*(\d[\d,.]*\s*[kKmM]?)/i,
    ];

    for (const el of candidates) {
      const txt = (el.innerText || el.textContent || "").trim();
      if (!txt || txt.length > 64) continue;
      for (const re of patterns) {
        const m = txt.match(re);
        if (m) {
          const val = parseCreditNumber(m[1]);
          if (val !== null) {
            return { value: val, raw: txt.slice(0, 48) };
          }
        }
      }
    }
    return null;
  }

  function reportSnapshot() {
    const detected = detectVisibleCredits();
    chrome.runtime.sendMessage({
      type: "UNBURN_PAGE_PING",
      domain: host,
      detectedCredits: detected ? detected.value : null,
      detectedCreditsRaw: detected ? detected.raw : "",
    });
  }

  // Initial scan after SPA hydration + periodic lightweight refresh while tab stays open
  setTimeout(reportSnapshot, 2500);
  setInterval(() => {
    if (document.visibilityState === "visible") reportSnapshot();
  }, 60_000);
})();
