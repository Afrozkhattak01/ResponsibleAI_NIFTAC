# Fleet Deployment (GPO / Intune)

Everything needed to push the agent and browser extension to a fleet of PCs
without touching each machine by hand. This replaces the manual "load
unpacked + set a console value" steps used for single-machine local
testing — those exist only because a real GPO/Intune/domain environment
isn't available in that testing context.

There are three independent pieces: the **agent** (silent installer), the
**browser extension** (enterprise force-install), and the **local capture
token** (a per-machine secret that force-install policy alone can't
deliver correctly — see below).

## 1. Agent: silent install

`installer/agent.iss` now accepts command-line parameters so it never
needs an interactive wizard:

```
AIUsageMonitorAgentSetup.exe /VERYSILENT /SUPPRESSMSGBOXES /NORESTART ^
  /SERVERURL=https://ai-monitor.corp.internal ^
  /ENROLLMENTKEY=<your enrollment key> ^
  /DEPARTMENTID=<optional department UUID>
```

- `/SERVERURL` and `/ENROLLMENTKEY` are required for a silent run — if
  either is missing, the installer falls back to its interactive wizard
  (still useful for a handful of manual installs).
- `/DEPARTMENTID` is optional. Omit it and the endpoint enrolls
  unassigned (an admin assigns it later from the dashboard); pass it if
  you're targeting a GPO OU that maps to a specific department, so PCs
  come up pre-assigned.
- The installer still registers the service, applies the tamper-resistant
  ACL, and starts it — nothing else changes from the single-PC path.

**Push mechanism**, pick whichever your org already uses:

| Mechanism | How |
|---|---|
| GPO Software Installation | Wrap the command above in a `.bat`/`.cmd` and deploy via a GPO **Computer Startup Script**, or use a scheduled task pushed via GPO Preferences pointing at the EXE with those arguments. |
| Intune | Package as a **Win32 app** (`.intunewin`), set the install command to the line above, detection rule = `HKLM\SOFTWARE\...` key the installer's `AppId` writes, or simply "service AIUsageMonitorAgent exists". |
| SCCM | Standard EXE deployment type with the same install command line. |

## 2. Browser extension: enterprise force-install

### One-time: pin a stable extension ID

Chrome/Edge policy targets a fixed extension ID. Generate one once:

```
cd browser-extension
node scripts/generate-key.js
```

This creates `extension-key.pem` (**back it up, never commit it** — losing
it means a new ID and a policy update for every PC) and injects a `key`
field into `manifest.json`, pinning the ID printed to the console.

### Choose a hosting path

**Path A — Chrome Web Store, "Unlisted" (recommended, simplest):**
Publish the extension as Unlisted (not searchable, installable only by
direct link/policy) via the [Chrome Web Store developer
dashboard](https://chrome.google.com/webstore/devconsole) — a one-time $5
registration. Chrome/Edge then handle hosting and updates automatically;
`ExtensionInstallForcelist` just references the Store ID.

**Path B — self-hosted (no Chrome Web Store account):**
Package a signed `.crx` and host it yourself:

```
"C:\Program Files\Google\Chrome\Application\chrome.exe" ^
  --pack-extension=browser-extension ^
  --pack-extension-key=browser-extension\extension-key.pem
```

This uses Chrome's own official packer against the key generated above —
deliberately not a custom script, since a self-written CRX3 signer is real
binary-format risk for something that has to work unattended on every PC.
Host the resulting `.crx` plus `deploy/update.xml` (edit its `codebase` URL
and `version` to match) at a stable internal URL, and bump both on every
release.

### GPO / Intune policy values

Both Chrome and Edge read their own copies of these policies (Edge is
Chromium-based but has a separate policy namespace) — set both.

**`ExtensionInstallForcelist`** (Computer Configuration → Administrative
Templates → Google Chrome / Microsoft Edge → Extensions, after importing
the official Chrome/Edge ADMX templates — those come from Google/Microsoft,
not from this repo):

```
Path A (Web Store):   <extension-id>;https://clients2.google.com/service/update2/crx
Path B (self-hosted):  <extension-id>;https://your-internal-host.example.com/update.xml
```

Same value goes in both the Chrome and the Edge policy.

## 3. The local capture token — why it needs its own step

Each agent generates its own `LocalCaptureToken` locally, at first run —
unique per machine, never transmitted anywhere. A single GPO/Intune policy
value is the same across every targeted PC, so it **cannot** hand each of
100 machines its own correct token directly.

`deploy/sync-local-capture-token.ps1` solves this: deploy the **same
script** to every PC (GPO logon/startup script, Intune platform script, or
a scheduled task), and each copy reads its own machine's already-generated
token from `agent.json` and writes it into that same machine's Chrome/Edge
managed-storage policy registry key. No per-machine authoring — the script
is identical everywhere; the data it reads is already correct locally.

```
powershell -ExecutionPolicy Bypass -File sync-local-capture-token.ps1 -ExtensionId <extension-id>
```

Run it once after the agent installer has completed (chain it after the
agent install in the same GPO/Intune deployment), and again periodically
(e.g. a daily scheduled task) in case the agent's token is ever
regenerated.

## Rollout order

1. Generate the extension key + pick a hosting path (once, not per PC).
2. Push the agent installer with `/SERVERURL` + `/ENROLLMENTKEY` (+
   optional `/DEPARTMENTID`).
3. Push `ExtensionInstallForcelist` for Chrome and Edge.
4. Push `sync-local-capture-token.ps1` to run after step 2 completes on
   each PC.
5. Verify on the dashboard's Endpoints page — PCs should appear within one
   discovery cycle, and the PII Leakage Board should show "Live" once the
   extension's managed policy has propagated (Chrome/Edge refresh policy
   every few hours, or immediately after a browser restart).
