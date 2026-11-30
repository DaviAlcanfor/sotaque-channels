import base64
import json
from collections.abc import AsyncIterator

import httpx
import pytest
import respx

from conftest import audio_message, text_message
from whatsapp_gateway.agent_client import AgentClient, AgentReply, Progress
from whatsapp_gateway.config import get_settings
from whatsapp_gateway.handler import WebhookHandler, format_progress, format_reply
from whatsapp_gateway.meta.client import MetaClient
from whatsapp_gateway.meta.schemas import InboundMessage

AGENT = "https://agent.test/v1"
GRAPH = "https://graph.facebook.com/v23.0"
MESSAGES = f"{GRAPH}/1055/messages"
MEDIA = f"{GRAPH}/1055/media"
TO = "5511999999999"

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
        yield WebhookHandler(MetaClient(http, settings), AgentClient(http, settings))


def _message(raw: dict[str, object]) -> InboundMessage:
    return InboundMessage.model_validate(raw)


def _sent(route: respx.Route) -> dict[str, object]:
    body: dict[str, object] = json.loads(route.calls.last.request.content)
    return body


def _sent_text(route: respx.Route) -> str:
    text = _sent(route)["text"]
    assert isinstance(text, dict)
    return str(text["body"])


@respx.mock
async def test_text_flow_formats_correction(handler: WebhookHandler) -> None:
    agent = respx.post(f"{AGENT}/conversations/{TO}/messages").respond(json=REPLY)
    send = respx.post(MESSAGES).respond(json={"messages": [{"id": "x"}]})

    await handler.handle(_message(text_message()))

    assert json.loads(agent.calls.last.request.content) == {"text": "I go to school yesterday"}
    assert agent.calls.last.request.headers["X-Internal-Key"] == "internal-test"
    assert send.calls.last.request.headers["Authorization"] == "Bearer meta-token"
    assert _sent(send)["to"] == TO
    assert _sent_text(send) == (
        '✏️ *Correções*\n• "I go" → "*I went*"\n  _Passado de go é went._\n\nNice! What did you do?'
    )


@respx.mock
async def test_audio_flow_downloads_transcribes_and_sends_voice(handler: WebhookHandler) -> None:
    respx.get(f"{GRAPH}/MEDIA1").respond(json={"url": "https://media.example.test/audio.oga"})
    download = respx.get("https://media.example.test/audio.oga").respond(content=b"OGGDATA")
    agent = respx.post(f"{AGENT}/conversations/{TO}/audio").respond(
        json=REPLY
        | {"transcript": "I go to school", "audio_ogg_b64": base64.b64encode(b"AUD").decode()}
    )
    upload = respx.post(MEDIA).respond(json={"id": "UP1"})
    send = respx.post(MESSAGES).respond(json={})

    await handler.handle(_message(audio_message()))

    assert download.calls.last.request.headers["Authorization"] == "Bearer meta-token"
    assert b"OGGDATA" in agent.calls.last.request.content
    assert b"AUD" in upload.calls.last.request.content
    sent = [json.loads(c.request.content) for c in send.calls]
    assert sent[0]["text"]["body"].startswith("🎧 _Entendi:_ I go to school")
    assert sent[1]["type"] == "audio" and sent[1]["audio"] == {"id": "UP1"}


@respx.mock
async def test_voice_command_updates_preference_without_calling_tutor(
    handler: WebhookHandler,
) -> None:
    patch = respx.patch(f"{AGENT}/learners/{TO}/preferences").respond(json={})
    send = respx.post(MESSAGES).respond(json={})

    await handler.handle(_message(text_message("/voz on")))

    assert json.loads(patch.calls.last.request.content) == {"voice_replies": True}
    assert "ligadas" in _sent_text(send)


@respx.mock
async def test_progress_command_is_formatted_by_gateway(handler: WebhookHandler) -> None:
    respx.get(f"{AGENT}/learners/{TO}/progress").respond(
        json={
            "language_label": "🇫🇷 Francês",
            "level": "A1",
            "streak_days": 2,
            "mistakes_by_category": {"grammar": 3},
            "next_goal": "dominar o passado",
        }
    )
    send = respx.post(MESSAGES).respond(json={})

    await handler.handle(_message(text_message("/progresso")))

    text = _sent_text(send)
    assert "Streak: 2" in text and "grammar: 3" in text and "dominar o passado" in text
    assert "Idioma: 🇫🇷 Francês" in text


@respx.mock
async def test_language_command_is_forwarded_to_agent(handler: WebhookHandler) -> None:
    agent = respx.post(f"{AGENT}/conversations/{TO}/messages").respond(
        json={"text": "Idioma ativo: 🇨🇳 Chinês (mandarim)."}
    )
    send = respx.post(MESSAGES).respond(json={})

    await handler.handle(_message(text_message("/idioma zh")))

    assert json.loads(agent.calls.last.request.content) == {"text": "/idioma zh"}
    assert "Chinês" in _sent_text(send)


@respx.mock
async def test_agent_failure_sends_friendly_error(handler: WebhookHandler) -> None:
    respx.post(f"{AGENT}/conversations/{TO}/messages").respond(status_code=500)
    send = respx.post(MESSAGES).respond(json={})

    await handler.handle(_message(text_message()))

    assert "problema" in _sent_text(send)


@respx.mock
async def test_alphabet_images_are_uploaded_and_sent_with_captions_before_the_text(
    handler: WebhookHandler,
) -> None:
    png = base64.b64encode(b"\x89PNGDATA").decode()
    respx.post(f"{AGENT}/conversations/{TO}/messages").respond(
        json={
            "text": "📖 Símbolos 1–2 de 28",
            "images": [
                {"png_b64": png, "caption": "ا alif"},
                {"png_b64": png, "caption": "ب bā"},
            ],
        }
    )
    upload = respx.post(MEDIA).respond(json={"id": "IMG"})
    send = respx.post(MESSAGES).respond(json={})

    await handler.handle(_message(text_message("/alfabeto")))

    assert b"\x89PNGDATA" in upload.calls.last.request.content
    assert b"image/png" in upload.calls.last.request.content
    sent = [json.loads(c.request.content) for c in send.calls]
    assert [s["type"] for s in sent] == ["image", "image", "text"]
    assert sent[0]["image"] == {"id": "IMG", "caption": "ا alif"}
    assert sent[1]["image"]["caption"] == "ب bā"


@respx.mock
async def test_anki_deck_is_sent_as_a_document_with_name_and_caption(
    handler: WebhookHandler,
) -> None:
    data = base64.b64encode(b"PKDECK").decode()
    respx.post(f"{AGENT}/conversations/{TO}/messages").respond(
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
    upload = respx.post(MEDIA).respond(json={"id": "DOC"})
    send = respx.post(MESSAGES).respond(json={})

    await handler.handle(_message(text_message("/anki")))

    assert b"PKDECK" in upload.calls.last.request.content
    assert _sent(send)["document"] == {
        "id": "DOC",
        "filename": "sotaque-fr.apkg",
        "caption": "12 cartões",
    }


@respx.mock
async def test_proactive_falls_back_to_the_template_when_the_24h_window_is_closed(
    handler: WebhookHandler,
) -> None:
    closed = httpx.Response(400, json={"error": {"code": 131047, "message": "Re-engagement"}})
    send = respx.post(MESSAGES).mock(side_effect=[closed, httpx.Response(200, json={})])

    await handler.deliver_proactive(TO, AgentReply(text="Missão!"))

    assert _sent(send)["type"] == "template"
    assert _sent(send)["template"] == {"name": "estudo_lembrete", "language": {"code": "pt_BR"}}


@respx.mock
async def test_proactive_does_not_hide_other_meta_errors(handler: WebhookHandler) -> None:
    respx.post(MESSAGES).respond(status_code=400, json={"error": {"code": 100}})

    with pytest.raises(httpx.HTTPStatusError):
        await handler.deliver_proactive(TO, AgentReply(text="Missão!"))


def test_progress_shows_alphabet_only_when_present() -> None:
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
    assert format_reply(AgentReply(text="Hi")) == "Hi"
