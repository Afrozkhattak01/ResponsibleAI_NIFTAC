#Requires -RunAsAdministrator
<#
.SYNOPSIS
  Copies this machine's own agent-generated local capture token into the
  Chrome and Edge enterprise managed-storage policy for the AI Usage
  Monitor browser extension.

.DESCRIPTION
  Each agent generates its own LocalCaptureToken locally, at first run
  (agent/config/config.go's EnsureLocalCaptureToken) — a value that is
  unique per machine and never transmitted anywhere. A single GPO/Intune
  policy push can only set ONE literal value across every targeted
  machine, so it cannot deliver a different, correct token to each of 100
  PCs directly.

  This script is the fix: it's deployed IDENTICALLY to every PC (via a GPO
  startup script, an Intune Win32 app, or a scheduled task), and each copy
  reads its OWN machine's already-installed agent config and writes THAT
  value into the SAME machine's Chrome/Edge managed-storage policy. No
  per-machine authoring is required — the script is generic; the data it
  reads is already correctly local to each PC.

  Safe to re-run: it's idempotent, and picks up a rotated/regenerated
  token automatically on its next run (e.g. via a daily scheduled task,
  recommended below).

.PARAMETER ExtensionId
  The extension's Chrome/Edge ID — from browser-extension/scripts/
  generate-key.js's output, after that key has been baked into
  manifest.json. Must match what ExtensionInstallForcelist targets.

.EXAMPLE
  .\sync-local-capture-token.ps1 -ExtensionId ohldlfldjgbemkfoiopflndbhpbkgmfp
#>

param(
    [Parameter(Mandatory = $true)]
    [string]$ExtensionId,

    [string]$AgentConfigPath = "$env:ProgramData\AIUsageMonitor\agent.json"
)

$ErrorActionPreference = "Stop"

if (-not (Test-Path $AgentConfigPath)) {
    Write-Warning "Agent config not found at $AgentConfigPath — the agent may not be installed/enrolled yet on this PC. Nothing to sync."
    exit 0
}

$config = Get-Content $AgentConfigPath -Raw | ConvertFrom-Json
$token = $config.local_capture_token

if ([string]::IsNullOrWhiteSpace($token)) {
    Write-Warning "agent.json has no local_capture_token yet (agent may still be starting up for the first time). Nothing to sync."
    exit 0
}

# Chrome and Edge each read managed storage from their OWN policy hive,
# despite sharing the same underlying Chromium extension platform — both
# must be written for coverage across whichever browser(s) are in use.
$browserHives = @(
    "HKLM:\SOFTWARE\Policies\Google\Chrome\3rdparty\extensions\$ExtensionId",
    "HKLM:\SOFTWARE\Policies\Microsoft\Edge\3rdparty\extensions\$ExtensionId"
)

foreach ($hive in $browserHives) {
    # Managed storage is read from a "policy" SUBKEY of the extension's key,
    # holding one registry value per managed_schema.json property
    # (https://www.chromium.org/administrators/configuring-policy-for-extensions/):
    #   ...\3rdparty\extensions\<id>\policy   localCaptureToken = <token>
    # Test-Path first: New-Item -Force on an existing registry key would wipe
    # any other values an admin keeps there.
    $policyKey = Join-Path $hive "policy"
    if (-not (Test-Path $policyKey)) {
        New-Item -Path $policyKey -Force | Out-Null
    }
    New-ItemProperty -Path $policyKey -Name "localCaptureToken" -Value $token -PropertyType String -Force | Out-Null

    # Earlier versions of this script wrote a single "policy" VALUE holding a
    # JSON blob at the extension key, which the browsers ignore. Remove it so
    # it can't be mistaken for the live setting.
    Remove-ItemProperty -Path $hive -Name "policy" -ErrorAction SilentlyContinue

    Write-Host "Synced local capture token to $policyKey"
}

Write-Host "Done. Restart Chrome/Edge (or wait for their next policy refresh, ~ every few hours) for the extension to pick it up."
Write-Host "Verify at chrome://policy (or edge://policy): the extension's row should list localCaptureToken."
