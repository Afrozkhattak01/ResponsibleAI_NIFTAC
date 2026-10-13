const test = require("node:test");
const assert = require("node:assert/strict");
const { getConfigForHostname, ALLOWLIST } = require("./allowlist.js");

test("getConfigForHostname finds ChatGPT by exact hostname", () => {
  const config = getConfigForHostname("chat.openai.com");
  assert.equal(config.toolName, "ChatGPT");
});

test("getConfigForHostname finds ChatGPT by its chatgpt.com hostname alias", () => {
  const config = getConfigForHostname("chatgpt.com");
  assert.equal(config.toolName, "ChatGPT");
});

test("getConfigForHostname finds Claude", () => {
  const config = getConfigForHostname("claude.ai");
  assert.equal(config.toolName, "Claude");
});

test("getConfigForHostname returns null for an unlisted hostname", () => {
  const config = getConfigForHostname("example.com");
  assert.equal(config, null);
});

test("getConfigForHostname is case-insensitive", () => {
  const config = getConfigForHostname("Chat.OpenAI.com");
  assert.equal(config.toolName, "ChatGPT");
});

test("every allowlist entry has a toolName, at least one hostname, and at least one selector", () => {
  for (const entry of ALLOWLIST) {
    assert.ok(entry.toolName, `entry missing toolName: ${JSON.stringify(entry)}`);
    assert.ok(entry.hostnames.length > 0, `entry missing hostnames: ${entry.toolName}`);
    assert.ok(entry.selectors.length > 0, `entry missing selectors: ${entry.toolName}`);
  }
});

test("no two allowlist entries claim the same hostname", () => {
  const seen = new Set();
  for (const entry of ALLOWLIST) {
    for (const host of entry.hostnames) {
      assert.ok(!seen.has(host), `hostname ${host} claimed by more than one entry`);
      seen.add(host);
    }
  }
});

test("getConfigForHostname maps copilot.com (where copilot.microsoft.com now redirects) to Copilot", () => {
  assert.equal(getConfigForHostname("copilot.com").toolName, "Microsoft Copilot");
  assert.equal(getConfigForHostname("www.copilot.com").toolName, "Microsoft Copilot");
});

test("Perplexity tries its contenteditable #ask-input before any textarea", () => {
  assert.equal(getConfigForHostname("www.perplexity.ai").selectors[0], "#ask-input");
});

test("every allowlisted hostname is matched and permitted by both manifests", () => {
  for (const file of ["./manifest.json", "./manifest.firefox.json"]) {
    const manifest = require(file);
    const matches = manifest.content_scripts[0].matches;
    for (const entry of ALLOWLIST) {
      for (const host of entry.hostnames) {
        const pattern = `https://${host}/*`;
        assert.ok(matches.includes(pattern), `${file} content_scripts.matches lacks ${pattern}`);
        assert.ok(manifest.host_permissions.includes(pattern), `${file} host_permissions lacks ${pattern}`);
      }
    }
  }
});

test("both manifests request scripting (re-injection on update) and run in all frames", () => {
  for (const file of ["./manifest.json", "./manifest.firefox.json"]) {
    const manifest = require(file);
    assert.ok(manifest.permissions.includes("scripting"), `${file} lacks the scripting permission`);
    assert.ok(manifest.permissions.includes("alarms"), `${file} lacks the alarms permission (health ping)`);
    assert.equal(manifest.content_scripts[0].all_frames, true, `${file} content script not in all frames`);
  }
});
