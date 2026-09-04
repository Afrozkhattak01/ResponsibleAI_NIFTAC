# Product Requirements Document (PRD)
## AI Usage & Organizational Data Leakage Monitoring System

**Version:** 1.0 | **Status:** Approved for Implementation | **Classification:** Internal/Confidential

---

## 1. Executive Summary

An internal system deployed across ~100 organizational endpoints (scalable beyond) that (1) discovers every AI/LLM tool in use across the fleet — installed, running, or browser-based — without relying on a static product list, and (2) detects when organization-confidential information (personnel data, project details, department data) is entered into any of those tools. All activity surfaces on a role-based central dashboard, hosted locally, with real-time alerting. The system exists to help the organization uphold NDA obligations employees have already signed — it is detect-only in this version, not a blocking/enforcement tool.

## 2. Problem Statement

Employees increasingly use AI/LLM tools — via browser, desktop apps, or local model runtimes — as part of daily work. There is currently no visibility into which AI tools are in use across the organization, nor any mechanism to detect when confidential organizational information (project details, personnel data, department-specific content) is being typed into these tools, creating an unmanaged data-leakage risk against existing NDA commitments.

## 3. Goals & Objectives

- Provide complete, continuously updated visibility into AI tool usage across the endpoint fleet.
- Detect, in near real time, when organization-sensitive data is submitted to any detected AI tool.
- Minimize data captured/retained to only what's flagged as sensitive — no general surveillance.
- Give department-level and organization-wide administrators appropriate, scoped visibility and control.
- Deploy without requiring firewall/network infrastructure changes or per-user manual installation steps.
- Operate at zero/near-zero ongoing licensing cost (open-source stack, local inference).

## 4. Target Users / Roles

| Role | Description |
|---|---|
| **Super Admin** | One default account. Organization-wide visibility and control across all departments. Creates departments and Admin accounts. Can grant/revoke an Admin's configuration permission. |
| **Admin** | Department-scoped. Created only by Super Admin. Views and configures monitoring only for their own department (if permitted). |
| **End users (employees)** | Subject to monitoring per existing signed NDAs (§ Legal Basis below). Not system users — no login, no visible UI on their machines beyond normal system operation. |

## 5. Legal / Compliance Basis

Monitoring is grounded in employees' existing signed NDAs, which the organization has confirmed already cover this scope. The system is architected for data minimization — only flagged (positive-match) sensitive-data snippets are ever transmitted or stored; no benign input, browsing history, or general activity is captured.

## 6. Complete Feature List

### 6.1 System Discovery Module
- Continuous, list-free discovery of local AI software (installed and running) via property/evidence-based classification (bundled model files, local API signatures, outbound hostname patterns, metadata) — not a static product-name list.
- Continuous, list-free discovery of browser-based AI products via page network/DOM structural signals — not a domain allowlist.
- Self-building AI product catalog, populated automatically fleet-wide as new tools are classified; admin review/override supported.
- New AI tool discovery triggers an informational (non-critical) dashboard alert.
- Fleet-wide usage statistics with drill-down (tool → PCs using it → individual PC profile).

### 6.2 PII/Sensitive-Data Leakage Module
- Browser component: real-time input inspection on pages classified as AI products, evaluated at/before submission.
- Local-AI component: real-time input inspection within windows belonging to a recognized locally running AI tool.
- Two-stage detection: deterministic Stage 1 (personnel/project/department gazetteer fuzzy-match + structured identifier regex, e.g. national ID formats) and probabilistic Stage 2 (local LLM zero-shot semantic classification) for content the deterministic layer doesn't resolve.
- Only flagged content transmitted — PC name, timestamp, AI tool, category, flagged snippet, severity. No benign content ever captured.

### 6.3 Personnel/Department Gazetteer
- Automated, periodic, read-only sync from Active Directory/Azure AD or HRIS — not manually maintained.
- Manual CSV fallback for personnel not present in the primary directory (e.g., contractors).
- Department taxonomy mapping between directory fields and internal department names.

### 6.4 Multi-Browser, Multi-OS Coverage
- Single installer per endpoint (Windows primary; macOS and Ubuntu supported) bundling the local agent and local LLM runtime.
- Automatic, policy-based extension deployment across all installed browsers where the vendor supports enterprise policy (Chrome, Edge, Firefox, Brave, Comet confirmed supported; Opera confirmed unsupported — falls back to coarser agent-level network-signal detection).
- Documented, per-browser private/incognito-mode coverage state; extension does not operate in private windows where the browser platform disallows it, and no private-browsing feature is disabled to compensate.

### 6.5 Admin Dashboard (Role- and Department-Scoped)
- **Profiles view** — per-endpoint combined inventory, PII event history, browser coverage state, effective monitoring configuration.
- **PII Leakage Board** — live, filterable, red-highlighted alert feed; alert format `{PC name} — {AI tool} — Input: "{flagged snippet}"`; expandable on-demand AI-generated context/intent/sentiment explanation (clearly labeled as interpretation, not fact).
- **System Discovery Board** — fleet-wide AI tool usage charts with drill-down.
- **Configuration view** — monitoring toggle sliders (web extension monitoring, desktop discovery, desktop PII monitoring), settable department-wide or per-person; Super-Admin-only department/Admin account management and permission control.
- Super Admin can view any single department, any Admin's scope, or a combined global view.

### 6.6 Admin-Side Insight Generation
- Separate, larger local LLM (admin machine only) periodically summarizes flagged events and inventory changes into readable insight bulletins, scoped per department or globally.

### 6.7 Security & Access Control
- Single local database (no external network exposure).
- Username/password authentication (no MFA, per organizational simplicity requirement), passwords hashed.
- Role-based, department-scoped access enforced server-side on every API call, not just hidden in the UI.
- Full audit log of configuration changes (who changed what, for whom, when).

## 7. Out of Scope (This Version)

- Blocking/prevention of AI tool usage (detect-only).
- Monitoring of AI tool outputs (input only).
- Document attachment and image/OCR-based detection (planned Phase 4 addition — see Roadmap).
- Logo, location, and facial-recognition detection (planned Phase 5 — requires separate legal review for biometric data processing before any development begins).
- General-purpose DLP unrelated to organizational data (credit cards, health records, etc.).
- Mobile/BYOD device monitoring.

## 8. Success Metrics

- 100/100 endpoints reporting agent heartbeat and discovery inventory.
- Detection coverage across major known AI tools, browser and local.
- Alert latency under 10 seconds from input to dashboard alert.
- Zero benign-content transmission (auditable).
- No firewall/network infrastructure changes required for standard deployment.
- Admin/Super Admin can access all three defined dashboard views plus configuration, correctly scoped by role.

## 9. Assumptions & Constraints

- Fleet is majority Windows, with some macOS and Ubuntu.
- PCs are domain-joined or otherwise reachable via enterprise policy tooling (Group Policy/Intune/SCCM) for automated deployment.
- Admin machine hosting the central server/dashboard/database has adequate local compute for running two local LLM instances (small endpoint-side model class, larger admin-side model class).
- Department VLANs route to the admin PC's subnet (standard for single-site networks); no firewall changes expected.
- Legal/HR has already confirmed the existing NDA basis covers this monitoring scope.

## 10. Future Roadmap (Not This Build)

- Phase 3: Blocking/enforcement layer evaluation.
- Phase 4: Document attachment + image OCR-based detection (reuses existing detection pipeline).
- Phase 5: Logo/location/facial-recognition detection — gated on dedicated legal review for biometric data handling.
