package app

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/google/uuid"

	"local/lecturewave/internal/lecture"
	"local/lecturewave/internal/provider"
)

func TestLanguageProviders(t *testing.T) {
	for _, tc := range []struct{ id, host, base string }{
		{provider.DeepSeek, "api.deepseek.com", ""},
		{provider.Groq, "api.groq.com", "/openai/v1"},
		{provider.SiliconFlow, "api.siliconflow.cn", "/v1"},
		{provider.OpenAI, "api.openai.com", "/v1"},
		{provider.Compatible, "llm.example", "/enterprise/v1"},
	} {
		t.Run(tc.id, func(t *testing.T) {
			endpoint := provider.Find(provider.Language, tc.id).Defaults()
			if tc.id == provider.Compatible {
				endpoint.Base = "https://" + tc.host + tc.base
				endpoint.Model = "local/chat:latest"
			}
			calls := 0
			a, _ := recoveryApp(t, func(r *http.Request) (*http.Response, error) {
				if r.URL.Host != tc.host || r.Header.Get("Authorization") != "Bearer language-only" || r.URL.RawQuery != "" {
					t.Fatal("wrong model host or credentials")
				}
				calls++
				if r.Method == "GET" && r.URL.Path == tc.base+"/models" {
					return jsonResponse(200, `{"data":[{"id":"`+endpoint.Model+`"},{"id":"`+endpoint.Model+`"},{"id":"invalid name"}]}`), nil
				}
				if r.Method != "POST" || r.URL.Path != tc.base+"/chat/completions" {
					t.Fatal("incorrect chat path", r.URL.Path)
				}
				var body struct {
					Model          string
					Format         struct{ Type string } `json:"response_format"`
					Thinking       struct{ Type string }
					EnableThinking *bool `json:"enable_thinking"`
					MaxTokens      int   `json:"max_tokens"`
					Completion     int   `json:"max_completion_tokens"`
					Messages       []struct{ Content, Role string }
				}
				if json.NewDecoder(r.Body).Decode(&body) != nil || body.Model != endpoint.Model || body.Format.Type != "json_object" || len(body.Messages) != 2 || body.Messages[1].Content != `{"course":"电路"}` {
					t.Fatal("incorrect structured chat request")
				}
				if tc.id == provider.OpenAI || tc.id == provider.Groq {
					if body.Completion != 600 || body.MaxTokens != 0 {
						t.Fatal("token format")
					}
				} else if body.MaxTokens != 600 || body.Completion != 0 {
					t.Fatal("token format")
				}
				if (tc.id == provider.DeepSeek) != (body.Thinking.Type == "disabled") || (tc.id == provider.SiliconFlow) != (body.EnableThinking != nil && !*body.EnableThinking) {
					t.Fatal("vendor-specific parameters crossed services")
				}
				return suggestionReply("电路", "电阻"), nil
			})
			savePreset(t, a, provider.Speech, provider.Groq, "audio-only")
			if _, err := a.saveService(serviceInput{Role: provider.Language, Endpoint: endpoint, Key: "language-only", AutoFill: true}); err != nil {
				t.Fatal(err)
			}
			cfg := currentSettings(t, a)
			if _, err := provider.Check(a.ctx, provider.Language, cfg.LLM); err != nil {
				t.Fatal(err)
			}
			out, err := provider.Suggest(a.ctx, cfg, map[string]string{"course": "电路"})
			if err != nil || out.Course != "电路" || len(out.Terms) != 2 || calls != 2 {
				t.Fatal("language request", err)
			}
		})
	}
}

// Exercise both APIs over actual HTTP in separate loopback servers. This
// covers saved endpoint prefixes, multipart parsing and both model features.
func TestIndependentHTTPDestinations(t *testing.T) {
	var speechCalls, modelCalls atomic.Int32
	speechServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		speechCalls.Add(1)
		if r.Header.Get("Authorization") != "Bearer speech-secret" || r.Method != "POST" || r.URL.Path != "/asr/v1/audio/transcriptions" {
			t.Error("unexpected request at audio server")
		}
		if err := r.ParseMultipartForm(1 << 20); err != nil {
			t.Error("unable to read file form", err)
			w.WriteHeader(400)
			return
		}
		defer r.MultipartForm.RemoveAll()
		files := r.MultipartForm.File["file"]
		if len(files) != 1 || files[0].Filename != "lecture.mp3" || files[0].Size < 300 || r.FormValue("model") != "asr-test" || r.FormValue("prompt") != "" || len(r.MultipartForm.Value) != 1 {
			t.Error("unexpected form or unnecessary metadata")
		}
		io.WriteString(w, `{"text":"合成录音中讲述了电阻和电流。"}`)
	}))
	defer speechServer.Close()
	modelServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		modelCalls.Add(1)
		if r.Header.Get("Authorization") != "Bearer model-secret" || r.Method != "POST" || r.URL.Path != "/language/v1/chat/completions" {
			t.Error("unexpected request at model server")
		}
		var body struct {
			Model    string
			Messages []struct{ Content string }
		}
		if json.NewDecoder(r.Body).Decode(&body) != nil || body.Model != "model-test" || len(body.Messages) != 2 {
			t.Error("not a chat request")
			w.WriteHeader(400)
			return
		}
		content := body.Messages[1].Content
		var reply string
		switch {
		case content == `{"course":"电路原理"}`:
			reply = `{"course":"电路原理","terms":["电阻"]}`
		case strings.Contains(content, "合成录音中讲述了电阻和电流"):
			reply = `{"edits":[],"fillers":[]}`
		default:
			t.Error("unexpected LLM payload")
		}
		fmt.Fprintf(w, `{"choices":[{"message":{"content":%s},"finish_reason":"stop"}]}`, provider.MustJSON(reply))
	}))
	defer modelServer.Close()
	real := provider.HTTPClient
	a, _ := recoveryApp(t, nil)
	provider.HTTPClient = real
	a.vault, a.keys = testCredentials{}, nil
	if _, err := a.saveService(serviceInput{Role: provider.Speech, Endpoint: provider.Endpoint{Provider: provider.Compatible, Base: speechServer.URL + "/asr/v1", Model: "asr-test"}, Key: "speech-secret"}); err != nil {
		t.Fatal(err)
	}
	if _, err := a.saveService(serviceInput{Role: provider.Language, Endpoint: provider.Endpoint{Provider: provider.Compatible, Base: modelServer.URL + "/language/v1", Model: "model-test"}, Key: "model-secret", AutoFill: true}); err != nil {
		t.Fatal(err)
	}
	a.keys = nil
	cfg := currentSettings(t, a)
	terms, err := provider.Suggest(a.ctx, cfg, map[string]string{"course": "电路原理"})
	if err != nil || len(terms.Terms) != 1 {
		t.Fatal("autofill", err)
	}
	j := fixtureJob(t, a, terms.Terms[0])
	a.prepare(j, cfg)
	j = storedJob(t, a, j.ID)
	if j.State != "done" || j.Subtitles || speechCalls.Load() != 1 || modelCalls.Load() != 1 {
		t.Fatal(j.State, j.Message)
	}
	// The model needs no audio credential, even when proofreading a past job.
	delete(a.vault.(testCredentials), cfg.ASR.Account(provider.Speech))
	a.keys = nil
	report, err := a.proofreadBatch([]string{j.ID})
	if err != nil || report.Started != 1 {
		t.Fatal("proofread batch", err)
	}
	a.wg.Wait()
	edits, err := get[lecture.Cache](a.db, "transcript_edits", j.ID)
	if err != nil || !edits.Done || edits.Error != "" || modelCalls.Load() != 2 || speechCalls.Load() != 1 {
		t.Fatal("model and speech requests mixed", edits.Error, err)
	}
	savePreset(t, a, provider.Language, provider.Disabled, "")
	if _, err = a.proofreadBatch([]string{j.ID}); err == nil || !strings.Contains(err.Error(), "大语言模型") {
		t.Fatal("disabled LLM accepted request")
	}
}

func TestConnectionFailureAndRedaction(t *testing.T) {
	for _, tc := range []struct {
		label string
		fail  error
	}{
		{"dial", &net.OpError{Op: "dial", Err: errors.New("sensitive address")}},
		{"dns", &net.DNSError{Name: "private.example"}},
		{"rejected", nil},
	} {
		t.Run(tc.label, func(t *testing.T) {
			a, _ := recoveryApp(t, func(r *http.Request) (*http.Response, error) {
				if tc.fail != nil {
					return nil, tc.fail
				}
				return jsonResponse(401, `{"error":{"code":"echo-secret-key","message":"private error"}}`), nil
			})
			savePreset(t, a, provider.Speech, provider.Groq, "secret-key")
			j := fixtureJob(t, a, "")
			a.prepare(j, currentSettings(t, a))
			bad := storedJob(t, a, j.ID)
			if bad.State != "failed" || !bad.Retryable || strings.Contains(bad.Message, "secret") || strings.Contains(bad.Message, "private") || strings.Contains(bad.Message, "sensitive") {
				t.Fatal("invalid network error handling")
			}
		})
	}
}

func TestMissingCheckpointDoesNotReplay(t *testing.T) {
	a, _ := recoveryApp(t, func(*http.Request) (*http.Response, error) { t.Fatal("replayed completed request"); return nil, nil })
	savePreset(t, a, provider.Speech, provider.Groq, "test-speech")
	j := fixtureJob(t, a, "")
	j.CompletedParts, j.Parts, j.Part = 1, 1, 1
	if err := put(a.db, "jobs", j.ID, j); err != nil {
		t.Fatal(err)
	}
	a.prepare(j, currentSettings(t, a))
	if got := storedJob(t, a, j.ID); got.State != "failed" || got.Retryable {
		t.Fatal("missing checkpoint was ignored")
	}
}

func TestKeylessLocalEndpointsStayKeyless(t *testing.T) {
	a, _ := recoveryApp(t, nil)
	previous := provider.Endpoint{Provider: provider.Compatible, Base: "http://127.0.0.1:9381/v1", Model: "a"}
	a.vault = testCredentials{previous.Account(provider.Speech): uuid.NewString()}
	a.keys = nil
	if _, err := a.saveService(serviceInput{Role: provider.Speech, Endpoint: previous}); err != nil {
		t.Fatal(err)
	}
	a.keys = nil
	cfg := currentSettings(t, a)
	if !cfg.ASR.Ready() || cfg.ASR.Key != "" || !cfg.ASR.Keyless {
		t.Fatal("stale credential picked up from the same local port")
	}
	if _, err := a.saveService(serviceInput{Role: provider.Speech, Endpoint: cfg.ASR.Endpoint, Key: "authorized"}); err != nil {
		t.Fatal(err)
	}
	a.keys = nil
	cfg = currentSettings(t, a)
	if cfg.ASR.Key != "authorized" || cfg.ASR.Keyless {
		t.Fatal("local credentials not saved")
	}
}
