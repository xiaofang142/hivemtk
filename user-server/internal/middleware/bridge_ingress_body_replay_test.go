package middleware

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
)

func TestBridgeIdentifyBodyReplay_LargeValidBatch(t *testing.T) {
	gin.SetMode(gin.TestMode)
	const code = "synthetic-large-body-code"
	for _, body := range []string{
		`{"identify_code":"` + code + `","content":"` + strings.Repeat("x", 128<<10) + `"}`,
		`{"content":"` + strings.Repeat("x", 128<<10) + `","identify_code":"` + code + `"}`,
	} {
		c, _ := gin.CreateTestContext(httptest.NewRecorder())
		c.Request = httptest.NewRequest(http.MethodPost, "/gateway", strings.NewReader(body))
		c.Request.Header.Set("Content-Type", "application/json")
		if got := extractIdentifyCode(c); got != code {
			t.Errorf("valid gateway-sized JSON did not yield credential")
		}
		gotBody, err := io.ReadAll(c.Request.Body)
		if err != nil || string(gotBody) != body {
			t.Fatalf("credential probe changed downstream body: bytes=%d want=%d error=%v", len(gotBody), len(body), err)
		}
	}
}

type identifyBodyCloseProbe struct {
	io.Reader
	closed bool
}

func (p *identifyBodyCloseProbe) Close() error {
	p.closed = true
	return nil
}

func TestBridgeIdentifyBodyReplay_OversizeKeepsOriginalStreamAndClose(t *testing.T) {
	gin.SetMode(gin.TestMode)
	body := `{"identify_code":"synthetic-oversize-code","content":"` + strings.Repeat("x", (4<<20)+32) + `"}`
	original := &identifyBodyCloseProbe{Reader: strings.NewReader(body)}
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	c.Request = httptest.NewRequest(http.MethodPost, "/gateway", nil)
	c.Request.Body = original
	c.Request.Header.Set("Content-Type", "application/json")
	if got := extractIdentifyCode(c); got != "" {
		t.Error("oversized body must not authenticate via body fallback")
	}
	gotBody, err := io.ReadAll(c.Request.Body)
	if err != nil || string(gotBody) != body {
		t.Fatalf("probe truncated oversized original body: bytes=%d want=%d error=%v", len(gotBody), len(body), err)
	}
	if err := c.Request.Body.Close(); err != nil || !original.closed {
		t.Fatalf("replay reader lost original Close: closed=%v error=%v", original.closed, err)
	}
}
