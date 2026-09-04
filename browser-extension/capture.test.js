const test = require("node:test");
const assert = require("node:assert/strict");
const { extractText, isSubmitKeyEvent, shouldCapture, rankCandidates } = require("./capture.js");

test("extractText reads .value from a textarea-like element", () => {
  assert.equal(extractText({ value: "hello world" }), "hello world");
});

test("extractText reads innerText from a contenteditable-like element", () => {
  assert.equal(extractText({ innerText: "hello world" }), "hello world");
});

test("extractText falls back to textContent when innerText is missing", () => {
  assert.equal(extractText({ textContent: "hello world" }), "hello world");
});

test("extractText returns empty string for null element", () => {
  assert.equal(extractText(null), "");
});

test("extractText treats an empty .value as a textarea, not falling through to textContent", () => {
  assert.equal(extractText({ value: "", textContent: "placeholder text" }), "");
});

test("isSubmitKeyEvent is true for a plain Enter press", () => {
  assert.equal(isSubmitKeyEvent({ key: "Enter" }), true);
});

test("isSubmitKeyEvent is false for Shift+Enter (newline, not submit)", () => {
  assert.equal(isSubmitKeyEvent({ key: "Enter", shiftKey: true }), false);
});

test("isSubmitKeyEvent is false for Ctrl+Enter and Meta+Enter", () => {
  assert.equal(isSubmitKeyEvent({ key: "Enter", ctrlKey: true }), false);
  assert.equal(isSubmitKeyEvent({ key: "Enter", metaKey: true }), false);
});

test("isSubmitKeyEvent is false for non-Enter keys", () => {
  assert.equal(isSubmitKeyEvent({ key: "a" }), false);
});

test("shouldCapture is false for empty or whitespace-only text", () => {
  assert.equal(shouldCapture("", null, 0), false);
  assert.equal(shouldCapture("   ", null, 0), false);
});

test("shouldCapture is true for the first capture of some text", () => {
  assert.equal(shouldCapture("hello", null, 1000), true);
});

test("shouldCapture dedupes an identical capture within the debounce window", () => {
  const last = { text: "hello", time: 1000 };
  assert.equal(shouldCapture("hello", last, 1500), false);
});

test("shouldCapture allows the same text again after the debounce window passes", () => {
  const last = { text: "hello", time: 1000 };
  assert.equal(shouldCapture("hello", last, 3500), true);
});

test("shouldCapture allows different text even within the debounce window", () => {
  const last = { text: "hello", time: 1000 };
  assert.equal(shouldCapture("goodbye", last, 1200), true);
});

test("rankCandidates prefers visible over hidden elements", () => {
  const candidates = [
    { id: "hidden", isVisible: false, area: 10000 },
    { id: "visible", isVisible: true, area: 100 },
  ];
  assert.equal(rankCandidates(candidates).id, "visible");
});

test("rankCandidates prefers the larger element among visible candidates", () => {
  const candidates = [
    { id: "small", isVisible: true, area: 100 },
    { id: "big", isVisible: true, area: 5000 },
  ];
  assert.equal(rankCandidates(candidates).id, "big");
});

test("rankCandidates returns null for an empty candidate list", () => {
  assert.equal(rankCandidates([]), null);
});

test("rankCandidates returns null when every candidate is hidden", () => {
  const candidates = [
    { id: "a", isVisible: false, area: 100 },
    { id: "b", isVisible: false, area: 200 },
  ];
  assert.equal(rankCandidates(candidates), null);
});
