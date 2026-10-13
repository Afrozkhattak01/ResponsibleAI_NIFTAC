// Shared message shape between content-script.js and background.js, and
// the mapping into the agent's capture API request body (agent/captureapi).
(function (root, factory) {
  if (typeof module === "object" && module.exports) {
    module.exports = factory();
  } else {
    root.AIMonitorMessages = factory();
  }
})(typeof self !== "undefined" ? self : this, function () {
  const CANDIDATE_TEXT_TYPE = "ai-monitor-candidate-text";

  function isCandidateTextMessage(msg) {
    return !!msg && msg.type === CANDIDATE_TEXT_TYPE && !!msg.engine && !!msg.aiTool && !!msg.text;
  }

  function buildCaptureRequestBody(msg) {
    return { engine: msg.engine, ai_tool: msg.aiTool, text: msg.text };
  }

  // buildCaptureRequestOptions builds the fetch() init object for a capture
  // request, including the shared-secret bearer token the agent's local
  // capture API requires (Security Gate Checklist: the capture API must
  // reject any caller that doesn't present it — see
  // agent/captureapi/handler.go's isAuthorized). token is expected to come
  // from chrome.storage.managed (an IT-pushed enterprise policy value); an
  // empty/missing token still produces a request so the existing
  // best-effort error handling in background.js can log the resulting 401
  // rather than the extension silently doing nothing.
  function buildCaptureRequestOptions(msg, token) {
    return {
      method: "POST",
      headers: {
        "Content-Type": "application/json",
        Authorization: `Bearer ${token || ""}`,
      },
      body: JSON.stringify(buildCaptureRequestBody(msg)),
    };
  }

  // detectBrowser names the browser this extension runs in, from the
  // service worker's user agent. Order matters: Edge and Opera user agents
  // also contain "Chrome/". Brave presents a Chrome user agent and is told
  // apart by navigator.brave.
  function detectBrowser(userAgent, nav) {
    const ua = userAgent || "";
    if (/Firefox\//.test(ua)) return "Firefox";
    if (/Edg\//.test(ua)) return "Edge";
    if (/OPR\//.test(ua)) return "Opera";
    if (/Vivaldi\//.test(ua)) return "Vivaldi";
    if (nav && nav.brave) return "Brave";
    if (/Chrome\//.test(ua)) return "Chrome";
    return "Other";
  }

  // buildPingRequestOptions builds the extension's health check-in to the
  // agent (POST /extension-ping). The token is sent when present, so the
  // agent can tell "installed, no token" from "installed, wrong token"
  // from "working".
  function buildPingRequestOptions(ping, token) {
    const headers = { "Content-Type": "application/json" };
    if (token) headers.Authorization = `Bearer ${token}`;
    return {
      method: "POST",
      headers,
      body: JSON.stringify({
        browser: ping.browser,
        extension_version: ping.extensionVersion,
        incognito_allowed: typeof ping.incognitoAllowed === "boolean" ? ping.incognitoAllowed : null,
      }),
    };
  }

  return {
    CANDIDATE_TEXT_TYPE, isCandidateTextMessage, buildCaptureRequestBody, buildCaptureRequestOptions,
    detectBrowser, buildPingRequestOptions,
  };
});
