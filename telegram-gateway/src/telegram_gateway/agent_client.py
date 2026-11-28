from typing import Final

import httpx
from pydantic import BaseModel, Field

from telegram_gateway.config import Settings

AGENT_TIMEOUT_S: Final = 90  # LLM + STT + TTS na mesma rodada


# Espelho do contrato do agent-api (v1). Mudou lá, muda aqui no mesmo PR.
class CorrectionOut(BaseModel):
    original: str
    corrected: str
    explanation_pt: str


class ReplyImage(BaseModel):
    png_b64: str
    caption: str = ""


class ReplyFile(BaseModel):
    filename: str
    mime: str
    data_b64: str
    caption: str = ""


class AgentReply(BaseModel):
    text: str
    corrections: list[CorrectionOut] = Field(default_factory=list)
    transcript: str | None = None
    audio_ogg_b64: str | None = None
    images: list[ReplyImage] = Field(default_factory=list)
    files: list[ReplyFile] = Field(default_factory=list)


class Progress(BaseModel):
    alphabet_progress: str | None = None
    language_label: str
    level: str
    streak_days: int
    mistakes_by_category: dict[str, int]
    next_goal: str


class AgentClient:
    def __init__(self, http: httpx.AsyncClient, settings: Settings) -> None:
        self._http = http
        self._base = f"{settings.agent_api_url.rstrip('/')}/v1"
        self._headers = {"X-Internal-Key": settings.internal_api_key.get_secret_value()}

    async def send_text(self, user_id: str, text: str) -> AgentReply:
        response = await self._http.post(
            f"{self._base}/conversations/{user_id}/messages",
            json={"text": text},
            headers=self._headers,
            timeout=AGENT_TIMEOUT_S,
        )
        response.raise_for_status()
        return AgentReply.model_validate(response.json())

    async def send_audio(
        self, user_id: str, audio: bytes, filename: str = "audio.ogg"
    ) -> AgentReply:
        response = await self._http.post(
            f"{self._base}/conversations/{user_id}/audio",
            files={"file": (filename, audio)},
            headers=self._headers,
            timeout=AGENT_TIMEOUT_S,
        )
        response.raise_for_status()
        return AgentReply.model_validate(response.json())

    async def set_voice_replies(self, user_id: str, enabled: bool) -> None:
        response = await self._http.patch(
            f"{self._base}/learners/{user_id}/preferences",
            json={"voice_replies": enabled},
            headers=self._headers,
            timeout=AGENT_TIMEOUT_S,
        )
        response.raise_for_status()

    async def get_progress(self, user_id: str) -> Progress:
        response = await self._http.get(
            f"{self._base}/learners/{user_id}/progress",
            headers=self._headers,
            timeout=AGENT_TIMEOUT_S,
        )
        response.raise_for_status()
        return Progress.model_validate(response.json())
