from conftest import load_fixture
from whatsapp_gateway.greenapi.schemas import GreenWebhook, classify


def test_text_webhook_is_classified_as_text() -> None:
    webhook = GreenWebhook.model_validate(load_fixture("incoming_text.json"))
    assert classify(webhook) == "text"
    assert webhook.message_data and webhook.message_data.text() == "I go to school yesterday"


def test_audio_webhook_is_classified_as_audio() -> None:
    webhook = GreenWebhook.model_validate(load_fixture("incoming_audio.json"))
    assert classify(webhook) == "audio"


def test_other_webhook_types_are_unsupported() -> None:
    payload = load_fixture("incoming_text.json") | {"typeWebhook": "outgoingMessageReceived"}
    assert classify(GreenWebhook.model_validate(payload)) == "unsupported"
