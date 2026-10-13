// Background service worker (SRS §2.3a, Implementation Guide §5.5):
// relays candidate text from content scripts to the local agent's
// capture API. Does no detection itself — that's the agent's job (the
// same Stage 1/2 pipeline used by the Local AI Engine).
//
// Chrome/Chromium (manifest.json) runs this as a real service worker,
// where importScripts is how a background script pulls in another file.
// Firefox (manifest.firefox.json) runs MV3 background scripts as a
// classic background page instead — no service worker, no importScripts
// — so manifest.firefox.json lists messages.js ahead of this file in
// background.scripts and it's already in scope by the time this runs.
if (typeof importScripts === "function") {
  importScripts("messages.js");
}

// Must match the agent's default -capture-addr flag (agent/main.go).
const CAPTURE_API_URL = "http://127.0.0.1:8734/capture";
const PING_URL = "http://127.0.0.1:8734/extension-ping";
const PING_ALARM = "ai-monitor-health-ping";
const PING_PERIOD_MINUTES = 15;

// getLocalCaptureToken resolves the shared secret the agent's capture API
// requires. In a real deployment it always comes from chrome.storage.managed
// (IT-pushed enterprise policy, see managed_schema.json). chrome.storage.local
// is a fallback ONLY for local testing on a machine with no enterprise
// policy infrastructure set up — set it once from this extension's own
// service worker console:
//   chrome.storage.local.set({localCaptureToken: "<value from agent.json>"})
// A real managed-policy value always wins over a local one if both are set.
function getLocalCaptureToken(callback) {
  try {
    chrome.storage.managed.get(["localCaptureToken"], (managed) => {
      if (chrome.runtime.lastError || !managed || !managed.localCaptureToken) {
        chrome.storage.local.get(["localCaptureToken"], (local) => {
          callback(local.localCaptureToken);
        });
        return;
      }
      callback(managed.localCaptureToken);
    });
  } catch (_) {
    chrome.storage.local.get(["localCaptureToken"], (local) => {
      callback(local.localCaptureToken);
    });
  }
}

chrome.runtime.onMessage.addListener((message) => {
  if (!AIMonitorMessages.isCandidateTextMessage(message)) return;

  getLocalCaptureToken((token) => {
    if (!token) {
      console.error("AI Usage Monitor: no capture token configured — set one with: chrome.storage.local.set({localCaptureToken: '<token from agent.json>'})");
      return;
    }

    console.log("AI Usage Monitor: relaying capture from %s (%s), %d chars", message.aiTool, message.engine, message.text.length);

    fetch(CAPTURE_API_URL, AIMonitorMessages.buildCaptureRequestOptions(message, token))
      .then((response) => {
        if (!response.ok) {
          console.error("AI Usage Monitor: agent rejected capture — HTTP %d %s (token may be wrong or agent misconfigured)", response.status, response.statusText);
          return;
        }
        return response.json();
      })
      .then((data) => {
        if (data && data.flagged) {
          console.warn("AI Usage Monitor: TEXT FLAGGED by agent — %s on %s", message.aiTool, message.engine);
        } else if (data) {
          console.log("AI Usage Monitor: capture accepted, not flagged");
        }
      })
      .catch((err) => {
        console.error("AI Usage Monitor: agent unreachable at %s — is the agent running? (%s)", CAPTURE_API_URL, err.message);
      });
  });
});

// Content scripts declared in the manifest only run on pages loaded AFTER the
// extension starts. On install, on update and on every reload, the copies in
// already-open AI tabs are orphaned (chrome.runtime disappears), so prompts
// typed there would be lost until the tab is refreshed. Inject a fresh copy
// into every matching tab; content-script.js makes the newest copy the only
// one that acts.
chrome.runtime.onInstalled.addListener(() => {
  for (const entry of chrome.runtime.getManifest().content_scripts || []) {
    chrome.tabs.query({ url: entry.matches }, (tabs) => {
      for (const tab of tabs || []) {
        chrome.scripting
          .executeScript({ target: { tabId: tab.id, allFrames: true }, files: entry.js })
          .catch((err) => console.warn("AI Usage Monitor: could not re-inject into tab %d (%s)", tab.id, err.message));
      }
    });
  }
});

// Health check-in: tells the agent this extension is installed and running
// in this browser, and whether it has a working capture token. The agent
// reports that to the dashboard as browser coverage, so a missing token or
// a disabled extension shows up there instead of failing silently. Sent at
// browser startup, on install/update, and every 15 minutes.
function isAllowedIncognitoAccess() {
  return new Promise((resolve) => {
    try {
      chrome.extension.isAllowedIncognitoAccess((allowed) => resolve(allowed));
    } catch (_) {
      resolve(null);
    }
  });
}

async function sendHealthPing() {
  const token = await new Promise((resolve) => getLocalCaptureToken(resolve));
  const ping = {
    browser: AIMonitorMessages.detectBrowser(navigator.userAgent, navigator),
    extensionVersion: chrome.runtime.getManifest().version,
    incognitoAllowed: await isAllowedIncognitoAccess(),
  };
  try {
    const response = await fetch(PING_URL, AIMonitorMessages.buildPingRequestOptions(ping, token));
    const result = response.ok ? await response.json() : null;
    if (result && !result.token_ok) {
      console.error("AI Usage Monitor: the agent did not accept this extension's capture token — prompts are not being checked");
    }
  } catch (err) {
    console.error("AI Usage Monitor: agent unreachable at %s — is the agent running? (%s)", PING_URL, err.message);
  }
}

chrome.alarms.create(PING_ALARM, { periodInMinutes: PING_PERIOD_MINUTES });
chrome.alarms.onAlarm.addListener((alarm) => {
  if (alarm.name === PING_ALARM) sendHealthPing();
});
chrome.runtime.onStartup.addListener(sendHealthPing);
chrome.runtime.onInstalled.addListener(sendHealthPing);
