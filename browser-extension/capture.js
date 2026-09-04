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

  function findInputElement(config, doc) {
    for (const selector of config.selectors) {
      const el = doc.querySelector(selector);
      if (el) return el;
    }
    return findGenericFallback(doc);
  }

  function findGenericFallback(doc) {
    const elements = Array.from(doc.querySelectorAll('textarea, [contenteditable="true"]'));
    const descriptors = elements.map((el) => {
      const rect = el.getBoundingClientRect();
      return { el, isVisible: rect.width > 0 && rect.height > 0, area: rect.width * rect.height };
    });
    const winner = rankCandidates(descriptors);
    return winner ? winner.el : null;
  }

  return { extractText, isSubmitKeyEvent, shouldCapture, rankCandidates, findInputElement, findGenericFallback, DEBOUNCE_MS };
});
