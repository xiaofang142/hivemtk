package router

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"hivemtk-user/internal/health"
	"hivemtk-user/internal/pkg/db"

	"github.com/gin-gonic/gin"
)

type errorPinger struct {
	err error
}

func (f *errorPinger) Ping(ctx context.Context) error {
	return f.err
}

func noDBProbe() health.DBProbe {
	return func(ctx context.Context) (bool, error) { return false, nil }
}

func TestHealthCheck_NoDependencies(t *testing.T) {
	gin.SetMode(gin.TestMode)
	prevDB := db.GetDB()
	db.SetTestDB(nil)
	t.Cleanup(func() { db.SetTestDB(prevDB) })

	r := gin.New()
	r.GET("/health", health.New(nil, noDBProbe()).Check)

	req := httptest.NewRequest("GET", "/health", nil)
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Errorf("expected 200, got %d", w.Code)
	}
}

func TestHealthCheck_RedisDown(t *testing.T) {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	// 错误原文里带内网地址：既验证 HTTP 503（F-S005-07），也验证原文不外泄（F-S005-06）。
	r.GET("/health", health.New(&errorPinger{err: errors.New("dial tcp 10.0.0.9:6379: connect: connection refused")}, noDBProbe()).Check)

	req := httptest.NewRequest("GET", "/health", nil)
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)

	if w.Code != http.StatusServiceUnavailable {
		t.Errorf("degraded /health must return 503, got %d", w.Code)
	}
	if body := w.Body.String(); strings.Contains(body, "10.0.0.9") || strings.Contains(body, "connection refused") {
		t.Errorf("/health leaked internal error detail: %s", body)
	}
	if body := w.Body.String(); !strings.Contains(body, "cache unavailable") || !strings.Contains(body, "ref=") {
		t.Errorf("/health should return a fixed category + correlation id, got %s", body)
	}
}

func TestLivenessCheck(t *testing.T) {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.GET("/healthz", health.New(nil, noDBProbe()).Live)

	req := httptest.NewRequest("GET", "/healthz", nil)
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Errorf("expected 200, got %d", w.Code)
	}
}

func TestReadinessCheck_NoDB(t *testing.T) {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.GET("/readyz", health.New(nil, noDBProbe()).Ready)

	req := httptest.NewRequest("GET", "/readyz", nil)
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)

	if w.Code != http.StatusServiceUnavailable {
		t.Errorf("expected 503 when no DB, got %d", w.Code)
	}
}
