package provider

import (
	"net/url"
	"testing"
	"time"
)

func TestSpeechSignatures(t *testing.T) {
	// Fixed synthetic credentials, UTC offsets and expected signatures from
	// an independent implementation of the two vendors' signing formats.
	s := Service{Endpoint: Find(Speech, IFlytek).Defaults(), Key: MustJSON(AppCredential{"app00001", "demo-id", "demo-secret"})}
	now := time.Date(2026, 12, 29, 10, 5, 7, 0, time.FixedZone("CST", 8*3600))
	req, err := iflyRequest(t.Context(), s, "/upload", "0123456789abcdef", url.Values{"fileName": {"lecture.mp3"}}, nil, now)
	if err != nil || req.Header.Get("Signature") != "L19HcxmhhnUnkqfXhFqYsOLDH/o=" {
		t.Fatal("unexpected iFlytek signature", err)
	}
	s = Service{Endpoint: Find(Speech, Tencent).Defaults(), Key: MustJSON(AppCredential{"123456789", "demo-id", "demo-secret"})}
	req, err = tencentRequest(t.Context(), s, nil, []string{"频率", "振幅"}, time.Unix(1700000000, 0))
	if err != nil || req.Header.Get("Authorization") != "h1ZXnUikg5D0Amqq8zLwJJZfios=" {
		t.Fatal("unexpected Tencent signature", err)
	}
}

func TestIFlyMalformedResult(t *testing.T) {
	if _, err := parseIflyResult(`{"lattice":[{"json_1best":"bad"}]}`); err == nil {
		t.Fatal("ignored corrupt response")
	}
}
