package provider

import (
	"crypto/sha256"
	"fmt"
)

type Endpoint struct {
	Provider   string `json:"provider"`
	Base       string `json:"base,omitempty"`
	Model      string `json:"model,omitempty"`
	Legacy     bool   `json:"legacyKey,omitempty"`
	OldConsole bool   `json:"oldConsole,omitempty"`
	TOSHost    string `json:"tosHost,omitempty"`
	Keyless    bool   `json:"keyless,omitempty"`
	Whisper    bool   `json:"whisper,omitempty"`
}

type Service struct {
	Endpoint
	Key      string `json:"-"`
	KeyError bool   `json:"-"`
}

func (s Service) Ready() bool {
	return !s.KeyError && (s.Key != "" || s.Local())
}

type Settings struct {
	ASR      Service             `json:"asr"`
	LLM      Service             `json:"llm"`
	AutoFill bool                `json:"autoFill"`
	Profiles map[string]Endpoint `json:"profiles,omitempty"`
}

func (s Settings) AutoFillEnabled() bool { return s.AutoFill && s.LLM.Ready() }

func (s Settings) Service(role Role) Service {
	if role == Language {
		return s.LLM
	}
	return s.ASR
}

func ProfileID(role Role, id string) string { return string(role) + "/" + id }

func (e Endpoint) Account(role Role) string {
	if e.Legacy && e.Provider == Bailian {
		return Bailian
	}
	id := ProfileID(role, e.Provider)
	if e.OldConsole {
		id += "/old-console"
	}
	address := e.Base
	if e.TOSHost != "" {
		address += "\n" + e.TOSHost
	}
	return fmt.Sprintf("%s/%x", id, sha256.Sum256([]byte(address)))
}

func (s Settings) Profile(role Role, id string) Endpoint {
	if svc := s.Service(role); svc.Provider == id {
		return svc.Endpoint
	}
	return s.Profiles[ProfileID(role, id)]
}
