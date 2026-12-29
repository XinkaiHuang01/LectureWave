package provider

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestCompatibleDoesNotFollowRedirects(t *testing.T) {
	target := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { t.Error("forwarded a request outside its selected endpoint") }))
	defer target.Close()
	service := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/models") {
			w.WriteHeader(404)
			return
		}
		http.Redirect(w, r, target.URL, http.StatusTemporaryRedirect)
	}))
	defer service.Close()
	s := Service{Endpoint: Endpoint{Provider: Compatible, Base: service.URL + "/v1", Model: "local-model"}, Key: "fixture"}
	if _, err := Check(t.Context(), Speech, s); err == nil || !strings.Contains(err.Error(), "模型列表") {
		t.Fatal("missing list should explain manual verification", err)
	}
	if _, err := Suggest(t.Context(), Settings{LLM: s, AutoFill: true}, map[string]string{"course": "fixture"}); err == nil {
		t.Fatal("redirect accepted")
	}
	req, err := DirectRequest(t.Context(), s, []byte("test audio"), nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = TranscribeDirect(req, Compatible); err == nil {
		t.Fatal("audio redirect accepted")
	}
}
