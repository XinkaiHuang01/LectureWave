package app

import (
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"local/lecturewave/internal/lecture"
	"local/lecturewave/internal/provider"
)

func freshConnectionTest(t *testing.T) *nativeTest {
	t.Helper()
	q := newNativeTest(t)
	q.a.vault, q.a.keys = testCredentials{}, nil
	q.s.connection = publicSettings(currentSettings(t, q.a))
	q.Frame()
	return q
}

func (q *nativeTest) provider(name string) {
	q.t.Helper()
	q.click("选择服务商")
	q.click(name)
	q.Advance(200 * time.Millisecond)
	if f := q.s.settings.form(); f.name != name || provider.Find(q.s.settings.role(), f.Provider).Name != name {
		q.t.Fatalf("provider did not change to %q", name)
	}
}

func TestNativeServicePanes(t *testing.T) {
	q := freshConnectionTest(t)
	q.click("连接设置")
	p := q.s.settings
	q.Type("sk-do-not-send")
	q.provider("Groq")
	if p.form().key != "" || p.form().Model != "whisper-large-v3-turbo" {
		t.Fatal("provider switch carried over typed credential or model")
	}
	q.field("Groq API Key")
	q.Type("speech-test-token")
	q.click("转写模型名称")
	q.click("whisper-large-v3")
	q.click("大语言模型")
	if p.role() != provider.Language || p.form().key != "" {
		t.Fatal("speech form leaked into model configuration")
	}
	q.provider("DeepSeek")
	q.field("DeepSeek API Key")
	q.Type("text-test-token")
	if !q.HasText("音频转写页也有未保存的更改，请分别保存。") {
		t.Fatal("missing dirty pane warning")
	}
	q.click("保存本页")
	q.settle()
	if p.problem || q.s.connection.ASR.Ready || !q.s.connection.LLM.Ready || p.form().key != "" {
		t.Fatal("LLM save", p.message)
	}
	q.click("音频转写")
	if p.form().key != "speech-test-token" || p.form().Model != "whisper-large-v3" || p.form().Provider != provider.Groq {
		t.Fatal("tab switch lost unsaved edits")
	}
	q.click("保存本页")
	q.settle()
	if p.problem || !q.s.connection.ASR.Ready || q.s.connection.LLM.Provider != provider.DeepSeek {
		t.Fatal("ASR save", p.message)
	}
	q.click("完成")
	if p.panes[0].key != "" || p.panes[1].key != "" || q.s.settings != nil {
		t.Fatal("closing retained credential drafts")
	}
	q.click("连接设置")
	q.click("大语言模型")
	if q.s.settings.role() != provider.Language || q.s.settings.form().Provider != provider.DeepSeek || q.s.settings.form().key != "" {
		t.Fatal("wrong settings entry point")
	}
	q.provider("不使用大语言模型")
	q.click("保存本页")
	q.settle()
	q.click("完成")
	if q.s.connection.LLM.Ready || !q.s.connection.ASR.Ready {
		t.Fatal("ASR is not independent")
	}
	q.s.drop([]string{localRecording(t, "testdata/synthetic.m4a").Path})
	q.settle()
	q.click("开始转写")
	q.settle()
	if len(q.s.jobs) != 1 || q.s.jobs[0].Provider != provider.Groq || q.s.jobs[0].ASRModel != "whisper-large-v3" {
		t.Fatal("wrong queue configuration")
	}
	q.s.batchCorrection(exampleJobs()[1:2])
	if q.s.settings == nil || q.s.settings.role() != provider.Language {
		t.Fatal("missing LLM should open only the language pane")
	}
}

func TestNativeCredentialFieldsTencent(t *testing.T) {
	q := freshConnectionTest(t)
	q.SetSize(390, 844)
	q.click("连接设置")
	q.provider("腾讯云 · 极速版")
	for _, item := range [][2]string{{"AppID", "123456789"}, {"SecretID", "id-Synthetic"}, {"SecretKey", "a-test-secret"}} {
		label := "腾讯云 " + item[0]
		q.field(label)
		q.Type(item[1])
		elem, ok := q.AccessByRole(ui.RoleTextField, label)
		if !ok || !elem.Password || elem.Value == item[1] {
			t.Fatal("unmasked credential")
		}
	}
	q.click("保存本页")
	q.settle()
	if q.s.settings.problem || q.s.connection.ASR.Provider != provider.Tencent {
		t.Fatal("Tencent credentials", q.s.settings.message)
	}
	cfg := currentSettings(t, q.a)
	raw := provider.MustJSON(cfg)
	for _, value := range []string{"a-test-secret", "123456789", "id-Synthetic"} {
		if strings.Contains(raw, value) {
			t.Fatal("saved credential in settings")
		}
	}
	if _, err := cfg.ASR.AppCredential(); err != nil {
		t.Fatal(err)
	}
	q.click("完成")
	q.click("连接设置")
	if q.s.settings.form().key != "" || q.s.settings.form().appID != "" || q.s.settings.form().secretID != "" {
		t.Fatal("prefilled credentials")
	}
	q.click("保存本页")
	q.settle()
	if q.s.settings.problem {
		t.Fatal("unable to reuse credentials")
	}
}

func TestNativeCustomServiceNarrowWindow(t *testing.T) {
	q := freshConnectionTest(t)
	q.SetSize(320, 520)
	q.click("连接设置")
	q.click("选择服务商")
	q.Key(0, ui.KeyEnd)
	q.Key(0, ui.KeyEnter)
	q.Frame()
	if q.s.settings.form().Provider != provider.Compatible {
		t.Fatal("last provider unreachable by keyboard")
	}
	q.field("Base URL")
	q.Type("http://127.0.0.1:8090/v1")
	q.Scroll(150, 288, 0, 650)
	q.Advance(250 * time.Millisecond)
	visibleControl(t, q, "使用 Whisper 扩展参数", 320, 520)
	q.click("使用 Whisper 扩展参数")
	q.click("保存本页")
	q.settle()
	cfg := currentSettings(t, q.a)
	if !cfg.ASR.Ready() || !cfg.ASR.Whisper || cfg.ASR.Key != "" || cfg.ASR.Base != "http://127.0.0.1:8090/v1" {
		t.Fatal("local connection not saved", q.s.settings.message)
	}
	q.click("大语言模型")
	visibleControl(t, q, "选择服务商", 320, 520)
	q.provider("DeepSeek")
	q.Scroll(150, 288, 0, 650)
	q.Advance(250 * time.Millisecond)
	visibleControl(t, q, "自动填写课程和热词", 320, 520)
	visibleControl(t, q, "拉取模型", 320, 520)
	q.click("保存本页")
	q.settle()
	if !q.s.settings.problem || !strings.Contains(q.s.settings.message, "API Key") {
		t.Fatal("model credential required")
	}
	visibleControl(t, q, "保存本页", 320, 520)
	q.click("取消")
}

func TestNativeUnconfiguredLLMAndAutoFill(t *testing.T) {
	q := freshConnectionTest(t)
	view := savePreset(t, q.a, provider.Language, provider.DeepSeek, "for-text")
	q.s.connection = view
	q.click("连接设置")
	q.click("大语言模型")
	q.click("自动填写课程和热词")
	q.click("保存本页")
	q.settle()
	q.click("完成")
	if !q.s.connection.AutoFill || q.s.connection.ASR.Ready {
		t.Fatal("LLM-only setup")
	}
	calls := 0
	provider.HTTPClient = &http.Client{Transport: roundTrip(func(r *http.Request) (*http.Response, error) {
		calls++
		if r.URL.Host != "api.deepseek.com" || r.URL.Path != "/chat/completions" || r.Header.Get("Authorization") != "Bearer for-text" {
			t.Error("unexpected destination")
		}
		return suggestionReply("频率"), nil
	})}
	q.s.drop([]string{localRecording(t, "testdata/synthetic.m4a").Path})
	q.settle()
	if calls != 1 || len(q.s.draft.terms) != 1 {
		t.Fatal("LLM requires speech configuration")
	}
	q.click("连接设置")
	if q.s.settings.role() != provider.Speech {
		t.Fatal("expected speech settings")
	}
	q.provider("Groq")
	q.field("Groq API Key")
	q.Type("for-speech")
	q.click("保存本页")
	q.settle()
	if calls != 1 {
		t.Fatal("ASR-only save repeated auto-fill request")
	}
}

func TestNativeProviderChangeCancelsPendingStart(t *testing.T) {
	q := suggestionDraft(t)
	calls := 0
	provider.HTTPClient = &http.Client{Transport: roundTrip(func(r *http.Request) (*http.Response, error) {
		calls++
		return suggestionReply("已生成的术语"), nil
	})}
	q.s.start()
	q.a.wg.Wait()
	if !q.s.draft.waiting {
		t.Fatal("expected pending import")
	}
	q.s.openSettings()
	p := q.s.settings
	p.form().selectProvider(q.s.connection, provider.Speech, provider.Groq)
	p.form().key = "fixture"
	q.s.saveConnection(p)
	q.settle()
	if p.problem || q.s.draft.waiting || len(q.s.jobs) != 0 || len(q.s.draft.files) != 2 || len(q.s.draft.terms) != 1 || calls != 1 {
		t.Fatal("speech destination changed during a pending start")
	}
}

func TestNativeVolcCredentialSwitch(t *testing.T) {
	q := freshConnectionTest(t)
	q.SetSize(390, 844)
	q.click("连接设置")
	q.provider("火山引擎 · 豆包标准版")
	if q.s.settings.form().Model != provider.VolcStandard2 {
		t.Fatal("default model must be 2.0")
	}
	q.click("标准版 1.0")
	if q.s.settings.form().Model != provider.VolcStandard1 {
		t.Fatal("standard edition selection failed")
	}
	q.field("火山引擎 API Key")
	q.Type("temporary-token")
	q.click("使用旧版控制台凭据")
	if q.s.settings.form().key != "" {
		t.Fatal("moved new-console key into old-console token")
	}
	q.field("火山引擎 AppID")
	q.Type("sample123")
	q.field("火山引擎 Access Token")
	q.Type("old-console-token")
	q.Scroll(192, 390, 0, 700)
	q.Advance(250 * time.Millisecond)
	q.field("TOS 桶外网域名")
	q.Type("example.tos-cn-beijing.volces.com")
	for _, name := range []string{"TOS AccessKey ID", "TOS Secret Access Key"} {
		q.field(name)
		q.Type("fixture-key")
		if e, ok := q.AccessByRole(ui.RoleTextField, name); !ok || !e.Password || e.Value == "fixture-key" {
			t.Fatal("TOS credential unmasked")
		}
	}
	q.click("保存本页")
	q.settle()
	auth, err := currentSettings(t, q.a).ASR.VolcCredentials()
	if err != nil || auth.AppID != "sample123" || auth.APIKey != "old-console-token" || auth.AccessKeyID != "fixture-key" || auth.SecretAccessKey != "fixture-key" {
		t.Fatal("legacy provider credentials", err)
	}
	q.Scroll(192, 390, 0, -700)
	q.Advance(250 * time.Millisecond)
	q.provider("科大讯飞 · 录音文件转写")
	for _, item := range [][2]string{{"AppID", "id1"}, {"APIKey", "api-key-id"}, {"APISecret", "sample-secret"}} {
		q.field("科大讯飞 " + item[0])
		q.Type(item[1])
	}
	q.click("转写模型名称")
	q.click("autominor")
	q.click("保存本页")
	q.settle()
	if cfg := currentSettings(t, q.a); cfg.ASR.Provider != provider.IFlytek || cfg.ASR.OldConsole || cfg.ASR.Model != "autominor" || !cfg.ASR.Ready() {
		t.Fatal("iflytek credentials", q.s.settings.message)
	}
}

func TestNativeReviewedResume(t *testing.T) {
	q := freshConnectionTest(t)
	q.s.connection = savePreset(t, q.a, provider.Speech, provider.Groq, "test-speech")
	j := fixtureJob(t, q.a, "")
	j.State, j.SubmittedAt, j.Part, j.Parts, j.CompletedParts = "uncertain", 123456789, 2, 4, 1
	if err := put(q.a.db, "jobs", j.ID, j); err != nil {
		t.Fatal(err)
	}
	q.s.setRecords([]lecture.Job{j})
	q.s.current = libraryPage
	q.SetSize(320, 520)
	q.click("续转")
	if b, ok := q.AccessByRole(ui.RoleButton, "继续转写"); !ok || !b.Disabled {
		t.Fatal("missing repeat-charge guard")
	}
	q.click("已核查，接受本段可能重复计费")
	q.click("继续转写")
	q.settle()
	if got := storedJob(t, q.a, j.ID); got.State != "queued" || got.CompletedParts != 1 {
		t.Fatal("lost progress after review")
	}
}

func TestNativeSingleConnectionEntry(t *testing.T) {
	q := freshConnectionTest(t)
	for _, enabled := range []bool{false, true} {
		q.s.connection.AutoFill = enabled
		q.Frame()
		entries := 0
		for _, e := range q.AccessAll() {
			if e.Role == ui.RoleButton {
				switch e.Name {
				case "连接设置":
					entries++
				case "智能填写设置", "智能填写已开启", "配置音频转写":
					t.Fatalf("additional settings entry %s", e.Name)
				}
			}
		}
		if entries != 1 || q.HasText("智能填写已开启") != enabled || q.HasText("智能填写设置") {
			t.Fatalf("toolbar count %d, auto-fill %v", entries, enabled)
		}
		if enabled {
			if _, ok := q.AccessByRole(ui.RoleStatus, "智能填写已开启"); !ok {
				t.Fatal("missing auto-fill status")
			}
			q.click("智能填写已开启")
			if q.s.settings != nil {
				t.Fatal("status is interactive")
			}
		}
	}
}

func TestNativeModelFetchSize(t *testing.T) {
	for _, size := range [][2]int{{1440, 900}, {834, 1194}, {390, 844}, {320, 520}} {
		t.Run(fmt.Sprint(size), func(t *testing.T) {
			q := freshConnectionTest(t)
			q.s.connection = savePreset(t, q.a, provider.Language, provider.DeepSeek, "fixture")
			q.SetSize(size[0], size[1])
			q.s.openModelSettings()
			q.Frame()
			if size[0] == 320 {
				q.Scroll(160, 280, 0, 650)
				q.Advance(250 * time.Millisecond)
			}
			bounds := func() [3]ui.Rect {
				t.Helper()
				dialog, ok := q.AccessByRole(ui.RoleDialog, "连接设置")
				if !ok {
					t.Fatal("missing settings dialog")
				}
				return [3]ui.Rect{dialog.Bounds, visibleControl(t, q, "保存本页", size[0], size[1]), visibleControl(t, q, "拉取模型", size[0], size[1])}
			}
			before := bounds()
			for _, response := range []struct {
				code         int
				body, status string
			}{
				{200, `{"data":[{"id":"deepseek-flash"},{"id":"deepseek-v4-pro"}]}`, "已获取 2 个"},
				{200, `{"data":[]}`, "暂无模型"},
				{401, `{"error":{"code":"invalid_api_key"}}`, "拉取失败"},
			} {
				provider.HTTPClient = &http.Client{Transport: roundTrip(func(r *http.Request) (*http.Response, error) {
					if r.Method != "GET" || r.URL.Path != "/models" {
						t.Error("wrong model list request")
					}
					return jsonResponse(response.code, response.body), nil
				})}
				q.click("拉取模型")
				if got := bounds(); got != before || !q.HasText("拉取中…") {
					t.Fatalf("fetching: %v -> %v", before, got)
				}
				q.settle()
				if got := bounds(); got != before || !q.HasText(response.status) {
					t.Fatalf("%s: %v -> %v, %v", response.status, before, got, q.Texts())
				}
			}
		})
	}
}

func TestNativeOfficialKeyLinks(t *testing.T) {
	q := freshConnectionTest(t)
	old := openConsole
	t.Cleanup(func() { openConsole = old })
	var opened []string
	openConsole = func(address string) error { opened = append(opened, address); return nil }
	for _, role := range []provider.Role{provider.Speech, provider.Language} {
		q.s.showSettings(role)
		for _, svc := range provider.Presets(role) {
			f := q.s.settings.form()
			f.selectProvider(q.s.connection, role, svc.ID)
			f.key = "never-send-me"
			q.Frame()
			n := 0
			for _, elem := range q.AccessAll() {
				if elem.Role == ui.RoleButton && elem.Name == "获取密钥" {
					n++
				}
			}
			if svc.ID == provider.Disabled || svc.ID == provider.Compatible {
				if n != 0 || f.keyConsole() != "" {
					t.Fatal("custom endpoint key link")
				}
				continue
			}
			u, err := url.Parse(f.keyConsole())
			if n != 1 || err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil || strings.Contains(u.String(), f.key) {
				t.Fatalf("invalid console for %s %s, %d buttons", role, svc.ID, n)
			}
			opened = nil
			q.click("获取密钥")
			if len(opened) != 1 || opened[0] != keyConsoles[svc.ID] {
				t.Fatalf("console for %s", svc.ID)
			}
			if svc.ID == provider.VolcEngine {
				q.click("管理存储桶")
				q.click("使用旧版控制台凭据")
				q.click("获取密钥")
				if len(opened) != 3 || opened[1] != tosConsole || opened[2] != "https://console.volcengine.com/speech/app" {
					t.Fatal("storage and application links crossed")
				}
			}
		}
		q.click("关闭设置")
	}
	openConsole = func(string) error { return errors.New("private failure") }
	q.click("连接设置")
	q.click("获取密钥")
	if !q.s.settings.problem || !q.HasText("无法打开浏览器") || q.HasText("private failure") {
		t.Fatal("failed external link")
	}
}

func TestNativeVolcSavedKeyAndScroll(t *testing.T) {
	q := freshConnectionTest(t)
	q.click("连接设置")
	q.provider("火山引擎 · 豆包标准版")
	for _, entry := range [][2]string{{"火山引擎 API Key", "voice-fixture"}, {"TOS 桶外网域名", fixtureTOS}, {"TOS AccessKey ID", "storage-id"}, {"TOS Secret Access Key", "storage-secret"}} {
		q.field(entry[0])
		q.Type(entry[1])
	}
	q.click("保存本页")
	q.settle()
	p := q.s.settings
	f := p.form()
	if p.problem || f.key != "" || f.tosID != "" || f.tosSecret != "" || !q.s.connection.ASR.Ready || f.Model != provider.VolcStandard2 {
		t.Fatal("speech settings", p.message)
	}
	q.click("完成")
	q.SetSize(320, 520)
	q.click("连接设置")
	q.click("标准版 1.0")
	q.Scroll(160, 280, 0, 950)
	q.Advance(250 * time.Millisecond)
	visibleControl(t, q, "TOS Secret Access Key", 320, 520)
	q.click("大语言模型")
	visibleControl(t, q, "选择服务商", 320, 520)
	q.click("音频转写")
	visibleControl(t, q, "TOS Secret Access Key", 320, 520)
	q.click("保存本页")
	q.settle()
	if q.s.settings.problem || currentSettings(t, q.a).ASR.Model != provider.VolcStandard1 {
		t.Fatal("unable to reuse original credentials", q.s.settings.message)
	}
	q.click("完成")
	q.click("连接设置")
	visibleControl(t, q, "选择服务商", 320, 520)
	visibleControl(t, q, "标准版 1.0", 320, 520)
}

func TestNativeSaveOnlyChangedConnection(t *testing.T) {
	q := freshConnectionTest(t)
	q.s.connection = savePreset(t, q.a, provider.Language, provider.DeepSeek, "text-fixture")
	q.click("连接设置")
	expectDisabled := func(name string, disabled bool) {
		t.Helper()
		if b, ok := q.AccessByRole(ui.RoleButton, name); !ok || b.Disabled != disabled {
			t.Fatalf("%s: got disabled=%v found=%v, want disabled=%v", name, b.Disabled, ok, disabled)
		}
	}
	expectDisabled("保存本页", false)
	q.click("大语言模型")
	expectDisabled("保存本页", true)
	expectDisabled("测试已保存连接", false)
	q.click("自动填写课程和热词")
	expectDisabled("保存本页", false)
	expectDisabled("测试已保存连接", true)
	q.click("自动填写课程和热词")
	expectDisabled("保存本页", true)
	q.field("DeepSeek API Key")
	q.Type("new-key")
	expectDisabled("保存本页", false)
	q.Key(ui.Cmd, ui.KeyA)
	q.Key(0, ui.KeyBackspace)
	expectDisabled("保存本页", true)
	q.provider("不使用大语言模型")
	expectDisabled("保存本页", false)
	q.click("保存本页")
	q.settle()
	expectDisabled("保存本页", true)
	q.click("完成")
}
