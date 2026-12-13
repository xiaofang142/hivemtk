package controller

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/repository"
	"hivemtk-user/internal/service"
)

type unavailableFollowUpStore struct {
	repository.FollowUpReminderStore
}

func (unavailableFollowUpStore) ListPending(context.Context, string, int) ([]*model.FollowUpReminder, error) {
	return nil, errors.New("internal-reminder-store-down")
}

func (unavailableFollowUpStore) ListOverdue(context.Context, string, time.Time) ([]*model.FollowUpReminder, error) {
	return nil, errors.New("internal-reminder-store-down")
}

func (unavailableFollowUpStore) ListRange(context.Context, string, time.Time, time.Time) ([]*model.FollowUpReminder, error) {
	return nil, errors.New("internal-reminder-store-down")
}

func TestFollowUpController_RepositoryReadFailure(t *testing.T) {
	engine := followupEngine(service.NewFollowUpServiceWithStore(nil, unavailableFollowUpStore{}))
	for _, path := range []string{"/today", "/pending", "/overdue"} {
		t.Run(path, func(t *testing.T) {
			recorder := httptest.NewRecorder()
			engine.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, path, nil))
			if recorder.Code != http.StatusServiceUnavailable {
				t.Fatalf("读取失败不得返回成功空列表，期望 503，实际 %d: %s", recorder.Code, recorder.Body.String())
			}
			if strings.Contains(recorder.Body.String(), "internal-reminder-store-down") {
				t.Fatalf("响应不得泄漏仓储内部错误：%s", recorder.Body.String())
			}
		})
	}
}
