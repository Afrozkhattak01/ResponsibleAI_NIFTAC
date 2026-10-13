import uuid
from datetime import datetime
from typing import ClassVar

from sqlalchemy import ARRAY, Boolean, DateTime, ForeignKey, Text, UniqueConstraint, text
from sqlalchemy.dialects.postgresql import UUID
from sqlalchemy.orm import DeclarativeBase, Mapped, mapped_column, relationship


class Base(DeclarativeBase):
    type_annotation_map: ClassVar = {datetime: DateTime(timezone=True)}


class UUIDPrimaryKeyMixin:
    id: Mapped[uuid.UUID] = mapped_column(
        UUID(as_uuid=True), primary_key=True, server_default=text("gen_random_uuid()")
    )


class Department(UUIDPrimaryKeyMixin, Base):
    __tablename__ = "departments"

    name: Mapped[str] = mapped_column(unique=True)
    description: Mapped[str | None] = mapped_column(default=None)
    # Optional department alert channel (alerts.py). Never returned by the
    # API: a Slack/Teams webhook URL is itself a credential.
    alert_webhook_url: Mapped[str | None] = mapped_column(default=None)
    created_at: Mapped[datetime] = mapped_column(server_default=text("now()"))

    @property
    def alert_webhook_configured(self) -> bool:
        return bool(self.alert_webhook_url)


class AdminUser(UUIDPrimaryKeyMixin, Base):
    __tablename__ = "admin_users"

    username: Mapped[str] = mapped_column(unique=True)
    password_hash: Mapped[str]
    role: Mapped[str]  # 'super_admin' | 'admin'
    department_id: Mapped[uuid.UUID | None] = mapped_column(ForeignKey("departments.id"), default=None)
    can_configure: Mapped[bool] = mapped_column(Boolean, default=True)
    must_change_password: Mapped[bool] = mapped_column(Boolean, default=True)
    created_by: Mapped[uuid.UUID | None] = mapped_column(ForeignKey("admin_users.id"), default=None)
    created_at: Mapped[datetime] = mapped_column(server_default=text("now()"))
    last_login: Mapped[datetime | None] = mapped_column(default=None)


class Endpoint(UUIDPrimaryKeyMixin, Base):
    __tablename__ = "endpoints"

    pc_name: Mapped[str] = mapped_column(unique=True)
    os: Mapped[str]  # 'windows' | 'macos' | 'ubuntu'
    department_id: Mapped[uuid.UUID | None] = mapped_column(ForeignKey("departments.id"), default=None)
    logged_in_user: Mapped[str | None] = mapped_column(default=None)
    # None means an admin reset this endpoint's enrollment: its old token no
    # longer works and the next /agent/register for this PC name may claim it.
    agent_token_hash: Mapped[str | None] = mapped_column(default=None)
    agent_version: Mapped[str | None] = mapped_column(default=None)
    last_heartbeat: Mapped[datetime | None] = mapped_column(default=None)
    # Local LLM health from the latest heartbeat: 'ok' | 'unreachable' |
    # 'model_missing'. stage2_failures_total counts prompts whose Stage 2
    # check failed (they were reported as not flagged).
    llm_status: Mapped[str | None] = mapped_column(default=None)
    llm_error: Mapped[str | None] = mapped_column(default=None)
    llm_checked_at: Mapped[datetime | None] = mapped_column(default=None)
    stage2_failures_total: Mapped[int] = mapped_column(default=0, server_default=text("0"))
    created_at: Mapped[datetime] = mapped_column(server_default=text("now()"))

    pii_events: Mapped[list["PiiEvent"]] = relationship(back_populates="endpoint")


class AIProductCatalog(UUIDPrimaryKeyMixin, Base):
    __tablename__ = "ai_product_catalog"

    fingerprint: Mapped[str] = mapped_column(unique=True)
    fingerprint_type: Mapped[str]  # 'binary_hash' | 'domain'
    product_name_guess: Mapped[str | None] = mapped_column(default=None)
    category: Mapped[str | None] = mapped_column(default=None)
    is_ai_product: Mapped[bool] = mapped_column(Boolean)
    confidence: Mapped[str | None] = mapped_column(default=None)  # 'high' | 'medium' | 'low'
    classified_at: Mapped[datetime] = mapped_column(server_default=text("now()"))
    admin_reviewed: Mapped[bool] = mapped_column(Boolean, default=False)
    admin_override: Mapped[bool | None] = mapped_column(default=None)


class EndpointInventory(Base):
    __tablename__ = "endpoint_inventory"

    endpoint_id: Mapped[uuid.UUID] = mapped_column(ForeignKey("endpoints.id", ondelete="CASCADE"), primary_key=True)
    catalog_id: Mapped[uuid.UUID] = mapped_column(ForeignKey("ai_product_catalog.id"), primary_key=True)
    first_seen: Mapped[datetime] = mapped_column(server_default=text("now()"))
    last_seen: Mapped[datetime] = mapped_column(server_default=text("now()"))
    detection_source: Mapped[str]  # 'local_agent' | 'browser_extension'

    catalog: Mapped["AIProductCatalog"] = relationship()


class BrowserCoverage(Base):
    __tablename__ = "browser_coverage"

    endpoint_id: Mapped[uuid.UUID] = mapped_column(ForeignKey("endpoints.id", ondelete="CASCADE"), primary_key=True)
    browser_name: Mapped[str] = mapped_column(primary_key=True)
    # 'active' | 'no_token' | 'token_rejected' | 'not_seen' (from extension
    # pings); the legacy 'full' | 'partial_fallback' | 'unclassified' remain valid.
    coverage_state: Mapped[str]
    private_mode_gap: Mapped[bool] = mapped_column(Boolean, default=False)
    extension_version: Mapped[str | None] = mapped_column(default=None)
    last_seen: Mapped[datetime | None] = mapped_column(default=None)
    updated_at: Mapped[datetime] = mapped_column(server_default=text("now()"))


class PiiEvent(Base):
    __tablename__ = "pii_events"

    id: Mapped[uuid.UUID] = mapped_column(
        UUID(as_uuid=True), primary_key=True, server_default=text("gen_random_uuid()")
    )
    timestamp: Mapped[datetime] = mapped_column(primary_key=True, server_default=text("now()"))
    endpoint_id: Mapped[uuid.UUID | None] = mapped_column(ForeignKey("endpoints.id"), default=None)
    department_id: Mapped[uuid.UUID | None] = mapped_column(ForeignKey("departments.id"), default=None)
    catalog_id: Mapped[uuid.UUID | None] = mapped_column(ForeignKey("ai_product_catalog.id"), default=None)
    source: Mapped[str]  # 'local_agent' | 'browser_extension'
    category: Mapped[str]  # 'personnel_name' | 'project_name' | 'department' | 'structured_id' | 'semantic'
    flagged_snippet: Mapped[str]
    severity: Mapped[str]  # 'medium' | 'high' | 'critical'
    detection_stage: Mapped[str]  # 'stage1' | 'stage2'
    confidence: Mapped[str | None] = mapped_column(default=None)
    ai_tool: Mapped[str | None] = mapped_column(default=None)
    reviewed: Mapped[bool] = mapped_column(Boolean, default=False)
    false_positive: Mapped[bool | None] = mapped_column(default=None)
    explanation_context: Mapped[str | None] = mapped_column(Text, default=None)
    explanation_intent: Mapped[str | None] = mapped_column(Text, default=None)
    explanation_sentiment: Mapped[str | None] = mapped_column(default=None)
    explanation_generated_at: Mapped[datetime | None] = mapped_column(default=None)

    endpoint: Mapped["Endpoint | None"] = relationship()


class GazetteerPersonnel(UUIDPrimaryKeyMixin, Base):
    __tablename__ = "gazetteer_personnel"

    full_name: Mapped[str]
    department_id: Mapped[uuid.UUID | None] = mapped_column(ForeignKey("departments.id"), default=None)
    source: Mapped[str]  # 'ad_sync' | 'hris_sync' | 'manual'
    synced_at: Mapped[datetime] = mapped_column(server_default=text("now()"))
    active: Mapped[bool] = mapped_column(Boolean, default=True)


class GazetteerProject(UUIDPrimaryKeyMixin, Base):
    __tablename__ = "gazetteer_projects"

    project_name: Mapped[str]
    codenames: Mapped[list[str] | None] = mapped_column(ARRAY(Text), default=None)
    department_id: Mapped[uuid.UUID | None] = mapped_column(ForeignKey("departments.id"), default=None)
    source: Mapped[str]
    synced_at: Mapped[datetime] = mapped_column(server_default=text("now()"))


class StructuredIdPattern(UUIDPrimaryKeyMixin, Base):
    __tablename__ = "structured_id_patterns"

    label: Mapped[str]
    pattern: Mapped[str]
    department_id: Mapped[uuid.UUID | None] = mapped_column(ForeignKey("departments.id"), default=None)
    created_at: Mapped[datetime] = mapped_column(server_default=text("now()"))


class MonitoringConfig(UUIDPrimaryKeyMixin, Base):
    __tablename__ = "monitoring_config"
    __table_args__ = (UniqueConstraint("scope_type", "scope_id"),)

    scope_type: Mapped[str]  # 'department' | 'user'
    scope_id: Mapped[str]
    web_extension_enabled: Mapped[bool] = mapped_column(Boolean, default=True)
    desktop_discovery_enabled: Mapped[bool] = mapped_column(Boolean, default=True)
    desktop_pii_monitoring_enabled: Mapped[bool] = mapped_column(Boolean, default=True)
    set_by: Mapped[uuid.UUID | None] = mapped_column(ForeignKey("admin_users.id"), default=None)
    updated_at: Mapped[datetime] = mapped_column(server_default=text("now()"))


class ConfigAuditLog(UUIDPrimaryKeyMixin, Base):
    __tablename__ = "config_audit_log"

    changed_by: Mapped[uuid.UUID | None] = mapped_column(ForeignKey("admin_users.id"), default=None)
    scope_type: Mapped[str]
    scope_id: Mapped[str]
    field_changed: Mapped[str]
    old_value: Mapped[str | None] = mapped_column(default=None)
    new_value: Mapped[str | None] = mapped_column(default=None)
    changed_at: Mapped[datetime] = mapped_column(server_default=text("now()"))


class InsightBulletin(UUIDPrimaryKeyMixin, Base):
    __tablename__ = "insight_bulletins"

    department_id: Mapped[uuid.UUID | None] = mapped_column(ForeignKey("departments.id"), default=None)
    generated_at: Mapped[datetime] = mapped_column(server_default=text("now()"))
    summary_text: Mapped[str]
    period_start: Mapped[datetime | None] = mapped_column(default=None)
    period_end: Mapped[datetime | None] = mapped_column(default=None)
