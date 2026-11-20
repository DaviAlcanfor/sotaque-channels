import base64
import json

import httpx
import pytest
import respx

from conftest import load_fixture
from whatsapp_gateway.agent_client import AgentClient
from whatsapp_gateway.config import get_settings
from whatsapp_gateway.greenapi.client import GreenApiClient
from whatsapp_gateway.greenapi.schemas import GreenWebhook
from whatsapp_gateway.handler import WebhookHandler, format_reply

AGENT = "https://agent.test/v1"
SEND_TEXT = "https://green.test/waInstance1101/sendMessage/green-token"
SEND_FILE = "https://media.green.test/waInstance1101/sendFileByUpload/green-token"
CHAT = "5511999999999@c.us"

REPLY = {
    "text": "Nice! What did you do?",
    "corrections": [
        {"original": "I go", "corrected": "I went", "explanation_pt": "Passado de go é went."}
    ],
    "transcript": None,
    "audio_ogg_b64": None,
}


@pytest.fixture
async def handler() -> WebhookHandler:
    settings = get_settings()
    async with httpx.AsyncClient() as http:
        yield WebhookHandler(GreenApiClient(http, settings), AgentClient(http, settings))  # type: ignore[misc]


def _sent_text(route: respx.Route) -> str:
    return str(json.loads(route.calls.last.request.content)["message"])


@respx.mock
async def test_text_flow_formats_correction(handler: WebhookHandler) -> None:
    agent = respx.post(f"{AGENT}/conversations/5511999999999/messages").respond(json=REPLY)
    send = respx.post(SEND_TEXT).respond(json={"idMessage": "x"})

    await handler.handle(GreenWebhook.model_validate(load_fixture("incoming_text.json")))

    assert json.loads(agent.calls.last.request.content) == {"text": "I go to school yesterday"}
    assert agent.calls.last.request.headers["X-Internal-Key"] == "internal-test"
    assert _sent_text(send) == (
        '✏️ *Correções*\n• "I go" → "*I went*"\n  _Passado de go é went._\n\nNice! What did you do?'
    )


@respx.mock
async def test_audio_flow_downloads_transcribes_and_sends_voice(handler: WebhookHandler) -> None:
    respx.get("https://media.example.test/audio.oga").respond(content=b"OGGDATA")
    agent = respx.post(f"{AGENT}/conversations/5511999999999/audio").respond(
        json=REPLY
        | {"transcript": "I go to school", "audio_ogg_b64": base64.b64encode(b"AUD").decode()}
    )
    send = respx.post(SEND_TEXT).respond(json={})
    voice = respx.post(SEND_FILE).respond(json={})

    await handler.handle(GreenWebhook.model_validate(load_fixture("incoming_audio.json")))

    assert b"OGGDATA" in agent.calls.last.request.content
    assert _sent_text(send).startswith("🎧 _Entendi:_ I go to school")
    assert b"AUD" in voice.calls.last.request.content


@respx.mock
async def test_voice_command_updates_preference_without_calling_graph(
    handler: WebhookHandler,
) -> None:
    payload = load_fixture("incoming_text.json")
    payload["messageData"]["textMessageData"]["textMessage"] = "/voz on"
    patch = respx.patch(f"{AGENT}/learners/5511999999999/preferences").respond(json={})
    send = respx.post(SEND_TEXT).respond(json={})

    await handler.handle(GreenWebhook.model_validate(payload))

    assert json.loads(patch.calls.last.request.content) == {"voice_replies": True}
    assert "ligadas" in _sent_text(send)


@respx.mock
async def test_progress_command_is_formatted_by_gateway(handler: WebhookHandler) -> None:
    payload = load_fixture("incoming_text.json")
    payload["messageData"]["textMessageData"]["textMessage"] = "/progresso"
    respx.get(f"{AGENT}/learners/5511999999999/progress").respond(
        json={
            "language_label": "🇫🇷 Francês",
            "level": "A1",
            "streak_days": 2,
            "mistakes_by_category": {"grammar": 3},
            "next_goal": "dominar o passado",
        }
    )
    send = respx.post(SEND_TEXT).respond(json={})

    await handler.handle(GreenWebhook.model_validate(payload))

    text = _sent_text(send)
    assert "Streak: 2" in text and "grammar: 3" in text and "dominar o passado" in text
    assert "Idioma: 🇫🇷 Francês" in text


@respx.mock
async def test_language_command_is_forwarded_to_agent(handler: WebhookHandler) -> None:
    payload = load_fixture("incoming_text.json")
    payload["messageData"]["textMessageData"]["textMessage"] = "/idioma zh"
    agent = respx.post(f"{AGENT}/conversations/5511999999999/messages").respond(
        json={"text": "Idioma ativo: 🇨🇳 Chinês (mandarim)."}
    )
    send = respx.post(SEND_TEXT).respond(json={})

    await handler.handle(GreenWebhook.model_validate(payload))

    assert json.loads(agent.calls.last.request.content) == {"text": "/idioma zh"}
    assert "Chinês" in _sent_text(send)


@respx.mock
async def test_agent_failure_sends_friendly_error(handler: WebhookHandler) -> None:
    respx.post(f"{AGENT}/conversations/5511999999999/messages").respond(status_code=500)
    send = respx.post(SEND_TEXT).respond(json={})

    await handler.handle(GreenWebhook.model_validate(load_fixture("incoming_text.json")))

    assert "problema" in _sent_text(send)


@respx.mock
async def test_alphabet_images_are_sent_with_captions_before_the_text(
    handler: WebhookHandler,
) -> None:
    payload = load_fixture("incoming_text.json")
    payload["messageData"]["textMessageData"]["textMessage"] = "/alfabeto"
    png = base64.b64encode(b"\x89PNGDATA").decode()
    respx.post(f"{AGENT}/conversations/5511999999999/messages").respond(
        json={
            "text": "📖 Símbolos 1–2 de 28",
            "images": [
                {"png_b64": png, "caption": "ا alif"},
                {"png_b64": png, "caption": "ب bā"},
            ],
        }
    )
    order: list[str] = []
    image_route = respx.post(SEND_FILE).mock(
        side_effect=lambda request: (order.append("image"), httpx.Response(200, json={}))[1]
    )
    respx.post(SEND_TEXT).mock(
        side_effect=lambda request: (order.append("text"), httpx.Response(200, json={}))[1]
    )

    await handler.handle(GreenWebhook.model_validate(payload))

    assert order == ["image", "image", "text"]
    first, second = image_route.calls[0].request.content, image_route.calls[1].request.content
    assert b"\x89PNGDATA" in first and "ا alif".encode() in first and "ب bā".encode() in second
    assert b"image/png" in first


@respx.mock
async def test_anki_deck_is_sent_as_a_file_with_name_and_caption(handler: WebhookHandler) -> None:
    payload = load_fixture("incoming_text.json")
    payload["messageData"]["textMessageData"]["textMessage"] = "/anki"
    data = base64.b64encode(b"PKDECK").decode()
    respx.post(f"{AGENT}/conversations/5511999999999/messages").respond(
        json={
            "text": "📦 Baralho exportado!",
            "files": [
                {
                    "filename": "sotaque-fr.apkg",
                    "mime": "application/octet-stream",
                    "data_b64": data,
                    "caption": "12 cartões",
                }
            ],
        }
    )
    respx.post(SEND_TEXT).respond(json={})
    send_file = respx.post(SEND_FILE).respond(json={})

    await handler.handle(GreenWebhook.model_validate(payload))

    body = send_file.calls.last.request.content
    assert b"PKDECK" in body and b"sotaque-fr.apkg" in body and b"12 cart" in body


def test_progress_shows_alphabet_only_when_present() -> None:
    from whatsapp_gateway.agent_client import Progress
    from whatsapp_gateway.handler import format_progress

    base = {
        "language_label": "🇨🇳 Chinês",
        "level": "A1",
        "streak_days": 0,
        "mistakes_by_category": {},
        "next_goal": "x",
    }
    assert "Alfabeto: 6/24" in format_progress(
        Progress.model_validate(base | {"alphabet_progress": "6/24"})
    )
    assert "Alfabeto" not in format_progress(Progress.model_validate(base))


def test_format_reply_plain_text_only() -> None:
    from whatsapp_gateway.agent_client import AgentReply

    assert format_reply(AgentReply(text="Hi")) == "Hi"
