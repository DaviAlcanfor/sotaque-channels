import logging
import secrets
from collections.abc import AsyncIterator
from contextlib import asynccontextmanager
from typing import Annotated

import httpx
from fastapi import BackgroundTasks, FastAPI, Header, HTTPException, Request, status
from pydantic import BaseModel

from telegram_gateway import observability
from telegram_gateway.agent_client import AgentClient, AgentReply
from telegram_gateway.config import get_settings
from telegram_gateway.dedup import Deduplicator
from telegram_gateway.handler import WebhookHandler, chat_id_of
from telegram_gateway.telegram.client import TelegramClient
from telegram_gateway.telegram.schemas import TelegramUpdate

logger = logging.getLogger("telegram_gateway")


class StatusOut(BaseModel):
    status: str


class OutboundMessage(BaseModel):
    """Mensagem proativa (missão diária ou lembrete) vinda do agent-api."""

    user_id: str
    reply: AgentReply


@asynccontextmanager
async def lifespan(app: FastAPI) -> AsyncIterator[None]:
    settings = get_settings()
    async with httpx.AsyncClient() as http:
        app.state.dedup = Deduplicator()
        app.state.handler = WebhookHandler(
            TelegramClient(http, settings), AgentClient(http, settings)
        )
        yield


app = FastAPI(title="Sotaque — Telegram Gateway", version="0.1.0", lifespan=lifespan)
observability.setup(app)


@app.get("/health")
async def health() -> StatusOut:
    return StatusOut(status="ok")


def _same_secret(received: str | None, expected: str) -> bool:
    return received is not None and secrets.compare_digest(received, expected)


@app.post("/webhooks/telegram")
async def telegram_webhook(
    update: TelegramUpdate,
    request: Request,
    background: BackgroundTasks,
    x_telegram_bot_api_secret_token: Annotated[str | None, Header()] = None,
) -> StatusOut:
    settings = get_settings()
    expected = settings.telegram_webhook_secret.get_secret_value()
    if not expected or not _same_secret(x_telegram_bot_api_secret_token, expected):
        raise HTTPException(status.HTTP_401_UNAUTHORIZED)

    sender = update.message.chat.id if update.message else None
    if sender not in settings.allowed_chat_ids:
        return StatusOut(status="ignored")  # allowlist: só o dono do bot

    if not await request.app.state.dedup.first_time(update.update_id):
        return StatusOut(status="duplicate")

    # Responde 200 rápido; processa em background para o Telegram não reenviar
    background.add_task(request.app.state.handler.handle, update)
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
    if chat_id is None or chat_id not in settings.allowed_chat_ids:
        raise HTTPException(status.HTTP_403_FORBIDDEN, "recipient not in allowlist")
    await request.app.state.handler.deliver(chat_id, body.reply)
    return StatusOut(status="sent")
