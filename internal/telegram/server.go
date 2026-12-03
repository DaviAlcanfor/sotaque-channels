package telegram

import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"net/http"
	"strconv"
	"sync"
	"time"

	"github.com/DaviAlcanfor/sotaque-channels/internal/agent"
	"github.com/DaviAlcanfor/sotaque-channels/internal/dedup"
)

const (
	maxUpdateBody = 1 << 20
	handleTimeout = 3 * time.Minute
)

// Responder é o que o servidor precisa do Handler (os testes do servidor usam um falso).
type Responder interface {
	Handle(ctx context.Context, u Update)
	Deliver(ctx context.Context, chatID int64, reply agent.Reply) error
}

type Server struct {
	cfg       Config
	responder Responder
	dedup     *dedup.Deduplicator
	inFlight  sync.WaitGroup
}

func NewServer(cfg Config, responder Responder) *Server {
	return &Server{cfg: cfg, responder: responder, dedup: dedup.New()}
}

func (s *Server) Routes() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /health", func(w http.ResponseWriter, _ *http.Request) { writeStatus(w, "ok") })
	mux.HandleFunc("POST /webhooks/telegram", s.webhook)
	mux.HandleFunc("POST /outbound", s.outbound)
	return mux
}

// Wait bloqueia até as respostas em andamento terminarem.
func (s *Server) Wait() { s.inFlight.Wait() }

// Accept aplica a allowlist e o dedup e, se a atualização é nova, responde em segundo plano.
// O webhook e o polling local passam por aqui.
func (s *Server) Accept(u Update) string {
	if u.Message == nil || !s.cfg.AllowedChats[u.Message.Chat.ID] {
		return "ignored" // allowlist: só o dono do bot
	}
	if !s.dedup.FirstTime(strconv.FormatInt(u.UpdateID, 10)) {
		return "duplicate"
	}
	s.inFlight.Go(func() {
		ctx, cancel := context.WithTimeout(context.Background(), handleTimeout)
		defer cancel()
		s.responder.Handle(ctx, u)
	})
	return "accepted"
}

func (s *Server) webhook(w http.ResponseWriter, r *http.Request) {
	if s.cfg.WebhookSecret == "" || !sameSecret(r.Header.Get("X-Telegram-Bot-Api-Secret-Token"), s.cfg.WebhookSecret) {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}
	var u Update
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxUpdateBody)).Decode(&u); err != nil {
		http.Error(w, "invalid update", http.StatusUnprocessableEntity)
		return
	}
	// Responde 200 já e processa depois, para o Telegram não reenviar.
	writeStatus(w, s.Accept(u))
}

// outbound recebe do agents uma mensagem proativa (missão, lembrete), só para a allowlist.
func (s *Server) outbound(w http.ResponseWriter, r *http.Request) {
	if !sameSecret(r.Header.Get("X-Internal-Key"), s.cfg.InternalAPIKey) {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}
	var body struct {
		UserID string      `json:"user_id"`
		Reply  agent.Reply `json:"reply"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 25<<20)).Decode(&body); err != nil {
		http.Error(w, "invalid payload", http.StatusUnprocessableEntity)
		return
	}
	chatID, ok := ChatIDOf(body.UserID)
	if !ok || !s.cfg.AllowedChats[chatID] {
		http.Error(w, "recipient not in allowlist", http.StatusForbidden)
		return
	}
	if err := s.responder.Deliver(r.Context(), chatID, body.Reply); err != nil {
		http.Error(w, "delivery failed", http.StatusBadGateway)
		return
	}
	writeStatus(w, "sent")
}

func sameSecret(received, expected string) bool {
	return received != "" && subtle.ConstantTimeCompare([]byte(received), []byte(expected)) == 1
}

func writeStatus(w http.ResponseWriter, status string) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]string{"status": status})
}
