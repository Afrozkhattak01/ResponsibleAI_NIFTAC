#!/usr/bin/env node
// Generates (once) a stable RSA keypair for the Chrome/Edge extension and
// prints its resulting extension ID — a prerequisite for enterprise
// deployment via ExtensionInstallForcelist, since that policy targets a
// fixed ID. Without a pinned key, Chrome derives a different ID for every
// unpacked/rebuilt copy of the extension (from the folder path in dev mode,
// or from a random keypair each time it's packed), which GPO/Intune can't
// target ahead of time.
//
// Usage:
//   node scripts/generate-key.js            # generate + inject into manifest.json
//   node scripts/generate-key.js --id-only  # just print the ID, no file changes
//
// The private key (extension-key.pem) signs the .crx for self-hosted
// updates (see deploy/README.md) and must never be committed — .gitignore
// already excludes it. Losing it means every future version needs a new
// ID and a fresh GPO/Intune policy update.

const crypto = require("crypto");
const fs = require("fs");
const path = require("path");

const ROOT = path.join(__dirname, "..");
const KEY_PATH = path.join(ROOT, "extension-key.pem");
const MANIFEST_PATH = path.join(ROOT, "manifest.json");

function loadOrCreateKeyPair() {
  if (fs.existsSync(KEY_PATH)) {
    const pem = fs.readFileSync(KEY_PATH, "utf8");
    return crypto.createPrivateKey(pem);
  }
  const { privateKey } = crypto.generateKeyPairSync("rsa", { modulusLength: 2048 });
  fs.writeFileSync(KEY_PATH, privateKey.export({ type: "pkcs8", format: "pem" }), { mode: 0o600 });
  console.error(`Generated new extension signing key at ${KEY_PATH} — back this up. Never commit it.`);
  return privateKey;
}

// Chrome's extension ID: SHA-256 of the DER-encoded SubjectPublicKeyInfo,
// first 16 bytes, each hex nibble mapped 0-9,a-f -> a-p.
function extensionIdFromPublicKeyDer(publicKeyDer) {
  const hash = crypto.createHash("sha256").update(publicKeyDer).digest("hex");
  const first16Bytes = hash.slice(0, 32); // 16 bytes = 32 hex chars
  return first16Bytes.replace(/[0-9a-f]/g, (c) => String.fromCharCode("a".charCodeAt(0) + parseInt(c, 16)));
}

function main() {
  const privateKey = loadOrCreateKeyPair();
  const publicKey = crypto.createPublicKey(privateKey);
  const publicKeyDer = publicKey.export({ type: "spki", format: "der" });
  const extensionId = extensionIdFromPublicKeyDer(publicKeyDer);

  console.log(`Extension ID: ${extensionId}`);

  if (process.argv.includes("--id-only")) return;

  const manifest = JSON.parse(fs.readFileSync(MANIFEST_PATH, "utf8"));
  manifest.key = publicKeyDer.toString("base64");
  fs.writeFileSync(MANIFEST_PATH, JSON.stringify(manifest, null, 2) + "\n");
  console.log(`Injected "key" into ${MANIFEST_PATH} — the extension ID is now pinned to ${extensionId}.`);
  console.log("Use this ID in ExtensionInstallForcelist and ExtensionSettings policies (see deploy/README.md).");
}

main();
