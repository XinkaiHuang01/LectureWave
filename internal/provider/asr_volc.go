package provider

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"local/lecturewave/internal/lecture"
)

const (
	VolcStandard2 = "volc.seedasr.auc"
	VolcStandard1 = "volc.bigasr.auc"
)

func (e Endpoint) VolcStandard() bool {
	return e.Provider == VolcEngine && e.TOSHost != "" && (e.Model == VolcStandard2 || e.Model == VolcStandard1)
}

// The system credential store holds the entire set. Only speech credentials
// are sent in ASR headers. Only the TOS SDK receives the storage key pair.
type VolcCredentials struct {
	APIKey, AppID, AccessKeyID, SecretAccessKey string
}

func (s Service) VolcCredentials() (VolcCredentials, error) {
	var c VolcCredentials
	if json.Unmarshal([]byte(s.Key), &c) != nil || !tokenPattern.MatchString(c.APIKey) || len(c.APIKey) > 1024 ||
		s.OldConsole && !appIdentifier.MatchString(c.AppID) || !s.OldConsole && c.AppID != "" {
		return c, errors.New("请填写完整的豆包语音凭据。更新时需一并填写存储密钥。")
	}
	if !tokenPattern.MatchString(c.AccessKeyID) || !tokenPattern.MatchString(c.SecretAccessKey) ||
		len(c.AccessKeyID) > 256 || len(c.SecretAccessKey) > 512 {
		return c, errors.New("请填写 TOS 的 AccessKey ID 和 Secret Access Key。")
	}
	return c, nil
}

func VolcEndpoint(j lecture.Job) Endpoint {
	return Endpoint{Provider: j.Provider, Model: j.ASRModel, Base: j.APIBase, TOSHost: j.TOSHost, OldConsole: j.OldConsole}
}

func RetiredVolc(j lecture.Job) bool {
	return j.Provider == VolcEngine && !VolcEndpoint(j).VolcStandard()
}

// A lost submit response can be recovered with the client-generated request
// ID. The worker persists that ID before issuing the billable request.
func volcRequest(ctx context.Context, s Service, id, audioURL string, terms []string) (*http.Request, error) {
	auth, err := s.VolcCredentials()
	if err != nil {
		return nil, err
	}
	if !s.VolcStandard() || !lecture.ValidID(id) || s.Base != Find(Speech, VolcEngine).Base {
		return nil, errors.New("豆包标准版任务配置无效。")
	}
	path, body := "/query", "{}"
	if audioURL != "" {
		path = "/submit"
		params := map[string]any{"model_name": "bigmodel", "show_utterances": true, "enable_punc": true}
		if len(terms) > 0 {
			var words []map[string]string
			for _, term := range terms {
				words = append(words, map[string]string{"word": term})
			}
			params["corpus"] = map[string]string{"context": MustJSON(map[string]any{"hotwords": words})}
		}
		body = MustJSON(map[string]any{
			"user":    map[string]string{"uid": "LectureWave"},
			"audio":   map[string]string{"url": audioURL, "format": "mp3"},
			"request": params,
		})
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, s.Base+path, strings.NewReader(body))
	if err != nil {
		return nil, errors.New("无法创建豆包语音请求。")
	}
	req.Header.Set("Content-Type", "application/json")
	if s.OldConsole {
		req.Header.Set("X-Api-App-Key", auth.AppID)
		req.Header.Set("X-Api-Access-Key", auth.APIKey)
	} else {
		req.Header.Set("X-Api-Key", auth.APIKey)
	}
	req.Header.Set("X-Api-Resource-Id", s.Model)
	req.Header.Set("X-Api-Request-Id", id)
	if path == "/submit" {
		req.Header.Set("X-Api-Sequence", "-1")
	}
	return req, nil
}

// Only unambiguous speech-service failures end the task. In particular,
// 45000001 can be a duplicate submit and 55000001 can be a failed read.
func volcFailure(code string) string {
	switch code {
	case "20000003":
		return "豆包没有识别到有效语音。"
	case "45000002", "45000151":
		return "豆包无法识别这段音频，请检查文件内容和格式。"
	case "45000006":
		return "豆包无法下载临时音频，请检查 TOS 桶域名和读取权限。"
	case "45000130", "45000132":
		return "音频超过豆包的大小或时长限制，请分段后导入。"
	case "45000131":
		return "已达到豆包半小时内的提交时长上限，请稍后重试。"
	case "55001010", "55001011":
		return "豆包因排队或识别超时结束了这次任务。"
	}
	return ""
}

func SubmitVolc(ctx context.Context, s Service, j lecture.Job, audioURL string) error {
	ctx, cancel := context.WithTimeout(ctx, time.Minute)
	defer cancel()
	if audioURL == "" {
		return errors.New("缺少临时音频链接。")
	}
	req, err := volcRequest(ctx, s, j.CloudID, audioURL, j.Terms)
	if err != nil {
		return err
	}
	const stage = "提交豆包转写任务"
	res, err := HTTPClient.Do(req)
	if err != nil {
		return requestFailure(ctx, stage, err)
	}
	defer res.Body.Close()
	code := res.Header.Get("X-Api-Status-Code")
	// Parameter error can also mean a duplicate request. Always query it.
	if code == "45000001" {
		return errors.New("豆包任务状态待确认。")
	}
	if msg := volcFailure(code); msg != "" {
		return fmt.Errorf("%w%s", cloudError{stage, 400, code}, msg)
	}
	if res.StatusCode < 200 || res.StatusCode >= 300 {
		return cloudError{stage, res.StatusCode, ""}
	}
	switch code {
	case "20000000", "20000001", "20000002":
		return nil
	}
	return errors.New("未收到豆包提交状态。")
}

func PollVolc(ctx context.Context, s Service, j lecture.Job) (string, lecture.Transcript, string, error) {
	ctx, cancel := context.WithTimeout(ctx, time.Minute)
	defer cancel()
	var empty lecture.Transcript
	req, err := volcRequest(ctx, s, j.CloudID, "", nil)
	if err != nil {
		return "", empty, "", err
	}
	const stage = "查询豆包转写任务"
	res, err := HTTPClient.Do(req)
	if err != nil {
		return "", empty, "", requestFailure(ctx, stage, err)
	}
	defer res.Body.Close()
	code := res.Header.Get("X-Api-Status-Code")
	if msg := volcFailure(code); msg != "" {
		return "failed", empty, msg, nil
	}
	if res.StatusCode == http.StatusUnauthorized || res.StatusCode == http.StatusForbidden {
		return "uncertain", empty, "请核对豆包语音凭据和模型权限后查询原任务。", nil
	}
	if code == "45000001" || res.StatusCode == http.StatusNotFound {
		return "uncertain", empty, "豆包无法确认原任务，请在控制台核对用量后查询原任务。", nil
	}
	if res.StatusCode < 200 || res.StatusCode >= 300 {
		return "", empty, "", cloudError{stage, res.StatusCode, ""}
	}
	switch code {
	case "20000001", "20000002":
		return "recognizing", empty, "", nil
	case "20000000":
		var data struct{ Result json.RawMessage }
		if err := decodeCloudJSON(res, stage, &data); err != nil {
			return "", empty, "", err
		}
		// The documented result is a list, but mono examples return an object.
		type channel struct {
			Text       string
			Utterances []lecture.Segment
		}
		var results []channel
		raw := bytes.TrimSpace(data.Result)
		if len(raw) > 0 && raw[0] == '{' {
			raw = append(append([]byte{'['}, raw...), ']')
		}
		if json.Unmarshal(raw, &results) == nil && len(results) == 1 {
			t := speechResult(results[0].Text, results[0].Utterances)
			if t.Text != "" {
				return "done", t, "", nil
			}
		}
		return "", empty, "", errors.New("豆包未返回有效文稿。")
	default:
		return "", empty, "", errors.New("豆包未返回有效任务状态。")
	}
}
