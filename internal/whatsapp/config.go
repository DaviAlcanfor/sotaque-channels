package whatsapp

import (
	"cmp"
	"fmt"
	"strings"
)

// Config vem só de variáveis de ambiente (os mesmos nomes do gateway em Python).
type Config struct {
	AccessToken   string // META_ACCESS_TOKEN
	PhoneNumberID string // META_PHONE_NUMBER_ID
	AppSecret     string // META_APP_SECRET: valida o X-Hub-Signature-256
	VerifyToken   string // META_VERIFY_TOKEN: você inventa; o mesmo valor vai no painel do webhook
	GraphVersion  string // META_GRAPH_VERSION
	// Template aprovado usado fora da janela de 24h (missão, lembrete).
	NudgeTemplate string // META_NUDGE_TEMPLATE
	NudgeLanguage string // META_NUDGE_LANGUAGE
	// Allowlist: números (wa_id) separados por vírgula, já no formato canônico.
	AllowedNumbers map[string]bool // ALLOWED_NUMBERS
	AgentAPIURL    string          // AGENT_API_URL
	InternalAPIKey string          // INTERNAL_API_KEY: compartilhada com o agents
}

func LoadConfig(getenv func(string) string) (Config, error) {
	cfg := Config{
		AccessToken:    getenv("META_ACCESS_TOKEN"),
		PhoneNumberID:  getenv("META_PHONE_NUMBER_ID"),
		AppSecret:      getenv("META_APP_SECRET"),
		VerifyToken:    getenv("META_VERIFY_TOKEN"),
		GraphVersion:   cmp.Or(getenv("META_GRAPH_VERSION"), "v23.0"),
		NudgeTemplate:  cmp.Or(getenv("META_NUDGE_TEMPLATE"), "estudo_lembrete"),
		NudgeLanguage:  cmp.Or(getenv("META_NUDGE_LANGUAGE"), "pt_BR"),
		AllowedNumbers: map[string]bool{},
		AgentAPIURL:    strings.TrimRight(getenv("AGENT_API_URL"), "/"),
		InternalAPIKey: getenv("INTERNAL_API_KEY"),
	}
	for _, n := range strings.Split(getenv("ALLOWED_NUMBERS"), ",") {
		if n = strings.TrimSpace(n); n != "" {
			cfg.AllowedNumbers[CanonicalNumber(n)] = true
		}
	}

	required := map[string]string{
		"META_ACCESS_TOKEN": cfg.AccessToken, "META_PHONE_NUMBER_ID": cfg.PhoneNumberID,
		"META_APP_SECRET": cfg.AppSecret, "META_VERIFY_TOKEN": cfg.VerifyToken,
		"AGENT_API_URL": cfg.AgentAPIURL, "INTERNAL_API_KEY": cfg.InternalAPIKey,
	}
	for name, value := range required {
		if value == "" {
			return Config{}, fmt.Errorf("variável de ambiente obrigatória: %s", name)
		}
	}
	return cfg, nil
}
