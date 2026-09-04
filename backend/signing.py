"""Ed25519 response signing for gazetteer/pull (Security Gate Checklist:
"signed/verified gazetteer/catalog updates"). This is defense in depth
against a compromised or misconfigured TLS path — most notably the pilot
-insecure-skip-verify agent flag documented in agent/transport/transport.go
— not a replacement for TLS: an agent that never had a trustworthy first
connection couldn't pin a trustworthy key either. Scoped to gazetteer/pull
specifically because that's the response Stage 1 detection directly trusts
and acts on; catalog/classify responses are just acks of the agent's own
submission and don't carry the same risk if tampered with.

The signature covers the exact response bytes as sent — never a
re-serialized/reconstructed form — so verification never has to worry about
JSON canonicalization differences between Python and Go (whitespace, key
order, unicode escaping). See routers/agent.py's pull_gazetteer for how the
raw bytes are produced and signed together.

The private key is generated once (on first use) and persisted to
signing_key_path (a dedicated volume in docker-compose.yml, not the
database — key material doesn't belong in the general app DB's backup/
restore path). It never leaves this module.
"""

import base64
from pathlib import Path

from cryptography.hazmat.primitives.asymmetric.ed25519 import Ed25519PrivateKey
from cryptography.hazmat.primitives.serialization import (
    Encoding,
    NoEncryption,
    PrivateFormat,
    PublicFormat,
    load_pem_private_key,
)

from config import settings


def _load_or_create_key() -> Ed25519PrivateKey:
    path = Path(settings.signing_key_path)
    if path.exists():
        return load_pem_private_key(path.read_bytes(), password=None)

    key = Ed25519PrivateKey.generate()
    path.parent.mkdir(parents=True, exist_ok=True)
    path.write_bytes(key.private_bytes(Encoding.PEM, PrivateFormat.PKCS8, NoEncryption()))
    return key


# Single uvicorn process per container (Dockerfile has no --workers flag),
# so this module-level lazy singleton can't race with itself.
_private_key = _load_or_create_key()

public_key_b64 = base64.b64encode(_private_key.public_key().public_bytes(Encoding.Raw, PublicFormat.Raw)).decode()


def sign(body: bytes) -> str:
    return base64.b64encode(_private_key.sign(body)).decode()
