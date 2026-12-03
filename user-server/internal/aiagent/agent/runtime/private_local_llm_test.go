package agent_runtime

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"hivemtk-user/internal/model"
)

func TestPrivateLocalLLMRejectsPublicDestination(t *testing.T) {
	for _, address := range []string{"https://public.example/v1", "http://mtk-llm.public.example", "http://8.8.8.8", "http://user@localhost"} {
		_, err := NewPrivateLocalLLMClient(LocalLLMConfig{BaseURL: address, DefaultModel: "test"})
		if !errors.Is(err, ErrPrivateLocalLLMDestination) {
			t.Errorf("address %q: got %v", address, err)
		}
	}
}

func TestPrivateLocalLLMDoesNotFollowRedirect(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/moved" {
			t.Error("conversation text forwarded to redirect")
			return
		}
		w.Header().Set("Location", "/moved")
		w.WriteHeader(http.StatusTemporaryRedirect)
	}))
	defer server.Close()
	client, err := NewPrivateLocalLLMClient(LocalLLMConfig{BaseURL: server.URL + "/v1", DefaultModel: "test"})
	if err != nil {
		t.Fatal(err)
	}
	_, err = client.Chat(context.Background(), []model.AssetBundleMessage{{Role: "user", Content: "test"}}, "", 0)
	if err == nil {
		t.Fatal("expected redirect to fail")
	}
}
