from collections.abc import AsyncIterator

import httpx
import pytest

from conftest import load_fixture
from telegram_gateway.agent_client import AgentReply
from telegram_gateway.dedup import Deduplicator
from telegram_gateway.main import app
from telegram_gateway.telegram.schemas import TelegramUpdate

AUTH = {"X-Telegram-Bot-Api-Secret-Token": "tg-hook-secret"}


class RecordingHandler:
    def __init__(self) -> None:
        self.handled: list[int] = []
        self.delivered: list[int] = []

    async def handle(self, update: TelegramUpdate) -> None:
        self.handled.append(update.update_id)

    async def deliver(self, chat_id: int, reply: AgentReply) -> None:
        self.delivered.append(chat_id)


@pytest.fixture
async def api() -> AsyncIterator[tuple[httpx.AsyncClient, RecordingHandler]]:
    handler = RecordingHandler()
    app.state.handler = handler
    app.state.dedup = Deduplicator()
    async with httpx.AsyncClient(transport=httpx.ASGITransport(app=app), base_url="http://t") as c:
        yield c, handler


async def test_rejects_bad_secret(api: tuple[httpx.AsyncClient, RecordingHandler]) -> None:
    client, handler = api
    r = await client.post("/webhooks/telegram", json=load_fixture("incoming_text.json"))
    assert r.status_code == 401
    assert handler.handled == []


async def test_accepts_allowlisted_and_dedups(
    api: tuple[httpx.AsyncClient, RecordingHandler],
) -> None:
    client, handler = api
    payload = load_fixture("incoming_text.json")

    first = await client.post("/webhooks/telegram", json=payload, headers=AUTH)
    second = await client.post("/webhooks/telegram", json=payload, headers=AUTH)

    assert first.json() == {"status": "accepted"}
    assert second.json() == {"status": "duplicate"}
    assert handler.handled == [100001]


async def test_ignores_chat_outside_allowlist(
    api: tuple[httpx.AsyncClient, RecordingHandler],
) -> None:
    client, handler = api
    payload = load_fixture("incoming_text.json")
    payload["message"]["chat"]["id"] = 999999999

    r = await client.post("/webhooks/telegram", json=payload, headers=AUTH)

    assert r.json() == {"status": "ignored"}
    assert handler.handled == []


async def test_outbound_requires_key_and_allowlist(
    api: tuple[httpx.AsyncClient, RecordingHandler],
) -> None:
    client, handler = api
    body = {"user_id": "tg:123456789", "reply": {"text": "Mission!"}}
    key = {"X-Internal-Key": "internal-test"}

    assert (await client.post("/outbound", json=body)).status_code == 401
    for invalid_id in ("tg:999999999", "5511999999999"):
        assert (
            await client.post("/outbound", json=body | {"user_id": invalid_id}, headers=key)
        ).status_code == 403
    assert (await client.post("/outbound", json=body, headers=key)).status_code == 200
    assert handler.delivered == [123456789]
