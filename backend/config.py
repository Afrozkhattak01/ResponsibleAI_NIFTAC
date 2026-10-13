from pydantic_settings import BaseSettings, SettingsConfigDict


class Settings(BaseSettings):
    model_config = SettingsConfigDict(env_file=".env", extra="ignore")

    database_url: str = "postgresql+asyncpg://postgres:testpass@localhost:55432/ai_monitor_test"
    jwt_secret: str = "dev-secret-change-me"
    jwt_algorithm: str = "HS256"
    jwt_expire_minutes: int = 480
    enrollment_key: str = "dev-enrollment-key-change-me"
    insight_llm_url: str = "http://host.docker.internal:11434"
    insight_llm_model: str = "llama3.1:8b"
    # Backend Schema §5: raw flagged snippets are not retained indefinitely.
    pii_retention_days: int = 90
    pii_retention_sweep_interval_seconds: int = 24 * 60 * 60
    # PRD §6.6 / App Flow §3.2: periodic per-department Insight bulletins.
    bulletin_period_hours: int = 24
    bulletin_sweep_interval_seconds: int = 24 * 60 * 60
    # Ed25519 key signing gazetteer/pull responses (signing.py) — mounted on
    # a dedicated volume in production so it survives container recreation.
    signing_key_path: str = "./keys/signing_key.pem"
    # Outbound alerts for new findings (alerts.py). An empty value turns that
    # channel off. ALERT_WEBHOOK_URL receives every finding, including those
    # from endpoints with no department; departments can add their own.
    alert_webhook_url: str = ""
    alert_syslog_host: str = ""
    alert_syslog_port: int = 514
    # Flagged text is sensitive; alerts carry it only when this is set.
    alert_include_snippet: bool = False
    # The dashboard's public URL, for links in alerts.
    dashboard_url: str = ""
    # Local testing only: allow the built-in placeholder secrets.
    allow_insecure_defaults: bool = False


# Values that ship in this repo (config defaults, .env.example). A server
# started with any of them would accept forged admin JWTs or let anyone
# enroll agents, so main.py refuses to start with them.
PLACEHOLDER_SECRETS = {
    "dev-secret-change-me",
    "dev-enrollment-key-change-me",
    "change-me",
    "change-me-to-a-long-random-string",
}
MIN_SECRET_LENGTH = 32


def insecure_settings(s: "Settings") -> list[str]:
    """Problems with the secrets in s, as messages naming the env variable."""
    problems = []
    for name in ("jwt_secret", "enrollment_key"):
        value = getattr(s, name)
        if value in PLACEHOLDER_SECRETS or len(value) < MIN_SECRET_LENGTH:
            problems.append(f"{name.upper()} must be a random value of at least {MIN_SECRET_LENGTH} characters")
    return problems


settings = Settings()
