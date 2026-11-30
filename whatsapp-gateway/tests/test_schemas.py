from conftest import audio_message, sign, text_message, webhook_payload
from whatsapp_gateway.meta.schemas import (
    WebhookPayload,
    canonical_number,
    classify,
    valid_signature,
)


def _first(message: dict[str, object]):  # type: ignore[no-untyped-def]
    return WebhookPayload.model_validate(webhook_payload(message)).messages()[0]


def test_text_message_is_classified_as_text() -> None:
    message = _first(text_message())
    assert classify(message) == "text"
    assert message.sender == "5511999999999" and message.text and message.text.body


def test_audio_message_is_classified_as_audio() -> None:
    assert classify(_first(audio_message())) == "audio"


def test_other_types_are_unsupported() -> None:
    sticker = {"from": "5511999999999", "id": "wamid.S", "type": "sticker"}
    assert classify(_first(sticker)) == "unsupported"


def test_status_updates_carry_no_messages() -> None:
    payload = {"entry": [{"changes": [{"value": {"statuses": [{"id": "x", "status": "read"}]}}]}]}
    assert WebhookPayload.model_validate(payload).messages() == []


def test_signature_checks_the_raw_body() -> None:
    body = b'{"a":1}'
    assert valid_signature("app-secret", body, sign(body))
    assert not valid_signature("app-secret", body + b" ", sign(body))
    assert not valid_signature("app-secret", body, None)


def test_old_brazilian_numbers_get_the_ninth_digit() -> None:
    assert canonical_number("551199999999") == "5511999999999"
    assert canonical_number("5511999999999") == "5511999999999"
    assert canonical_number("14155550100") == "14155550100"
