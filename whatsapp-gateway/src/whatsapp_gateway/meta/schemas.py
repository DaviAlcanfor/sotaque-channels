import hashlib
import hmac
from typing import Final, Literal

from pydantic import BaseModel, ConfigDict, Field

BRAZIL_PREFIX: Final = "55"
BRAZIL_OLD_LENGTH: Final = 12  # 55 + DDD + 8 dígitos (sem o nono dígito)
BRAZIL_DDD_END: Final = 4


class _MetaModel(BaseModel):
    model_config = ConfigDict(populate_by_name=True, extra="ignore")


class TextBody(_MetaModel):
    body: str


class AudioBody(_MetaModel):
    id: str  # media id: a URL de download sai de GET /{id}


class InboundMessage(_MetaModel):
    sender: str = Field(alias="from")  # wa_id: só dígitos, sem "+"
    id: str  # wamid.…
    type: str
    text: TextBody | None = None
    audio: AudioBody | None = None


class _Value(_MetaModel):
    messages: list[InboundMessage] = Field(default_factory=list)  # `statuses` são ignorados


class _Change(_MetaModel):
    value: _Value


class _Entry(_MetaModel):
    changes: list[_Change] = Field(default_factory=list)


class WebhookPayload(_MetaModel):
    entry: list[_Entry] = Field(default_factory=list)

    def messages(self) -> list[InboundMessage]:
        return [m for e in self.entry for c in e.changes for m in c.value.messages]


IncomingKind = Literal["text", "audio", "unsupported"]


def classify(message: InboundMessage) -> IncomingKind:
    if message.type == "audio" and message.audio:
        return "audio"

    return "text" if message.type == "text" and message.text else "unsupported"


def valid_signature(app_secret: str, body: bytes, header: str | None) -> bool:
    """`X-Hub-Signature-256`: HMAC-SHA256 do corpo cru com o app secret."""
    expected = "sha256=" + hmac.new(app_secret.encode(), body, hashlib.sha256).hexdigest()

    return header is not None and hmac.compare_digest(header, expected)


def canonical_number(wa_id: str) -> str:
    """Contas antigas do Brasil chegam sem o nono dígito; padroniza para casar com a allowlist
    e manter um único user_id por pessoa."""
    if wa_id.startswith(BRAZIL_PREFIX) and len(wa_id) == BRAZIL_OLD_LENGTH:
        return f"{wa_id[:BRAZIL_DDD_END]}9{wa_id[BRAZIL_DDD_END:]}"

    return wa_id
