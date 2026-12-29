package provider

import (
	"cmp"
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"net/url"
	"os"
	"strings"
	"time"

	"local/lecturewave/internal/lecture"
)

func safeCloudURL(value string) (string, error) {
	u, e := url.Parse(value)
	if e != nil || u.Scheme != "https" || u.User != nil || u.Port() != "" || !strings.HasSuffix(strings.ToLower(u.Hostname()), ".aliyuncs.com") {
		return "", errors.New("百炼返回了异常的文件地址。")
	}
	return u.String(), nil
}

type uploadPolicy struct {
	Host        string          `json:"upload_host"`
	Dir         string          `json:"upload_dir"`
	Access      string          `json:"oss_access_key_id"`
	Signature   string          `json:"signature"`
	Policy      string          `json:"policy"`
	ACL         string          `json:"x_oss_object_acl"`
	NoOverwrite json.RawMessage `json:"x_oss_forbid_overwrite"`
	MaxMB       json.Number     `json:"max_file_size_mb"`
}

func getPolicy(ctx context.Context, s Service) (uploadPolicy, error) {
	var response struct{ Data uploadPolicy }
	e := requestJSON(ctx, 40*time.Second, "GET", s.Base+"/uploads?action=getPolicy&model="+url.QueryEscape(s.Model), s.Key, "获取百炼上传权限", nil, nil, &response)
	if e != nil {
		return response.Data, e
	}
	p := response.Data
	if p.Host == "" || p.Dir == "" || p.Access == "" || p.Signature == "" || p.Policy == "" || p.ACL != "private" || len(p.NoOverwrite) == 0 || string(p.NoOverwrite) == "null" {
		return p, errors.New("百炼未提供完整的私有上传权限，请检查工作空间和 Key。")
	}
	return p, nil
}

func UploadBailian(ctx context.Context, s Service, jobID, path string) (string, error) {
	p, e := getPolicy(ctx, s)
	if e != nil {
		return "", e
	}
	host, e := safeCloudURL(p.Host)
	if e != nil {
		return "", e
	}
	file, e := os.Open(path)
	if e != nil {
		return "", e
	}
	defer file.Close()
	info, e := file.Stat()
	if e != nil {
		return "", e
	}
	if mb, _ := p.MaxMB.Float64(); mb > 0 && float64(info.Size()) > mb*1024*1024 {
		return "", errors.New("提取的音频超过百炼允许的上传大小，请分段。")
	}
	// A missing upload acknowledgement does not mean storage rejected the
	// object. Keep private/no-overwrite policy and give each attempt its own key.
	name := "lecture-" + jobID + "-" + rand.Text() + ".mp3"
	key := strings.TrimRight(p.Dir, "/") + "/" + name
	ctx, cancel := context.WithTimeout(ctx, 30*time.Minute)
	defer cancel()
	req, e := multipartAudio(ctx, host, file, info.Size(), "file", name, [][2]string{{"OSSAccessKeyId", p.Access}, {"Signature", p.Signature}, {"policy", p.Policy}, {"x-oss-object-acl", "private"}, {"x-oss-forbid-overwrite", strings.Trim(string(p.NoOverwrite), "\"")}, {"key", key}, {"success_action_status", "200"}})
	if e != nil {
		return "", e
	}
	res, e := HTTPClient.Do(req)
	if e != nil {
		return "", errors.New("上传音轨未完成，请检查网络连接。")
	}
	defer res.Body.Close()
	if res.StatusCode < 200 || res.StatusCode >= 300 {
		return "", cloudError{"上传音轨", res.StatusCode, ""}
	}
	return "oss://" + key, nil
}

func SubmitBailian(ctx context.Context, s Service, file string, terms []string) (string, error) {
	var response struct {
		Output struct {
			ID string `json:"task_id"`
		}
	}
	parameters := map[string]any{}
	if len(terms) > 0 {
		v := map[string]int{}
		for _, term := range terms {
			v[term] = 4
		}
		parameters["vocabulary"] = v
	}
	input := map[string]any{"model": s.Model, "input": map[string]any{"file_urls": []string{file}}, "parameters": parameters}
	e := requestJSON(ctx, 40*time.Second, "POST", s.Base+"/services/audio/asr/transcription", s.Key, "提交百炼任务",
		map[string]string{"X-DashScope-Async": "enable", "X-DashScope-OssResourceResolve": "enable"}, input, &response)
	if e != nil {
		return "", e
	}
	if !lecture.ValidID(response.Output.ID) {
		return "", errors.New("未收到百炼任务编号。")
	}
	return response.Output.ID, nil
}

func PollBailian(ctx context.Context, s Service, job lecture.Job) (string, lecture.Transcript, string, error) {
	var t lecture.Transcript
	var response struct {
		Output struct {
			Status  string `json:"task_status"`
			Code    string
			Results []struct {
				Status string `json:"subtask_status"`
				URL    string `json:"transcription_url"`
			}
		}
	}
	e := requestJSON(ctx, 40*time.Second, "GET", s.Base+"/tasks/"+url.PathEscape(job.CloudID), s.Key, "查询百炼任务", nil, nil, &response)
	if e != nil {
		var ce cloudError
		if errors.As(e, &ce) && ce.Status == 404 {
			return "failed", t, "百炼未找到任务，结果可能已超过可查询期限。", nil
		}
		return "", t, "", e
	}
	switch response.Output.Status {
	case "PENDING", "RUNNING":
		return "recognizing", t, "", nil
	case "FAILED", "CANCELED", "UNKNOWN":
		return "failed", t, "百炼没有完成转写。", nil
	case "SUCCEEDED":
	default:
		return "", t, "", errors.New("未收到有效的任务状态。")
	}
	for _, result := range response.Output.Results {
		if result.Status != "SUCCEEDED" || result.URL == "" {
			continue
		}
		address, e := safeCloudURL(result.URL)
		if e != nil {
			return "", t, "", e
		}
		var data struct {
			Transcripts []struct {
				Text, Transcript string
				Sentences        []struct {
					Start *int64 `json:"begin_time"`
					End   *int64 `json:"end_time"`
					Text  string
				}
			}
		}
		if e = requestJSON(ctx, time.Minute, "GET", address, "", "下载转写结果", nil, nil, &data); e != nil {
			return "", t, "", e
		}
		t.Segments = []lecture.Segment{}
		var text []string
		for _, track := range data.Transcripts {
			if v := cmp.Or(track.Text, track.Transcript); strings.TrimSpace(v) != "" {
				text = append(text, v)
			}
			for _, part := range track.Sentences {
				if strings.TrimSpace(part.Text) != "" {
					t.Segments = append(t.Segments, lecture.Segment{Start: part.Start, End: part.End, Text: part.Text})
				}
			}
		}
		if len(text) == 0 {
			for _, s := range t.Segments {
				text = append(text, s.Text)
			}
		}
		if len(text) == 0 {
			return "failed", t, "百炼没有识别到有效语音。", nil
		}
		t.Text = strings.Join(text, "\n")
		return "done", t, "", nil
	}
	return "failed", t, "百炼没有返回文稿。", nil
}

func CancelBailian(ctx context.Context, s Service, id string) error {
	var response map[string]any
	return requestJSON(ctx, 10*time.Second, "POST", s.Base+"/tasks/"+id+"/cancel", s.Key, "取消百炼任务", nil, nil, &response)
}
