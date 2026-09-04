# App Flow Document
## AI Usage & Organizational Data Leakage Monitoring System — Admin Dashboard

**Version:** 1.0

---

## 1. Entry Point

```
[Login Screen]
  - Username + Password fields
  - "Log In" button
  ↓ (on success)
  Role/Department resolved server-side from account
  ↓
  Super Admin → [Global Home] (department/admin selector visible)
  Admin       → [Department Home] (locked to own department, no selector)
```

## 2. Primary Navigation (persistent side/top nav, visible on all authenticated screens)

```
[ Profiles ]  [ PII Leakage Board ]  [ System Discovery Board ]  [ Configuration ]
```

- Super Admin additionally sees a **Department/Admin selector** at the top of every view: "Viewing: [All Departments ▾]" — switching this filters all four views to that scope.
- Admin does not see this selector; their scope is fixed to their own department.

## 3. Screen-by-Screen Flow

### 3.1 Profiles

```
[Profiles List]
  - Table: PC Name | User | Department | OS | Last Seen | Coverage State
  - Click a row →
    ↓
[Endpoint Profile Detail]
  - AI Tool Inventory (from Discovery Module)
  - PII Leakage Event History (from Leakage Module)
  - Agent Health/Version
  - Per-browser coverage state (Full / Partial-fallback / Unclassified)
  - Effective Monitoring Configuration (with source: person-override / department-default)
  - [Back to Profiles] button
```

### 3.2 PII Leakage Board

```
[PII Leakage Board — Live Feed]
  - Real-time alert rows: {PC Name} — {AI Tool} — Input: "{flagged snippet}" [severity color] [timestamp]
  - Filter bar: PC | Department | AI Tool | Category | Severity | Time Range
  - Click an alert row →
    ↓
[Alert Detail — Expanded]
  - Full flagged snippet
  - Category, severity, detection stage (Stage 1 / Stage 2), confidence
  - [Explain] button (if not already generated) →
    ↓ (on-demand LLM call)
    - Context Summary
    - Inferred Intent (hedged language)
    - Sentiment/Tone label
    - Disclaimer: "AI-generated interpretation for triage only..."
  - [Mark Reviewed] / [Mark False Positive] buttons
  - [Export CSV] button (on the list view)
```

### 3.3 System Discovery Board

```
[System Discovery Board]
  - Fleet-wide chart: AI tool usage breakdown (bar/pie)
  - New/unclassified tool alerts list
  - Click a tool segment/bar →
    ↓
[Tool Detail — PCs Using This Tool]
  - List of PCs using the selected tool
  - Click a PC →
    ↓
    [Endpoint Profile Detail] (same screen as §3.1)
```

### 3.4 Configuration

```
[Configuration]
  - Monitoring Toggle Sliders section:
    - Web Extension Monitoring [ON/OFF]
    - Desktop AI Discovery [ON/OFF]
    - Desktop AI Prompt Monitoring [ON/OFF]
    - Scope selector: [Entire Department] or [Specific Person ▾]
  - [Save Configuration] button → writes to config, triggers audit log entry

  --- Super Admin only, additional sections visible ---
  - Department Management:
    - List of departments, [+ New Department] button
    - Click a department → edit name/description
  - Admin Account Management:
    - List of Admin accounts, [+ New Admin] button
    - Create form: Username, Password, Assign Department, can_configure toggle
    - Click an existing Admin → edit assigned department / toggle can_configure
  - Configuration Audit Log:
    - Table: Changed By | Scope | Field | Old Value | New Value | Timestamp
```

## 4. Cross-Cutting Flows

### 4.1 Permission-Gated Actions
```
Admin attempts to open [Configuration] →
  IF can_configure == false:
    Sliders shown as read-only (visible, disabled), banner: 
    "Your configuration permission has been disabled by the Super Admin."
  ELSE:
    Sliders fully interactive, scoped to own department only.
```

### 4.2 Department Scope Switching (Super Admin only)
```
[Department/Admin Selector] → select "Engineering" →
  All four nav views (Profiles, PII Leakage Board, Discovery Board, Configuration)
  re-filter to Engineering-only data, without leaving the current screen type.
Select "All Departments" → returns to global combined view.
```

### 4.3 Session/Auth
```
Any API call returns 401 →
  Redirect to [Login Screen], session cleared.
```

## 5. Out-of-Band (Not Dashboard UI — Endpoint-Side, No User-Facing Screens)

- Endpoint agent and browser extension run silently in the background on employee machines — no login, no visible interface, no end-user interaction points. This is intentional and matches the detect-only, minimal-footprint design.
