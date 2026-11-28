from typing import Literal

from pydantic import BaseModel, ConfigDict, Field


class _TelegramModel(BaseModel):
    model_config = ConfigDict(extra="ignore")


class TelegramChat(_TelegramModel):
    id: int
    type: str = "private"


class TelegramUser(_TelegramModel):
    id: int
    first_name: str = ""


class TelegramVoice(_TelegramModel):
    file_id: str
    mime_type: str | None = None
    duration: int | None = None


class TelegramAudio(_TelegramModel):
    file_id: str
    mime_type: str | None = None
    file_name: str | None = None


class TelegramMessage(_TelegramModel):
    message_id: int
    chat: TelegramChat
    from_user: TelegramUser | None = Field(default=None, alias="from")
    text: str | None = None
    voice: TelegramVoice | None = None
    audio: TelegramAudio | None = None

    def audio_file(self) -> tuple[str, str] | None:
        if self.voice is not None:
            return self.voice.file_id, "audio.ogg"
        if self.audio is not None:
            return self.audio.file_id, self.audio.file_name or "audio.mp3"
        return None


class TelegramUpdate(_TelegramModel):
    update_id: int
    message: TelegramMessage | None = None


IncomingKind = Literal["text", "audio", "unsupported"]


def classify(update: TelegramUpdate) -> IncomingKind:
    if update.message is None:
        return "unsupported"
    if update.message.audio_file() is not None:
        return "audio"
    return "text" if update.message.text and update.message.text.strip() else "unsupported"
