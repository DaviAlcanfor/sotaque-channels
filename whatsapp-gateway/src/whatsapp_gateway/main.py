import logging
import secrets
from collections.abc import AsyncIterator
from contextlib import asynccontextmanager
from typing import Annotated

import httpx
from fastapi import BackgroundTasks, FastAPI, Header, HTTPException, Query, Request, status
from fastapi.responses import PlainTextResponse
from pydantic import BaseModel

from whatsapp_gateway import observability
from whatsapp_gateway.agent_client import AgentClient, AgentReply
from whatsapp_gateway.config import get_settings
from whatsapp_gateway.dedup import Deduplicator
from whatsapp_gateway.handler import WebhookHandler
from whatsapp_gateway.meta.client import MetaClient
from whatsapp_gateway.meta.schemas import WebhookPayload, canonical_number, valid_signature

logger = logging.getLogger("whatsapp_gateway")


class StatusOut(BaseModel):
    status: str


class OutboundMessage(BaseModel):
    """Mensagem proativa (missão diária) vinda do agent-api."""

    user_id: str
    reply: AgentReply


@asynccontextmanager
async def lifespan(app: FastAPI) -> AsyncIterator[None]:
    settings = get_settings()
    async with httpx.AsyncClient() as http:
        app.state.dedup = Deduplicator()
        app.state.handler = WebhookHandler(MetaClient(http, settings), AgentClient(http, settings))
        yield


app = FastAPI(title="Idioma em Contexto — WhatsApp Gateway", version="0.2.0", lifespan=lifespan)
observability.setup(app)


@app.get("/health")
async def health() -> StatusOut:
    return StatusOut(status="ok")


def _same_secret(received: str | None, expected: str) -> bool:
    return received is not None and secrets.compare_digest(received, expected)


@app.get("/webhooks/whatsapp")
async def verify_webhook(
    mode: Annotated[str | None, Query(alias="hub.mode")] = None,
    token: Annotated[str | None, Query(alias="hub.verify_token")] = None,
    challenge: Annotated[str, Query(alias="hub.challenge")] = "",
) -> PlainTextResponse:
    """Handshake que a Meta faz ao cadastrar a URL do webhook."""
    expected = get_settings().meta_verify_token.get_secret_value()
    if mode != "subscribe" or not _same_secret(token, expected):
        raise HTTPException(status.HTTP_403_FORBIDDEN)

    return PlainTextResponse(challenge)


@app.post("/webhooks/whatsapp")
async def whatsapp_webhook(
    request: Request,
    background: BackgroundTasks,
    x_hub_signature_256: Annotated[str | None, Header()] = None,
) -> StatusOut:
    settings = get_settings()
    body = await request.body()
    if not valid_signature(settings.meta_app_secret.get_secret_value(), body, x_hub_signature_256):
        raise HTTPException(status.HTTP_401_UNAUTHORIZED)

    accepted = 0
    for message in WebhookPayload.model_validate_json(body).messages():
        if canonical_number(message.sender) not in settings.allowed_numbers:
            continue  # allowlist: protege a cota e o número

        if not await request.app.state.dedup.first_time(message.id):
            continue  # a Meta reenvia quando demoramos a responder 200

        # Responde 200 rápido; processa em background para a Meta não reenviar
        background.add_task(request.app.state.handler.handle, message)
        accepted += 1

    return StatusOut(status="accepted" if accepted else "ignored")


@app.post("/outbound")
async def outbound(
    body: OutboundMessage,
    request: Request,
    x_internal_key: Annotated[str | None, Header()] = None,
) -> StatusOut:
    settings = get_settings()
    if not _same_secret(x_internal_key, settings.internal_api_key.get_secret_value()):
        raise HTTPException(status.HTTP_401_UNAUTHORIZED)

    if canonical_number(body.user_id) not in settings.allowed_numbers:
        raise HTTPException(status.HTTP_403_FORBIDDEN, "recipient not in allowlist")

    await request.app.state.handler.deliver_proactive(body.user_id, body.reply)

    return StatusOut(status="sent")
