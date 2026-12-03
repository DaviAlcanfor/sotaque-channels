# Uma imagem com os dois gateways; cada serviço do Railway escolhe qual sobe (railway.<canal>.json).
FROM golang:1.26-alpine AS build
WORKDIR /src
COPY go.mod ./
COPY cmd ./cmd
COPY internal ./internal
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/whatsapp ./cmd/whatsapp \
 && CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/telegram ./cmd/telegram

# Sem shell, sem root; traz os certificados para falar HTTPS com a Meta, o Telegram e o agents.
FROM gcr.io/distroless/static-debian12:nonroot
COPY --from=build /out/ /app/
CMD ["/app/whatsapp"]
