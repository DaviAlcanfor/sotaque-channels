import logging
import secrets
from collections.abc import AsyncIterator
from contextlib import asynccontextmanager
from typing import Annotated

import httpx
from fastapi import BackgroundTasks, FastAPI, Header, HTTPException, Request, status
from pydantic import BaseModel

from whatsapp_gateway.agent_client import AgentClient, AgentReply
from whatsapp_gateway.config import get_settings
from whatsapp_gateway.dedup import Deduplicator
from whatsapp_gateway.greenapi.client import GreenApiClient
from whatsapp_gateway.greenapi.schemas import GreenWebhook
from whatsapp_gateway.handler import WebhookHandler, chat_id_of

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
        app.state.handler = WebhookHandler(
            GreenApiClient(http, settings), AgentClient(http, settings)
        )
        yield


app = FastAPI(title="Idioma em Contexto — WhatsApp Gateway", version="0.1.0", lifespan=lifespan)


@app.get("/health")
async def health() -> StatusOut:
    return StatusOut(status="ok")


def _same_secret(received: str | None, expected: str) -> bool:
    return received is not None and secrets.compare_digest(received, expected)


@app.post("/webhooks/green-api")
async def green_api_webhook(
    webhook: GreenWebhook,
    request: Request,
    background: BackgroundTasks,
    authorization: Annotated[str | None, Header()] = None,
) -> StatusOut:
    settings = get_settings()
    expected = f"Bearer {settings.green_webhook_token.get_secret_value()}"
    if not _same_secret(authorization, expected):
        raise HTTPException(status.HTTP_401_UNAUTHORIZED)

    sender = webhook.sender_data.chat_id if webhook.sender_data else None
    if sender not in settings.allowed_chat_ids:
        return StatusOut(status="ignored")  # allowlist: protege a cota e o número

    if webhook.id_message and not await request.app.state.dedup.first_time(webhook.id_message):
        return StatusOut(status="duplicate")

    # Responde 200 rápido; processa em background para a Green API não reenviar
    background.add_task(request.app.state.handler.handle, webhook)
    return StatusOut(status="accepted")


@app.post("/outbound")
async def outbound(
    body: OutboundMessage,
    request: Request,
    x_internal_key: Annotated[str | None, Header()] = None,
) -> StatusOut:
    settings = get_settings()
    if not _same_secret(x_internal_key, settings.internal_api_key.get_secret_value()):
        raise HTTPException(status.HTTP_401_UNAUTHORIZED)
    chat_id = chat_id_of(body.user_id)
    if chat_id not in settings.allowed_chat_ids:
        raise HTTPException(status.HTTP_403_FORBIDDEN, "recipient not in allowlist")
    await request.app.state.handler.deliver(chat_id, body.reply)
    return StatusOut(status="sent")
