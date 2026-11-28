from conftest import load_fixture
from telegram_gateway.telegram.schemas import TelegramUpdate, classify


def test_text_update_is_classified_as_text() -> None:
    update = TelegramUpdate.model_validate(load_fixture("incoming_text.json"))
    assert classify(update) == "text"
    assert update.message and update.message.text == "I go to school yesterday"


def test_voice_update_is_classified_as_audio() -> None:
    update = TelegramUpdate.model_validate(load_fixture("incoming_voice.json"))
    assert classify(update) == "audio"
    assert update.message and update.message.audio_file() == ("AwACAgIAAxkBAAIB", "audio.ogg")


def test_audio_file_update_is_classified_as_audio() -> None:
    payload = load_fixture("incoming_text.json")
    del payload["message"]["text"]
    payload["message"]["audio"] = {"file_id": "FILE-MP3", "file_name": "note.mp3"}
    update = TelegramUpdate.model_validate(payload)
    assert classify(update) == "audio"
    assert update.message and update.message.audio_file() == ("FILE-MP3", "note.mp3")


def test_empty_or_non_message_updates_are_unsupported() -> None:
    assert classify(TelegramUpdate.model_validate({"update_id": 1})) == "unsupported"
    payload = load_fixture("incoming_text.json")
    payload["message"]["text"] = "   "
    assert classify(TelegramUpdate.model_validate(payload)) == "unsupported"
