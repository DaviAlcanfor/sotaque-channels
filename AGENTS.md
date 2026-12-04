# AGENTS.md

## Projeto
Gateways do Sotaque (tutor de idiomas A1–B2 para brasileiros) para WhatsApp e Telegram. Eles só
traduzem formatos: recebem do canal, chamam o `sotaque-agents` e entregam a resposta. Nenhuma regra
pedagógica mora aqui.

Escritos em Go. A versão anterior em Python (FastAPI) saiu do repositório; está na tag
`python-gateways` (`git checkout python-gateways`) caso precise voltar enquanto o Go não está no ar.

| Canal | Código | Estado |
|---|---|---|
| WhatsApp | `cmd/whatsapp`, `internal/whatsapp` | Paridade de testes com o Python; falta o deploy |
| Telegram | `cmd/telegram`, `internal/telegram` | Paridade de testes com o Python; falta o deploy |

## Regras (Go)
- Go 1.26, só biblioteca padrão. Dependência nova só com problema concreto, e o motivo no PR.
- `cmd/<canal>/main.go` só monta e sobe. Lógica em `internal/<canal>/`; o que dois canais usam vai
  para `internal/<pacote>` (`agent`, `dedup`). Testes falam HTTP com `internal/fakehttp`.
- O contrato com o agents mora em `internal/agent`, espelho de `schemas/conversation.py` de lá:
  mudou lá, muda aqui no mesmo dia.
- Configuração só por variável de ambiente (`LoadConfig(os.Getenv)`), com os mesmos nomes da versão em Python.
- O webhook responde 200 na hora e processa numa goroutine com contexto próprio; o desligamento
  espera as respostas em andamento (`Server.Wait`).
- Erro sobe com `return err`; só quem roda em segundo plano (`Handler.Handle`) loga e avisa o aluno.
- Interface só onde há um segundo implementador de verdade (o `Responder` tem o falso dos testes).
- Testes com `httptest` no lugar da Meta, do Telegram e do agents. Nada de mock de função.
- Segredos só por variável de ambiente. Nunca logue token, número de telefone, chatId, texto nem
  áudio do aluno: logs com `slog`, sem esses campos.
- Nunca mande mensagem proativa para número fora da allowlist.

## Comandos (na raiz)
- Testes: `go test -race ./...`
- Checagem: `gofmt -l .` (tem que sair vazio) e `go vet ./...`
- Rodar: `go run ./cmd/whatsapp` ou `go run ./cmd/telegram -poll` (teste local), com as variáveis
  listadas em `internal/<canal>/config.go`
- Deploy: `Dockerfile` (uma imagem, os dois binários) e `railway.<canal>.json` (qual binário sobe)

## Antes de terminar uma mudança
`gofmt`, `go vet` e `go test -race ./...` limpos. Mudou comportamento: teste novo que falha sem a mudança.
