# sotaque-channels

Gateways que levam o Sotaque para o chat. Eles só traduzem formatos: recebem a mensagem do canal, chamam o [sotaque-agents](https://github.com/DaviAlcanfor/sotaque-agents) e devolvem a resposta. Nenhuma lógica pedagógica mora aqui.

| Pasta | Canal | Como roda |
|---|---|---|
| `whatsapp-gateway/` | WhatsApp, pela Cloud API oficial da Meta (webhook com assinatura `X-Hub-Signature-256`) | `uv run fastapi dev --port 8001` |
| `telegram-gateway/` | Telegram, pela Bot API | `uv run python poll_local.py` (local) ou webhook |

## Rodar

```bash
cd telegram-gateway        # ou whatsapp-gateway
cp ../../sotaque-agents/.env.example .env   # use a seção do gateway
uv sync
uv run python poll_local.py
```

Variáveis principais:

- WhatsApp: `META_ACCESS_TOKEN`, `META_PHONE_NUMBER_ID`, `META_APP_SECRET`, `META_VERIFY_TOKEN`, `ALLOWED_NUMBERS`, `AGENT_API_URL`, `INTERNAL_API_KEY`.
- Telegram: `TELEGRAM_BOT_TOKEN`, `TELEGRAM_WEBHOOK_SECRET`, `ALLOWED_CHAT_IDS`, `AGENT_API_URL`, `INTERNAL_API_KEY`.

O `INTERNAL_API_KEY` é o mesmo do sotaque-agents. Mensagem proativa só vai para números e chats da allowlist.

## Qualidade

Em cada pasta:

```bash
uv run pytest
uv run mypy src
uv run ruff check . && uv run ruff format --check .
```

## Contrato

O gateway do WhatsApp guarda uma cópia dos modelos de resposta do agents em `agent_client.py`. Se o contrato mudar lá, muda aqui no mesmo dia. Detalhes em `ARCHITECTURE.md` do sotaque-agents.
