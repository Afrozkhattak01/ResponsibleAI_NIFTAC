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

// Minimal DOM stand-ins: an element knows its tag, attributes, children and
// optional open shadow root; querySelector supports "tag", "#id" and "*".
function el(tag, { id, children = [], shadow } = {}) {
  const node = { tagName: tag.toUpperCase(), id, children, shadowRoot: shadow || null };
  return node;
}
function root(children) {
  const all = (n) => n.children.flatMap((c) => [c, ...all(c)]);
  const matches = (n, sel) => sel === "*" || (sel.startsWith("#") ? n.id === sel.slice(1) : n.tagName === sel.toUpperCase());
  const r = {
    children,
    querySelectorAll: (sel) => all(r).filter((n) => sel.split(",").some((s) => matches(n, s.trim()))),
    querySelector: (sel) => r.querySelectorAll(sel)[0] || null,
  };
  return r;
}

const { queryDeep, queryAllDeep, findInputElement } = require("./capture.js");

test("queryDeep finds an element inside nested open shadow roots", () => {
  const inner = el("textarea", { id: "prompt" });
  const doc = root([el("app-shell", { shadow: root([el("chat-box", { shadow: root([inner]) })]) })]);
  assert.equal(queryDeep(doc, "#prompt"), inner);
});

test("queryDeep prefers the light DOM match", () => {
  const light = el("textarea", { id: "prompt" });
  const doc = root([light, el("x-widget", { shadow: root([el("textarea", { id: "prompt" })]) })]);
  assert.equal(queryDeep(doc, "#prompt"), light);
});

test("queryAllDeep collects matches from the light DOM and shadow roots", () => {
  const doc = root([el("textarea"), el("x-widget", { shadow: root([el("textarea")]) })]);
  assert.equal(queryAllDeep(doc, "textarea").length, 2);
});

test("findInputElement resolves a site selector that lives in a shadow root", () => {
  const inner = el("textarea", { id: "ask-input" });
  const doc = root([el("x-composer", { shadow: root([inner]) })]);
  assert.equal(findInputElement({ selectors: ["#ask-input"] }, doc), inner);
});
