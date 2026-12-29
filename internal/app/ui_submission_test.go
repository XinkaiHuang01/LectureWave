package app

import (
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"local/lecturewave/internal/lecture"
	"local/lecturewave/internal/media"
	"local/lecturewave/internal/provider"
)

// Keep the model and worker queue separate. No test needs an actual API key
// or a cloud job, and the pending state is observable before completion.
func suggestionDraft(t *testing.T) *nativeTest {
	t.Helper()
	q := newNativeTest(t)
	q.s.connection.ASR.Ready, q.s.connection.LLM.Ready, q.s.connection.AutoFill = true, true, true
	if err := put(q.a.db, "settings", 2, legacySettings{AutoFill: true}); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"A.m4a", "B.m4a"} {
		path := filepath.Join(q.a.root, name)
		if err := os.WriteFile(path, []byte(name), 0600); err != nil {
			t.Fatal(err)
		}
		q.s.draft.appendFiles([]media.LocalFile{localRecording(t, path)})
	}
	return q
}

func suggestionReply(terms ...string) *http.Response {
	content := provider.MustJSON(provider.Suggestions{Course: "样本课程", Terms: terms})
	return jsonResponse(200, `{"choices":[{"finish_reason":"stop","message":{"content":`+provider.MustJSON(content)+`}}]}`)
}

func TestNativeStartWaitsForVocabulary(t *testing.T) {
	for _, debounced := range []bool{false, true} {
		t.Run(fmt.Sprintf("debounced=%t", debounced), func(t *testing.T) {
			q := suggestionDraft(t)
			d := &q.s.draft
			var calls atomic.Int32
			received := make(chan map[string]string, 2)
			release := make(chan struct{})
			provider.HTTPClient = &http.Client{Transport: roundTrip(func(r *http.Request) (*http.Response, error) {
				calls.Add(1)
				var req struct{ Messages []struct{ Content string } }
				var payload map[string]string
				if json.NewDecoder(r.Body).Decode(&req) != nil || len(req.Messages) != 2 || json.Unmarshal([]byte(req.Messages[1].Content), &payload) != nil {
					return nil, fmt.Errorf("invalid request")
				}
				select {
				case received <- payload:
				case <-r.Context().Done():
					return nil, r.Context().Err()
				}
				select {
				case <-release:
				case <-r.Context().Done():
					return nil, r.Context().Err()
				}
				return suggestionReply("频率", "振幅"), nil
			})}
			if debounced {
				d.course = "声学"
				q.s.scheduleSuggestions(time.Hour)
				q.s.start()
			} else {
				q.s.scheduleSuggestions(0)
			}
			select {
			case values := <-received:
				if (debounced && values["course"] != "声学") || (!debounced && values["fileName"] != "A.m4a") || len(values) != 1 {
					t.Fatal(values)
				}
			case <-time.After(3 * time.Second):
				t.Fatal("start did not flush pending request")
			}
			q.s.start()
			q.s.start()
			q.Frame()
			if !d.waiting || d.submitting || len(q.s.jobs) != 0 || !q.HasText("等待热词后转写…") {
				t.Fatal("failed to join model request")
			}
			close(release)
			q.settle()
			if calls.Load() != 1 || len(d.files) != 0 || len(q.s.jobs) != 2 {
				t.Fatalf("requests=%d jobs=%d files=%d", calls.Load(), len(q.s.jobs), len(d.files))
			}
			course := "样本课程"
			if debounced {
				course = "声学"
			} else if d.course != "" || len(d.terms) != 0 {
				t.Fatal("inferred fields left in draft")
			}
			for _, j := range q.s.jobs {
				if j.Course != course || !slices.Equal(j.Terms, []string{"频率", "振幅"}) {
					t.Fatal(j)
				}
			}
		})
	}
}

func TestNativeIncompleteVocabularyKeepsDraft(t *testing.T) {
	q := suggestionDraft(t)
	var calls atomic.Int32
	provider.HTTPClient = &http.Client{Transport: roundTrip(func(r *http.Request) (*http.Response, error) {
		switch calls.Add(1) {
		case 1:
			return nil, fmt.Errorf("offline")
		case 2:
			return suggestionReply(), nil
		case 3:
			return jsonResponse(200, `{"choices":[{"finish_reason":"length","message":{"content":"{}"}}]}`), nil
		default:
			return suggestionReply("频率"), nil
		}
	})}
	for range 3 {
		q.s.start()
		q.settle()
		d := &q.s.draft
		if len(d.files) != 2 || d.working() || d.suggesting || d.warning == "" || len(q.s.jobs) != 0 {
			t.Fatalf("error lost pending files or queued prematurely: %+v", d)
		}
	}
	q.s.start()
	q.settle()
	if calls.Load() != 4 || len(q.s.jobs) != 2 || len(q.s.draft.files) != 0 {
		t.Fatal("explicit retry did not finish")
	}
}

func TestNativePendingStartCanBeSuperseded(t *testing.T) {
	for _, manual := range []bool{false, true} {
		t.Run(fmt.Sprintf("manual=%t", manual), func(t *testing.T) {
			q := suggestionDraft(t)
			d := &q.s.draft
			var calls atomic.Int32
			provider.HTTPClient = &http.Client{Transport: roundTrip(func(*http.Request) (*http.Response, error) {
				calls.Add(1)
				return suggestionReply("旧结果"), nil
			})}
			q.s.start()
			q.a.wg.Wait() // Response is waiting for the next UI update.
			if manual {
				d.word = "手动术语"
				d.editedTerms()
			} else {
				if err := put(q.a.db, "settings", 2, legacySettings{AutoFill: false}); err != nil {
					t.Fatal(err)
				}
				q.s.connection.AutoFill = false
				q.s.scheduleSuggestions(0)
			}
			q.settle()
			if d.working() || d.course != "" || len(d.files) != 2 || len(q.s.jobs) != 0 {
				t.Fatal("a stale suggestion submitted a job")
			}
			q.s.start()
			q.settle()
			if calls.Load() != 1 || len(q.s.jobs) != 2 {
				t.Fatal("extra request or missing file")
			}
			var want []string
			if manual {
				want = []string{"手动术语"}
			}
			for _, j := range q.s.jobs {
				if !slices.Equal(j.Terms, want) {
					t.Fatal("stale terms replaced current terms")
				}
			}
		})
	}
}

func (q *nativeTest) acknowledge(label, action string) {
	q.t.Helper()
	if b, ok := q.AccessByRole(ui.RoleButton, action); !ok || !b.Disabled {
		q.t.Fatal("confirmation should start disabled", action)
	}
	b, ok := q.AccessByRole(ui.RoleCheckBox, label)
	if !ok {
		q.t.Fatal("missing acknowledgment", label)
	}
	q.ClickAt(b.Bounds.X+8, b.Bounds.Y+b.Bounds.H/2)
	q.Frame()
	if b, ok := q.AccessByRole(ui.RoleButton, action); !ok || b.Disabled {
		q.t.Fatal("acknowledgment didn't enable action", action)
	}
	q.click(action)
	q.settle()
}

func TestNativeSubmissionReview(t *testing.T) {
	q := newNativeTest(t)
	q.SetSize(320, 520)
	j := lecture.Job{ID: exampleJobs()[0].ID, Name: "样本课程.m4a", State: "uncertain", Duration: 301, SubmittedAt: time.Now().UnixMilli()}
	if err := put(q.a.db, "jobs", j.ID, j); err != nil {
		t.Fatal(err)
	}
	q.a.changed()
	q.settle()
	q.click("文稿库")
	q.click("需关注")
	for _, action := range []string{"取消", "查询原任务", "重试"} {
		if _, ok := q.Find(action); ok {
			t.Fatal("unsafe action", action)
		}
	}
	q.click("如何核查")
	if q.s.pendingAction == nil || !strings.Contains(q.s.pendingAction.detail, "本机提交时间") {
		t.Fatal("missing submission time")
	}
	visibleControl(t, q, "解除保护", 320, 520)
	q.click("返回")
	q.click("如何核查")
	q.acknowledge("我已核查，允许重新导入", "解除保护")
	saved, err := get[lecture.Job](q.a.db, "jobs", j.ID)
	if err != nil || saved.State != "closed" || !strings.Contains(saved.Message, "未撤销") || len(q.s.jobs) != 1 {
		t.Fatal(saved, err)
	}
	q.click("已停止")
	if !q.HasText("本地已结束") {
		t.Fatal("reviewed job missing from history")
	}
}

func TestNativeDuplicateOnlyImportsConfirmedFile(t *testing.T) {
	q := newNativeTest(t)
	q.s.connection.ASR.Ready = true
	q.SetSize(390, 844)
	d := &q.s.draft
	j := lecture.Job{ID: exampleJobs()[0].ID, Name: "样本课程.m4a", State: "uncertain", Size: media.WholeSourceLimit + 1}
	for _, name := range []string{"A.m4a", "B.m4a"} {
		path := filepath.Join(q.a.root, name)
		if err := os.WriteFile(path, make([]byte, j.Size), 0600); err != nil {
			t.Fatal(err)
		}
		d.appendFiles([]media.LocalFile{localRecording(t, path)})
	}
	var err error
	j.SourceDigest, err = media.ReadSource(d.files[0].Path, j.Size)
	if err != nil {
		t.Fatal(err)
	}
	if err = put(q.a.db, "jobs", j.ID, j); err != nil {
		t.Fatal(err)
	}
	firstID, secondID := d.files[0].id, d.files[1].id
	q.s.start()
	q.settle()
	if len(d.files) != 2 || d.files[0].previous != j.ID || d.files[1].previous != j.ID {
		t.Fatal(d.files)
	}
	q.click("核查")
	q.acknowledge("我已核查，确认是不同文件", "只转写此项")
	if len(d.files) != 1 || d.files[0].id != secondID || d.files[0].previous != j.ID || len(q.s.jobs) != 2 {
		t.Fatal("confirmation applied to wrong batch")
	}
	saved, err := get[lecture.Job](q.a.db, "jobs", firstID)
	if err != nil || saved.State != "queued" || saved.AllowSource != j.ID {
		t.Fatal(saved, err)
	}
	old, err := get[lecture.Job](q.a.db, "jobs", j.ID)
	if err != nil || old.State != "uncertain" {
		t.Fatal("original protection was removed")
	}
}
