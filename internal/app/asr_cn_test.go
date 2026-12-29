package app

import (
	"errors"
	"io"
	"net/http"
	"strconv"
	"strings"
	"testing"

	"local/lecturewave/internal/lecture"
	"local/lecturewave/internal/provider"
)

func TestIflyOrderSurvivesProviderChange(t *testing.T) {
	var nonce string
	count := 0
	const id = "order-fixture-ID"
	a, _ := recoveryApp(t, func(r *http.Request) (*http.Response, error) {
		count++
		query := r.URL.Query()
		if r.Method != "POST" || r.URL.Host != "office-api-ist-dx.iflyaisol.com" || query.Get("accessKeyId") != "id-1" || query.Get("dateTime") == "" || r.Header.Get("signature") == "" || r.Header.Get("Authorization") != "" || strings.Contains(r.URL.String(), "secret-value") {
			t.Fatal("unexpected order request")
		}
		if count == 1 {
			data, err := io.ReadAll(r.Body)
			nonce = query.Get("signatureRandom")
			if err != nil || r.URL.Path != "/v2/upload" || r.Header.Get("Content-Type") != "application/octet-stream" || r.ContentLength != int64(len(data)) || len(data) < 500 || query.Get("fileName") != "lecture.mp3" || query.Get("fileSize") != strconv.Itoa(len(data)) || query.Get("appId") != "app1" || query.Get("duration") == "" || query.Get("language") != "autodialect" || !provider.ValidQueryNonce(nonce) || strings.Contains(r.URL.RawQuery, "test-terms") {
				t.Fatal("wrong upload payload")
			}
			return jsonResponse(200, `{"code":"000000","content":{"orderId":"`+id+`"}}`), nil
		}
		if r.URL.Path != "/v2/getResult" || r.Header.Get("Content-Type") != "application/json" || query.Get("orderId") != id || query.Get("signatureRandom") != nonce || query.Get("appId") != "" || query.Get("resultType") != "transfer" {
			t.Fatal("incorrect polling parameters")
		}
		if count == 2 {
			return jsonResponse(200, `{"code":"000000","content":{"orderInfo":{"status":3}}}`), nil
		}
		line := `{"st":{"bg":"240","ed":"1540","rt":[{"ws":[{"cw":[{"w":"第一","wp":"n"},{"w":"第二"}]},{"cw":[{"w":"段","wp":"n"}]},{"cw":[{"w":"。","wp":"p"}]}]}]}}`
		result := provider.MustJSON(map[string]any{"lattice": []map[string]string{{"json_1best": line}}})
		return jsonResponse(200, `{"code":"000000","content":{"orderInfo":{"orderId":"`+id+`","status":4},"orderResult":`+provider.MustJSON(result)+`}}`), nil
	})
	savePreset(t, a, provider.Speech, provider.IFlytek, provider.MustJSON(provider.AppCredential{AppID: "app1", KeyID: "id-1", Secret: "secret-value"}))
	j := fixtureJob(t, a, "test-terms")
	a.prepare(j, currentSettings(t, a))
	savePreset(t, a, provider.Speech, provider.Groq, "different-credential")
	a.keys = nil
	for _, state := range []string{"recognizing", "done"} {
		j = storedJob(t, a, j.ID)
		if j.State != "recognizing" || j.CloudID != id || !provider.ValidCloudID(j) || j.QueryNonce != nonce || strings.Contains(provider.MustJSON(j), "id-1") {
			t.Fatal("missing order data or saved credential")
		}
		a.checkCloud(j, currentSettings(t, a))
		if job := storedJob(t, a, j.ID); job.State != state {
			t.Fatal("unexpected order state", job.State, job.Message)
		}
	}
	tr, err := get[lecture.Transcript](a.db, "transcripts", j.ID)
	if err != nil || tr.Text != "第一段。" || !strings.Contains(lecture.Export(j, tr, "srt"), "00:00:00,240 --> 00:00:01,540") || count != 3 {
		t.Fatal("unexpected transcript", err)
	}
}

func TestIflySubmissionRecovery(t *testing.T) {
	for _, tc := range []struct {
		code, state string
		retry       bool
	}{{"100007", "failed", true}, {"100012", "failed", true}, {"000000", "uncertain", false}, {"unknown", "uncertain", false}} {
		t.Run(tc.code, func(t *testing.T) {
			a, _ := recoveryApp(t, func(r *http.Request) (*http.Response, error) {
				return jsonResponse(200, `{"code":"`+tc.code+`","desc":"private error"}`), nil
			})
			savePreset(t, a, provider.Speech, provider.IFlytek, provider.MustJSON(provider.AppCredential{AppID: "app1", KeyID: "id-1", Secret: "secret-value"}))
			j := fixtureJob(t, a, "")
			a.prepare(j, currentSettings(t, a))
			j = storedJob(t, a, j.ID)
			if j.State != tc.state || j.Retryable != tc.retry || strings.Contains(j.Message, "private") {
				t.Fatal(j.State, j.Message)
			}
		})
	}
}

func TestProviderTermsBeforeEnqueue(t *testing.T) {
	for _, tc := range []struct{ id, key, term string }{
		{provider.OpenAI, "token", "abc<def"},
		{provider.AssemblyAI, "token", "one two three four five six seven"},
		{provider.Tencent, provider.MustJSON(provider.AppCredential{AppID: "123", KeyID: "id", Secret: "key"}), "这是超过十个汉字的一个热词"},
		{provider.Tencent, provider.MustJSON(provider.AppCredential{AppID: "123", KeyID: "id", Secret: "key"}), "one|two"},
	} {
		t.Run(tc.id, func(t *testing.T) {
			a, _ := recoveryApp(t, func(r *http.Request) (*http.Response, error) { return nil, errors.New("unexpected request") })
			v := savePreset(t, a, provider.Speech, tc.id, tc.key)
			source := localRecording(t, "testdata/synthetic.m4a")
			if _, err := a.addJob(source.Path, "12345678-1234-1234-1234-123456789000", "", tc.term); err == nil || !strings.Contains(err.Error(), "热词") {
				t.Fatal("bad keyword reached queue", err)
			}
			if err := v.ASR.ValidateTerms([]string{"工学", "信号处理"}); err != nil {
				t.Fatal(err)
			}
		})
	}
}
