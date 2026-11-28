import base64
import json
from collections.abc import AsyncIterator

import httpx
import pytest
import respx

from conftest import load_fixture
from telegram_gateway.agent_client import AgentClient, AgentReply, Progress
from telegram_gateway.config import get_settings
from telegram_gateway.handler import (
    WebhookHandler,
    chat_id_of,
    format_progress,
    format_reply,
    normalize_command,
    user_id_of,
)
from telegram_gateway.telegram.client import TelegramClient
from telegram_gateway.telegram.schemas import TelegramUpdate

AGENT = "https://agent.test/v1"
TG_BOT = "https://telegram.test/bot123456:tg-bot-token"
TG_FILE = "https://telegram.test/file/bot123456:tg-bot-token"

REPLY = {
    "text": "Nice! What did you do?",
    "corrections": [
        {"original": "I go", "corrected": "I went", "explanation_pt": "Passado de go é went."}
    ],
    "transcript": None,
    "audio_ogg_b64": None,
}


@pytest.fixture
async def handler() -> AsyncIterator[WebhookHandler]:
    settings = get_settings()
    async with httpx.AsyncClient() as http:
        yield WebhookHandler(TelegramClient(http, settings), AgentClient(http, settings))


def _sent_text(route: respx.Route) -> str:
    return str(json.loads(route.calls.last.request.content)["text"])


def test_user_and_chat_id_roundtrip() -> None:
    assert user_id_of(123456789) == "tg:123456789"
    assert chat_id_of("tg:123456789") == 123456789
    assert chat_id_of("5511999999999") is None
    assert chat_id_of("tg:abc") is None


def test_normalize_command_strips_bot_mention() -> None:
    assert normalize_command("/revisar@sotaque_bot") == "/revisar"
    assert normalize_command("/criadores@sotaque_bot valorant") == "/criadores valorant"
    assert normalize_command("hello@world") == "hello@world"


@respx.mock
async def test_text_flow_formats_correction_in_html(handler: WebhookHandler) -> None:
    agent = respx.post(f"{AGENT}/conversations/tg:123456789/messages").respond(json=REPLY)
    send = respx.post(f"{TG_BOT}/sendMessage").respond(json={"ok": True})

    await handler.handle(TelegramUpdate.model_validate(load_fixture("incoming_text.json")))

    assert json.loads(agent.calls.last.request.content) == {"text": "I go to school yesterday"}
    assert agent.calls.last.request.headers["X-Internal-Key"] == "internal-test"
    assert _sent_text(send) == (
        '✏️ <b>Correções</b>\n• "I go" → "<b>I went</b>"\n  <i>Passado de go é went.</i>'
        "\n\nNice! What did you do?"
    )


@respx.mock
async def test_voice_flow_downloads_transcribes_and_sends_voice(handler: WebhookHandler) -> None:
    respx.get(f"{TG_BOT}/getFile").respond(
        json={"ok": True, "result": {"file_path": "voice/a.oga"}}
    )
    respx.get(f"{TG_FILE}/voice/a.oga").respond(content=b"OGGDATA")
    agent = respx.post(f"{AGENT}/conversations/tg:123456789/audio").respond(
        json=REPLY
        | {"transcript": "I go to school", "audio_ogg_b64": base64.b64encode(b"AUD").decode()}
    )
    send = respx.post(f"{TG_BOT}/sendMessage").respond(json={"ok": True})
    voice = respx.post(f"{TG_BOT}/sendVoice").respond(json={"ok": True})

    await handler.handle(TelegramUpdate.model_validate(load_fixture("incoming_voice.json")))

    assert b"OGGDATA" in agent.calls.last.request.content
    assert _sent_text(send).startswith("🎧 <i>Entendi:</i> I go to school")
    assert b"AUD" in voice.calls.last.request.content


@respx.mock
async def test_voice_command_updates_preference_without_calling_graph(
    handler: WebhookHandler,
) -> None:
    payload = load_fixture("incoming_text.json")
    payload["message"]["text"] = "/voz@sotaque_bot on"
    patch = respx.patch(f"{AGENT}/learners/tg:123456789/preferences").respond(json={})
    send = respx.post(f"{TG_BOT}/sendMessage").respond(json={"ok": True})

    await handler.handle(TelegramUpdate.model_validate(payload))

    assert json.loads(patch.calls.last.request.content) == {"voice_replies": True}
    assert "ligadas" in _sent_text(send)


@respx.mock
async def test_progress_command_is_formatted_by_gateway(handler: WebhookHandler) -> None:
    payload = load_fixture("incoming_text.json")
    payload["message"]["text"] = "/progresso"
    respx.get(f"{AGENT}/learners/tg:123456789/progress").respond(
        json={
            "language_label": "🇫🇷 Francês",
            "level": "A1",
            "streak_days": 2,
            "mistakes_by_category": {"grammar": 3},
            "next_goal": "dominar o passado",
        }
    )
    send = respx.post(f"{TG_BOT}/sendMessage").respond(json={"ok": True})

    await handler.handle(TelegramUpdate.model_validate(payload))

    text = _sent_text(send)
    assert "Streak: 2" in text and "grammar: 3" in text and "dominar o passado" in text
    assert "Idioma: 🇫🇷 Francês" in text


@respx.mock
async def test_alphabet_images_are_sent_with_captions_before_the_text(
    handler: WebhookHandler,
) -> None:
    payload = load_fixture("incoming_text.json")
    payload["message"]["text"] = "/alfabeto"
    png = base64.b64encode(b"\x89PNGDATA").decode()
    respx.post(f"{AGENT}/conversations/tg:123456789/messages").respond(
        json={
            "text": "📖 Símbolos 1–2 de 28",
            "images": [
                {"png_b64": png, "caption": "ا alif"},
                {"png_b64": png, "caption": "ب bā"},
            ],
        }
    )
    order: list[str] = []
    photo_route = respx.post(f"{TG_BOT}/sendPhoto").mock(
        side_effect=lambda _req: (order.append("photo"), httpx.Response(200, json={"ok": True}))[1]
    )
    respx.post(f"{TG_BOT}/sendMessage").mock(
        side_effect=lambda _req: (order.append("text"), httpx.Response(200, json={"ok": True}))[1]
    )

    await handler.handle(TelegramUpdate.model_validate(payload))

    assert order == ["photo", "photo", "text"]
    first, second = photo_route.calls[0].request.content, photo_route.calls[1].request.content
    assert b"\x89PNGDATA" in first and "ا alif".encode() in first and "ب bā".encode() in second


@respx.mock
async def test_anki_deck_is_sent_as_document(handler: WebhookHandler) -> None:
    payload = load_fixture("incoming_text.json")
    payload["message"]["text"] = "/anki"
    data = base64.b64encode(b"PKDECK").decode()
    respx.post(f"{AGENT}/conversations/tg:123456789/messages").respond(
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
    respx.post(f"{TG_BOT}/sendMessage").respond(json={"ok": True})
    send_doc = respx.post(f"{TG_BOT}/sendDocument").respond(json={"ok": True})

    await handler.handle(TelegramUpdate.model_validate(payload))

    body = send_doc.calls.last.request.content
    assert b"PKDECK" in body and b"sotaque-fr.apkg" in body and b"12 cart" in body


@respx.mock
async def test_agent_failure_sends_friendly_error(handler: WebhookHandler) -> None:
    respx.post(f"{AGENT}/conversations/tg:123456789/messages").respond(status_code=500)
    send = respx.post(f"{TG_BOT}/sendMessage").respond(json={"ok": True})

    await handler.handle(TelegramUpdate.model_validate(load_fixture("incoming_text.json")))

    assert "problema" in _sent_text(send)


def test_format_reply_escapes_html_and_progress_alphabet() -> None:
    assert format_reply(AgentReply(text="A < B & C")) == "A &lt; B &amp; C"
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
