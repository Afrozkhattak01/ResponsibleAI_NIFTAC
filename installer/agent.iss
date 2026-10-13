; AI Usage Monitoring System — single-EXE agent installer (SRS §2.2c,
; Implementation Guide §5.4/§7.2). Bundles the compiled agent.exe, silently
; installs Ollama, seeds the agent's config from installer-time prompts,
; registers the agent as a Windows service, and starts it — no separate
; deployment steps.
;
; Build (from repo root):
;   1. GOOS=windows GOARCH=amd64 go build -o agent\agent.exe .\agent
;   2. Drop the official Ollama Windows installer at installer\OllamaSetup.exe
;      (download from https://ollama.com/download/windows) — not bundled in
;      source control; §1.8 of the SRS notes this is a real, separately
;      licensed download, not something to vendor here.
;   3. ISCC.exe installer\agent.iss
;
; The agent service is started with -ollama-exe pointing at the bundled
; Ollama, so the agent itself runs `ollama serve` (as LocalSystem) and pulls
; its model (llama3.2:3b by default) on first start; endpoints need outbound
; access to the Ollama model registry for that one download.
;
; The resulting installer/dist/AIUsageMonitorAgentSetup.exe is the single
; EXE described in SRS §1.4/§2.2c.

#define MyAppName "AI Usage Monitor Agent"
#define MyAppVersion "0.1.0"
#define MyAppPublisher "Internal IT Security"
#define ServiceName "AIUsageMonitorAgent"
#define ServiceDisplayName "AI Usage Monitor Agent"

[Setup]
AppId={{9E6E2B7A-2C0B-4C7B-9C7B-AIUM0001AGENT}}
AppName={#MyAppName}
AppVersion={#MyAppVersion}
AppPublisher={#MyAppPublisher}
DefaultDirName={autopf}\AIUsageMonitor
DisableProgramGroupPage=yes
DisableWelcomePage=no
PrivilegesRequired=admin
ArchitecturesInstallIn64BitMode=x64compatible
OutputDir=dist
OutputBaseFilename=AIUsageMonitorAgentSetup
Compression=lzma
SolidCompression=yes
; Detect-only monitoring tool per NDA policy (SRS §1.7) — not silently
; hidden from IT, installed via the same managed-software channel as any
; other endpoint agent (GPO/Intune/SCCM), matching real EDR/DLP deployment
; norms named in the SRS.
WizardStyle=modern

[Languages]
Name: "english"; MessagesFile: "compiler:Default.isl"

[Files]
Source: "..\agent\agent.exe"; DestDir: "{app}"; Flags: ignoreversion
; Not present in source control — see the build note above. The [Run]
; step below silently skips Ollama installation if this file is absent,
; so the script still compiles and the agent installer still works
; end-to-end for testing without it (Stage 2/discovery-assist just won't
; have a local model to call until Ollama is installed separately).
Source: "OllamaSetup.exe"; DestDir: "{tmp}"; Flags: skipifsourcedoesntexist deleteafterinstall

[Dirs]
; %ProgramData% — not a per-user profile — so the service (running as
; LocalSystem) can always read/write its config and offline queue
; regardless of which admin account ran the installer.
Name: "{commonappdata}\AIUsageMonitor"

[Code]
var
  ServerURLPage: TInputQueryWizardPage;
  EnrollmentKeyPage: TInputQueryWizardPage;

// Silent unattended installs (GPO Software Installation, Intune Win32 app,
// SCCM — see deploy/README.md) can't answer interactive wizard prompts, so
// /SERVERURL=, /ENROLLMENTKEY=, and optionally /DEPARTMENTID= can be passed
// on the command line instead:
//   AIUsageMonitorAgentSetup.exe /VERYSILENT /SERVERURL=https://ai-monitor.corp.internal /ENROLLMENTKEY=xxx
// When both required params are supplied, the wizard pages are skipped
// entirely; otherwise the installer falls back to the interactive prompts
// below, unchanged, for manual/small-batch installs.
function ParamServerURL: String;
begin
  Result := ExpandConstant('{param:SERVERURL|}');
end;

function ParamEnrollmentKey: String;
begin
  Result := ExpandConstant('{param:ENROLLMENTKEY|}');
end;

function ParamDepartmentID: String;
begin
  Result := ExpandConstant('{param:DEPARTMENTID|}');
end;

function UsingSilentParams: Boolean;
begin
  Result := (ParamServerURL <> '') and (ParamEnrollmentKey <> '');
end;

procedure InitializeWizard;
begin
  if UsingSilentParams then
    Exit;

  ServerURLPage := CreateInputQueryPage(wpSelectDir,
    'Central Server', 'Where is the AI Usage Monitor server?',
    'Enter the HTTPS address of your organization''s AI Usage Monitor admin server.');
  ServerURLPage.Add('Server URL (e.g. https://ai-monitor.corp.internal):', False);
  ServerURLPage.Values[0] := 'https://ai-monitor.corp.internal';

  EnrollmentKeyPage := CreateInputQueryPage(ServerURLPage.ID,
    'Enrollment Key', 'Enter this endpoint''s enrollment key',
    'Provided by IT Security — used once, on first launch, to register this PC and obtain its own agent credential.');
  EnrollmentKeyPage.Add('Enrollment key:', False);
end;

function NextButtonClick(CurPageID: Integer): Boolean;
begin
  Result := True;
  if UsingSilentParams then
    Exit;
  if CurPageID = ServerURLPage.ID then
  begin
    if Trim(ServerURLPage.Values[0]) = '' then
    begin
      MsgBox('Please enter the server URL.', mbError, MB_OK);
      Result := False;
    end;
  end;
  if CurPageID = EnrollmentKeyPage.ID then
  begin
    if Trim(EnrollmentKeyPage.Values[0]) = '' then
    begin
      MsgBox('Please enter the enrollment key.', mbError, MB_OK);
      Result := False;
    end;
  end;
end;

function EffectiveServerURL: String;
begin
  if ParamServerURL <> '' then
    Result := ParamServerURL
  else
    Result := Trim(ServerURLPage.Values[0]);
end;

function EffectiveEnrollmentKey: String;
begin
  if ParamEnrollmentKey <> '' then
    Result := ParamEnrollmentKey
  else
    Result := Trim(EnrollmentKeyPage.Values[0]);
end;

// Minimal JSON string escaping for the handful of control characters that
// could plausibly appear (quotes, backslashes) — the values here come
// from an admin-typed URL/key and the machine's own computer name, not
// untrusted external input.
function JSONEscape(S: String): String;
begin
  StringChangeEx(S, '\', '\\', True);
  StringChangeEx(S, '"', '\"', True);
  Result := S;
end;

procedure WriteAgentConfig();
var
  ConfigPath: String;
  JSON: String;
  DepartmentLine: String;
begin
  ConfigPath := ExpandConstant('{commonappdata}\AIUsageMonitor\agent.json');
  DepartmentLine := '';
  if ParamDepartmentID <> '' then
    DepartmentLine := '  "department_id": "' + JSONEscape(ParamDepartmentID) + '",' + #13#10;

  JSON :=
    '{' + #13#10 +
    '  "server_url": "' + JSONEscape(EffectiveServerURL) + '",' + #13#10 +
    '  "enrollment_key": "' + JSONEscape(EffectiveEnrollmentKey) + '",' + #13#10 +
    DepartmentLine +
    '  "pc_name": "' + JSONEscape(ExpandConstant('{computername}')) + '",' + #13#10 +
    '  "os": "windows",' + #13#10 +
    '  "agent_token": "",' + #13#10 +
    '  "endpoint_id": ""' + #13#10 +
    '}';
  SaveStringToFile(ConfigPath, JSON, False);
end;

procedure CurStepChanged(CurStep: TSetupStep);
begin
  // Seed config before the [Run] section starts the service, so the
  // agent's first launch already knows where to enroll (see
  // loadOrEnroll in agent/main.go: it uses this file's fields directly
  // when no agent_token is present yet — no env vars needed).
  if CurStep = ssPostInstall then
    WriteAgentConfig();
end;

[Run]
; agent.json holds the fleet enrollment key, the agent's bearer token, and
; the local capture token. The folder would otherwise inherit %ProgramData%'s
; "BUILTIN\Users: read" entry, letting any local user read all three. Drop
; inheritance and grant only LocalSystem (S-1-5-18, the service account)
; and Administrators (S-1-5-32-544). SIDs, not names, so it works on
; non-English Windows.
Filename: "{sys}\icacls.exe"; Parameters: """{commonappdata}\AIUsageMonitor"" /inheritance:r /grant:r *S-1-5-18:(OI)(CI)F *S-1-5-32-544:(OI)(CI)F /T /Q"; StatusMsg: "Restricting access to the agent's configuration..."; Flags: runhidden
; Ollama's installer defaults to the installing user's profile; put it
; beside the agent instead, where the LocalSystem service can always run it.
Filename: "{tmp}\OllamaSetup.exe"; Parameters: "/VERYSILENT /SUPPRESSMSGBOXES /NORESTART /DIR=""{app}\ollama"""; StatusMsg: "Installing Ollama (local AI runtime)..."; Flags: skipifdoesntexist
Filename: "{sys}\sc.exe"; Parameters: "create ""{#ServiceName}"" binPath= ""\""{app}\agent.exe\"" -config \""{commonappdata}\AIUsageMonitor\agent.json\"" -ollama-exe \""{app}\ollama\ollama.exe\"" -ollama-pull"" start= auto DisplayName= ""{#ServiceDisplayName}"""; StatusMsg: "Registering the agent service..."; Flags: runhidden
Filename: "{sys}\sc.exe"; Parameters: "description ""{#ServiceName}"" ""Detects AI tool usage and flags organization-sensitive text submitted to AI tools, per company NDA policy. Detect-only, does not block."""; Flags: runhidden
; Tamper resistance (Security Gate Checklist): a standard non-admin user
; must not be able to stop, delete, or reconfigure this service — only
; query its status. This exact ACL is Windows' own out-of-the-box default
; for a freshly `sc create`d service (empirically confirmed against a
; stock Windows 11 service's `sc sdshow` output: Authenticated Users get
; only CCLCSWLOCRRC — query/status/enumerate/interrogate/read-control, no
; RP/WP/DC/SD), but it's set here explicitly rather than left to an
; assumed OS default, so a Group Policy override, a future Windows
; default change, or a different target SKU can't silently weaken it.
; SY = Local System (query, start, stop, pause, interrogate, read-control
; — the SCM itself needs this); BA = Administrators (full control,
; including delete/reconfigure); AU = Authenticated Users (read-only).
Filename: "{sys}\sc.exe"; Parameters: "sdset ""{#ServiceName}"" ""D:(A;;CCLCSWLOCRRC;;;AU)(A;;CCDCLCSWRPWPDTLOCRSDRCWDWO;;;BA)(A;;CCLCSWRPWPDTLOCRRC;;;SY)"""; StatusMsg: "Hardening the agent service against non-admin tampering..."; Flags: runhidden
Filename: "{sys}\sc.exe"; Parameters: "start ""{#ServiceName}"""; StatusMsg: "Starting the agent service..."; Flags: runhidden

[UninstallRun]
Filename: "{sys}\sc.exe"; Parameters: "stop ""{#ServiceName}"""; RunOnceId: "StopService"; Flags: runhidden
Filename: "{sys}\sc.exe"; Parameters: "delete ""{#ServiceName}"""; RunOnceId: "DeleteService"; Flags: runhidden

[UninstallDelete]
Type: filesandordirs; Name: "{commonappdata}\AIUsageMonitor"
