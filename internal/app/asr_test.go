package app

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/google/uuid"

	"local/lecturewave/internal/lecture"
	"local/lecturewave/internal/media"
	"local/lecturewave/internal/provider"
)

func fixtureJob(t *testing.T, a *App, words string) lecture.Job {
	t.Helper()
	path, err := filepath.Abs("testdata/synthetic.m4a")
	if err != nil {
		t.Fatal(err)
	}
	id := uuid.NewString()
	if _, err = a.addJob(path, id, "合成语音", words); err != nil {
		t.Fatal(err)
	}
	return storedJob(t, a, id)
}

func storedJob(t *testing.T, a *App, id string) lecture.Job {
	t.Helper()
	j, err := get[lecture.Job](a.db, "jobs", id)
	if err != nil {
		t.Fatal(err)
	}
	return j
}

func checkAudioForm(t *testing.T, r *http.Request, field string) {
	t.Helper()
	if r.ContentLength <= 0 {
		t.Fatal("missing upload size")
	}
	if err := r.ParseMultipartForm(8 << 20); err != nil {
		t.Fatal(err)
	}
	defer r.MultipartForm.RemoveAll()
	file, h, err := r.FormFile(field)
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	data, err := io.ReadAll(file)
	if err != nil || h.Filename != "lecture.mp3" || h.Header.Get("Content-Type") != "audio/mpeg" || len(data) < 300 || !bytes.HasPrefix(data, []byte{0xff, 0xf3, 0x68}) {
		t.Error("missing anonymous MP3")
	}
}

func TestDirectProviderWorkflows(t *testing.T) {
	const keywords = "频率、振幅"
	const verbose = `{"text":"原始文稿","segments":[{"start":0.125,"end":0.825,"text":"原始文稿"}]}`
	const token = "audio-only-token"
	for _, tc := range []struct {
		id, model, host, path string
		whisper, timed        bool
	}{
		{provider.OpenAI, "gpt-transcribe", "api.openai.com", "/v1/audio/transcriptions", false, false},
		{provider.OpenAI, "whisper-1", "api.openai.com", "/v1/audio/transcriptions", false, true},
		{provider.OpenAI, "gpt-4o-mini-transcribe", "api.openai.com", "/v1/audio/transcriptions", false, false},
		{provider.OpenAI, "gpt-4o-transcribe-diarize", "api.openai.com", "/v1/audio/transcriptions", false, true},
		{provider.Groq, "whisper-large-v3", "api.groq.com", "/openai/v1/audio/transcriptions", false, true},
		{provider.SiliconFlow, "FunAudioLLM/SenseVoiceSmall", "api.siliconflow.cn", "/v1/audio/transcriptions", false, false},
		{provider.Compatible, "local-whisper", "local.example", "/custom/v1/audio/transcriptions", true, true},
		{provider.Compatible, "simple", "local.example", "/custom/v1/audio/transcriptions", false, false},
		{provider.Deepgram, "nova-3", "api.deepgram.com", "/v1/listen", false, true},
		{provider.Tencent, "16k_zh", "asr.cloud.tencent.com", "/asr/flash/v1/123456789", false, true},
		{provider.Azure, "fast-transcription", "example.cognitiveservices.azure.com", "/speechtotext/transcriptions:transcribe", false, true},
	} {
		t.Run(tc.id+"-"+tc.model, func(t *testing.T) {
			calls := 0
			a, _ := recoveryApp(t, func(r *http.Request) (*http.Response, error) {
				calls++
				if r.Method != "POST" || r.URL.Host != tc.host || r.URL.Path != tc.path || strings.Contains(r.URL.String(), token) {
					t.Fatal("wrong speech destination")
				}
				auth := r.Header.Get("Authorization")
				switch tc.id {
				case provider.Tencent:
					params := r.URL.Query()
					if params.Get("secretid") != "example-id" || params.Get("word_info") != "3" || params.Get("hotword_list") != "频率|5,振幅|5" || params.Get("engine_type") != tc.model || params.Get("voice_format") != "mp3" || r.ContentLength < 300 || auth == "" || strings.Contains(auth, token) || strings.Contains(r.URL.String(), "private-value") {
						t.Fatal("invalid Tencent request")
					}
					return jsonResponse(200, `{"code":0,"flash_result":[{"text":"原始文稿","sentence_list":[{"text":"原始文稿","start_time":125,"end_time":825}]}]}`), nil
				case provider.Azure:
					checkAudioForm(t, r, "audio")
					if auth != "" || r.Header.Get("Ocp-Apim-Subscription-Key") != token || r.URL.Query().Get("api-version") != "2025-10-15" || !strings.Contains(r.FormValue("definition"), `"phrases":["频率","振幅"]`) {
						t.Fatal("invalid Azure request")
					}
					return jsonResponse(200, `{"combinedPhrases":[{"text":"原始文稿"}],"phrases":[{"text":"原始文稿","offsetMilliseconds":125,"durationMilliseconds":700}]}`), nil
				case provider.Deepgram:
					if auth != "Token "+token || r.ContentLength < 300 || r.Header.Get("Content-Type") != "audio/mpeg" || !slices.Equal(r.URL.Query()["keyterm"], lecture.SplitTerms(keywords)) || r.URL.Query().Get("redact_usage") != "true" || r.URL.Query().Get("language") != "multi" {
						t.Fatal("invalid Deepgram request")
					}
					return jsonResponse(200, `{"results":{"channels":[{"alternatives":[{"transcript":"原始文稿"}]}],"utterances":[{"start":0.125,"end":0.825,"transcript":"原始文稿"}]}}`), nil
				}
				checkAudioForm(t, r, "file")
				if auth != "Bearer "+token || r.FormValue("model") != tc.model {
					t.Fatal("wrong multipart credentials or model")
				}
				format, prompt := r.FormValue("response_format"), r.FormValue("prompt")
				switch {
				case tc.model == "gpt-transcribe":
					if !slices.Equal(r.MultipartForm.Value["keywords[]"], lecture.SplitTerms(keywords)) || format != "" || prompt != "" {
						t.Fatal("wrong OpenAI keywords")
					}
				case tc.model == "gpt-4o-transcribe-diarize":
					if format != "diarized_json" || prompt != "" || r.FormValue("chunking_strategy") != "auto" {
						t.Fatal("diarization fields")
					}
				case tc.timed:
					if format != "verbose_json" || prompt != keywords {
						t.Fatal("expected prompt and timestamps")
					}
				case tc.id == provider.SiliconFlow || tc.id == provider.Compatible:
					if len(r.MultipartForm.Value) != 1 {
						t.Fatal("unrequested field for minimal endpoint")
					}
				case prompt != keywords || format != "":
					t.Fatal("invalid transcription parameters")
				}
				if tc.timed {
					return jsonResponse(200, verbose), nil
				}
				return jsonResponse(200, `{"text":"原始文稿"}`), nil
			})
			a.vault, a.keys = testCredentials{}, nil
			service := provider.Endpoint{Provider: tc.id, Model: tc.model, Whisper: tc.whisper}
			key := token
			switch tc.id {
			case provider.Compatible:
				service.Base = "https://local.example/custom/v1"
			case provider.Azure:
				service.Base = "https://example.cognitiveservices.azure.com"
			case provider.Tencent:
				key = provider.MustJSON(provider.AppCredential{AppID: "123456789", KeyID: "example-id", Secret: "private-value"})
			}
			if _, err := a.saveService(serviceInput{Role: provider.Speech, Endpoint: service, Key: key}); err != nil {
				t.Fatal(err)
			}
			j := fixtureJob(t, a, keywords)
			if j.ASRModel != tc.model || j.Provider != tc.id || j.APIBase == "" {
				t.Fatal("lost queue destination")
			}
			// Switch providers and reopen the database before the worker starts.
			savePreset(t, a, provider.Speech, provider.Bailian, "sk-replacement")
			a.keys = nil
			s := currentSettings(t, a)
			a.prepare(j, s)
			a.prepare(j, s)
			done := storedJob(t, a, j.ID)
			if done.State != "done" || done.CloudID != "" || done.Subtitles != tc.timed || done.SourcePath != "" || calls != 1 {
				t.Fatalf("state=%s (%s), subtitles=%v requests=%d", done.State, done.Message, done.Subtitles, calls)
			}
			got, err := get[lecture.Transcript](a.db, "transcripts", j.ID)
			if err != nil || got.Text != "原始文稿" || got.HasSubtitles() != tc.timed {
				t.Fatal("transcript missing or invalid")
			}
			if tc.timed && !strings.Contains(lecture.Export(done, got, "srt"), "00:00:00,125 --> 00:00:00,825") {
				t.Fatal("timestamps not in ms")
			}
			if !tc.timed && (len(got.Segments) > 0 || len(lecture.ForReview(got).Segments) == 0) {
				t.Fatal("text-only handling")
			}
			if _, err = get[media.Progress](a.db, "transcription_parts", j.ID); !errors.Is(err, sql.ErrNoRows) {
				t.Fatal("temporary progress retained")
			}
			if _, err = os.Stat(filepath.Join(a.root, "media", j.ID)); !errors.Is(err, os.ErrNotExist) {
				t.Fatal("temporary audio retained")
			}
		})
	}
}

func TestAssemblyAIAsyncLifecycle(t *testing.T) {
	const key = "assembly-only"
	const id = "test_task-abc123"
	stage := 0
	a, _ := recoveryApp(t, func(r *http.Request) (*http.Response, error) {
		if r.URL.Host != "api.assemblyai.com" || r.Header.Get("Authorization") != key {
			t.Fatal("AssemblyAI authorization")
		}
		stage++
		switch stage {
		case 1:
			body, err := io.ReadAll(r.Body)
			if err != nil || r.URL.Path != "/v2/upload" || len(body) < 300 || r.Method != "POST" || r.ContentLength != int64(len(body)) {
				t.Fatal("upload")
			}
			return jsonResponse(200, `{"upload_url":"https://cdn.assemblyai.com/upload/file.mp3"}`), nil
		case 2:
			var req struct {
				Audio  string   `json:"audio_url"`
				Terms  []string `json:"keyterms_prompt"`
				Models []string `json:"speech_models"`
				Detect bool     `json:"language_detection"`
			}
			if r.Method != "POST" || r.URL.Path != "/v2/transcript" || json.NewDecoder(r.Body).Decode(&req) != nil || req.Audio != "https://cdn.assemblyai.com/upload/file.mp3" || !req.Detect || !slices.Equal(req.Models, []string{"assemblyai-stt-3-7"}) || !slices.Equal(req.Terms, []string{"频谱"}) {
				t.Fatal("submission")
			}
			return jsonResponse(200, `{"id":"`+id+`"}`), nil
		case 3, 4, 5:
			if r.Method != "GET" || r.URL.Path != "/v2/transcript/"+id {
				t.Fatal("query")
			}
			if stage == 3 {
				return jsonResponse(503, `{"error":"private message"}`), nil
			}
			if stage == 4 {
				return jsonResponse(200, `{"status":"processing"}`), nil
			}
			return jsonResponse(200, `{"status":"completed","text":"音频与频谱。"}`), nil
		case 6:
			if r.Method != "GET" || r.URL.Path != "/v2/transcript/"+id+"/sentences" {
				t.Fatal("sentences")
			}
			return jsonResponse(200, `{"sentences":[{"text":"音频与频谱。","start":10,"end":900}]}`), nil
		}
		return nil, errors.New("unexpected request")
	})
	savePreset(t, a, provider.Speech, provider.AssemblyAI, key)
	j := fixtureJob(t, a, "频谱")
	a.prepare(j, currentSettings(t, a))
	savePreset(t, a, provider.Speech, provider.Groq, "other-token")
	s := currentSettings(t, a)
	for _, state := range []string{"uncertain", "recognizing", "done"} {
		j = storedJob(t, a, j.ID)
		if !provider.ValidCloudID(j) || j.CloudID != id {
			t.Fatal("lost task ID")
		}
		a.checkCloud(j, s)
		j = storedJob(t, a, j.ID)
		if j.State != state {
			t.Fatalf("wanted %s, got %s: %s", state, j.State, j.Message)
		}
	}
	a.cancelRemote(j)
	if !j.Subtitles || stage != 6 {
		t.Fatal("failed or re-submitted")
	}
}
