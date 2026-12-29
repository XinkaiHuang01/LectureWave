package provider

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"

	"local/lecturewave/internal/lecture"
)

func UploadAssembly(ctx context.Context, s Service, file string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Minute)
	defer cancel()
	f, err := os.Open(file)
	if err != nil {
		return "", errors.New("无法读取提取的音轨。")
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return "", errors.New("无法读取音轨大小。")
	}
	req, err := http.NewRequestWithContext(ctx, "POST", s.Base+"/upload", f)
	if err != nil {
		return "", errors.New("AssemblyAI 上传地址无效。")
	}
	req.Header.Set("Authorization", s.Key)
	req.Header.Set("Content-Type", "application/octet-stream")
	req.ContentLength = st.Size()
	var res struct {
		URL string `json:"upload_url"`
	}
	if err = doCloudJSON(req, "上传音轨至 AssemblyAI", &res); err != nil {
		return "", err
	}
	u, err := url.Parse(res.URL)
	if err != nil || u.Scheme != "https" || u.User != nil || u.Port() != "" || !strings.HasSuffix(strings.ToLower(u.Hostname()), ".assemblyai.com") {
		return "", errors.New("AssemblyAI 返回的音频地址无效。")
	}
	return res.URL, nil
}

func assemblyRequest(ctx context.Context, s Service, method, path, stage string, body, out any) error {
	return requestJSON(ctx, time.Minute, method, s.Base+"/transcript"+path, "", stage, map[string]string{"Authorization": s.Key}, body, out)
}

func SubmitAssembly(ctx context.Context, s Service, remote string, terms []string) (string, error) {
	body := map[string]any{"audio_url": remote, "speech_models": []string{s.Model}, "language_detection": true}
	if len(terms) > 0 {
		body["keyterms_prompt"] = terms
	}
	var res struct{ ID string }
	if err := assemblyRequest(ctx, s, "POST", "", "提交 AssemblyAI 任务", body, &res); err != nil {
		return "", err
	}
	if !orderID.MatchString(res.ID) {
		return "", errors.New("未收到 AssemblyAI 任务编号。")
	}
	return res.ID, nil
}

func PollAssembly(ctx context.Context, s Service, j lecture.Job) (string, lecture.Transcript, string, error) {
	var data struct{ Status, Text string }
	var t lecture.Transcript
	path := "/" + j.CloudID
	err := assemblyRequest(ctx, s, "GET", path, "查询 AssemblyAI 任务", nil, &data)
	if err != nil {
		var ce cloudError
		if errors.As(err, &ce) && ce.Status == 404 {
			return "failed", t, "AssemblyAI 未找到原任务。", nil
		}
		return "", t, "", err
	}
	switch data.Status {
	case "queued", "processing":
		return "recognizing", t, "", nil
	case "error":
		return "failed", t, "AssemblyAI 未能完成转写，请在服务商控制台核查。", nil
	case "completed":
	default:
		return "", t, "", errors.New("未收到有效的任务状态。")
	}
	if strings.TrimSpace(data.Text) == "" {
		return "failed", t, "AssemblyAI 没有识别到有效语音。", nil
	}
	var detail struct {
		Sentences []struct {
			Start, End *int64
			Text       string
		}
	}
	err = assemblyRequest(ctx, s, "GET", path+"/sentences", "获取 AssemblyAI 分句", nil, &detail)
	if err != nil {
		return "", t, "", err
	}
	var segments []lecture.Segment
	for _, sentence := range detail.Sentences {
		segments = append(segments, lecture.Segment{Start: sentence.Start, End: sentence.End, Text: sentence.Text})
	}
	return "done", speechResult(data.Text, segments), "", nil
}
