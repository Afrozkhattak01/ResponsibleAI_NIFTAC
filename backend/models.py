import re
import uuid
from datetime import datetime
from typing import Literal

from pydantic import BaseModel, ConfigDict, Field, field_validator

Role = Literal["super_admin", "admin"]
OS = Literal["windows", "macos", "ubuntu"]
DetectionSource = Literal["local_agent", "browser_extension"]
Category = Literal["personnel_name", "project_name", "department", "structured_id", "semantic"]
Severity = Literal["medium", "high", "critical"]
DetectionStage = Literal["stage1", "stage2"]
FingerprintType = Literal["binary_hash", "domain"]
Confidence = Literal["high", "medium", "low"]
CoverageState = Literal[
    "active", "no_token", "token_rejected", "not_seen", "full", "partial_fallback", "unclassified"
]
LlmStatus = Literal["ok", "unreachable", "model_missing"]
ScopeType = Literal["department", "user"]
Sentiment = Literal["neutral", "curious", "concerned", "urgent", "negative"]


# ---------------------------------------------------------------- auth ----

class AdminLoginRequest(BaseModel):
    username: str
    password: str


class AdminLoginResponse(BaseModel):
    access_token: str
    token_type: str = "bearer"
    role: Role
    department_id: uuid.UUID | None
    must_change_password: bool


class ChangePasswordRequest(BaseModel):
    current_password: str
    new_password: str


# ----------------------------------------------------------- departments --

class DepartmentIn(BaseModel):
    name: str
    description: str | None = None


class DepartmentOut(DepartmentIn):
    model_config = ConfigDict(from_attributes=True)
    id: uuid.UUID
    alert_webhook_configured: bool = False


class DepartmentUpdate(BaseModel):
    """Partial update: only the fields sent are changed. alert_webhook_url
    set to "" removes the department's webhook."""

    name: str | None = None
    description: str | None = None
    alert_webhook_url: str | None = Field(default=None, max_length=2000)

    @field_validator("alert_webhook_url")
    @classmethod
    def _http_url(cls, v: str | None) -> str | None:
        if v and not re.match(r"^https?://[^\s/]+", v):
            raise ValueError("alert_webhook_url must be an http(s) URL, or empty to remove it")
        return v


# ---------------------------------------------------------- admin users ---

class AdminUserCreateRequest(BaseModel):
    username: str
    password: str
    department_id: uuid.UUID
    can_configure: bool = True


class AdminUserOut(BaseModel):
    model_config = ConfigDict(from_attributes=True)

    id: uuid.UUID
    username: str
    role: Role
    department_id: uuid.UUID | None
    can_configure: bool
    created_at: datetime
    last_login: datetime | None


class AdminPermissionUpdateRequest(BaseModel):
    can_configure: bool | None = None
    department_id: uuid.UUID | None = None


# -------------------------------------------------------------- agent -----

class AgentRegisterRequest(BaseModel):
    enrollment_key: str
    pc_name: str
    os: OS
    department_id: uuid.UUID | None = None
    logged_in_user: str | None = None


class AgentRegisterResponse(BaseModel):
    endpoint_id: uuid.UUID
    agent_token: str
    # Base64 Ed25519 public key the agent pins at enrollment time (TOFU) to
    # verify gazetteer/pull's signature on every subsequent sync — see
    # signing.py.
    signing_public_key: str


class EndpointDepartmentUpdate(BaseModel):
    department_id: uuid.UUID


class HeartbeatRequest(BaseModel):
    agent_version: str | None = None
    # The person signed in at the PC's console now (the agent runs as
    # LocalSystem, so its own account says nothing about who is using it).
    logged_in_user: str | None = Field(default=None, max_length=256)
    llm_status: LlmStatus | None = None
    llm_error: str | None = Field(default=None, max_length=500)
    # Prompts since the previous heartbeat whose Stage 2 check failed.
    stage2_failures: int = Field(default=0, ge=0, le=1_000_000)


class AgentTokenRotateResponse(BaseModel):
    agent_token: str


# ----------------------------------------------------- discovery/catalog --

class CatalogClassifyRequest(BaseModel):
    fingerprint: str
    fingerprint_type: FingerprintType
    product_name_guess: str | None = None
    category: str | None = None
    is_ai_product: bool
    confidence: Confidence | None = None


class CatalogOut(BaseModel):
    model_config = ConfigDict(from_attributes=True)

    id: uuid.UUID
    fingerprint: str
    fingerprint_type: FingerprintType
    product_name_guess: str | None
    category: str | None
    is_ai_product: bool
    confidence: Confidence | None
    admin_reviewed: bool
    admin_override: bool | None


class CatalogOverrideRequest(BaseModel):
    is_ai_product: bool
    product_name_guess: str | None = None


class InventoryItemIn(BaseModel):
    fingerprint: str
    detection_source: DetectionSource


class InventorySyncRequest(BaseModel):
    agent_version: str | None = None
    items: list[InventoryItemIn] = []


class BrowserCoverageIn(BaseModel):
    browser_name: str = Field(max_length=50)
    coverage_state: CoverageState
    private_mode_gap: bool = False
    extension_version: str | None = Field(default=None, max_length=50)
    # When the extension in this browser last pinged the agent.
    last_seen: datetime | None = None


class BrowserCoverageSyncRequest(BaseModel):
    coverage: list[BrowserCoverageIn] = []


# -------------------------------------------------------------- pii -------

class PiiEventRequest(BaseModel):
    source: DetectionSource
    fingerprint: str | None = None  # resolves catalog_id server-side; unknown fingerprints are tolerated
    category: Category
    flagged_snippet: str
    severity: Severity
    detection_stage: DetectionStage
    confidence: str | None = None
    # The AI tool's display name as the capture source identified it (e.g.
    # "ChatGPT" from the browser extension's domain allowlist). Browser events
    # have no catalog fingerprint, so without this the tool would be unknown.
    ai_tool: str | None = Field(default=None, max_length=100)


class PiiEventOut(BaseModel):
    id: uuid.UUID
    endpoint_id: uuid.UUID | None
    pc_name: str | None
    department_id: uuid.UUID | None
    source: str
    ai_tool: str | None
    category: str
    flagged_snippet: str
    severity: str
    detection_stage: str
    confidence: str | None
    timestamp: datetime
    reviewed: bool
    false_positive: bool | None


class PiiEventReviewRequest(BaseModel):
    reviewed: bool | None = None
    false_positive: bool | None = None


class PiiEventExplainResponse(BaseModel):
    explanation_context: str
    explanation_intent: str
    explanation_sentiment: Sentiment
    explanation_generated_at: datetime
    disclaimer: str = "AI-generated interpretation for triage only — not a factual determination. Verify before acting."


# --------------------------------------------------------- endpoints/UI ---

class DiscoveredToolOut(BaseModel):
    tool_name: str
    tool_category: str | None
    source: str
    admin_reviewed: bool
    first_seen: datetime
    last_seen: datetime


class EndpointProfile(BaseModel):
    model_config = ConfigDict(from_attributes=True)

    id: uuid.UUID
    pc_name: str
    os: str
    department_id: uuid.UUID | None
    logged_in_user: str | None
    agent_version: str | None
    last_heartbeat: datetime | None
    llm_status: str | None = None
    llm_error: str | None = None
    llm_checked_at: datetime | None = None
    stage2_failures_total: int = 0
    # Browsers on this endpoint whose extension isn't reporting healthily.
    coverage_issues: int = 0


class EffectiveConfig(BaseModel):
    web_extension_enabled: bool
    desktop_discovery_enabled: bool
    desktop_pii_monitoring_enabled: bool
    source: Literal["person-override", "department-default", "system-default"]


class EndpointProfileDetail(EndpointProfile):
    discovered_tools: list[DiscoveredToolOut]
    pii_events: list[PiiEventOut]
    browser_coverage: list[BrowserCoverageIn]
    effective_config: EffectiveConfig
    # True after an admin reset the enrollment and before the agent re-enrolls.
    enrollment_reset: bool = False


class DiscoveryStatsEntry(BaseModel):
    catalog_id: uuid.UUID
    product_name_guess: str | None
    category: str | None
    endpoint_count: int


# --------------------------------------------------------- gazetteers -----

class GazetteerPersonnelIn(BaseModel):
    full_name: str
    department_id: uuid.UUID | None = None


class GazetteerPersonnelOut(BaseModel):
    model_config = ConfigDict(from_attributes=True)

    id: uuid.UUID
    full_name: str
    department_id: uuid.UUID | None
    source: str
    active: bool


class GazetteerProjectIn(BaseModel):
    project_name: str
    codenames: list[str] | None = None
    department_id: uuid.UUID | None = None


class GazetteerProjectOut(BaseModel):
    model_config = ConfigDict(from_attributes=True)

    id: uuid.UUID
    project_name: str
    codenames: list[str] | None
    department_id: uuid.UUID | None
    source: str


class StructuredIdPatternIn(BaseModel):
    label: str
    pattern: str
    department_id: uuid.UUID | None = None

    @field_validator("pattern")
    @classmethod
    def pattern_must_be_valid_regex(cls, v: str) -> str:
        # Rejected here, not left for the agent to discover at match time —
        # every endpoint would otherwise silently fail to compile it.
        try:
            re.compile(v)
        except re.error as exc:
            raise ValueError(f"not a valid regular expression: {exc}") from exc
        return v


class StructuredIdPatternOut(BaseModel):
    model_config = ConfigDict(from_attributes=True)

    id: uuid.UUID
    label: str
    pattern: str
    department_id: uuid.UUID | None


# ------------------------------------------------------------- config -----

class MonitoringConfigUpdate(BaseModel):
    scope_type: ScopeType
    scope_id: str
    web_extension_enabled: bool
    desktop_discovery_enabled: bool
    desktop_pii_monitoring_enabled: bool


class MonitoringConfigOut(BaseModel):
    model_config = ConfigDict(from_attributes=True)

    id: uuid.UUID
    scope_type: str
    scope_id: str
    web_extension_enabled: bool
    desktop_discovery_enabled: bool
    desktop_pii_monitoring_enabled: bool
    updated_at: datetime


class ConfigAuditLogOut(BaseModel):
    model_config = ConfigDict(from_attributes=True)

    id: uuid.UUID
    changed_by: uuid.UUID | None
    scope_type: str
    scope_id: str
    field_changed: str
    old_value: str | None
    new_value: str | None
    changed_at: datetime


# ------------------------------------------------------------ insights ----

class InsightBulletinOut(BaseModel):
    model_config = ConfigDict(from_attributes=True)

    id: uuid.UUID
    department_id: uuid.UUID | None
    generated_at: datetime
    summary_text: str
    period_start: datetime | None
    period_end: datetime | None
