package service

import (
	"context"
	"errors"
	"testing"
	"time"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/repository"
)

type failingFollowUpReadStore struct {
	repository.FollowUpReminderStore
	err error
}

func (s failingFollowUpReadStore) ListPending(context.Context, string, int) ([]*model.FollowUpReminder, error) {
	return nil, s.err
}

func (s failingFollowUpReadStore) ListOverdue(context.Context, string, time.Time) ([]*model.FollowUpReminder, error) {
	return nil, s.err
}

func (s failingFollowUpReadStore) ListRange(context.Context, string, time.Time, time.Time) ([]*model.FollowUpReminder, error) {
	return nil, s.err
}

func TestFollowUpReadFailure_ErrorReturningReads(t *testing.T) {
	readFailure := errors.New("reminder store unavailable")
	svc := NewFollowUpServiceWithStore(nil, failingFollowUpReadStore{err: readFailure})
	reader, ok := any(svc).(interface {
		ListPendingWithError(context.Context, string, int) ([]*Reminder, error)
		ListOverdueWithError(context.Context, string) ([]*Reminder, error)
		GetDailyCalendarWithError(context.Context, string, time.Time) ([]*Reminder, error)
	})
	if !ok {
		t.Fatal("HTTP 读侧必须有保留仓储错误的服务接口")
	}
	ctx := tenant.WithTenantID(context.Background(), 7)
	tests := []struct {
		name string
		read func() ([]*Reminder, error)
	}{
		{"pending", func() ([]*Reminder, error) { return reader.ListPendingWithError(ctx, "u1", 10) }},
		{"overdue", func() ([]*Reminder, error) { return reader.ListOverdueWithError(ctx, "u1") }},
		{"today", func() ([]*Reminder, error) { return reader.GetDailyCalendarWithError(ctx, "u1", time.Now()) }},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			rows, err := test.read()
			if !errors.Is(err, readFailure) || rows != nil {
				t.Fatalf("仓储失败应返回原错误而非成功空列表，实际 rows=%v err=%v", rows, err)
			}
		})
	}
}
