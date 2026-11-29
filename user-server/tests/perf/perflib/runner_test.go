package perflib

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
)

// 每个并发请求都必须携带完整请求体：共享 *bytes.Reader 时只有第一个请求有 body，
// 其余请求发出空 body（F-S116-02）；-race 下并发 Read 还会报数据竞争。
func TestRunEachRequestGetsBody(t *testing.T) {
	var (
		mu     sync.Mutex
		bodies []string
	)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		mu.Lock()
		bodies = append(bodies, string(b))
		mu.Unlock()
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	want, err := json.Marshal(map[string]any{"hello": "world"})
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}

	res, err := NewLoadRunner().Run(context.Background(), Config{
		Name:        "body-per-request",
		URL:         srv.URL,
		Method:      http.MethodPost,
		Body:        map[string]any{"hello": "world"},
		Concurrency: 4,
		Total:       20,
	})
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if res.SuccessCount != 20 || res.FailedCount != 0 {
		t.Fatalf("success=%d failed=%d, want 20/0", res.SuccessCount, res.FailedCount)
	}

	mu.Lock()
	defer mu.Unlock()
	if len(bodies) != 20 {
		t.Fatalf("server saw %d requests, want 20", len(bodies))
	}
	for i, got := range bodies {
		if got != string(want) {
			t.Fatalf("request %d body = %q, want %q", i, got, want)
		}
	}
}
