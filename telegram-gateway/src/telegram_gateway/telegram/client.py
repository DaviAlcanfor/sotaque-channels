import base64
from typing import Final

import httpx

from telegram_gateway.agent_client import ReplyFile, ReplyImage
from telegram_gateway.config import Settings
from telegram_gateway.telegram.schemas import TelegramUpdate

TEXT_TIMEOUT_S: Final = 15
MEDIA_TIMEOUT_S: Final = 30
POLL_TIMEOUT_S: Final = 25
MAX_TEXT_CHARS: Final = 4096
MAX_CAPTION_CHARS: Final = 1024


def _raise_for_status(response: httpx.Response, token: str) -> None:
    """Evita vazar o bot token em tracebacks/logs quando a Bot API retorna 4xx/5xx."""
    try:
        response.raise_for_status()
    except httpx.HTTPStatusError as exc:
        raise RuntimeError(str(exc).replace(token, "[REDACTED]")) from None


def _split_chunks(text: str, limit: int = MAX_TEXT_CHARS) -> list[str]:
    if len(text) <= limit:
        return [text]
    chunks: list[str] = []
    remaining = text
    while len(remaining) > limit:
        cut = remaining.rfind("\n", 0, limit)
        if cut <= 0:
            cut = remaining.rfind(" ", 0, limit)
        if cut <= 0:
            cut = limit
        chunks.append(remaining[:cut].rstrip())
        remaining = remaining[cut:].lstrip()
    if remaining:
        chunks.append(remaining)
    return chunks


class TelegramClient:
    def __init__(self, http: httpx.AsyncClient, settings: Settings) -> None:
        self._http = http
        self._s = settings
        self._base = settings.telegram_api_url.rstrip("/")

    def _token(self) -> str:
        return self._s.telegram_bot_token.get_secret_value()

    def _method(self, method: str) -> str:
        return f"{self._base}/bot{self._token()}/{method}"

    def _file_url(self, file_path: str) -> str:
        return f"{self._base}/file/bot{self._token()}/{file_path.lstrip('/')}"

    async def send_text(self, chat_id: int, text: str) -> None:
        token = self._token()
        for chunk in _split_chunks(text):
            response = await self._http.post(
                self._method("sendMessage"),
                json={"chat_id": chat_id, "text": chunk, "parse_mode": "HTML"},
                timeout=TEXT_TIMEOUT_S,
            )
            _raise_for_status(response, token)

    async def send_image(self, chat_id: int, image: ReplyImage) -> None:
        token = self._token()
        data: dict[str, str] = {"chat_id": str(chat_id)}
        if image.caption:
            data["caption"] = image.caption[:MAX_CAPTION_CHARS]
        response = await self._http.post(
            self._method("sendPhoto"),
            data=data,
            files={"photo": ("symbol.png", base64.b64decode(image.png_b64), "image/png")},
            timeout=MEDIA_TIMEOUT_S,
        )
        _raise_for_status(response, token)

    async def send_file(self, chat_id: int, file: ReplyFile) -> None:
        token = self._token()
        data: dict[str, str] = {"chat_id": str(chat_id)}
        if file.caption:
            data["caption"] = file.caption[:MAX_CAPTION_CHARS]
        response = await self._http.post(
            self._method("sendDocument"),
            data=data,
            files={"document": (file.filename, base64.b64decode(file.data_b64), file.mime)},
            timeout=MEDIA_TIMEOUT_S,
        )
        _raise_for_status(response, token)

    async def send_voice(self, chat_id: int, audio_ogg_b64: str) -> None:
        token = self._token()
        response = await self._http.post(
            self._method("sendVoice"),
            data={"chat_id": str(chat_id)},
            files={"voice": ("reply.ogg", base64.b64decode(audio_ogg_b64), "audio/ogg")},
            timeout=MEDIA_TIMEOUT_S,
        )
        _raise_for_status(response, token)

    async def download_file(self, file_id: str) -> bytes:
        token = self._token()
        meta = await self._http.get(
            self._method("getFile"),
            params={"file_id": file_id},
            timeout=TEXT_TIMEOUT_S,
        )
        _raise_for_status(meta, token)
        file_path = str(meta.json()["result"]["file_path"])
        media = await self._http.get(self._file_url(file_path), timeout=MEDIA_TIMEOUT_S)
        _raise_for_status(media, token)
        return media.content

    async def delete_webhook(self) -> None:
        token = self._token()
        response = await self._http.post(
            self._method("deleteWebhook"),
            json={"drop_pending_updates": False},
            timeout=TEXT_TIMEOUT_S,
        )
        _raise_for_status(response, token)

    async def get_updates(
        self, offset: int | None = None, timeout_s: int = POLL_TIMEOUT_S
    ) -> list[TelegramUpdate]:
        token = self._token()
        params: dict[str, int] = {"timeout": timeout_s}
        if offset is not None:
            params["offset"] = offset
        response = await self._http.get(
            self._method("getUpdates"),
            params=params,
            timeout=timeout_s + TEXT_TIMEOUT_S,
        )
        _raise_for_status(response, token)
        raw_updates = response.json().get("result", [])
        return [TelegramUpdate.model_validate(item) for item in raw_updates]
