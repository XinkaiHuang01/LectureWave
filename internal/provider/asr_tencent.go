package provider

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha1"
	"encoding/base64"
	"errors"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"local/lecturewave/internal/lecture"
)

func tencentRequest(ctx context.Context, s Service, audio []byte, terms []string, now time.Time) (*http.Request, error) {
	auth, err := s.AppCredential()
	if err != nil {
		return nil, err
	}
	params := url.Values{
		"secretid": {auth.KeyID}, "engine_type": {s.Model}, "voice_format": {"mp3"},
		"timestamp": {strconv.FormatInt(now.Unix(), 10)}, "word_info": {"3"}, "first_channel_only": {"1"},
	}
	if len(terms) > 0 {
		words := make([]string, len(terms))
		for i, term := range terms {
			words[i] = term + "|5"
		}
		params.Set("hotword_list", strings.Join(words, ","))
	}
	// Tencent Flash ASR signs the sorted, unescaped parameter values.
	// The URL on the wire still uses normal query encoding.
	query := params.Encode()
	raw, _ := url.QueryUnescape(query)
	address := s.Base + "/" + auth.AppID
	mac := hmac.New(sha1.New, []byte(auth.Secret))
	mac.Write([]byte("POST" + strings.TrimPrefix(address, "https://") + "?" + raw))
	req, err := http.NewRequestWithContext(ctx, "POST", address+"?"+query, bytes.NewReader(audio))
	if err != nil {
		return nil, errors.New("无法创建腾讯云转写请求。")
	}
	req.Header.Set("Content-Type", "application/octet-stream")
	req.Header.Set("Authorization", base64.StdEncoding.EncodeToString(mac.Sum(nil)))
	return req, nil
}

func tencentResult(res *http.Response) (lecture.Transcript, error) {
	var result struct {
		Code     *int
		Channels []struct {
			Text      string
			Sentences []lecture.Segment `json:"sentence_list"`
		} `json:"flash_result"`
	}
	if err := decodeCloudJSON(res, "腾讯云转写", &result); err != nil {
		return lecture.Transcript{}, err
	}
	if result.Code == nil {
		return lecture.Transcript{}, errors.New("未收到腾讯云转写状态。")
	}
	if code := *result.Code; code != 0 {
		status := 500
		switch code {
		case 4002, 4003:
			status = 403
		case 4006:
			status = 429
		case 4001, 4004, 4005, 4007, 4010, 4011, 4012:
			status = 400
		}
		return lecture.Transcript{}, cloudError{"腾讯云转写", status, strconv.Itoa(code)}
	}
	if len(result.Channels) == 0 {
		return lecture.Transcript{}, errors.New("未收到腾讯云转写结果。")
	}
	channel := result.Channels[0]
	return speechResult(channel.Text, channel.Sentences), nil
}
