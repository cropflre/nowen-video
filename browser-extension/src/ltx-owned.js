(() => {
  if (location.origin !== "https://ltxlib.dpdns.org") return;

  const selector = "article.card[data-code]";
  const badgeClass = "nowen-ltx-owned";
  const cardCodes = new Map();
  const cache = new Map();
  let epoch = 0;
  let active = false;
  let queued = false;
  let timer;
  let enabled = true;

  const codeFor = (card) => {
    const code = (card.dataset.code || "").normalize("NFKC").trim().toUpperCase();
    return /^(?:FC2[-_ ]*(?:PPV[-_ ]*)?\d{5,8}|(?:[A-Z]{2,10}|\d{3}[A-Z]{2,6})[-_ ]?\d{2,6}|\d{6}[-_]\d{2,3})$/.test(code) ? code : "";
  };

  const remove = (card) => card.querySelectorAll("." + badgeClass).forEach((badge) => badge.remove());
  const render = (card, code, owned) => {
    if (!card.isConnected || codeFor(card) !== code) return;
    const cover = card.querySelector(".cover");
    const existing = card.querySelector("." + badgeClass);
    if (!owned || !cover) { if (existing) remove(card); return; }
    if (existing?.parentElement === cover && existing.dataset.nowenCode === code) return;
    if (existing) remove(card);
    if (getComputedStyle(cover).position === "static") cover.classList.add("nowen-ltx-anchor");
    const badge = document.createElement("span");
    badge.className = badgeClass;
    badge.dataset.nowenCode = code;
    badge.textContent = "✓ 已拥有";
    cover.append(badge);
  };

  const schedule = () => {
    clearTimeout(timer);
    timer = setTimeout(() => void scan(), 120);
  };

  async function scan() {
    if (!enabled) return;
    if (active) { queued = true; return; }
    queued = false;
    active = true;
    const generation = epoch;
    try {
      const pending = new Set();
      for (const card of cardCodes.keys()) {
        if (!card.isConnected || !card.matches(selector)) { remove(card); cardCodes.delete(card); }
      }
      for (const card of document.querySelectorAll(selector)) {
        const code = codeFor(card);
        if (cardCodes.get(card) !== code) remove(card);
        cardCodes.set(card, code);
        if (!code) continue;
        if (cache.has(code)) render(card, code, cache.get(code));
        else pending.add(code);
      }
      const codes = [...pending];
      for (let offset = 0; offset < codes.length; offset += 200) {
        const batch = codes.slice(offset, offset + 200);
        const response = await chrome.runtime.sendMessage({ type: "NOWEN_CHECK_OWNED_BATCH", codes: batch });
        if (generation !== epoch) return;
        if (!response?.ok || !response.enabled) return;
        for (const code of batch) cache.set(code, response.owned?.[code]?.owned === true);
        for (const [card, code] of cardCodes) if (cache.has(code)) render(card, code, cache.get(code));
      }
    } catch {
      // An unavailable server is not evidence the item is missing. Leave unknown cards unmarked.
    } finally {
      active = false;
      if (generation !== epoch || queued) schedule();
    }
  }

  new MutationObserver((changes) => {
    if (changes.some((change) => change.type === "attributes" ||
        [...change.addedNodes, ...change.removedNodes].some((node) => node.nodeType === 1 && !node.classList.contains(badgeClass)))) {
      schedule();
    }
  }).observe(document.body, { childList: true, subtree: true, attributes: true, attributeFilter: ["data-code"] });

  chrome.storage.onChanged.addListener((changes, area) => {
    if (area !== "local" || !["enableInPageBadge", "serverUrl", "apiToken", "token"].some((key) => key in changes)) return;
    if (changes.enableInPageBadge) enabled = changes.enableInPageBadge.newValue !== false;
    epoch++;
    cache.clear();
    for (const card of cardCodes.keys()) remove(card);
    schedule();
  });
  schedule();
})();
