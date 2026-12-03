package whatsapp

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"slices"
	"strings"

	"github.com/DaviAlcanfor/sotaque-channels/internal/agent"
)

const (
	voiceUsage = "Use /voz on ou /voz off."
	voiceOn    = "🔊 Respostas por voz ligadas."
	voiceOff   = "🔇 Respostas por voz desligadas."
	errorReply = "Tive um problema agora 😕 Tente de novo em instantes."
)

// FormatReply aplica a formatação do WhatsApp (negrito com *, itálico com _).
func FormatReply(reply agent.Reply) string {
	var blocks []string
	if reply.Transcript != "" {
		blocks = append(blocks, "🎧 _Entendi:_ "+reply.Transcript)
	}
	if len(reply.Corrections) > 0 {
		lines := make([]string, len(reply.Corrections))
		for i, c := range reply.Corrections {
			lines[i] = fmt.Sprintf("• \"%s\" → \"*%s*\"\n  _%s_", c.Original, c.Corrected, c.ExplanationPT)
		}
		blocks = append(blocks, "✏️ *Correções*\n"+strings.Join(lines, "\n"))
	}
	blocks = append(blocks, reply.Text)
	return strings.Join(blocks, "\n\n")
}

func FormatProgress(p agent.Progress) string {
	alphabet := ""
	if p.AlphabetProgress != "" {
		alphabet = "Alfabeto: " + p.AlphabetProgress + "\n"
	}

	errorsBlock := "• nenhum erro registrado ainda"
	if len(p.MistakesByCategory) > 0 {
		// Mais frequente primeiro; empate pelo nome, para a ordem não variar.
		categories := slices.SortedFunc(maps.Keys(p.MistakesByCategory), func(a, b string) int {
			return cmp.Or(cmp.Compare(p.MistakesByCategory[b], p.MistakesByCategory[a]), cmp.Compare(a, b))
		})
		lines := make([]string, len(categories))
		for i, c := range categories {
			lines[i] = fmt.Sprintf("• %s: %d", c, p.MistakesByCategory[c])
		}
		errorsBlock = strings.Join(lines, "\n")
	}

	return fmt.Sprintf(
		"📈 *Seu progresso*\nIdioma: %s\n%sNível: %s\nStreak: %d dia(s) 🔥\n\n*Erros por categoria*\n%s\n\n🎯 Próximo objetivo: %s",
		p.LanguageLabel, alphabet, p.Level, p.StreakDays, errorsBlock, p.NextGoal,
	)
}

// Handler responde ao aluno: chama o agents e entrega pela Meta.
type Handler struct {
	meta  *Meta
	agent *agent.Client
	log   *slog.Logger
}

func NewHandler(meta *Meta, agentClient *agent.Client, log *slog.Logger) *Handler {
	return &Handler{meta: meta, agent: agentClient, log: log}
}

// Deliver manda as imagens primeiro: a pergunta do cartão e o fecho da lição vêm depois delas.
func (h *Handler) Deliver(ctx context.Context, to string, reply agent.Reply) error {
	for _, image := range reply.Images {
		if err := h.meta.SendImage(ctx, to, image); err != nil {
			return err
		}
	}
	if err := h.meta.SendText(ctx, to, FormatReply(reply)); err != nil {
		return err
	}
	for _, file := range reply.Files {
		if err := h.meta.SendFile(ctx, to, file); err != nil {
			return err
		}
	}
	if reply.AudioOGGB64 != "" {
		return h.meta.SendVoice(ctx, to, reply.AudioOGGB64)
	}
	return nil
}

// DeliverProactive entrega o que o aluno não pediu (missão, lembrete). Passadas 24h do último
// contato a Meta recusa texto livre: vai o template e o conteúdo é descartado.
//
// ponytail: sem fila. Para entregar o conteúdo quando o aluno responder, guardar um outbox no agents.
func (h *Handler) DeliverProactive(ctx context.Context, to string, reply agent.Reply) error {
	err := h.Deliver(ctx, to, reply)
	if errors.Is(err, ErrWindowClosed) {
		return h.meta.SendNudge(ctx, to)
	}
	return err
}

// Handle nunca falha para fora: roda em segundo plano, então um erro só vira log (sem o número).
func (h *Handler) Handle(ctx context.Context, m Message) {
	defer func() {
		if r := recover(); r != nil {
			h.log.Error("webhook: pânico ao responder", "panic", fmt.Sprint(r))
		}
	}()

	if err := h.dispatch(ctx, m); err != nil {
		h.log.Error("webhook: falha ao responder", "error", err.Error())
		if err := h.meta.SendText(ctx, m.From, errorReply); err != nil {
			h.log.Error("webhook: falha ao avisar o aluno", "error", err.Error())
		}
	}
}

func (h *Handler) dispatch(ctx context.Context, m Message) error {
	userID := CanonicalNumber(m.From)

	var reply agent.Reply
	var err error
	switch Classify(m) {
	case Text:
		text := strings.TrimSpace(m.Text.Body)
		if answer, ok, err := h.localCommand(ctx, userID, text); ok || err != nil {
			if err != nil {
				return err
			}
			return h.meta.SendText(ctx, m.From, answer)
		}
		reply, err = h.agent.SendText(ctx, userID, text)
	case Audio:
		audio, downloadErr := h.meta.Download(ctx, m.Audio.ID)
		if downloadErr != nil {
			return downloadErr
		}
		reply, err = h.agent.SendAudio(ctx, userID, audio)
	default:
		return nil
	}
	if err != nil {
		return err
	}
	return h.Deliver(ctx, m.From, reply)
}

// localCommand trata o que não passa pelo tutor (preferência e consulta).
func (h *Handler) localCommand(ctx context.Context, userID, text string) (string, bool, error) {
	parts := strings.Fields(strings.ToLower(text))
	if len(parts) == 0 {
		return "", false, nil
	}

	switch parts[0] {
	case "/progresso":
		progress, err := h.agent.Progress(ctx, userID)
		if err != nil {
			return "", true, err
		}
		return FormatProgress(progress), true, nil
	case "/voz":
		if len(parts) != 2 || (parts[1] != "on" && parts[1] != "off") {
			return voiceUsage, true, nil
		}
		enabled := parts[1] == "on"
		if err := h.agent.SetVoiceReplies(ctx, userID, enabled); err != nil {
			return "", true, err
		}
		if enabled {
			return voiceOn, true, nil
		}
		return voiceOff, true, nil
	}
	return "", false, nil
}
