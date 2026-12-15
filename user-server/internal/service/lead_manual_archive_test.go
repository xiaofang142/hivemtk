//go:build integration

package service

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	bizerr "hivemtk-user/internal/domain/errors"
	"hivemtk-user/internal/identity"
	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/testutil"
	"hivemtk-user/internal/repository"

	"github.com/stretchr/testify/require"
)

type leadArchiveCommitObserver struct {
	readContext context.Context
	clues       repository.ClueRepository
	calls       int
	input       ArchiveClueInput
	customerID  string
	committed   *model.Clue
}

func (observer *leadArchiveCommitObserver) NotifyOwner(_ context.Context, input ArchiveClueInput, customerID string) error {
	observer.calls++
	observer.input = input
	observer.customerID = customerID
	clue, err := observer.clues.GetByID(observer.readContext, input.ClueID)
	observer.committed = clue
	return err
}

type leadArchiveDurableNotifier struct {
	clues repository.ClueRepository
	fail  error
	calls int
	items map[string]ArchiveClueInput
}

func (notifier *leadArchiveDurableNotifier) NotifyOwner(ctx context.Context, input ArchiveClueInput, customerID string) error {
	return notifier.EnqueueOwner(ctx, input, customerID)
}

func (notifier *leadArchiveDurableNotifier) EnqueueOwner(ctx context.Context, input ArchiveClueInput, _ string) error {
	notifier.calls++
	clue, err := notifier.clues.GetByID(ctx, input.ClueID)
	if err != nil {
		return err
	}
	if clue == nil || clue.Status != "archived" {
		return errors.New("通知入队前线索归档尚未提交")
	}
	if notifier.fail != nil {
		return notifier.fail
	}
	if notifier.items == nil {
		notifier.items = map[string]ArchiveClueInput{}
	}
	notifier.items[input.ClueID] = input
	return nil
}

func TestLeadManualArchive_SelectedCustomerIsCommittedBeforeNotification(t *testing.T) {
	for _, scenario := range []struct {
		name             string
		previousCustomer string
		previousOneID    string
		input            LeadClueArchiveInput
	}{
		{name: "原线索未关联且未传可选字段"},
		{name: "原线索已关联其他客户且提交页面默认值", previousCustomer: "customer-a", previousOneID: "one-a",
			input: LeadClueArchiveInput{UserInfo: model.JSONPayload{}, SourceHitIDs: model.JSONStrings{}, Role: "unknown"}},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			database := testutil.NewTestDB(t, &model.Clue{}, &model.Customer{}, &model.OperationLog{})
			ctx := tenant.WithTenantID(t.Context(), 7)
			customers := repository.NewCustomerRepository()
			clues := repository.NewClueRepositoryWithDB(database)
			if scenario.previousCustomer != "" {
				require.NoError(t, customers.Create(ctx, &model.Customer{TenantID: 7, ID: scenario.previousCustomer, UnifiedID: scenario.previousOneID}))
			}
			selected := &model.Customer{TenantID: 7, ID: "customer-b", UnifiedID: "one-b"}
			require.NoError(t, customers.Create(ctx, selected))
			original := &model.Clue{
				TenantID: 7, CustomerID: scenario.previousCustomer, OneID: scenario.previousOneID, Status: "new",
				SourceChannel: "qq", SourceAccountID: "41", LeadRole: "demand", Summary: "采购咨询",
				UserInfo: `{"region":"华东","quantity":30}`, SourceHitIDs: model.JSONStrings{"7", "8"},
				MessageID: "19", EvidenceJSON: `[{"message_id":"hub:19"}]`,
			}
			require.NoError(t, clues.Create(ctx, original))
			observer := &leadArchiveCommitObserver{readContext: ctx, clues: clues}
			service := NewLeadClueArchiveService()
			service.SetNotifier(observer)
			input := scenario.input
			input.ClueID, input.CustomerID = original.ID, selected.ID
			result, err := service.Archive(ctx, input)
			require.NoError(t, err)
			require.NotNil(t, result)
			require.True(t, result.Linked && result.Notified, "归档应已关联并通知")
			require.Equal(t, selected.ID, result.CustomerID)
			stored, err := clues.GetByID(ctx, original.ID)
			require.NoError(t, err)
			require.Equal(t, selected.ID, stored.CustomerID, "读回的关联必须与人工选择一致")
			require.Equal(t, selected.UnifiedID, stored.OneID, "线索的统一身份必须属于所选客户")
			require.Equal(t, "archived", stored.Status)
			require.NotNil(t, stored.ArchivedAt)
			var profile model.JSONPayload
			require.NoError(t, json.Unmarshal([]byte(stored.UserInfo), &profile))
			require.Equal(t, "华东", profile["region"], "未提交的资料应保留")
			require.Equal(t, float64(30), profile["quantity"])
			require.Equal(t, original.LeadRole, stored.LeadRole, "页面默认角色不应覆盖已判定的角色")
			require.Equal(t, original.MessageID, stored.MessageID)
			require.Equal(t, original.SourceHitIDs, stored.SourceHitIDs)
			require.JSONEq(t, original.EvidenceJSON, stored.EvidenceJSON)
			require.Equal(t, 1, observer.calls)
			require.NotNil(t, observer.committed)
			require.Equal(t, stored.Status, observer.committed.Status, "通知时独立读取应已可见归档终态")
			require.Equal(t, stored.CustomerID, observer.committed.CustomerID)
			require.Equal(t, selected.ID, observer.customerID)
			require.Equal(t, selected.ID, observer.input.CustomerID)
			require.Equal(t, original.SourceChannel, observer.input.SourceChannel, "缺省通知路由应沿用原线索来源")
			require.Equal(t, original.SourceAccountID, observer.input.SourceAccountID)
			require.Equal(t, original.Summary, observer.input.Summary)
			require.JSONEq(t, original.EvidenceJSON, observer.input.EvidenceJSON)

			replayed, err := service.Archive(ctx, input)
			require.NoError(t, err)
			require.True(t, replayed.Linked)
			require.Equal(t, selected.ID, replayed.CustomerID)
			require.Equal(t, 1, observer.calls, "相同归档请求不得重复通知")
			var auditCount int64
			require.NoError(t, database.WithContext(ctx).Model(&model.OperationLog{}).
				Where("action = ? AND resource_id = ?", "clue_archive_link_customer", selected.ID).Count(&auditCount).Error)
			require.EqualValues(t, 1, auditCount, "相同关联只记录一次")
		})
	}
}

type conflictingLeadArchiveRepository struct {
	repository.ClueRepository
	conflict error
}

func (clues conflictingLeadArchiveRepository) UpdateByID(context.Context, string, map[string]any) error {
	return clues.conflict
}

func (clues conflictingLeadArchiveRepository) GetByIDForUpdate(ctx context.Context, id string) (*model.Clue, error) {
	locker, ok := clues.ClueRepository.(archiveClueLocker)
	if !ok {
		return clues.GetByID(ctx, id)
	}
	return locker.GetByIDForUpdate(ctx, id)
}

func TestLeadManualArchive_WriteConflictRollsBackCustomerAndAudit(t *testing.T) {
	database := testutil.NewTestDB(t, &model.Clue{}, &model.Customer{}, &model.OperationLog{})
	ctx := tenant.WithTenantID(t.Context(), 7)
	customers := repository.NewCustomerRepository()
	selected := &model.Customer{TenantID: 7, ID: "customer-b", UnifiedID: "one-b"}
	require.NoError(t, customers.Create(ctx, selected))
	clues := repository.NewClueRepositoryWithDB(database)
	original := &model.Clue{TenantID: 7, Status: "new", CustomerID: "customer-a", OneID: "one-a"}
	require.NoError(t, clues.Create(ctx, original))
	conflict := errors.New("归档时线索已被修改")
	service := NewLeadClueArchiveServiceWith(conflictingLeadArchiveRepository{ClueRepository: clues, conflict: conflict}, NewClueArchiveService())
	observer := &leadArchiveCommitObserver{readContext: ctx, clues: clues}
	service.SetNotifier(observer)
	result, err := service.Archive(ctx, LeadClueArchiveInput{ClueID: original.ID, CustomerID: selected.ID, Industry: "制造业"})
	require.ErrorIs(t, err, conflict, "归档失败应向调用者保留冲突原因")
	require.Nil(t, result)
	require.Zero(t, observer.calls, "归档未提交时禁止通知")
	stored, err := clues.GetByID(ctx, original.ID)
	require.NoError(t, err)
	require.Equal(t, original.Status, stored.Status)
	require.Equal(t, original.CustomerID, stored.CustomerID)
	customer, err := customers.GetByID(ctx, selected.ID)
	require.NoError(t, err)
	require.NotNil(t, customer)
	require.Empty(t, customer.Industry, "归档冲突应回滚客户补写")
	var auditCount int64
	require.NoError(t, database.WithContext(ctx).Model(&model.OperationLog{}).Where("action = ? AND resource_id = ?", "clue_archive_link_customer", selected.ID).Count(&auditCount).Error)
	require.Zero(t, auditCount, "归档冲突不得留下关联成功记录")
}

type rejectedArchiveAudit struct {
	repository.OperationLogRepository
	failure error
}

func (audit rejectedArchiveAudit) Create(context.Context, *model.OperationLog) error {
	return audit.failure
}

func TestLeadManualArchive_AuditFailureRollsBackNewCustomerAndAllowsRetry(t *testing.T) {
	database := testutil.NewTestDB(t, &model.Clue{}, &model.Customer{}, &model.OperationLog{})
	ctx := tenant.WithTenantID(t.Context(), 7)
	clues := repository.NewClueRepositoryWithDB(database)
	original := &model.Clue{TenantID: 7, Status: "new", UserInfo: `{"region":"华南","quantity":30}`}
	require.NoError(t, clues.Create(ctx, original))
	input := LeadClueArchiveInput{
		ClueID: original.ID, Industry: "制造业", Identifiers: identity.Identifiers{Email: " Buyer@example.com "},
		UserInfo: model.JSONPayload{"quantity": 0}, Role: "buyer",
	}
	observer := &leadArchiveCommitObserver{readContext: ctx, clues: clues}
	service := NewLeadClueArchiveService()
	service.SetNotifier(observer)
	auditFailure := errors.New("审计写入失败")
	service.archive.auditRepo = rejectedArchiveAudit{failure: auditFailure}
	result, err := service.Archive(ctx, input)
	require.ErrorIs(t, err, auditFailure)
	require.Nil(t, result)
	require.Zero(t, observer.calls)
	stored, err := clues.GetByID(ctx, original.ID)
	require.NoError(t, err)
	require.Equal(t, original.Status, stored.Status)
	require.Empty(t, stored.CustomerID)
	require.Nil(t, stored.ArchivedAt)
	require.JSONEq(t, original.UserInfo, stored.UserInfo)
	customers := repository.NewCustomerRepository()
	created, err := customers.GetByEmail(ctx, "buyer@example.com")
	require.NoError(t, err)
	require.Nil(t, created, "审计失败不应留下新客户")

	service = NewLeadClueArchiveService()
	service.SetNotifier(observer)
	result, err = service.Archive(ctx, input)
	require.NoError(t, err)
	require.NotNil(t, result)
	require.True(t, result.Linked && result.Notified)
	created, err = customers.GetByEmail(ctx, "buyer@example.com")
	require.NoError(t, err)
	require.NotNil(t, created)
	require.Equal(t, created.ID, result.CustomerID)
	require.Equal(t, "制造业", created.Industry)
	require.NotNil(t, observer.committed)
	require.Equal(t, created.UnifiedID, observer.committed.OneID)
	require.Equal(t, "demand", observer.committed.LeadRole)
	require.JSONEq(t, `{"region":"华南","quantity":0}`, observer.committed.UserInfo)
	require.Equal(t, 1, observer.calls)
}

func TestLeadManualArchive_RejectsConflictingCustomerAndIdentifiers(t *testing.T) {
	database := testutil.NewTestDB(t, &model.Clue{}, &model.Customer{}, &model.OperationLog{})
	ctx := tenant.WithTenantID(t.Context(), 7)
	clues := repository.NewClueRepositoryWithDB(database)
	customers := repository.NewCustomerRepository()
	owner := &model.Customer{TenantID: 7, Email: "owner@example.com"}
	selected := &model.Customer{TenantID: 7, Email: "selected@example.com"}
	require.NoError(t, customers.Create(ctx, owner))
	require.NoError(t, customers.Create(ctx, selected))
	original := &model.Clue{TenantID: 7, Status: "new", CustomerID: owner.ID, OneID: owner.UnifiedID}
	require.NoError(t, clues.Create(ctx, original))
	observer := &leadArchiveCommitObserver{readContext: ctx, clues: clues}
	service := NewLeadClueArchiveService()
	service.SetNotifier(observer)
	result, err := service.Archive(ctx, LeadClueArchiveInput{
		ClueID: original.ID, CustomerID: selected.ID, Identifiers: identity.Identifiers{Email: owner.Email},
	})
	require.Error(t, err)
	require.True(t, bizerr.IsClientError(err), "身份冲突应明确提示为客户端归档冲突")
	require.Nil(t, result)
	require.Zero(t, observer.calls)
	stored, err := clues.GetByID(ctx, original.ID)
	require.NoError(t, err)
	require.Equal(t, original.Status, stored.Status)
	require.Equal(t, owner.ID, stored.CustomerID)
	require.Equal(t, owner.UnifiedID, stored.OneID)
}

func TestLeadManualArchive_DurableNotificationCanRetryIdempotently(t *testing.T) {
	database := testutil.NewTestDB(t, &model.Clue{}, &model.Customer{}, &model.OperationLog{})
	ctx := tenant.WithTenantID(t.Context(), 7)
	clues := repository.NewClueRepositoryWithDB(database)
	selected := &model.Customer{TenantID: 7, ID: "customer-notify", UnifiedID: "one-notify"}
	require.NoError(t, repository.NewCustomerRepository().Create(ctx, selected))
	original := &model.Clue{TenantID: 7, Status: "new", CustomerID: "old-customer", OneID: "old-one"}
	require.NoError(t, clues.Create(ctx, original))
	notifier := &leadArchiveDurableNotifier{clues: clues, fail: errors.New("通知入队失败")}
	service := NewLeadClueArchiveService()
	service.SetNotifier(notifier)
	input := LeadClueArchiveInput{ClueID: original.ID, CustomerID: selected.ID}
	result, err := service.Archive(ctx, input)
	require.ErrorContains(t, err, "通知入队失败")
	require.NotNil(t, result, "入队失败发生在归档提交后")
	require.Equal(t, selected.ID, result.CustomerID)
	require.Empty(t, notifier.items)
	stored, err := clues.GetByID(ctx, original.ID)
	require.NoError(t, err)
	require.Equal(t, selected.ID, stored.CustomerID)
	require.Equal(t, selected.UnifiedID, stored.OneID)
	require.Equal(t, "archived", stored.Status)
	notifier.fail = nil
	result, err = service.Archive(ctx, input)
	require.NoError(t, err)
	require.True(t, result.Notified)
	require.Equal(t, 1, len(notifier.items), "重试必须只保留一个通知意图")
	result, err = service.Archive(ctx, input)
	require.NoError(t, err)
	require.True(t, result.Notified)
	require.Equal(t, 1, len(notifier.items), "重复提交不得创建第二条通知意图")
	require.Equal(t, 3, notifier.calls, "首轮失败、成功重试和重复提交都必须走幂等通知出口")
}
