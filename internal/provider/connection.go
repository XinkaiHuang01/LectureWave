package provider

import (
	"context"
	"errors"
	"regexp"
	"time"

	"local/lecturewave/internal/lecture"
)

var orderID = regexp.MustCompile(`^[A-Za-z0-9_-]{1,128}$`)
var queryNoncePattern = regexp.MustCompile(`^[A-Za-z0-9]{16}$`)

func ValidQueryNonce(nonce string) bool { return queryNoncePattern.MatchString(nonce) }

func ValidCloudID(j lecture.Job) bool {
	switch j.Provider {
	case "", Bailian:
		return lecture.ValidID(j.CloudID)
	case VolcEngine:
		return VolcEndpoint(j).VolcStandard() && lecture.ValidID(j.CloudID)
	case AssemblyAI:
		return orderID.MatchString(j.CloudID)
	case IFlytek:
		return orderID.MatchString(j.CloudID) && ValidQueryNonce(j.QueryNonce)
	}
	return false
}

func Check(ctx context.Context, role Role, s Service) (string, error) {
	if !s.Ready() {
		return "", errors.New("请先保存当前连接。")
	}
	if role == Speech {
		switch s.Provider {
		case Bailian:
			_, err := getPolicy(ctx, s)
			return "百炼上传权限正常，未上传音频。", err
		case VolcEngine, Tencent, Azure, IFlytek:
			return "", errors.New("此连接仅支持实际转写验证。")
		case Deepgram:
			var result map[string]any
			err := requestJSON(ctx, 15*time.Second, "GET", s.Base+"/auth/token", "", "验证 Deepgram 密钥", map[string]string{"Authorization": "Token " + s.Key}, nil, &result)
			return "Deepgram 已验证密钥，未上传音频。", err
		case AssemblyAI:
			var result struct{ Transcripts []struct{} }
			err := assemblyRequest(ctx, s, "GET", "?limit=1", "检查 AssemblyAI 任务列表权限", nil, &result)
			return "可读取 AssemblyAI 任务列表，未提交音频。", err
		}
	}
	models, err := ListModels(ctx, s)
	if err != nil {
		var ce cloudError
		if s.Provider == Compatible && errors.As(err, &ce) && (ce.Status == 404 || ce.Status == 405) {
			return "", errors.New("服务未提供模型列表。请核对 Base URL，并通过实际调用验证。")
		}
		return "", err
	}
	for _, m := range models {
		if m.ID == s.Model {
			return "已在列表中找到该模型，未调用模型。", nil
		}
	}
	return "", errors.New("可读取模型列表，但未找到所填模型。请核对名称和权限。")
}
