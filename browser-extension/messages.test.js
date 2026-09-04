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
