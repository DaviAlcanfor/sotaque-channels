import hashlib
import hmac
import json
import os

os.environ.setdefault("META_ACCESS_TOKEN", "meta-token")
os.environ.setdefault("META_PHONE_NUMBER_ID", "1055")
os.environ.setdefault("META_APP_SECRET", "app-secret")
os.environ.setdefault("META_VERIFY_TOKEN", "verify-me")
os.environ.setdefault("META_GRAPH_VERSION", "v23.0")
os.environ.setdefault("ALLOWED_NUMBERS", "5511999999999")
os.environ.setdefault("AGENT_API_URL", "https://agent.test")
os.environ.setdefault("INTERNAL_API_KEY", "internal-test")

APP_SECRET = "app-secret"


def webhook_payload(message: dict[str, object]) -> dict[str, object]:
    """Envelope do webhook da Cloud API com uma mensagem recebida."""
    return {
        "object": "whatsapp_business_account",
        "entry": [
            {
                "id": "WABA",
                "changes": [
                    {
                        "field": "messages",
                        "value": {
                            "messaging_product": "whatsapp",
                            "metadata": {"phone_number_id": "1055"},
                            "contacts": [{"profile": {"name": "Davi"}, "wa_id": "5511999999999"}],
                            "messages": [message],
                        },
                    }
                ],
            }
        ],
    }


def text_message(
    body: str = "I go to school yesterday", wamid: str = "wamid.TEXT1"
) -> dict[str, object]:
    return {"from": "5511999999999", "id": wamid, "type": "text", "text": {"body": body}}


def audio_message(wamid: str = "wamid.AUDIO1") -> dict[str, object]:
    audio = {"id": "MEDIA1", "mime_type": "audio/ogg; codecs=opus", "voice": True}
    return {"from": "5511999999999", "id": wamid, "type": "audio", "audio": audio}


def sign(body: bytes) -> str:
    return "sha256=" + hmac.new(APP_SECRET.encode(), body, hashlib.sha256).hexdigest()


def signed(payload: dict[str, object]) -> tuple[bytes, dict[str, str]]:
    body = json.dumps(payload).encode()
    return body, {"X-Hub-Signature-256": sign(body), "Content-Type": "application/json"}
