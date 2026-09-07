// Content script (SRS §2.3a, FR2.2): runs only on allow-listed AI domains
// (enforced by manifest.json's host_permissions/matches, drawn from
// allowlist.js). Watches the site's input field and relays candidate text
// to the background service worker on submission — no detection logic
// lives here, keeping this thin and easy to review/update centrally.
(function () {
  const config = AIMonitorAllowlist.getConfigForHostname(location.hostname);
  if (!config) return;

  let inputElement = null;
  let lastCapture = null;

  function ensureInputElement() {
    if (inputElement && document.contains(inputElement)) return inputElement;
    inputElement = AIMonitorCapture.findInputElement(config, document);
    return inputElement;
  }

  function captureAndSend() {
    const target = ensureInputElement();
    if (!target) return;

    const text = AIMonitorCapture.extractText(target);
    const now = Date.now();
    if (!AIMonitorCapture.shouldCapture(text, lastCapture, now)) return;

    lastCapture = { text: text.trim(), time: now };
    chrome.runtime.sendMessage({
      type: AIMonitorMessages.CANDIDATE_TEXT_TYPE,
      engine: "browser",
      aiTool: config.toolName,
      text: text.trim(),
    });
  }

  function handleKeydown(event) {
    if (!AIMonitorCapture.isSubmitKeyEvent(event)) return;
    const target = ensureInputElement();
    if (!target || (event.target !== target && !target.contains(event.target))) return;
    captureAndSend();
  }

  function handleClick(event) {
    const el = event.target.closest('button[data-testid="send-button"], button[aria-label*="Send"], button[aria-label*="send"], button.send-button, button[type="submit"]');
    if (!el) return;
    captureAndSend();
  }

  function handleSubmit(event) {
    if (event.target.tagName === "FORM") {
      captureAndSend();
    }
  }

  document.addEventListener("keydown", handleKeydown, true);
  document.addEventListener("click", handleClick, true);
  document.addEventListener("submit", handleSubmit, true);

  const observer = new MutationObserver(() => ensureInputElement());
  observer.observe(document.documentElement, { childList: true, subtree: true });
  ensureInputElement();
})();
