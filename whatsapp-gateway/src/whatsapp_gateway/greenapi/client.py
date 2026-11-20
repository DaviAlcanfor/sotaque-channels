import base64
from typing import Final

import httpx

from whatsapp_gateway.config import Settings

TEXT_TIMEOUT_S: Final = 15
MEDIA_TIMEOUT_S: Final = 30


class GreenApiClient:
    def __init__(self, http: httpx.AsyncClient, settings: Settings) -> None:
        self._http = http
        self._s = settings

    def _url(self, base: str, method: str) -> str:
        token = self._s.green_api_token.get_secret_value()
        return f"{base}/waInstance{self._s.green_api_instance_id}/{method}/{token}"

    async def send_text(self, chat_id: str, text: str) -> None:
        response = await self._http.post(
            self._url(self._s.green_api_url, "sendMessage"),
            json={"chatId": chat_id, "message": text},
            timeout=TEXT_TIMEOUT_S,
        )
        response.raise_for_status()

    async def send_image(self, chat_id: str, png_b64: str, caption: str) -> None:
        response = await self._http.post(
            self._url(self._s.green_api_media_url, "sendFileByUpload"),
            data={"chatId": chat_id, "caption": caption},
            files={"file": ("symbol.png", base64.b64decode(png_b64), "image/png")},
            timeout=MEDIA_TIMEOUT_S,
        )
        response.raise_for_status()

    async def send_file(
        self, chat_id: str, filename: str, mime: str, data_b64: str, caption: str
    ) -> None:
        response = await self._http.post(
            self._url(self._s.green_api_media_url, "sendFileByUpload"),
            data={"chatId": chat_id, "fileName": filename, "caption": caption},
            files={"file": (filename, base64.b64decode(data_b64), mime)},
            timeout=MEDIA_TIMEOUT_S,
        )
        response.raise_for_status()

    async def send_voice(self, chat_id: str, audio_ogg_b64: str) -> None:
        response = await self._http.post(
            self._url(self._s.green_api_media_url, "sendFileByUpload"),
            data={"chatId": chat_id},
            files={"file": ("reply.ogg", base64.b64decode(audio_ogg_b64), "audio/ogg")},
            timeout=MEDIA_TIMEOUT_S,
        )
        response.raise_for_status()

    async def download(self, url: str) -> bytes:
        response = await self._http.get(url, timeout=MEDIA_TIMEOUT_S)
        response.raise_for_status()
        return response.content
