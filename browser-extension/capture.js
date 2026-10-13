// Pure capture logic for the Browser Engine's content script (SRS §2.3a).
// Kept dependency-free and DOM-light so it's unit-testable under plain
// Node, with only the thin real-DOM adapters (findInputElement,
// findGenericFallback) needing a real browser to exercise.
(function (root, factory) {
  if (typeof module === "object" && module.exports) {
    module.exports = factory();
  } else {
    root.AIMonitorCapture = factory();
  }
})(typeof self !== "undefined" ? self : this, function () {
  const DEBOUNCE_MS = 2000;

  function extractText(element) {
    if (!element) return "";
    if ("value" in element) return element.value || "";
    return element.innerText || element.textContent || "";
  }

  function isSubmitKeyEvent(event) {
    return event.key === "Enter" && !event.shiftKey && !event.ctrlKey && !event.metaKey && !event.altKey;
  }

  function shouldCapture(text, lastCapture, now) {
    const trimmed = (text || "").trim();
    if (!trimmed) return false;
    if (lastCapture && lastCapture.text === trimmed && now - lastCapture.time < DEBOUNCE_MS) {
      return false;
    }
    return true;
  }

  // rankCandidates picks the best input element from plain descriptors
  // {isVisible, area, ...}: visible beats hidden, then largest area wins
  // (the main chat input is typically the largest visible text field).
  function rankCandidates(candidates) {
    let best = null;
    for (const c of candidates) {
      if (!c.isVisible) continue;
      if (!best || c.area > best.area) best = c;
    }
    return best;
  }

  // shadowRootsUnder lists every open shadow root below root, depth-first.
  // Closed shadow roots are unreachable from a content script by design.
  function shadowRootsUnder(root) {
    const roots = [];
    for (const el of root.querySelectorAll("*")) {
      if (el.shadowRoot) {
        roots.push(el.shadowRoot, ...shadowRootsUnder(el.shadowRoot));
      }
    }
    return roots;
  }

  // queryDeep is querySelector that also searches open shadow roots, so a
  // prompt box rendered inside a web component is still found. The light
  // DOM is tried first; shadow roots are only walked when it has no match.
  function queryDeep(root, selector) {
    const direct = root.querySelector(selector);
    if (direct) return direct;
    for (const shadow of shadowRootsUnder(root)) {
      const el = shadow.querySelector(selector);
      if (el) return el;
    }
    return null;
  }

  function queryAllDeep(root, selector) {
    const found = Array.from(root.querySelectorAll(selector));
    for (const shadow of shadowRootsUnder(root)) {
      found.push(...shadow.querySelectorAll(selector));
    }
    return found;
  }

  function findInputElement(config, doc) {
    for (const selector of config.selectors) {
      const el = queryDeep(doc, selector);
      if (el) return el;
    }
    return findGenericFallback(doc);
  }

  function findGenericFallback(doc) {
    const elements = queryAllDeep(doc, 'textarea, [contenteditable="true"]');
    const descriptors = elements.map((el) => {
      const rect = el.getBoundingClientRect();
      return { el, isVisible: rect.width > 0 && rect.height > 0, area: rect.width * rect.height };
    });
    const winner = rankCandidates(descriptors);
    return winner ? winner.el : null;
  }

  return {
    extractText, isSubmitKeyEvent, shouldCapture, rankCandidates, findInputElement, findGenericFallback,
    queryDeep, queryAllDeep, DEBOUNCE_MS,
  };
});
