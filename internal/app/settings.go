package app

import (
	"cmp"
	"database/sql"
	"errors"
	"strings"

	"local/lecturewave/internal/provider"
)

// Old desktop installations have one "bailian" entry in the keychain. The
// earlier web workspace can also contain a key, read only during migration.
type legacySettings struct {
	APIKey          string `json:"apiKey,omitempty"`
	APIBase         string `json:"apiBase,omitempty"`
	SuggestionModel string `json:"suggestionModel,omitempty"`
	AutoFill        bool   `json:"autoFill,omitempty"`
}

type credentialStore interface {
	ReadKey(account string) (string, error)
	SaveKey(account, key string) error
}

// Keep system credential I/O out of the polling loop. A failed read is
// isolated to its own connection, so it cannot block the other service.
func (a *App) loadServiceLocked(role provider.Role, endpoint provider.Endpoint) provider.Service {
	e, err := provider.Normalize(role, endpoint)
	if err != nil {
		return provider.Service{Endpoint: endpoint, KeyError: true}
	}
	s := provider.Service{Endpoint: e}
	if e.Provider == provider.Disabled || e.Keyless || a.vault == nil {
		return s
	}
	account := e.Account(role)
	key, ok := a.keys[account]
	if !ok {
		key, err = a.vault.ReadKey(account)
		if err != nil {
			s.KeyError = true
			return s
		}
		if a.keys == nil {
			a.keys = make(map[string]string)
		}
		a.keys[account] = key
	}
	s.Key = key
	if e.Provider == provider.VolcEngine && key != "" && s.ValidateKey() != nil {
		s.Key, s.KeyError = "", true
	}
	return s
}

func (a *App) settings() (provider.Settings, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.settingsLocked()
}

func (a *App) settingsLocked() (provider.Settings, error) {
	s, err := get[provider.Settings](a.db, "settings", 2)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return s, err
	}
	if s.ASR.Provider == "" && s.LLM.Provider == "" {
		var old legacySettings
		if err == nil {
			old, err = get[legacySettings](a.db, "settings", 2)
			if err != nil {
				return s, err
			}
		}
		// Keep both references to the original key until the corresponding
		// role is assigned a new one. Never copy it to a different host.
		s.ASR.Endpoint = provider.Endpoint{Provider: provider.Bailian, Base: old.APIBase, Model: provider.BailianASRModel, Legacy: true}
		s.LLM.Endpoint = provider.Endpoint{Provider: provider.Bailian, Base: old.APIBase, Model: cmp.Or(old.SuggestionModel, provider.BailianLanguageModel), Legacy: true}
	}
	// Older development builds sent audio directly. A storage-backed
	// connection needs explicit setup, never inherit its token or queue.
	if s.ASR.Provider == provider.VolcEngine && !s.ASR.VolcStandard() {
		s.ASR = provider.Service{Endpoint: provider.Find(provider.Speech, provider.VolcEngine).Defaults()}
	} else {
		s.ASR = a.loadServiceLocked(provider.Speech, s.ASR.Endpoint)
	}
	if id := provider.ProfileID(provider.Speech, provider.VolcEngine); !s.Profiles[id].VolcStandard() {
		delete(s.Profiles, id)
	}
	s.LLM = a.loadServiceLocked(provider.Language, s.LLM.Endpoint)
	return s, nil
}

// Connection is safe to retain in the UI. It never contains a saved key.
type connectionView struct {
	provider.Endpoint
	Ready, KeyError bool
}

type Connection struct {
	ASR, LLM connectionView
	AutoFill bool
	Profiles map[string]provider.Endpoint
}

func publicSettings(s provider.Settings) Connection {
	view := func(s provider.Service) connectionView { return connectionView{s.Endpoint, s.Ready(), s.KeyError} }
	return Connection{ASR: view(s.ASR), LLM: view(s.LLM), AutoFill: s.AutoFillEnabled(), Profiles: s.Profiles}
}

func (c Connection) view(role provider.Role) connectionView {
	if role == provider.Language {
		return c.LLM
	}
	return c.ASR
}

type serviceInput struct {
	Role provider.Role
	provider.Endpoint
	Key      string `json:"-"`
	AutoFill bool
}

func (a *App) resolveLocked(input serviceInput, saved provider.Settings) (provider.Service, error) {
	input.Legacy = false
	input.Keyless = false
	e, err := provider.Normalize(input.Role, input.Endpoint)
	if err != nil {
		return provider.Service{}, err
	}
	s := provider.Service{Endpoint: e, Key: strings.TrimSpace(input.Key)}
	if s.Provider == provider.Disabled {
		return provider.Service{Endpoint: e}, nil
	}
	if s.Key == "" {
		previous := saved.Profile(input.Role, e.Provider)
		if previous.Base == e.Base && previous.Provider == e.Provider && previous.OldConsole == e.OldConsole && previous.TOSHost == e.TOSHost {
			e.Legacy, e.Keyless = previous.Legacy, previous.Keyless
			s = a.loadServiceLocked(input.Role, e)
			if s.KeyError {
				return provider.Service{}, errors.New("无法读取系统凭据，请重新填写 API Key。")
			}
		}
	}
	// An explicitly keyless local endpoint must stay keyless across restarts.
	// A previous connection on the same loopback port may have used a token.
	s.Keyless = s.Local() && s.Key == ""
	return s, s.ValidateKey()
}

func (a *App) resolveService(input serviceInput) (provider.Service, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	old, err := a.settingsLocked()
	if err != nil {
		return provider.Service{}, err
	}
	return a.resolveLocked(input, old)
}

// Save only the active pane. Changing providers retains the last endpoint
// for each role and provider, including the original Bailian workspace.
func (a *App) saveService(input serviceInput) (Connection, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	s, err := a.settingsLocked()
	if err != nil {
		return Connection{}, err
	}
	value, err := a.resolveLocked(input, s)
	if err != nil {
		return Connection{}, err
	}
	previous := s.Service(input.Role)
	if s.Profiles == nil {
		s.Profiles = make(map[string]provider.Endpoint)
	}
	if previous.Provider != value.Provider && previous.Ready() {
		s.Profiles[provider.ProfileID(input.Role, previous.Provider)] = previous.Endpoint
	}
	delete(s.Profiles, provider.ProfileID(input.Role, value.Provider))
	if input.Role == provider.Speech {
		s.ASR = value
	} else {
		s.LLM = value
		s.AutoFill = input.AutoFill && value.Ready()
	}
	tx, err := a.db.Begin()
	if err != nil {
		return Connection{}, err
	}
	defer tx.Rollback()
	if err = put(tx, "settings", 2, s); err != nil {
		return Connection{}, err
	}
	if strings.TrimSpace(input.Key) != "" && value.Key != "" {
		account := value.Account(input.Role)
		if a.vault == nil || a.vault.SaveKey(account, value.Key) != nil {
			return Connection{}, errors.New("无法将 API Key 写入系统凭据库，请检查访问权限。")
		}
		if a.keys == nil {
			a.keys = make(map[string]string)
		}
		a.keys[account] = value.Key
	}
	if err = tx.Commit(); err != nil {
		return Connection{}, err
	}
	a.notifyWorker()
	return publicSettings(s), nil
}
