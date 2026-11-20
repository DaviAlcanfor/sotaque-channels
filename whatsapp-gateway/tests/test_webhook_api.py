from collections.abc import AsyncIterator

import httpx
import pytest

from conftest import load_fixture
from whatsapp_gateway.agent_client import AgentReply
from whatsapp_gateway.dedup import Deduplicator
from whatsapp_gateway.greenapi.schemas import GreenWebhook
from whatsapp_gateway.main import app

AUTH = {"Authorization": "Bearer hook-token"}


class RecordingHandler:
    def __init__(self) -> None:
        self.handled: list[str | None] = []
        self.delivered: list[str] = []

    async def handle(self, webhook: GreenWebhook) -> None:
        self.handled.append(webhook.id_message)

    async def deliver(self, chat_id: str, reply: AgentReply) -> None:
        self.delivered.append(chat_id)


@pytest.fixture
async def api() -> AsyncIterator[tuple[httpx.AsyncClient, RecordingHandler]]:
    handler = RecordingHandler()
    app.state.handler = handler
    app.state.dedup = Deduplicator()
    async with httpx.AsyncClient(transport=httpx.ASGITransport(app=app), base_url="http://t") as c:
        yield c, handler


async def test_rejects_bad_token(api: tuple[httpx.AsyncClient, RecordingHandler]) -> None:
    client, handler = api
    r = await client.post("/webhooks/green-api", json=load_fixture("incoming_text.json"))
    assert r.status_code == 401
    assert handler.handled == []


async def test_accepts_allowlisted_and_dedups(
    api: tuple[httpx.AsyncClient, RecordingHandler],
) -> None:
    client, handler = api
    payload = load_fixture("incoming_text.json")

    first = await client.post("/webhooks/green-api", json=payload, headers=AUTH)
    second = await client.post("/webhooks/green-api", json=payload, headers=AUTH)

    assert first.json() == {"status": "accepted"}
    assert second.json() == {"status": "duplicate"}
    assert handler.handled == ["MSG-TEXT-1"]


async def test_ignores_chat_outside_allowlist(
    api: tuple[httpx.AsyncClient, RecordingHandler],
) -> None:
    client, handler = api
    payload = load_fixture("incoming_text.json")
    payload["senderData"]["chatId"] = "5500000000000@c.us"

    r = await client.post("/webhooks/green-api", json=payload, headers=AUTH)

    assert r.json() == {"status": "ignored"}
    assert handler.handled == []


async def test_outbound_requires_key_and_allowlist(
    api: tuple[httpx.AsyncClient, RecordingHandler],
) -> None:
    client, handler = api
    body = {"user_id": "5511999999999", "reply": {"text": "Mission!"}}
    key = {"X-Internal-Key": "internal-test"}

    assert (await client.post("/outbound", json=body)).status_code == 401
    other = body | {"user_id": "5500000000000"}
    assert (await client.post("/outbound", json=other, headers=key)).status_code == 403
    assert (await client.post("/outbound", json=body, headers=key)).status_code == 200
    assert handler.delivered == ["5511999999999@c.us"]
