const test = require("node:test");
const assert = require("node:assert/strict");
const { isCandidateTextMessage, buildCaptureRequestBody, buildCaptureRequestOptions } = require("./messages.js");

test("isCandidateTextMessage accepts a well-formed message", () => {
  const msg = { type: "ai-monitor-candidate-text", engine: "browser", aiTool: "ChatGPT", text: "hello" };
  assert.equal(isCandidateTextMessage(msg), true);
});

test("isCandidateTextMessage rejects messages of a different type", () => {
  assert.equal(isCandidateTextMessage({ type: "something-else" }), false);
});

test("isCandidateTextMessage rejects a message missing aiTool or text", () => {
  assert.equal(isCandidateTextMessage({ type: "ai-monitor-candidate-text", engine: "browser" }), false);
});

test("buildCaptureRequestBody maps camelCase message fields to the agent's snake_case API", () => {
  const msg = { type: "ai-monitor-candidate-text", engine: "browser", aiTool: "ChatGPT", text: "hello world" };
  assert.deepEqual(buildCaptureRequestBody(msg), {
    engine: "browser",
    ai_tool: "ChatGPT",
    text: "hello world",
  });
});

test("buildCaptureRequestOptions sends the token as a Bearer header", () => {
  const msg = { type: "ai-monitor-candidate-text", engine: "browser", aiTool: "ChatGPT", text: "hello world" };
  const options = buildCaptureRequestOptions(msg, "shared-secret-123");

  assert.equal(options.method, "POST");
  assert.equal(options.headers.Authorization, "Bearer shared-secret-123");
  assert.equal(options.headers["Content-Type"], "application/json");
  assert.deepEqual(JSON.parse(options.body), { engine: "browser", ai_tool: "ChatGPT", text: "hello world" });
});

test("buildCaptureRequestOptions still produces a request when the token is missing", () => {
  const msg = { type: "ai-monitor-candidate-text", engine: "browser", aiTool: "ChatGPT", text: "hello world" };
  const options = buildCaptureRequestOptions(msg, undefined);

  assert.equal(options.headers.Authorization, "Bearer ");
});

const { detectBrowser, buildPingRequestOptions } = require("./messages.js");

test("detectBrowser tells Chromium-based browsers apart", () => {
  const chrome = "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/154.0.0.0 Safari/537.36";
  assert.equal(detectBrowser(chrome, {}), "Chrome");
  assert.equal(detectBrowser(chrome + " Edg/155.0.0.0", {}), "Edge");
  assert.equal(detectBrowser(chrome + " OPR/120.0.0.0", {}), "Opera");
  assert.equal(detectBrowser(chrome, { brave: {} }), "Brave");
  assert.equal(detectBrowser("Mozilla/5.0 (Windows NT 10.0; rv:140.0) Gecko/20100101 Firefox/140.0", {}), "Firefox");
  assert.equal(detectBrowser("", {}), "Other");
});

test("buildPingRequestOptions sends the token when present and omits it otherwise", () => {
  const ping = { browser: "Edge", extensionVersion: "0.2.0", incognitoAllowed: false };
  const withToken = buildPingRequestOptions(ping, "secret");
  assert.equal(withToken.headers.Authorization, "Bearer secret");
  assert.deepEqual(JSON.parse(withToken.body), { browser: "Edge", extension_version: "0.2.0", incognito_allowed: false });

  const without = buildPingRequestOptions({ browser: "Edge", extensionVersion: "0.2.0" }, undefined);
  assert.equal(without.headers.Authorization, undefined);
  assert.equal(JSON.parse(without.body).incognito_allowed, null);
});
