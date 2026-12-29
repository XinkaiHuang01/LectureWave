package provider

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net"
	"net/http"
	"net/textproto"
	"regexp"
	"strconv"
	"strings"
	"time"
)

func Rejected(err error) bool {
	var ce cloudError
	var offline connectionFailure
	return errors.As(err, &offline) || errors.As(err, &ce) && ce.Status >= 400 && ce.Status < 500 && ce.Status != 408
}

var codePattern = regexp.MustCompile(`^([0-9]{4,8}|InvalidApiKey|InvalidParameter|AccessDenied|ModelNotFound|invalid_api_key|model_not_found|insufficient_quota)$`)

// HTTPClient never follows redirects. A redirect must not send credentials
// or audio to a destination other than the selected provider.
var HTTPClient = &http.Client{CheckRedirect: func(_ *http.Request, _ []*http.Request) error { return http.ErrUseLastResponse }}

type cloudError struct {
	Stage  string
	Status int
	Code   string
}

func (e cloudError) Error() string {
	// Error payloads on compatible endpoints can echo a token or filename
	// even in the "code" field. Keep only known codes in UI and job records.
	code := e.Code
	if !codePattern.MatchString(code) {
		code = strconv.Itoa(e.Status)
	}
	extra := ""
	if e.Status == 401 || e.Status == 403 {
		extra = "请核对 Key、Base URL 和模型权限。"
	}
	if e.Status == 429 {
		extra = "请求过于频繁，请稍后重试。"
	}
	return fmt.Sprintf("%s失败（%s）。%s", e.Stage, code, extra)
}

// Distinguish a connection that never opened from losing the response to
// a potentially billable POST. Do not include the URL or headers in errors.
type connectionFailure struct{ stage string }

func (e connectionFailure) Error() string {
	return e.stage + "未能连接到服务，请检查地址、网络或本机服务是否已启动。"
}

func requestFailure(ctx context.Context, stage string, err error) error {
	var op *net.OpError
	var dns *net.DNSError
	if errors.As(err, &op) && op.Op == "dial" || errors.As(err, &dns) {
		return connectionFailure{stage}
	}
	if errors.Is(ctx.Err(), context.DeadlineExceeded) {
		return fmt.Errorf("%s超时。", stage)
	}
	return fmt.Errorf("%s未完成，请检查网络连接。", stage)
}

func requestJSON(ctx context.Context, limit time.Duration, method, address, key, stage string, headers map[string]string, input, out any) error {
	ctx, cancel := context.WithTimeout(ctx, limit)
	defer cancel()
	var body io.Reader
	if input != nil {
		raw, err := json.Marshal(input)
		if err != nil {
			return err
		}
		body = bytes.NewReader(raw)
	}
	req, err := http.NewRequestWithContext(ctx, method, address, body)
	if err != nil {
		return fmt.Errorf("%s的服务地址无效。", stage)
	}
	if key != "" {
		req.Header.Set("Authorization", "Bearer "+key)
	}
	if input != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	return doCloudJSON(req, stage, out)
}

func doCloudJSON(req *http.Request, stage string, out any) error {
	ctx := req.Context()
	res, err := HTTPClient.Do(req)
	if err != nil {
		return requestFailure(ctx, stage, err)
	}
	defer res.Body.Close()
	return decodeCloudJSON(res, stage, out)
}

func decodeCloudJSON(res *http.Response, stage string, out any) error {
	d := json.NewDecoder(io.LimitReader(res.Body, 40<<20))
	if res.StatusCode < 200 || res.StatusCode >= 300 {
		var data struct {
			Code  string
			Error struct{ Code string }
		}
		_ = d.Decode(&data)
		code := cmp.Or(data.Code, data.Error.Code)
		if res.Request != nil {
			for _, name := range []string{"Authorization", "X-Api-Key", "X-Api-Access-Key", "Ocp-Apim-Subscription-Key"} {
				if strings.Contains(res.Request.Header.Get(name), code) {
					code = ""
					break
				}
			}
		}
		if !codePattern.MatchString(code) {
			code = ""
		}
		return cloudError{stage, res.StatusCode, code}
	}
	if err := d.Decode(out); err != nil {
		return fmt.Errorf("%s返回的数据格式无效。", stage)
	}
	return nil
}

func multipartAudio(ctx context.Context, host string, file io.Reader, size int64, fieldName, name string, fields [][2]string) (*http.Request, error) {
	// Build the multipart prefix and suffix once, then stream the file with a known Content-Length.
	var layout bytes.Buffer
	writer := multipart.NewWriter(&layout)
	for _, field := range fields {
		if e := writer.WriteField(field[0], field[1]); e != nil {
			return nil, e
		}
	}
	h := textproto.MIMEHeader{"Content-Disposition": {fmt.Sprintf(`form-data; name="%s"; filename="%s"`, fieldName, name)}, "Content-Type": {"audio/mpeg"}}
	if _, e := writer.CreatePart(h); e != nil {
		return nil, e
	}
	prefix := layout.Len()
	if e := writer.Close(); e != nil {
		return nil, e
	}
	req, e := http.NewRequestWithContext(ctx, "POST", host, io.MultiReader(bytes.NewReader(layout.Bytes()[:prefix]), file, bytes.NewReader(layout.Bytes()[prefix:])))
	if e != nil {
		return nil, e
	}
	req.ContentLength = int64(layout.Len()) + size
	req.Header.Set("Content-Type", writer.FormDataContentType())
	return req, nil
}

func MustJSON(value any) string { raw, _ := json.Marshal(value); return string(raw) }
