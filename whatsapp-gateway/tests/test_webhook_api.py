from collections.abc import AsyncIterator

import httpx
import pytest

from conftest import signed, text_message, webhook_payload
from whatsapp_gateway.agent_client import AgentReply
from whatsapp_gateway.dedup import Deduplicator
from whatsapp_gateway.main import app
from whatsapp_gateway.meta.schemas import InboundMessage

URL = "/webhooks/whatsapp"


class RecordingHandler:
    def __init__(self) -> None:
        self.handled: list[str] = []
        self.proactive: list[str] = []

    async def handle(self, message: InboundMessage) -> None:
        self.handled.append(message.id)

    async def deliver_proactive(self, to: str, reply: AgentReply) -> None:
        self.proactive.append(to)


@pytest.fixture
async def api() -> AsyncIterator[tuple[httpx.AsyncClient, RecordingHandler]]:
    handler = RecordingHandler()
    app.state.handler = handler
    app.state.dedup = Deduplicator()
    async with httpx.AsyncClient(transport=httpx.ASGITransport(app=app), base_url="http://t") as c:
        yield c, handler


async def test_verification_handshake_echoes_the_challenge(
    api: tuple[httpx.AsyncClient, RecordingHandler],
) -> None:
    client, _ = api
    good = {"hub.mode": "subscribe", "hub.verify_token": "verify-me", "hub.challenge": "1158201444"}
    assert (await client.get(URL, params=good)).text == "1158201444"
    bad = good | {"hub.verify_token": "wrong"}
    assert (await client.get(URL, params=bad)).status_code == 403


async def test_rejects_missing_or_bad_signature(
    api: tuple[httpx.AsyncClient, RecordingHandler],
) -> None:
    client, handler = api
    body, headers = signed(webhook_payload(text_message()))
    assert (await client.post(URL, content=body)).status_code == 401
    forged = headers | {"X-Hub-Signature-256": "sha256=" + "0" * 64}
    assert (await client.post(URL, content=body, headers=forged)).status_code == 401
    assert handler.handled == []


async def test_accepts_allowlisted_and_dedups(
    api: tuple[httpx.AsyncClient, RecordingHandler],
) -> None:
    client, handler = api
    body, headers = signed(webhook_payload(text_message()))

    first = await client.post(URL, content=body, headers=headers)
    second = await client.post(URL, content=body, headers=headers)

    assert first.json() == {"status": "accepted"}
    assert second.json() == {"status": "ignored"}
    assert handler.handled == ["wamid.TEXT1"]


async def test_ignores_number_outside_allowlist(
    api: tuple[httpx.AsyncClient, RecordingHandler],
) -> None:
    client, handler = api
    stranger = text_message() | {"from": "5500000000000"}
    body, headers = signed(webhook_payload(stranger))

    assert (await client.post(URL, content=body, headers=headers)).json() == {"status": "ignored"}
    assert handler.handled == []


async def test_old_brazilian_number_matches_the_allowlist(
    api: tuple[httpx.AsyncClient, RecordingHandler],
) -> None:
    client, handler = api
    body, headers = signed(webhook_payload(text_message() | {"from": "551199999999"}))
    await client.post(URL, content=body, headers=headers)
    assert handler.handled == ["wamid.TEXT1"]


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
    assert handler.proactive == ["5511999999999"]
