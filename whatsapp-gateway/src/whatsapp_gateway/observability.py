"""Logfire: traces e logs de todos os serviços num lugar só.

Só envia com `LOGFIRE_TOKEN` no ambiente. Aqui passa o id do aluno (telefone ou chatId) e a
mídia dele, então nada disso vai para os spans: nem corpo, nem argumentos, nem o id na URL.
"""

import re
from typing import Final

import logfire
from fastapi import FastAPI, Request, WebSocket
from opentelemetry.trace import Span

LEARNER_ID_PATTERN: Final = r"\d{8,}"  # telefone (WhatsApp) e chatId (Telegram)
MASK: Final = "***"
# O Logfire não passa o scrubbing nestes atributos (nem na mensagem do span, que sai deles):
# por isso a URL é limpa já no início do span.
URL_ATTRIBUTES: Final = ("http.target", "http.url", "url.path", "url.full")


def mask_url(text: str) -> str:
    """Tira a query (links de mídia vêm assinados) e o id do aluno do caminho."""
    return re.sub(LEARNER_ID_PATTERN, MASK, text.split("?", 1)[0])


def mask_span_url(span: Span, *_request: object) -> None:
    attributes = getattr(span, "attributes", None) or {}
    for key in URL_ATTRIBUTES:
        value = attributes.get(key)
        if isinstance(value, str):
            span.set_attribute(key, mask_url(value))


async def mask_span_url_async(span: Span, *_request: object) -> None:
    """O mesmo para o AsyncClient (os gateways só usam ele): o hook síncrono não roda lá."""
    mask_span_url(span)


def no_arguments(
    _request: Request | WebSocket,
    attributes: dict[str, list[dict[str, object]]],  # "values" e "errors" do Logfire
) -> dict[str, object]:
    """Os argumentos das rotas têm o id e a mensagem do aluno: só vai onde a validação falhou."""
    errors = [{"loc": e.get("loc"), "type": e.get("type")} for e in attributes.get("errors", [])]
    return {"errors": errors} if errors else {}


def setup(app: FastAPI) -> None:
    logfire.configure(
        service_name="sotaque-whatsapp-gateway",
        send_to_logfire="if-token-present",
        console=False,
        scrubbing=logfire.ScrubbingOptions(extra_patterns=[LEARNER_ID_PATTERN]),
    )
    logfire.instrument_fastapi(
        app, request_attributes_mapper=no_arguments, server_request_hook=mask_span_url
    )
    logfire.instrument_httpx(request_hook=mask_span_url, async_request_hook=mask_span_url_async)
