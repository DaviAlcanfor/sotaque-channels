"""Roda o gateway do Telegram em modo long polling local (sem precisar de webhook público).

Útil para testar o protótipo direto do PC apontando para o agent-api local ou publicado.
Uso: uv run python poll_local.py
"""

import asyncio
import logging

import httpx

from telegram_gateway.agent_client import AgentClient
from telegram_gateway.config import get_settings
from telegram_gateway.dedup import Deduplicator
from telegram_gateway.handler import WebhookHandler
from telegram_gateway.telegram.client import TelegramClient

logging.basicConfig(level=logging.INFO, format="%(asctime)s %(levelname)s %(name)s: %(message)s")
logger = logging.getLogger("telegram_gateway.poll")


async def main() -> None:
    settings = get_settings()
    dedup = Deduplicator()
    offset: int | None = None
    async with httpx.AsyncClient() as http:
        telegram = TelegramClient(http, settings)
        handler = WebhookHandler(telegram, AgentClient(http, settings))
        await telegram.delete_webhook()
        logger.info("polling Telegram updates (Ctrl+C to stop)")
        while True:
            try:
                updates = await telegram.get_updates(offset=offset)
            except httpx.HTTPError:
                logger.warning("getUpdates failed; retrying")
                await asyncio.sleep(3)
                continue
            for update in updates:
                offset = update.update_id + 1
                sender = update.message.chat.id if update.message else None
                if sender not in settings.allowed_chat_ids:
                    logger.info("ignored update outside allowlist")
                    continue
                if await dedup.first_time(update.update_id):
                    await handler.handle(update)


if __name__ == "__main__":
    try:
        asyncio.run(main())
    except KeyboardInterrupt:
        pass
