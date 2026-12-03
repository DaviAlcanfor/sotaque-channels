package whatsapp

import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"io"
	"net/http"
	"sync"
	"time"

	"github.com/DaviAlcanfor/sotaque-channels/internal/agent"
	"github.com/DaviAlcanfor/sotaque-channels/internal/dedup"
)

const (
	maxWebhookBody = 1 << 20 // a Meta manda JSON pequeno; o áudio vem por media id
	handleTimeout  = 3 * time.Minute
)

// Responder é o que o servidor precisa do Handler (os testes do servidor usam um falso).
type Responder interface {
	Handle(ctx context.Context, m Message)
	DeliverProactive(ctx context.Context, to string, reply agent.Reply) error
}

type Server struct {
	cfg       Config
	responder Responder
	dedup     *dedup.Deduplicator
	// Mensagens sendo respondidas em segundo plano; o desligamento espera por elas.
	inFlight sync.WaitGroup
}

func NewServer(cfg Config, responder Responder) *Server {
	return &Server{cfg: cfg, responder: responder, dedup: dedup.New()}
}

func (s *Server) Routes() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /health", func(w http.ResponseWriter, _ *http.Request) { writeStatus(w, "ok") })
	mux.HandleFunc("GET /webhooks/whatsapp", s.verify)
	mux.HandleFunc("POST /webhooks/whatsapp", s.webhook)
	mux.HandleFunc("POST /outbound", s.outbound)
	return mux
}

// Wait bloqueia até as respostas em andamento terminarem (desligamento sem perder mensagem).
func (s *Server) Wait() { s.inFlight.Wait() }

// verify é o handshake que a Meta faz ao cadastrar a URL do webhook.
func (s *Server) verify(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	if q.Get("hub.mode") != "subscribe" || !sameSecret(q.Get("hub.verify_token"), s.cfg.VerifyToken) {
		http.Error(w, "forbidden", http.StatusForbidden)
		return
	}
	w.Header().Set("Content-Type", "text/plain")
	_, _ = io.WriteString(w, q.Get("hub.challenge"))
}

func (s *Server) webhook(w http.ResponseWriter, r *http.Request) {
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxWebhookBody))
	if err != nil {
		http.Error(w, "body too large", http.StatusRequestEntityTooLarge)
		return
	}
	if !ValidSignature(s.cfg.AppSecret, body, r.Header.Get("X-Hub-Signature-256")) {
		http.Error(w, "invalid signature", http.StatusUnauthorized)
		return
	}
	var payload Payload
	if err := json.Unmarshal(body, &payload); err != nil {
		http.Error(w, "invalid payload", http.StatusBadRequest)
		return
	}

	accepted := 0
	for _, m := range payload.Messages() {
		if !s.cfg.AllowedNumbers[CanonicalNumber(m.From)] {
			continue // allowlist: protege a cota e o número
		}
		if !s.dedup.FirstTime(m.ID) {
			continue // a Meta reenvia quando demoramos a responder 200
		}
		// Responde 200 já e processa depois, para a Meta não reenviar. Contexto próprio: o da
		// requisição acaba assim que o 200 sai.
		s.inFlight.Go(func() {
			ctx, cancel := context.WithTimeout(context.Background(), handleTimeout)
			defer cancel()
			s.responder.Handle(ctx, m)
		})
		accepted++
	}

	if accepted > 0 {
		writeStatus(w, "accepted")
	} else {
		writeStatus(w, "ignored")
	}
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
	if !s.cfg.AllowedNumbers[CanonicalNumber(body.UserID)] {
		http.Error(w, "recipient not in allowlist", http.StatusForbidden)
		return
	}
	if err := s.responder.DeliverProactive(r.Context(), body.UserID, body.Reply); err != nil {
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
