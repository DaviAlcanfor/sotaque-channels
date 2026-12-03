// Comando whatsapp: o gateway da WhatsApp Cloud API.
package main

import (
	"cmp"
	"context"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/DaviAlcanfor/sotaque-channels/internal/agent"
	"github.com/DaviAlcanfor/sotaque-channels/internal/whatsapp"
)

func main() {
	log := slog.New(slog.NewJSONHandler(os.Stdout, nil))
	if err := run(log); err != nil {
		log.Error("whatsapp-gateway parou", "error", err.Error())
		os.Exit(1)
	}
}

func run(log *slog.Logger) error {
	cfg, err := whatsapp.LoadConfig(os.Getenv)
	if err != nil {
		return err
	}

	httpClient := &http.Client{} // cada chamada leva o próprio timeout pelo contexto
	handler := whatsapp.NewHandler(
		whatsapp.NewMeta(httpClient, whatsapp.GraphURL, cfg),
		agent.New(httpClient, cfg.AgentAPIURL, cfg.InternalAPIKey),
		log,
	)
	server := whatsapp.NewServer(cfg, handler)

	addr := ":" + cmp.Or(os.Getenv("PORT"), "8080")
	srv := &http.Server{Addr: addr, Handler: server.Routes(), ReadHeaderTimeout: 10 * time.Second}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	go func() {
		<-ctx.Done()
		shutdown, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		_ = srv.Shutdown(shutdown)
	}()

	log.Info("whatsapp-gateway no ar", "addr", addr)
	if err := srv.ListenAndServe(); !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	server.Wait() // termina as respostas que já estavam em andamento
	return nil
}
