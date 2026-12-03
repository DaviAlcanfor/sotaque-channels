<div align="center">

<a href="https://davialcanfor.github.io/sotaque-site/">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="https://raw.githubusercontent.com/DaviAlcanfor/sotaque-design-system/main/brand/sotaque-logo-reverse.svg">
    <img src="https://raw.githubusercontent.com/DaviAlcanfor/sotaque-design-system/main/brand/sotaque-logo.svg" alt="Sotaque" width="260">
  </picture>
</a>

# sotaque-channels

**Gateways do WhatsApp e do Telegram.**

![Go 1.26](https://img.shields.io/badge/Go_1.26-12372F?logo=go&logoColor=white) ![WhatsApp Cloud API](https://img.shields.io/badge/WhatsApp_Cloud_API-12372F?logo=whatsapp&logoColor=white) ![Telegram Bot API](https://img.shields.io/badge/Telegram_Bot_API-12372F?logo=telegram&logoColor=white) [![License MIT](https://img.shields.io/badge/License_MIT-F4B331)](LICENSE)

Parte do Sotaque, tutor de idiomas para brasileiros:<br>
[core-api](https://github.com/DaviAlcanfor/sotaque-core-api) · [agents](https://github.com/DaviAlcanfor/sotaque-agents) · **channels** · [app](https://github.com/DaviAlcanfor/sotaque-app) · [database](https://github.com/DaviAlcanfor/sotaque-database) · [design-system](https://github.com/DaviAlcanfor/sotaque-design-system) · [site](https://github.com/DaviAlcanfor/sotaque-site)

</div>

---

## Sobre

Os gateways que levam o Sotaque para o chat. Eles só traduzem formatos: recebem a mensagem do canal, chamam o [sotaque-agents](https://github.com/DaviAlcanfor/sotaque-agents) e devolvem a resposta. Nenhuma lógica pedagógica mora aqui.

Escritos em Go, só com a biblioteca padrão. As pastas `whatsapp-gateway/` e `telegram-gateway/` são a versão anterior em Python, que fica até o Go estar no ar.

| Pasta | O que faz |
|---|---|
| `cmd/whatsapp`, `internal/whatsapp` | WhatsApp pela Cloud API oficial da Meta: valida o `X-Hub-Signature-256`, deduplica por `wamid`, formata para o WhatsApp e cai no template aprovado fora da janela de 24h |
| `cmd/telegram`, `internal/telegram` | Telegram pela Bot API oficial: webhook em produção, `-poll` para testar do PC |
| `internal/agent` | Contrato com o agents (cópia de `schemas/conversation.py` de lá) |

## Como se encaixa

```text
WhatsApp (Meta) ──► cmd/whatsapp ──┐
                                   ├──HTTP──► agents
Telegram        ──► cmd/telegram ──┘
```

## Começando

Pré-requisitos: Go 1.26+ e o sotaque-agents rodando.

```sh
# Telegram, recomendado para começar: sem risco de ban, sem número de telefone
TELEGRAM_BOT_TOKEN=... ALLOWED_CHAT_IDS=... AGENT_API_URL=http://localhost:8000 INTERNAL_API_KEY=... \
  go run ./cmd/telegram -poll
```

```sh
# WhatsApp (precisa de URL pública para o webhook da Meta)
go run ./cmd/whatsapp
```

## Configuração

| Gateway | Variáveis |
|---|---|
| WhatsApp | `META_ACCESS_TOKEN`, `META_PHONE_NUMBER_ID`, `META_APP_SECRET`, `META_VERIFY_TOKEN`, `META_NUDGE_TEMPLATE`, `ALLOWED_NUMBERS`, `AGENT_API_URL`, `INTERNAL_API_KEY` |
| Telegram | `TELEGRAM_BOT_TOKEN`, `TELEGRAM_WEBHOOK_SECRET` (só no webhook), `ALLOWED_CHAT_IDS`, `AGENT_API_URL`, `INTERNAL_API_KEY` |

O `INTERNAL_API_KEY` é o mesmo do sotaque-agents. Mensagem proativa só vai para quem está na allowlist. Sem uma variável obrigatória, o gateway não sobe e diz qual falta.

## Testes e qualidade

```sh
go test -race ./...
gofmt -l . && go vet ./...
```

## Deploy

No Railway, dois serviços apontando para este repositório e o mesmo `Dockerfile` (uma imagem com os dois binários). Em cada serviço, *Settings > Config-as-code* aponta para `railway.whatsapp.json` ou `railway.telegram.json`, que escolhem o binário e o health check em `/health`.

Depois do deploy, registre o webhook: Telegram por `setWebhook` (com `secret_token`), WhatsApp no painel da Meta em *WhatsApp > Configuration*. Passo a passo em [sotaque-agents/docs/deploy.md](https://github.com/DaviAlcanfor/sotaque-agents/blob/main/docs/deploy.md).

## Documentação

| Documento | Conteúdo |
|---|---|
| [AGENTS.md](AGENTS.md) | Convenções do código Go |
| [ARCHITECTURE.md (agents)](https://github.com/DaviAlcanfor/sotaque-agents/blob/main/ARCHITECTURE.md) | Contrato HTTP entre gateways e tutor |
| [ADR 0008](https://github.com/DaviAlcanfor/sotaque-agents/blob/main/docs/decisions/0008-whatsapp-cloud-api.md) | Por que a Cloud API oficial da Meta |

## Licença

Código sob a licença MIT ([LICENSE](LICENSE)).

<div align="center">

Feito por [Davi Alcanfor](https://github.com/DaviAlcanfor)

</div>
