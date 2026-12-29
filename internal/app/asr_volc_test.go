package app

import (
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/google/uuid"

	"local/lecturewave/internal/lecture"
	"local/lecturewave/internal/provider"
)

const fixtureTOS = "example.tos-cn-beijing.volces.com"

func volcInput(model, host string, old bool) serviceInput {
	auth := provider.VolcCredentials{APIKey: "voice-fixture", AccessKeyID: "storage-id", SecretAccessKey: "storage-secret"}
	if old {
		auth.AppID = "demo-123"
	}
	return serviceInput{Role: provider.Speech, Endpoint: provider.Endpoint{Provider: provider.VolcEngine, Model: model, TOSHost: host, OldConsole: old}, Key: provider.MustJSON(auth)}
}

func volcReply(code, body string) *http.Response {
	res := jsonResponse(200, body)
	res.Header.Set("X-Api-Status-Code", code)
	return res
}

func TestVolcStandardRoundTrip(t *testing.T) {
	for _, model := range []string{provider.VolcStandard2, provider.VolcStandard1} {
		t.Run(model, func(t *testing.T) {
			old := model == provider.VolcStandard1
			var a *App
			var job lecture.Job
			var object, id string
			var uploads, submits, queries, deletes int
			checkURL := func(u *url.URL, expires string) {
				t.Helper()
				q := u.Query()
				if u.Scheme != "https" || u.Host != fixtureTOS || u.Path != object || q.Get("X-Tos-Signature") == "" || q.Get("X-Tos-Expires") != expires || !strings.HasPrefix(q.Get("X-Tos-Credential"), "storage-id/") || strings.Contains(u.String(), "storage-secret") || strings.Contains(u.String(), "voice-fixture") {
					t.Fatal("bad signed object request or leaked credential")
				}
			}
			a, _ = recoveryApp(t, func(r *http.Request) (*http.Response, error) {
				if r.Body != nil {
					defer r.Body.Close()
				}
				if r.Header.Get("Authorization") != "" || strings.Contains(provider.MustJSON(r.Header), "storage-secret") {
					t.Fatal("unexpected credential header")
				}
				if r.URL.Host == fixtureTOS {
					if strings.Contains(provider.MustJSON(r.Header), "voice-fixture") {
						t.Fatal("speech credential sent to storage")
					}
					switch r.Method {
					case "PUT":
						uploads++
						object = r.URL.Path
						id = strings.TrimSuffix(strings.TrimPrefix(object, "/lecturewave/"), ".mp3")
						checkURL(r.URL, "1800")
						if !lecture.ValidID(id) || object != "/lecturewave/"+id+".mp3" || r.Header.Get("Content-Type") != "audio/mpeg" || r.Header.Get("X-Tos-Forbid-Overwrite") != "true" || !strings.Contains(r.URL.Query().Get("X-Tos-SignedHeaders"), "x-tos-forbid-overwrite") {
							t.Fatal("unsafe object name or upload headers")
						}
						if n, err := io.Copy(io.Discard, r.Body); err != nil || n != r.ContentLength || n < 300 {
							t.Fatal("MP3 upload", err)
						}
						var count int
						if err := a.db.QueryRow("SELECT count(*) FROM tos_uploads WHERE id=? AND job_id=?", id, job.ID).Scan(&count); err != nil || count != 1 {
							t.Fatal("upload not tracked before PUT")
						}
						res := jsonResponse(200, "")
						res.Header.Set("X-Tos-Version-Id", "version-4")
						return res, nil
					case "DELETE":
						deletes++
						checkURL(r.URL, "1800")
						if r.URL.Query().Get("versionId") != "version-4" {
							t.Fatal("lost object version")
						}
						if deletes == 1 {
							return jsonResponse(403, "storage-secret"), nil
						}
						return jsonResponse(204, ""), nil
					}
				}
				if r.Method != "POST" || r.URL.Host != "openspeech.bytedance.com" || r.Header.Get("X-Api-Request-Id") != id || r.Header.Get("X-Api-Resource-Id") != model || r.Header.Get("Content-Type") != "application/json" {
					t.Fatal("wrong speech request")
				}
				if old {
					if r.Header.Get("X-Api-App-Key") != "demo-123" || r.Header.Get("X-Api-Access-Key") != "voice-fixture" || r.Header.Get("X-Api-Key") != "" {
						t.Fatal("old console headers")
					}
				} else if r.Header.Get("X-Api-Key") != "voice-fixture" || r.Header.Get("X-Api-Access-Key") != "" || r.Header.Get("X-Api-App-Key") != "" {
					t.Fatal("new console headers")
				}
				raw, err := io.ReadAll(r.Body)
				if err != nil || strings.Contains(string(raw), "storage-secret") || strings.Contains(string(raw), job.Name) {
					t.Fatal("private data in speech request")
				}
				switch r.URL.Path {
				case "/api/v3/auc/bigmodel/submit":
					submits++
					j := storedJob(t, a, job.ID)
					if j.CloudID != id || j.State != "submitting" || j.SubmittedAt == 0 || r.Header.Get("X-Api-Sequence") != "-1" {
						t.Fatal("submit without persisted ID")
					}
					var body struct {
						Audio   struct{ URL, Format string }
						Request struct {
							Model  string `json:"model_name"`
							Timing bool   `json:"show_utterances"`
							Corpus struct{ Context string }
						}
					}
					if json.Unmarshal(raw, &body) != nil || body.Audio.Format != "mp3" || !body.Request.Timing || body.Request.Model != "bigmodel" || body.Request.Corpus.Context != `{"hotwords":[{"word":"频率"}]}` {
						t.Fatal("standard request body")
					}
					u, err := url.Parse(body.Audio.URL)
					if err != nil || u.Query().Get("X-Tos-SignedHeaders") != "host" {
						t.Fatal("GET requires extra headers")
					}
					checkURL(u, "14400")
					if old {
						return nil, io.ErrUnexpectedEOF
					}
					return volcReply("20000000", "{}"), nil
				case "/api/v3/auc/bigmodel/query":
					queries++
					if string(raw) != "{}" || r.Header.Get("X-Api-Sequence") != "" {
						t.Fatal("poll payload")
					}
					if queries == 1 {
						return volcReply("20000001", "{}"), nil
					}
					if queries == 2 {
						return volcReply("20000002", "{}"), nil
					}
					result := `{"text":"频率。","utterances":[{"start_time":120,"end_time":880,"text":"频率。"}]}`
					if old {
						result = "[" + result + "]"
					}
					return volcReply("20000000", `{"result":`+result+"}"), nil
				}
				t.Fatal("unexpected request")
				return nil, nil
			})
			if _, err := a.saveService(volcInput(model, fixtureTOS, old)); err != nil {
				t.Fatal(err)
			}
			job = fixtureJob(t, a, "频率")
			// A newly selected bucket must never take ownership of queued audio.
			newInput := volcInput(provider.VolcStandard2, "other.tos-cn-shanghai.volces.com", false)
			newInput.Key = strings.ReplaceAll(newInput.Key, "voice-fixture", "new-key")
			if _, err := a.saveService(newInput); err != nil {
				t.Fatal(err)
			}
			a.keys = nil
			cfg := currentSettings(t, a)
			a.prepare(job, cfg)
			j := storedJob(t, a, job.ID)
			if j.CloudID == "" || j.CloudID != id || j.ASRModel != model || old && j.State != "uncertain" || !old && j.State != "recognizing" {
				t.Fatalf("submit: %s %s", j.State, j.Message)
			}
			a.cleanTOS()
			if deletes != 0 {
				t.Fatal("deleted before speech service finished reading audio")
			}
			if err := a.retryJob(j.ID); err != nil {
				t.Fatal(err)
			}
			a.prepare(job, cfg)
			savePreset(t, a, provider.Speech, provider.Groq, "other-provider")
			a.keys = nil
			cfg = currentSettings(t, a)
			for i := 0; i < 3; i++ {
				a.checkCloud(storedJob(t, a, j.ID), cfg)
				j = storedJob(t, a, j.ID)
				if i < 2 && j.State != "recognizing" {
					t.Fatal("unexpected poll state", j.State)
				}
			}
			if uploads != 1 || submits != 1 || queries != 3 || j.State != "done" || !j.Subtitles {
				t.Fatalf("unexpected requests %d/%d/%d, %s", uploads, submits, queries, j.State)
			}
			tr, err := get[lecture.Transcript](a.db, "transcripts", j.ID)
			if err != nil || tr.Text != "频率。" || len(tr.Segments) != 1 || *tr.Segments[0].Start != 120 || *tr.Segments[0].End != 880 {
				t.Fatal("invalid timed transcript")
			}
			a.cleanTOS()
			a.cleanTOS()
			records, err := a.records()
			if err != nil || deletes != 1 || len(records) != 1 || !strings.Contains(records[0].Message, "待清理") || records[0].TOSHost != "" {
				t.Fatal("cleanup backoff or visible status", err)
			}
			if _, err := a.db.Exec("UPDATE tos_uploads SET retry_at=0"); err != nil {
				t.Fatal(err)
			}
			a.cleanTOS()
			a.cleanTOS()
			records, err = a.records()
			if err != nil || deletes != 2 || len(records) != 1 || records[0].Message != "" {
				t.Fatal("cleanup did not complete", err)
			}
			var stored string
			if err := a.db.QueryRow("SELECT group_concat(record) FROM (SELECT record FROM settings UNION ALL SELECT record FROM jobs)").Scan(&stored); err != nil {
				t.Fatal(err)
			}
			for _, private := range []string{"storage-secret", "storage-id", "voice-fixture", "X-Tos-", "new-key", "demo-123"} {
				if strings.Contains(stored, private) {
					t.Fatal("sensitive data in local records")
				}
			}
		})
	}
}

func TestVolcRetiredModels(t *testing.T) {
	a, _ := recoveryApp(t, func(*http.Request) (*http.Response, error) {
		t.Error("retired model contacted the network")
		return jsonResponse(400, ""), nil
	})
	legacy := provider.Endpoint{Provider: provider.VolcEngine, Model: "volc.bigasr.auc_turbo", Base: provider.Find(provider.Speech, provider.VolcEngine).Base}
	if err := put(a.db, "settings", 2, provider.Settings{ASR: provider.Service{Endpoint: legacy}, LLM: provider.Service{Endpoint: provider.Find(provider.Language, provider.Disabled).Defaults()}, Profiles: map[string]provider.Endpoint{provider.ProfileID(provider.Speech, provider.VolcEngine): legacy}}); err != nil {
		t.Fatal(err)
	}
	cfg := currentSettings(t, a)
	if cfg.ASR.Ready() || cfg.ASR.Model != provider.VolcStandard2 || len(cfg.Profiles) != 0 {
		t.Fatal("unsafe migration from retired connection")
	}
	for _, model := range []string{legacy.Model, "volc.bigasr.auc_idle"} {
		if _, err := a.saveService(volcInput(model, fixtureTOS, false)); err == nil {
			t.Fatal("retired model selectable")
		}
	}
	var jobs []lecture.Job
	for _, state := range []string{"queued", "sending", "transcribing", "failed", "done"} {
		j := lecture.Job{ID: uuid.NewString(), Provider: provider.VolcEngine, ASRModel: legacy.Model, State: state, Retryable: state == "failed"}
		jobs = append(jobs, j)
		if err := put(a.db, "jobs", j.ID, j); err != nil {
			t.Fatal(err)
		}
		if state == "done" {
			if err := put(a.db, "transcripts", j.ID, lecture.Transcript{Text: "已归档"}); err != nil {
				t.Fatal(err)
			}
		}
	}
	if err := a.workers(); err != nil {
		t.Fatal(err)
	}
	a.cancel()
	a.wg.Wait()
	for _, job := range jobs {
		j := storedJob(t, a, job.ID)
		switch job.State {
		case "done":
			doc, err := get[lecture.Transcript](a.db, "transcripts", j.ID)
			if err != nil || doc.Text != "已归档" || j.State != "done" {
				t.Fatal("lost archived document")
			}
		case "transcribing":
			if j.State != "uncertain" || canResumeParts(j) {
				t.Fatal("possible charge must remain guarded")
			}
		default:
			if j.State != "failed" || j.Retryable {
				t.Fatal("old job could be silently resubmitted")
			}
		}
		if err := a.retryJob(j.ID); err == nil {
			t.Fatal("retired retry accepted")
		}
	}
}

func TestVolcFailureAndCleanup(t *testing.T) {
	for _, tc := range []struct {
		name, state               string
		submits, queries, deletes int
	}{
		{"forbidden-upload", "failed", 0, 0, 0},
		{"interrupted-upload", "failed", 0, 0, 1},
		{"rejected-submit", "failed", 1, 0, 1},
		{"cancel", "canceled", 1, 0, 1},
		{"failed-download", "failed", 1, 1, 1},
		{"silence", "failed", 1, 1, 1},
		{"duplicate", "uncertain", 1, 1, 0},
		{"lost-access", "uncertain", 1, 1, 0},
		{"server-busy", "uncertain", 1, 1, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var submits, queries, deletes int
			var path string
			a, _ := recoveryApp(t, func(r *http.Request) (*http.Response, error) {
				if r.Body != nil {
					defer r.Body.Close()
				}
				switch r.Method {
				case "PUT":
					path = r.URL.Path
					switch tc.name {
					case "forbidden-upload":
						return jsonResponse(403, "private-error"), nil
					case "interrupted-upload":
						return nil, io.ErrUnexpectedEOF
					}
					return jsonResponse(200, ""), nil
				case "DELETE":
					deletes++
					if path != r.URL.Path || r.URL.Host != fixtureTOS || r.URL.Query().Has("versionId") {
						t.Fatal("bad cleanup target")
					}
					return jsonResponse(404, ""), nil
				case "POST":
					if strings.HasSuffix(r.URL.Path, "/submit") {
						submits++
						if tc.name == "rejected-submit" {
							return volcReply("45000131", "{}"), nil
						}
						if tc.name == "duplicate" {
							return volcReply("45000001", "{}"), nil
						}
						return volcReply("20000000", "{}"), nil
					}
					queries++
					switch tc.name {
					case "failed-download":
						return volcReply("45000006", "{}"), nil
					case "silence":
						return volcReply("20000003", "{}"), nil
					case "duplicate":
						return volcReply("45000001", "{}"), nil
					case "lost-access":
						return jsonResponse(401, "private-error"), nil
					case "server-busy":
						return volcReply("55000031", "{}"), nil
					}
				}
				t.Fatal("unexpected request")
				return nil, nil
			})
			if _, err := a.saveService(volcInput(provider.VolcStandard2, fixtureTOS, false)); err != nil {
				t.Fatal(err)
			}
			cfg := currentSettings(t, a)
			j := fixtureJob(t, a, "")
			a.prepare(j, cfg)
			j = storedJob(t, a, j.ID)
			if tc.name == "cancel" {
				if err := a.cancelJob(j.ID, false); err != nil {
					t.Fatal(err)
				}
				a.wg.Wait()
			} else if tc.queries > 0 {
				if tc.name == "duplicate" && (j.State != "uncertain" || j.CloudID == "") {
					t.Fatal("duplicate should recover by ID")
				}
				a.checkCloud(j, cfg)
			}
			j = storedJob(t, a, j.ID)
			if j.State != tc.state || strings.Contains(j.Message, "private-error") || strings.Contains(j.Message, "X-Tos-") || strings.Contains(j.Message, "storage-") {
				t.Fatal("wrong or unsafe failure", j.State)
			}
			if tc.queries == 0 && tc.state == "failed" && (!j.Retryable || j.CloudID != "") {
				t.Fatal("not safely retryable")
			}
			a.cleanTOS()
			a.cleanTOS()
			if submits != tc.submits || queries != tc.queries || deletes != tc.deletes {
				t.Fatalf("requests: %d/%d/%d", submits, queries, deletes)
			}
			if j.State == "uncertain" {
				if j.CloudID == "" || (j.NextQuery == manualQuery) != (tc.name != "server-busy") {
					t.Fatal("wrong poll policy")
				}
				if err := a.retryJob(j.ID); err != nil {
					t.Fatal(err)
				}
				next := storedJob(t, a, j.ID)
				if next.NextQuery != 0 || next.State != "recognizing" || next.CloudID != j.CloudID {
					t.Fatal("manual query lost original task")
				}
				if _, err := a.db.Exec("UPDATE tos_uploads SET expires_at=0"); err != nil {
					t.Fatal(err)
				}
				a.cleanTOS()
				if deletes != 1 {
					t.Fatal("expired recording retained")
				}
			}
			var left int
			if err := a.db.QueryRow("SELECT count(*) FROM tos_uploads").Scan(&left); err != nil || left != 0 {
				t.Fatal("cleanup was not retired")
			}
		})
	}
}

func TestVolcCredentialIsolation(t *testing.T) {
	a, _ := recoveryApp(t, nil)
	for _, host := range []string{"", "http://" + fixtureTOS, "a@" + fixtureTOS, fixtureTOS + ".example.org", fixtureTOS + ":8443", fixtureTOS + "/foo", fixtureTOS + "?token=test", "example.tos-cn-beijing.ivolces.com", "invalid.example.com", "foo.bar.tos-cn-beijing.volces.com"} {
		if _, err := a.saveService(volcInput(provider.VolcStandard2, host, false)); err == nil {
			t.Errorf("untrusted bucket accepted %s", host)
		}
	}
	input := volcInput(provider.VolcStandard2, "https://"+fixtureTOS+"/", false)
	view, err := a.saveService(input)
	if err != nil || view.ASR.TOSHost != fixtureTOS || !view.ASR.Ready {
		t.Fatal("bucket normalization", err)
	}
	input.Model, input.Key = provider.VolcStandard1, ""
	view, err = a.saveService(input)
	if err != nil || view.ASR.Model != provider.VolcStandard1 || !view.ASR.Ready {
		t.Fatal("could not change model with saved key", err)
	}
	input.OldConsole = true
	if _, err = a.saveService(input); err == nil {
		t.Fatal("changed authentication mode inherited secrets")
	}
	input.OldConsole, input.TOSHost = false, "another.tos-cn-beijing.volces.com"
	if _, err = a.saveService(input); err == nil {
		t.Fatal("changed bucket inherited secrets")
	}
	input.TOSHost = fixtureTOS
	for _, key := range []string{"voice-fixture", provider.MustJSON(provider.VolcCredentials{APIKey: "key"}), provider.MustJSON(provider.VolcCredentials{AccessKeyID: "id", SecretAccessKey: "secret"}), provider.MustJSON(provider.VolcCredentials{APIKey: "key", AppID: "legacy", AccessKeyID: "id", SecretAccessKey: "secret"})} {
		input.Key = key
		if _, err := a.saveService(input); err == nil {
			t.Fatal("partial or stale credentials accepted")
		}
	}
}
