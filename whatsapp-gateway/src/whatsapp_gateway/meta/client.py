import base64
from typing import Final

import httpx

from whatsapp_gateway.agent_client import ReplyFile, ReplyImage
from whatsapp_gateway.config import Settings

TEXT_TIMEOUT_S: Final = 15
MEDIA_TIMEOUT_S: Final = 30
WINDOW_CLOSED_CODE: Final = 131047  # "Re-engagement message": passou 24h da última msg do aluno
GRAPH_URL: Final = "https://graph.facebook.com"


class WindowClosedError(Exception):
    """Texto livre só vale até 24h depois da última mensagem do aluno; depois, só template."""


class MetaClient:
    """WhatsApp Cloud API (Graph API oficial da Meta)."""

    def __init__(self, http: httpx.AsyncClient, settings: Settings) -> None:
        self._http = http
        self._base = f"{GRAPH_URL}/{settings.meta_graph_version}"
        self._phone = settings.meta_phone_number_id
        self._headers = {"Authorization": f"Bearer {settings.meta_access_token.get_secret_value()}"}
        self._template = settings.meta_nudge_template
        self._template_language = settings.meta_nudge_language

    async def _post(self, path: str, timeout: float, **kwargs: object) -> dict[str, object]:
        response = await self._http.post(
            f"{self._base}/{path}",
            headers=self._headers,
            timeout=timeout,
            **kwargs,  # type: ignore[arg-type]  # json=/data=/files= repassados ao httpx
        )
        if response.status_code == httpx.codes.BAD_REQUEST and _error_code(response) == (
            WINDOW_CLOSED_CODE
        ):
            raise WindowClosedError

        response.raise_for_status()
        data: dict[str, object] = response.json()

        return data

    async def _send(self, to: str, kind: str, content: dict[str, object]) -> None:
        body = {"messaging_product": "whatsapp", "to": to, "type": kind, kind: content}
        await self._post(f"{self._phone}/messages", TEXT_TIMEOUT_S, json=body)

    async def _upload(self, data_b64: str, filename: str, mime: str) -> str:
        data = await self._post(
            f"{self._phone}/media",
            MEDIA_TIMEOUT_S,
            data={"messaging_product": "whatsapp", "type": mime},
            files={"file": (filename, base64.b64decode(data_b64), mime)},
        )

        return str(data["id"])

    async def send_text(self, to: str, text: str) -> None:
        await self._send(to, "text", {"body": text})

    async def send_image(self, to: str, image: ReplyImage) -> None:
        media_id = await self._upload(image.png_b64, "symbol.png", "image/png")
        await self._send(to, "image", {"id": media_id, "caption": image.caption})

    async def send_file(self, to: str, file: ReplyFile) -> None:
        media_id = await self._upload(file.data_b64, file.filename, file.mime)
        content: dict[str, object] = {
            "id": media_id,
            "filename": file.filename,
            "caption": file.caption,
        }
        await self._send(to, "document", content)

    async def send_voice(self, to: str, audio_ogg_b64: str) -> None:
        media_id = await self._upload(audio_ogg_b64, "reply.ogg", "audio/ogg")
        await self._send(to, "audio", {"id": media_id})

    async def send_nudge(self, to: str) -> None:
        """Template aprovado: o único tipo de mensagem permitido fora da janela de 24h."""
        await self._send(
            to, "template", {"name": self._template, "language": {"code": self._template_language}}
        )

    async def download(self, media_id: str) -> bytes:
        """Mídia recebida: GET /{id} devolve a URL, e o download também exige o token."""
        meta = await self._http.get(
            f"{self._base}/{media_id}", headers=self._headers, timeout=TEXT_TIMEOUT_S
        )
        meta.raise_for_status()
        response = await self._http.get(
            str(meta.json()["url"]), headers=self._headers, timeout=MEDIA_TIMEOUT_S
        )
        response.raise_for_status()

        return response.content


def _error_code(response: httpx.Response) -> int | None:
    try:
        code = response.json()["error"]["code"]
    except (ValueError, KeyError, TypeError):
        return None

    return code if isinstance(code, int) else None
