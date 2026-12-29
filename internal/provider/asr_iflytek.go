package provider

import (
	"context"
	"crypto/hmac"
	"crypto/sha1"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"

	"local/lecturewave/internal/lecture"
)

// The recording-file API creates an order on upload. Polling needs the
// same nonce as that upload but a fresh date and signature on every call.
type iflyReply struct {
	Code    json.RawMessage
	Content struct {
		OrderID   string
		OrderInfo struct {
			OrderID string
			Status  *int
		}
		OrderResult string
	}
}

func iflyRequest(ctx context.Context, s Service, path, nonce string, params url.Values, body io.Reader, now time.Time) (*http.Request, error) {
	auth, err := s.AppCredential()
	if err != nil {
		return nil, err
	}
	params.Set("accessKeyId", auth.KeyID)
	params.Set("dateTime", now.Format("2006-01-02T15:04:05-0700"))
	params.Set("signatureRandom", nonce)
	if path == "/upload" {
		params.Set("appId", auth.AppID)
	}
	query := params.Encode()
	mac := hmac.New(sha1.New, []byte(auth.Secret))
	mac.Write([]byte(query))
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, s.Base+path+"?"+query, body)
	if err != nil {
		return nil, errors.New("无法创建讯飞转写请求。")
	}
	req.Header.Set("signature", base64.StdEncoding.EncodeToString(mac.Sum(nil)))
	req.Header.Set("Content-Type", "application/json")
	if path == "/upload" {
		req.Header.Set("Content-Type", "application/octet-stream")
	}
	return req, nil
}

func iflyStatus(stage string, raw json.RawMessage) error {
	// Both string and numeric codes occur. Only explicit rejections are
	// retryable, never an unrecognized or missing submission response.
	code := strings.Trim(string(raw), "\"")
	status := 400
	switch code {
	case "000000", "0":
		return nil
	case "000002", "100007", "100008", "100009":
		status = 403
	case "100012":
		status = 429
	case "100001", "100037", "100039":
		status = 404
	case "000001", "100003", "100020", "100026", "100030", "100040":
	default:
		status = 500
	}
	return cloudError{stage, status, code}
}

func SubmitIfly(ctx context.Context, s Service, file string, j lecture.Job) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Minute)
	defer cancel()
	f, err := os.Open(file)
	if err != nil {
		return "", errors.New("无法读取提取的音轨。")
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return "", errors.New("无法读取音轨大小。")
	}
	params := url.Values{
		"fileName": {"lecture.mp3"}, "fileSize": {strconv.FormatInt(info.Size(), 10)},
		"duration": {strconv.FormatInt(int64(j.Duration*1000+0.5), 10)},
		"language": {s.Model}, "eng_smoothproc": {"false"},
	}
	req, err := iflyRequest(ctx, s, "/upload", j.QueryNonce, params, f, time.Now())
	if err != nil {
		return "", err
	}
	req.ContentLength = info.Size()
	var res iflyReply
	const stage = "提交讯飞任务"
	if err = doCloudJSON(req, stage, &res); err != nil {
		return "", err
	}
	if err = iflyStatus(stage, res.Code); err != nil {
		return "", err
	}
	if !orderID.MatchString(res.Content.OrderID) {
		return "", errors.New("未收到讯飞订单编号。")
	}
	return res.Content.OrderID, nil
}

func PollIfly(ctx context.Context, s Service, j lecture.Job) (string, lecture.Transcript, string, error) {
	ctx, cancel := context.WithTimeout(ctx, time.Minute)
	defer cancel()
	req, err := iflyRequest(ctx, s, "/getResult", j.QueryNonce, url.Values{"orderId": {j.CloudID}, "resultType": {"transfer"}}, strings.NewReader("{}"), time.Now())
	var t lecture.Transcript
	if err != nil {
		return "", t, "", err
	}
	var res iflyReply
	const stage = "查询讯飞任务"
	if err = doCloudJSON(req, stage, &res); err == nil {
		err = iflyStatus(stage, res.Code)
	}
	if err != nil {
		var ce cloudError
		if errors.As(err, &ce) && ce.Status == 404 {
			return "failed", t, "讯飞未找到原订单。", nil
		}
		return "", t, "", err
	}
	info := res.Content.OrderInfo
	if info.Status == nil || info.OrderID != "" && info.OrderID != j.CloudID {
		return "", t, "", errors.New("讯飞订单信息不完整或不匹配。")
	}
	switch *info.Status {
	case 0, 3:
		return "recognizing", t, "", nil
	case -1:
		return "failed", t, "讯飞未能完成转写，请在服务商控制台核查。", nil
	case 4:
		t, err = parseIflyResult(res.Content.OrderResult)
		if err != nil {
			return "", t, "", err
		}
		if t.Text == "" {
			return "failed", t, "讯飞没有识别到有效语音。", nil
		}
		return "done", t, "", nil
	}
	return "", t, "", errors.New("讯飞订单状态无效。")
}

func parseIflyResult(raw string) (lecture.Transcript, error) {
	var data struct {
		Lattice []struct {
			Best string `json:"json_1best"`
		}
	}
	invalid := errors.New("讯飞分句结果格式无效。")
	if json.Unmarshal([]byte(raw), &data) != nil || data.Lattice == nil {
		return lecture.Transcript{}, invalid
	}
	var parts []lecture.Segment
	timestamp := func(n json.Number) *int64 {
		v, err := n.Int64()
		if err != nil {
			return nil
		}
		return &v
	}
	for _, item := range data.Lattice {
		var sentence struct {
			ST struct {
				BG, ED json.Number
				RT     []struct {
					WS []struct {
						CW []struct{ W, WP string }
					}
				}
			}
		}
		if json.Unmarshal([]byte(item.Best), &sentence) != nil || sentence.ST.RT == nil {
			return lecture.Transcript{}, invalid
		}
		var text strings.Builder
		for _, rt := range sentence.ST.RT {
			for _, word := range rt.WS {
				if len(word.CW) > 0 && word.CW[0].WP != "g" {
					text.WriteString(word.CW[0].W)
				}
			}
		}
		parts = append(parts, lecture.Segment{Start: timestamp(sentence.ST.BG), End: timestamp(sentence.ST.ED), Text: text.String()})
	}
	return speechResult("", parts), nil
}
