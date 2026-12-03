from telegram_gateway.observability import mask_span_url, mask_url


def test_learner_id_and_signed_query_never_reach_the_span() -> None:
    assert mask_url("https://agents.test/v1/conversations/5511999998888/messages") == (
        "https://agents.test/v1/conversations/***/messages"
    )
    assert mask_url("https://lookaside.fbsbx.com/media?mid=1&ext=2&hash=abc") == (
        "https://lookaside.fbsbx.com/media"
    )


def test_span_url_attributes_are_rewritten() -> None:
    class FakeSpan:
        def __init__(self) -> None:
            self.attributes: dict[str, object] = {"url.full": "https://a.test/c/123456789?t=x"}

        def set_attribute(self, key: str, value: object) -> None:
            self.attributes[key] = value

    span = FakeSpan()
    mask_span_url(span)  # type: ignore[arg-type]  # só usa attributes e set_attribute

    assert span.attributes["url.full"] == "https://a.test/c/***"
