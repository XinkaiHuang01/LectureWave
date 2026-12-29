package app

import (
	"bytes"
	"database/sql"
	"encoding/binary"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"local/lecturewave/internal/lecture"
	"local/lecturewave/internal/media"
	"local/lecturewave/internal/provider"
)

// A sparse linear PCM file exercises extraction and the real chunk boundary
// without requiring a large fixture or any network access.
func longRecording(t *testing.T, root string) string {
	t.Helper()
	const samples = 16000 * 905
	name := filepath.Join(root, "合成长录音.wav")
	f, err := os.Create(name)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	header := []byte("RIFF....WAVEfmt ....................data....")
	binary.LittleEndian.PutUint32(header[4:], samples*2+36)
	binary.LittleEndian.PutUint32(header[16:], 16)
	binary.LittleEndian.PutUint16(header[20:], 1)
	binary.LittleEndian.PutUint16(header[22:], 1)
	binary.LittleEndian.PutUint32(header[24:], 16000)
	binary.LittleEndian.PutUint32(header[28:], 32000)
	binary.LittleEndian.PutUint16(header[32:], 2)
	binary.LittleEndian.PutUint16(header[34:], 16)
	binary.LittleEndian.PutUint32(header[40:], samples*2)
	if _, err = f.Write(header); err != nil {
		t.Fatal(err)
	}
	if err = f.Truncate(44 + samples*2); err != nil {
		t.Fatal(err)
	}
	// Force the nominal midpoint (452.5 s) into a noisy stretch. A
	// better boundary is in the first pause just after second 453.
	noise := make([]byte, 5*16000*2)
	var value uint32 = 11
	for i := 0; i < len(noise); i += 2 {
		value = 1664525*value + 1013904223
		binary.LittleEndian.PutUint16(noise[i:], uint16(value>>16))
	}
	if _, err = f.WriteAt(noise, 44+448*16000*2); err != nil {
		t.Fatal(err)
	}
	return name
}

func TestLongRecordingResumesAtRejectedPart(t *testing.T) {
	for _, reason := range []string{"rejected", "lost"} {
		t.Run(reason, func(t *testing.T) { testPartRetry(t, reason == "lost") })
	}
}

func testPartRetry(t *testing.T, lost bool) {
	if testing.Short() {
		t.Skip("exercises two full-length encodes")
	}
	const firstPart = `{"text":"第一段","segments":[{"start":0.2,"end":1.0001,"text":"第一段"}]}`
	const secondPart = `{"text":"第二段","segments":[{"start":0.15,"end":0.525,"text":"第二段"}]}`
	calls := 0
	var offset int64
	var rejectedAudio []byte
	a, _ := recoveryApp(t, func(r *http.Request) (*http.Response, error) {
		calls++
		if err := r.ParseMultipartForm(8 << 20); err != nil {
			t.Fatal(err)
		}
		defer r.MultipartForm.RemoveAll()
		file, _, err := r.FormFile("file")
		if err != nil {
			t.Fatal(err)
		}
		defer file.Close()
		data, err := io.ReadAll(file)
		if err != nil || len(data) > media.FramesPerPart*media.FrameBytes || len(data)%media.FrameBytes != 0 {
			t.Fatal("invalid chunk")
		}
		switch calls {
		case 1:
			offset = int64(len(data)/media.FrameBytes) * media.FrameMS
			return jsonResponse(200, firstPart), nil
		case 2:
			rejectedAudio = data
			if lost {
				return nil, io.ErrUnexpectedEOF
			}
			return jsonResponse(429, `{"error":{"message":"do not expose"}}`), nil
		case 3:
			if !bytes.Equal(data, rejectedAudio) {
				t.Error("did not retry the original second part")
			}
			return jsonResponse(200, secondPart), nil
		}
		return nil, errors.New("duplicate request")
	})
	savePreset(t, a, provider.Speech, provider.Groq, "test-speech")
	j := lecture.Job{ID: uuid.NewString()}
	source := longRecording(t, a.root)
	if _, err := a.addJob(source, j.ID, "分段测试", ""); err != nil {
		t.Fatal(err)
	}
	a.prepare(storedJob(t, a, j.ID), currentSettings(t, a))
	j = storedJob(t, a, j.ID)
	if j.Parts != 2 || j.Part != 2 || calls != 2 || strings.Contains(j.Message, "expose") {
		t.Fatalf("unexpected first attempt %s %d/%d: %s", j.State, j.Part, j.Parts, j.Message)
	}
	progress, err := get[media.Progress](a.db, "transcription_parts", j.ID)
	if err != nil || len(progress.Results) != 1 || progress.Results[0].Text != "第一段" || len(progress.Breaks) != 1 || progress.Breaks[0]*media.FrameMS != offset || j.CompletedParts != 1 {
		t.Fatal("checkpoint lost")
	}
	if lost {
		if !canResumeParts(j) || j.Retryable || a.retryJob(j.ID) == nil {
			t.Fatal("uncertain part not protected")
		}
		stale := j
		stale.SubmittedAt--
		if a.retryAfterReview(j.ID, &stale) == nil {
			t.Fatal("stale consent")
		}
		if err = a.retryAfterReview(j.ID, &j); err != nil {
			t.Fatal(err)
		}
		if a.retryAfterReview(j.ID, &j) == nil {
			t.Fatal("replayed consent")
		}
	} else if j.State != "failed" || !j.Retryable {
		t.Fatal("wrong rejection state")
	} else if err = a.retryJob(j.ID); err != nil {
		t.Fatal(err)
	}
	a.prepare(storedJob(t, a, j.ID), currentSettings(t, a))
	done := storedJob(t, a, j.ID)
	tr, err := get[lecture.Transcript](a.db, "transcripts", j.ID)
	if err != nil || done.State != "done" || calls != 3 || tr.Text != "第一段\n第二段" || len(tr.Segments) != 2 {
		t.Fatalf("failed to join: %s, calls %d (%v)", done.Message, calls, err)
	}
	if offset < 453000 || offset > 456200 || *tr.Segments[1].Start != offset+150 || *tr.Segments[1].End != offset+525 {
		t.Fatal("misaligned subtitles or did not prefer a pause", offset)
	}
	t.Logf("pause at %.3f s, second subtitle starts at %.3f s", float64(offset)/1000, float64(*tr.Segments[1].Start)/1000)
	if _, err = get[media.Progress](a.db, "transcription_parts", j.ID); !errors.Is(err, sql.ErrNoRows) {
		t.Fatal("checkpoint retained after completion")
	}
}

func TestDirectLostResponseIsNotReplayed(t *testing.T) {
	for _, response := range []string{"disconnect", "timeout", "server_error", "malformed", "no_text_field"} {
		t.Run(response, func(t *testing.T) {
			n := 0
			a, _ := recoveryApp(t, func(r *http.Request) (*http.Response, error) {
				n++
				switch response {
				case "disconnect":
					return nil, io.ErrUnexpectedEOF
				case "timeout":
					return jsonResponse(408, `{}`), nil
				case "server_error":
					return jsonResponse(503, `{"message":"private"}`), nil
				case "malformed":
					return jsonResponse(200, `{"text":`), nil
				default:
					return jsonResponse(200, `{"error":"bad"}`), nil
				}
			})
			savePreset(t, a, provider.Speech, provider.OpenAI, "audio-secret")
			j := fixtureJob(t, a, "")
			s := currentSettings(t, a)
			a.prepare(j, s)
			a.prepare(j, s)
			blocked := storedJob(t, a, j.ID)
			if n != 1 || blocked.State != "uncertain" || blocked.Retryable || blocked.CloudID != "" || blocked.SubmittedAt == 0 || strings.Contains(blocked.Message, "private") {
				t.Fatal("unknown submission not protected")
			}
			if a.retryJob(j.ID) == nil || a.cancelJob(j.ID, false) == nil {
				t.Fatal("unreviewed resubmission")
			}
			if _, err := a.addJob(j.SourcePath, uuid.NewString(), "", ""); err == nil {
				t.Fatal("duplicate upload accepted")
			}
			if err := a.cancelJob(j.ID, true); err != nil {
				t.Fatal(err)
			}
			if _, err := a.addJob(j.SourcePath, uuid.NewString(), "", ""); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestDirectCancellationAndRestart(t *testing.T) {
	started := make(chan struct{})
	a, _ := recoveryApp(t, func(r *http.Request) (*http.Response, error) {
		close(started)
		<-r.Context().Done()
		return nil, r.Context().Err()
	})
	savePreset(t, a, provider.Speech, provider.Deepgram, "deep-secret")
	j := fixtureJob(t, a, "")
	s := currentSettings(t, a)
	done := make(chan struct{})
	go func() { defer close(done); a.prepare(j, s) }()
	select {
	case <-started:
	case <-time.After(5 * time.Second):
		t.Fatal("request never started")
	}
	if err := a.cancelJob(j.ID, false); err != nil {
		t.Fatal(err)
	}
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("transport did not stop")
	}
	if got := storedJob(t, a, j.ID); got.State != "uncertain" || got.SourceDigest == "" || got.Retryable {
		t.Fatal("canceled in-flight upload lost submission protection")
	}
	if err := a.cancelJob(j.ID, true); err != nil {
		t.Fatal(err)
	}
	j.ID = uuid.NewString()
	j.State = "transcribing"
	if err := put(a.db, "jobs", j.ID, j); err != nil {
		t.Fatal(err)
	}
	if err := a.workers(); err != nil {
		t.Fatal(err)
	}
	if got := storedJob(t, a, j.ID); got.State != "uncertain" || got.Retryable {
		t.Fatal("restarted in-flight request")
	}
}

func TestJobDestinationGuard(t *testing.T) {
	a, _ := recoveryApp(t, func(*http.Request) (*http.Response, error) { t.Fatal("contacted wrong endpoint"); return nil, nil })
	input := serviceInput{Role: provider.Speech, Endpoint: provider.Endpoint{Provider: provider.Compatible, Base: "https://one.example/v1", Model: "custom"}, Key: "first-key"}
	if _, err := a.saveService(input); err != nil {
		t.Fatal(err)
	}
	j := fixtureJob(t, a, "")
	input.Base, input.Key = "https://two.example/v1", "other-key"
	if _, err := a.saveService(input); err != nil {
		t.Fatal(err)
	}
	s := currentSettings(t, a)
	a.prepare(j, s)
	if got := storedJob(t, a, j.ID); got.State != "failed" || !got.Retryable || !strings.Contains(got.Message, "恢复") {
		t.Fatal("did not block endpoint change")
	}
	for _, bad := range []lecture.Job{{Provider: provider.Groq, CloudID: uuid.NewString()}, {Provider: provider.AssemblyAI, CloudID: "../../other"}, {Provider: provider.Bailian, CloudID: "invalid"}} {
		if provider.ValidCloudID(bad) {
			t.Fatal("invalid ID accepted")
		}
		a.cancelRemote(bad)
	}
}
