// Comando telegram: o gateway da Bot API. Em produção recebe por webhook; com -poll, busca as
// mensagens do PC (long polling), sem precisar de URL pública.
package main

import (
	"cmp"
	"context"
	"errors"
	"flag"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/DaviAlcanfor/sotaque-channels/internal/agent"
	"github.com/DaviAlcanfor/sotaque-channels/internal/telegram"
)

func main() {
	poll := flag.Bool("poll", false, "busca as mensagens por long polling (teste local, sem webhook)")
	flag.Parse()

	log := slog.New(slog.NewJSONHandler(os.Stdout, nil))
	if err := run(log, *poll); err != nil {
		log.Error("telegram-gateway parou", "error", err.Error())
		os.Exit(1)
	}
}

func run(log *slog.Logger, poll bool) error {
	cfg, err := telegram.LoadConfig(os.Getenv)
	if err != nil {
		return err
	}

	httpClient := &http.Client{} // cada chamada leva o próprio timeout pelo contexto
	bot := telegram.NewBot(httpClient, cfg.APIURL, cfg.BotToken)
	handler := telegram.NewHandler(bot, agent.New(httpClient, cfg.AgentAPIURL, cfg.InternalAPIKey), log)
	server := telegram.NewServer(cfg, handler)

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	defer server.Wait() // termina as respostas que já estavam em andamento

	if poll {
		return pollUpdates(ctx, log, bot, server)
	}
	if cfg.WebhookSecret == "" {
		return errors.New("variável de ambiente obrigatória no webhook: TELEGRAM_WEBHOOK_SECRET")
	}

	addr := ":" + cmp.Or(os.Getenv("PORT"), "8080")
	srv := &http.Server{Addr: addr, Handler: server.Routes(), ReadHeaderTimeout: 10 * time.Second}
	go func() {
		<-ctx.Done()
		shutdown, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		_ = srv.Shutdown(shutdown)
	}()

	log.Info("telegram-gateway no ar (webhook)", "addr", addr)
	if err := srv.ListenAndServe(); !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}

func pollUpdates(ctx context.Context, log *slog.Logger, bot *telegram.Bot, server *telegram.Server) error {
	if err := bot.DeleteWebhook(ctx); err != nil {
		return err
	}
	log.Info("telegram-gateway buscando mensagens (Ctrl+C para parar)")

	var offset int64
	for ctx.Err() == nil {
		updates, err := bot.Updates(ctx, offset)
		if err != nil {
			if ctx.Err() == nil {
				log.Warn("getUpdates falhou; tentando de novo", "error", err.Error())
				time.Sleep(3 * time.Second)
			}
			continue
		}
		for _, u := range updates {
			offset = u.UpdateID + 1
			server.Accept(u)
		}
	}
	return nil
}
