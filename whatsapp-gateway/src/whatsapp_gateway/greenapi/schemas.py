from typing import Literal

from pydantic import BaseModel, ConfigDict
from pydantic.alias_generators import to_camel


class _GreenModel(BaseModel):
    model_config = ConfigDict(alias_generator=to_camel, populate_by_name=True, extra="ignore")


class InstanceData(_GreenModel):
    id_instance: int
    wid: str


class SenderData(_GreenModel):
    chat_id: str
    sender: str
    sender_name: str = ""


class TextMessageData(_GreenModel):
    text_message: str


class ExtendedTextMessageData(_GreenModel):
    text: str


class FileMessageData(_GreenModel):
    download_url: str
    mime_type: str | None = None
    file_name: str | None = None


class MessageData(_GreenModel):
    type_message: str
    text_message_data: TextMessageData | None = None
    extended_text_message_data: ExtendedTextMessageData | None = None
    file_message_data: FileMessageData | None = None

    def text(self) -> str | None:
        if self.text_message_data:
            return self.text_message_data.text_message
        if self.extended_text_message_data:
            return self.extended_text_message_data.text
        return None


class GreenWebhook(_GreenModel):
    type_webhook: str
    id_message: str | None = None
    instance_data: InstanceData | None = None
    sender_data: SenderData | None = None
    message_data: MessageData | None = None


IncomingKind = Literal["text", "audio", "unsupported"]


def classify(webhook: GreenWebhook) -> IncomingKind:
    if webhook.type_webhook != "incomingMessageReceived" or webhook.message_data is None:
        return "unsupported"
    if webhook.message_data.type_message == "audioMessage":
        return "audio"
    return "text" if webhook.message_data.text() else "unsupported"
