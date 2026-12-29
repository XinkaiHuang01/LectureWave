package app

import (
	"errors"
	"strings"
	"testing"

	"local/lecturewave/internal/provider"
)

// A per-test credential store makes it impossible for the offline suite to
// read or modify real Keychain or Windows Credential Manager entries.
type testCredentials map[string]string

func (v testCredentials) ReadKey(account string) (string, error) { return v[account], nil }
func (v testCredentials) SaveKey(account, key string) error      { v[account] = key; return nil }

func savePreset(t *testing.T, a *App, role provider.Role, id, key string) Connection {
	t.Helper()
	view, err := a.saveService(serviceInput{Role: role, Endpoint: provider.Find(role, id).Defaults(), Key: key})
	if err != nil {
		t.Fatal(err)
	}
	return view
}

func currentSettings(t *testing.T, a *App) provider.Settings {
	t.Helper()
	s, err := a.settings()
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func TestIndependentServiceCredentials(t *testing.T) {
	a, _ := recoveryApp(t, nil)
	vault := testCredentials{}
	a.vault, a.keys = vault, nil
	view := savePreset(t, a, provider.Speech, provider.Groq, "speech-token")
	if !view.ASR.Ready || view.LLM.Ready || view.AutoFill {
		t.Fatal("configuring speech enabled the language service")
	}
	input := serviceInput{Role: provider.Language, Endpoint: provider.Find(provider.Language, provider.Groq).Defaults(), AutoFill: true}
	if _, err := a.saveService(input); err == nil {
		t.Fatal("speech key was reused for the same vendor's language service")
	}
	input.Key = "language-token"
	view, err := a.saveService(input)
	if err != nil || !view.AutoFill || !view.LLM.Ready || !view.ASR.Ready {
		t.Fatal("save LLM", err)
	}
	// Re-open the settings without relying on in-memory credentials.
	a.keys = nil
	s := currentSettings(t, a)
	if s.LLM.Key != input.Key || s.ASR.Key != "speech-token" || len(vault) != 2 || !s.AutoFillEnabled() {
		t.Fatal("the two credentials were not restored independently")
	}
	var raw string
	if err := a.db.QueryRow("SELECT record FROM settings WHERE id=2").Scan(&raw); err != nil {
		t.Fatal(err)
	}
	for _, data := range []string{raw, provider.MustJSON(view), provider.MustJSON(s)} {
		if strings.Contains(data, "-token") || strings.Contains(data, "apiKey") {
			t.Fatal("credential copied outside the credential store")
		}
	}
	savePreset(t, a, provider.Speech, provider.Deepgram, "deepgram-token")
	view = savePreset(t, a, provider.Speech, provider.Groq, "")
	if !view.AutoFill || view.LLM.Provider != provider.Groq || currentSettings(t, a).ASR.Key != "speech-token" {
		t.Fatal("reselecting a provider lost the previous credentials")
	}
	view = savePreset(t, a, provider.Language, provider.Disabled, "")
	if view.LLM.Ready || view.AutoFill || !view.ASR.Ready {
		t.Fatal("disabling the LLM also disabled speech")
	}
	savePreset(t, a, provider.Language, provider.Groq, "")
	if currentSettings(t, a).LLM.Key != "language-token" {
		t.Fatal("turning off the model destroyed the saved key")
	}
}

func TestLegacySharedKeyCanBeSplit(t *testing.T) {
	for _, role := range []provider.Role{provider.Speech, provider.Language} {
		t.Run(string(role), func(t *testing.T) {
			a, _ := recoveryApp(t, nil)
			vault := testCredentials{provider.Bailian: "sk-ws-previous"}
			a.vault, a.keys = vault, nil
			const host = "https://test.cn-beijing.maas.aliyuncs.com"
			err := put(a.db, "settings", 2, legacySettings{APIBase: host + "/compatible-mode/v1", SuggestionModel: "qwen-custom", AutoFill: true})
			if err != nil {
				t.Fatal(err)
			}
			old := currentSettings(t, a)
			if old.ASR.Key != vault[provider.Bailian] || old.LLM.Key != vault[provider.Bailian] || old.ASR.Base != host+"/api/v1" || old.LLM.Model != "qwen-custom" || !old.AutoFillEnabled() {
				t.Fatal("original workspace settings lost")
			}
			updated := old.Service(role)
			if _, err := a.saveService(serviceInput{Role: role, Endpoint: updated.Endpoint, Key: "sk-new-split", AutoFill: true}); err != nil {
				t.Fatal(err)
			}
			a.keys = nil
			next := currentSettings(t, a)
			if next.Service(role).Key != "sk-new-split" || next.Service(role).Legacy || next.LLM.Model != "qwen-custom" || !next.AutoFill {
				t.Fatal("replacement failed")
			}
			other := provider.Speech
			if role == provider.Speech {
				other = provider.Language
			}
			if !next.Service(other).Legacy || next.Service(other).Key != "sk-ws-previous" || vault[provider.Bailian] != "sk-ws-previous" {
				t.Fatal("overwrote original shared key")
			}
			changed := updated.Endpoint
			changed.Base = "https://elsewhere.cn-beijing.maas.aliyuncs.com"
			if _, err := a.resolveService(serviceInput{Role: role, Endpoint: changed}); err == nil {
				t.Fatal("silent reuse at new workspace")
			}
		})
	}
}

func TestCustomEndpointIsolation(t *testing.T) {
	a, _ := recoveryApp(t, nil)
	original := provider.Endpoint{Provider: provider.Compatible, Base: "https://STT.example:8443/openai/v1/", Model: "local/large-v3"}
	view, err := a.saveService(serviceInput{Role: provider.Speech, Endpoint: original, Key: "custom-key"})
	if err != nil || view.ASR.Base != "https://stt.example:8443/openai/v1" {
		t.Fatal("custom endpoint", err)
	}
	if _, err := a.resolveService(serviceInput{Role: provider.Language, Endpoint: original}); err == nil {
		t.Fatal("model list would get the audio credential")
	}
	for _, base := range []string{"https://stt.example:8443/other/v1", "https://other.example/v1", "https://stt.example:443/openai/v1"} {
		changed := original
		changed.Base = base
		if _, err := a.saveService(serviceInput{Role: provider.Speech, Endpoint: changed}); err == nil {
			t.Fatal("blank key accepted for a different endpoint")
		}
	}
	for _, base := range []string{"", "/v1", "http://remote.example/v1", "https://user:key@remote.example/v1", "https://remote.example/v1?token=secret", "https://remote.example/v1#key", "https://remote.example/a/../v1", "https://remote.example:bad/v1", "https://remote.example:65536/v1", "https://remote.example/%2e%2e/v1", "https://remote.example/v1/audio/transcriptions", "https://remote.example/v1/chat/completions", "http://localhost.example/v1"} {
		if _, err := provider.CustomBase(base); err == nil {
			t.Errorf("accepted %q", base)
		}
	}
	for _, base := range []string{"http://127.0.0.1:9090/v1", "http://[::1]:8000", "http://localhost:11434/v1"} {
		config, err := a.resolveService(serviceInput{Role: provider.Speech, Endpoint: provider.Endpoint{Provider: provider.Compatible, Base: base, Model: "local-model"}})
		if err != nil || !config.Ready() || config.Key != "" {
			t.Errorf("keyless loopback %s: %v", base, err)
		}
	}
	for _, id := range []string{provider.Bailian, provider.Tencent, provider.VolcEngine, provider.SiliconFlow, provider.OpenAI, provider.Groq, provider.Deepgram, provider.Azure, provider.AssemblyAI, "invalid"} {
		if _, err := provider.Normalize(provider.Speech, provider.Endpoint{Provider: id, Base: "https://other.example/v1"}); err == nil {
			t.Error("overrode fixed host", id)
		}
	}
	if currentSettings(t, a).ASR.Key != "custom-key" {
		t.Fatal("invalid save replaced credentials")
	}
}

type failedCredentialStore struct {
	testCredentials
	blocked string
}

func (v failedCredentialStore) ReadKey(account string) (string, error) {
	if v.blocked == account {
		return "", errors.New("unavailable")
	}
	return v.testCredentials.ReadKey(account)
}

func (v failedCredentialStore) SaveKey(account, key string) error {
	return errors.New("confidential " + key)
}

func TestCredentialFailureDoesNotBlockOtherService(t *testing.T) {
	a, _ := recoveryApp(t, nil)
	view := savePreset(t, a, provider.Speech, provider.Groq, "groq-key")
	view = savePreset(t, a, provider.Language, provider.DeepSeek, "deepseek-key")
	a.vault = failedCredentialStore{a.vault.(testCredentials), view.LLM.Account(provider.Language)}
	a.keys = nil
	s := currentSettings(t, a)
	if s.LLM.Ready() || !s.LLM.KeyError || !s.ASR.Ready() {
		t.Fatal("keychain access error spread to another service")
	}
	_, err := a.saveService(serviceInput{Role: provider.Speech, Endpoint: provider.Find(provider.Speech, provider.Deepgram).Defaults(), Key: "new-confidential-key"})
	if err == nil || strings.Contains(err.Error(), "confidential") {
		t.Fatal("keychain write error leaked")
	}
	if got := currentSettings(t, a); got.ASR.Provider != provider.Groq || got.ASR.Key != "groq-key" {
		t.Fatal("credential write failure changed saved settings")
	}
}

func TestLLMOnlyDoesNotEnableTranscription(t *testing.T) {
	a, _ := recoveryApp(t, nil)
	a.vault, a.keys = testCredentials{}, nil
	view := savePreset(t, a, provider.Language, provider.DeepSeek, "model-only")
	if view.ASR.Ready || !view.LLM.Ready {
		t.Fatal("LLM-only connection")
	}
	if _, err := a.addJob("testdata/synthetic.m4a", "12345678-1234-1234-1234-123456789abc", "", ""); err == nil || !strings.Contains(err.Error(), "音频转写") {
		t.Fatal("model key allowed audio upload")
	}
}
