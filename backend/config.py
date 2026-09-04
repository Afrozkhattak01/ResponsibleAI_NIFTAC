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


settings = Settings()
