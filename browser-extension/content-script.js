// Content script (SRS §2.3a, FR2.2): runs only on allow-listed AI domains
// (enforced by manifest.json's host_permissions/matches, drawn from
// allowlist.js). Watches the site's input field and relays candidate text
// to the background service worker just before submission — no detection
// logic lives here, keeping this thin and easy to review/update centrally.
(function () {
  const config = AIMonitorAllowlist.getConfigForHostname(location.hostname);
  if (!config) return; // not an allow-listed AI tool; do nothing

  let inputElement = null;
  let lastCapture = null;

  function ensureInputElement() {
    if (inputElement && document.contains(inputElement)) return inputElement;
    inputElement = AIMonitorCapture.findInputElement(config, document);
    return inputElement;
  }

  function handleKeydown(event) {
    if (!AIMonitorCapture.isSubmitKeyEvent(event)) return;

    const target = ensureInputElement();
    if (!target || (event.target !== target && !target.contains(event.target))) return;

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

  // Event delegation on document (capture phase) so this keeps working
  // even when the SPA replaces the input element after navigation.
  document.addEventListener("keydown", handleKeydown, true);

  // Chat UIs commonly mount their input box asynchronously; retry until found.
  const observer = new MutationObserver(() => ensureInputElement());
  observer.observe(document.documentElement, { childList: true, subtree: true });
  ensureInputElement();
})();
