package provider

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"strings"
	"time"

	"github.com/volcengine/ve-tos-golang-sdk/v2/tos"
	"github.com/volcengine/ve-tos-golang-sdk/v2/tos/enum"

	"local/lecturewave/internal/lecture"
)

// Only public, regional TOS endpoints support a private object that can be
// fetched by the speech service. Never follow a user-supplied host or path.
var tosDomain = regexp.MustCompile(`^([a-z0-9-]{3,63})\.tos-([a-z]{2}-[a-z0-9]+(?:-[a-z0-9]+)*)\.volces\.(com|cn)$`)

func normalizeTOSHost(raw string) (string, error) {
	host := strings.TrimSuffix(strings.TrimPrefix(strings.ToLower(strings.TrimSpace(raw)), "https://"), "/")
	m := tosDomain.FindStringSubmatch(host)
	if m == nil || len(m[2]) > 48 || tos.IsValidBucketName(m[1]) != nil {
		return "", errors.New("请填写 TOS 桶的外网域名，如 example.tos-cn-beijing.volces.com。")
	}
	return host, nil
}

const TOSLifetime = 4 * time.Hour

// Sign locally with the official SDK. The app's HTTP client rejects redirects
// and never logs a signed address, including on a transport error.
func TOSURL(s Service, id string, method enum.HttpMethodType, version string) (string, map[string]string, error) {
	host, err := normalizeTOSHost(s.TOSHost)
	if err != nil || !s.VolcStandard() || !lecture.ValidID(id) {
		return "", nil, errors.New("临时存储地址无效。")
	}
	creds, err := s.VolcCredentials()
	if err != nil {
		return "", nil, err
	}
	m := tosDomain.FindStringSubmatch(host)
	client, err := tos.NewClientV2("https://"+strings.TrimPrefix(host, m[1]+"."),
		tos.WithRegion(m[2]), tos.WithCredentials(tos.NewStaticCredentials(creds.AccessKeyID, creds.SecretAccessKey)))
	if err != nil {
		return "", nil, errors.New("无法初始化 TOS，请核对桶域名和存储密钥。")
	}
	defer client.Close()
	input := tos.PreSignedURLInput{Bucket: m[1], Key: "lecturewave/" + id + ".mp3", HTTPMethod: method, Expires: 1800}
	switch method {
	case enum.HttpMethodPut:
		input.Header = map[string]string{"Content-Type": "audio/mpeg", "X-Tos-Forbid-Overwrite": "true"}
		input.IsSignedAllHeaders = true
	case enum.HttpMethodGet:
		input.Expires = int64(TOSLifetime / time.Second)
	case enum.HttpMethodDelete:
		if version != "" {
			input.Query = map[string]string{"versionId": version}
		}
	default:
		return "", nil, errors.New("不支持的存储操作。")
	}
	signed, err := client.PreSignedURL(&input)
	if err != nil {
		return "", nil, errors.New("无法签发 TOS 临时链接。")
	}
	u, err := url.Parse(signed.SignedUrl)
	if err != nil || u.Scheme != "https" || u.Host != host || u.Path != "/"+input.Key || u.Query().Get("X-Tos-Signature") == "" {
		return "", nil, errors.New("TOS 临时链接无效。")
	}
	return signed.SignedUrl, input.Header, nil
}

func TOSTransfer(ctx context.Context, s Service, id string, file *os.File, version string) (string, error) {
	method, stage, timeout := enum.HttpMethodDelete, "清理 TOS 临时音频", 10*time.Second
	var body io.Reader
	var size int64
	if file != nil {
		fi, err := file.Stat()
		if err != nil || fi.Size() == 0 || fi.Size() >= 512<<20 {
			return "", errors.New("请确认提取的音频有效且小于 512 MB。")
		}
		size, body = fi.Size(), file
		method, stage, timeout = enum.HttpMethodPut, "上传 TOS 临时音频", 30*time.Minute
	}
	address, headers, err := TOSURL(s, id, method, version)
	if err != nil {
		return "", err
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, string(method), address, body)
	if err != nil {
		return "", errors.New("无法创建存储请求。")
	}
	req.ContentLength = size
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	res, err := HTTPClient.Do(req)
	if err != nil {
		return "", requestFailure(ctx, stage, err)
	}
	defer res.Body.Close()
	if method == enum.HttpMethodDelete && res.StatusCode == http.StatusNotFound {
		return "", nil
	}
	if res.StatusCode < 200 || res.StatusCode >= 300 {
		return "", cloudError{stage, res.StatusCode, ""}
	}
	return res.Header.Get("X-Tos-Version-Id"), nil
}
