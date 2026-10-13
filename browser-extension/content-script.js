// Content script (SRS §2.3a, FR2.2): runs only on allow-listed AI domains
// (enforced by manifest.json's host_permissions/matches, drawn from
// allowlist.js). Watches the site's input field and relays candidate text
// to the background service worker on submission — no detection logic
// lives here, keeping this thin and easy to review/update centrally.
(function () {
  const config = AIMonitorAllowlist.getConfigForHostname(location.hostname);
  if (!config) return;

  // background.js re-injects this script into already-open tabs whenever the
  // extension is installed, updated or reloaded. The copy injected before
  // that reload is orphaned (chrome.runtime is gone) but its listeners stay
  // attached, so each copy claims the page and only the newest one acts.
  const instanceId = `${Date.now()}-${Math.random()}`;
  globalThis.__aiMonitorActiveInstance = instanceId;

  const SEND_BUTTON_SELECTOR =
    'button[data-testid="send-button"], button[aria-label*="Send"], button[aria-label*="send"], button.send-button, button[type="submit"]';

  let inputElement = null;
  let lastCapture = null;

  function isActive() {
    if (globalThis.__aiMonitorActiveInstance !== instanceId) return false;
    // An orphaned copy whose extension context was invalidated by a reload.
    return typeof chrome !== "undefined" && !!chrome.runtime && !!chrome.runtime.id;
  }

  function ensureInputElement() {
    // isConnected (not document.contains) also holds for elements inside shadow roots.
    if (inputElement && inputElement.isConnected) return inputElement;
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
    try {
      chrome.runtime.sendMessage({
        type: AIMonitorMessages.CANDIDATE_TEXT_TYPE,
        engine: "browser",
        aiTool: config.toolName,
        text: text.trim(),
      });
    } catch (_) {
      // The extension was reloaded between isActive() and here; the
      // re-injected copy handles this page from now on.
    }
  }

  // composedPath() rather than event.target: events from inside a shadow
  // root are retargeted to the shadow host by the time they reach document.
  function handleKeydown(event) {
    if (!isActive() || !AIMonitorCapture.isSubmitKeyEvent(event)) return;
    const target = ensureInputElement();
    if (!target || !event.composedPath().includes(target)) return;
    captureAndSend();
  }

  function handleClick(event) {
    if (!isActive()) return;
    const onSendButton = event.composedPath().some((el) => el instanceof Element && el.matches(SEND_BUTTON_SELECTOR));
    if (onSendButton) captureAndSend();
  }

  function handleSubmit(event) {
    if (isActive() && event.target.tagName === "FORM") {
      captureAndSend();
    }
  }

  document.addEventListener("keydown", handleKeydown, true);
  document.addEventListener("click", handleClick, true);
  document.addEventListener("submit", handleSubmit, true);

  // Chat UIs mutate constantly while answers stream in; look for the input
  // at most a few times a second instead of on every mutation.
  let pendingLookup = null;
  const observer = new MutationObserver(() => {
    if (!isActive()) {
      observer.disconnect();
      return;
    }
    if (pendingLookup) return;
    pendingLookup = setTimeout(() => {
      pendingLookup = null;
      ensureInputElement();
    }, 250);
  });
  observer.observe(document.documentElement, { childList: true, subtree: true });
  ensureInputElement();
})();
