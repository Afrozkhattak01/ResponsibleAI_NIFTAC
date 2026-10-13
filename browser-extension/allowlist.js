// AI-domain allowlist (SRS §2.3a, FR2.2): the Browser Engine only ever
// activates on these domains — this list IS the real scoping boundary for
// the extension (host_permissions in manifest.json is drawn from it).
// Centrally maintained: updating this file and shipping a new extension
// version is how the org keeps the allowlist current (per the
// Implementation Guide's "no build step" simplicity — no runtime fetch).
//
// Keep this in sync with agent/main.go's knownBrowserTools map.
(function (root, factory) {
  if (typeof module === "object" && module.exports) {
    module.exports = factory();
  } else {
    root.AIMonitorAllowlist = factory();
  }
})(typeof self !== "undefined" ? self : this, function () {
  const ALLOWLIST = [
    {
      toolName: "ChatGPT",
      hostnames: ["chat.openai.com", "chatgpt.com"],
      selectors: [
        '#prompt-textarea',
        'div#prompt-textarea[contenteditable="true"]',
        "textarea[data-id]",
        'div[contenteditable="true"]',
      ],
    },
    {
      toolName: "Claude",
      hostnames: ["claude.ai"],
      selectors: [
        'div[contenteditable="true"].ProseMirror',
        'div.ProseMirror[contenteditable="true"]',
        'div[contenteditable="true"]',
      ],
    },
    {
      toolName: "Gemini",
      hostnames: ["gemini.google.com"],
      selectors: [
        'div.ql-editor[contenteditable="true"]',
        'div[contenteditable="true"].ql-editor',
        "rich-textarea textarea",
        'div[contenteditable="true"]',
      ],
    },
    {
      toolName: "Microsoft Copilot",
      // copilot.microsoft.com now redirects to copilot.com.
      hostnames: ["copilot.microsoft.com", "copilot.com", "www.copilot.com"],
      selectors: ["textarea#userInput", '#searchbox textarea', "textarea", '[contenteditable="true"][role="textbox"]'],
    },
    {
      toolName: "Perplexity",
      hostnames: ["www.perplexity.ai", "perplexity.ai"],
      // The prompt box became a contenteditable div#ask-input (Lexical editor).
      selectors: ["#ask-input", 'div[contenteditable="true"][role="textbox"]', "textarea[placeholder]", "textarea"],
    },
    {
      toolName: "DeepSeek",
      hostnames: ["chat.deepseek.com"],
      selectors: ["textarea#chat-input", "textarea"],
    },
  ];

  function getConfigForHostname(hostname) {
    const lower = hostname.toLowerCase();
    return ALLOWLIST.find((entry) => entry.hostnames.includes(lower)) || null;
  }

  return { ALLOWLIST, getConfigForHostname };
});
