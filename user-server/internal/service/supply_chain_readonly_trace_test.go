package service_test

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/repository"
	"hivemtk-user/internal/service"
)

type readonlyTraceRepositoryStub struct {
	snapshot *repository.SupplyChainReadonlyTraceSnapshot
	err      error
	calls    int
	tenantID uint
	anchor   repository.SupplyChainReadonlyTraceAnchor
}

func (stub *readonlyTraceRepositoryStub) LoadSupplyChainReadonlyTrace(_ context.Context, tenantID uint, anchor repository.SupplyChainReadonlyTraceAnchor) (*repository.SupplyChainReadonlyTraceSnapshot, error) {
	stub.calls++
	stub.tenantID = tenantID
	stub.anchor = anchor
	if stub.err != nil {
		return nil, stub.err
	}
	return stub.snapshot, nil
}

type readonlyTraceAuthorizerStub struct {
	allowed  bool
	err      error
	calls    int
	tenantID uint
	userID   uint
}

func (stub *readonlyTraceAuthorizerStub) AuthorizeSupplyChainTrace(_ context.Context, tenantID, userID uint) (bool, error) {
	stub.calls++
	stub.tenantID = tenantID
	stub.userID = userID
	return stub.allowed, stub.err
}

func TestSupplyChainReadonlyTraceServiceFailsClosedBeforeRepositoryLookup(t *testing.T) {
	ctx := tenant.WithTenantID(context.Background(), 71)
	anchor := service.SupplyChainReadonlyTraceRequest{TenantID: 71, TaskID: "task-71"}
	tests := []struct {
		name       string
		ctx        context.Context
		request    service.SupplyChainReadonlyTraceRequest
		userID     uint
		authorizer service.SupplyChainTraceAuthorizer
		want       error
		authCalls  int
	}{
		{
			name: "missing tenant", ctx: context.Background(), request: anchor, userID: 23,
			authorizer: &readonlyTraceAuthorizerStub{allowed: true}, want: service.ErrSupplyChainReadonlyTraceUnauthorized,
		},
		{
			name: "system scope", ctx: tenant.WithSystemScope(ctx), request: anchor, userID: 23,
			authorizer: &readonlyTraceAuthorizerStub{allowed: true}, want: service.ErrSupplyChainReadonlyTraceUnauthorized,
		},
		{
			name: "cross tenant context", ctx: tenant.WithTenantID(context.Background(), 72), request: anchor, userID: 23,
			authorizer: &readonlyTraceAuthorizerStub{allowed: true}, want: service.ErrSupplyChainReadonlyTraceUnauthorized,
		},
		{
			name: "zero tenant", ctx: ctx, request: service.SupplyChainReadonlyTraceRequest{TenantID: 0, TaskID: "task-71"}, userID: 23,
			authorizer: &readonlyTraceAuthorizerStub{allowed: true}, want: service.ErrSupplyChainReadonlyTraceUnauthorized,
		},
		{
			name: "zero user", ctx: ctx, request: anchor, userID: 0,
			authorizer: &readonlyTraceAuthorizerStub{allowed: true}, want: service.ErrSupplyChainReadonlyTraceUnauthorized,
		},
		{
			name: "nil authorizer", ctx: ctx, request: anchor, userID: 23,
			authorizer: nil, want: service.ErrSupplyChainReadonlyTraceForbidden,
		},
		{
			name: "denied authorizer", ctx: ctx, request: anchor, userID: 23,
			authorizer: &readonlyTraceAuthorizerStub{allowed: false}, want: service.ErrSupplyChainReadonlyTraceForbidden, authCalls: 1,
		},
		{
			name: "authorizer error", ctx: ctx, request: anchor, userID: 23,
			authorizer: &readonlyTraceAuthorizerStub{err: errors.New("authorization backend unavailable")},
			want:       service.ErrSupplyChainReadonlyTraceUnavailable, authCalls: 1,
		},
	}
	for _, scenario := range tests {
		t.Run(scenario.name, func(t *testing.T) {
			repo := &readonlyTraceRepositoryStub{snapshot: &repository.SupplyChainReadonlyTraceSnapshot{}}
			traceService := service.NewSupplyChainReadonlyTraceService(repo, scenario.authorizer)
			result, err := traceService.GetSupplyChainReadonlyTrace(scenario.ctx, scenario.userID, scenario.request)
			if !errors.Is(err, scenario.want) || result != nil {
				t.Fatalf("want %v, got result=%+v err=%v", scenario.want, result, err)
			}
			if repo.calls != 0 {
				t.Fatalf("repository must not be touched when denied, got %d calls", repo.calls)
			}
			if scenario.authCalls == 0 {
				if stub, ok := scenario.authorizer.(*readonlyTraceAuthorizerStub); ok && stub.calls != 0 {
					t.Fatalf("authorizer must not be called for invalid context, got %d", stub.calls)
				}
			} else if stub, ok := scenario.authorizer.(*readonlyTraceAuthorizerStub); !ok || stub.calls != scenario.authCalls {
				t.Fatalf("authorizer calls mismatch: %+v", scenario.authorizer)
			}
		})
	}
	deniedAuthorizer := &readonlyTraceAuthorizerStub{allowed: false}
	traceService := service.NewSupplyChainReadonlyTraceService(&readonlyTraceRepositoryStub{}, deniedAuthorizer)
	_, firstErr := traceService.GetSupplyChainReadonlyTrace(ctx, 23, service.SupplyChainReadonlyTraceRequest{TenantID: 71, EventID: "existing"})
	_, secondErr := traceService.GetSupplyChainReadonlyTrace(ctx, 23, service.SupplyChainReadonlyTraceRequest{TenantID: 71, EventID: "missing"})
	if !errors.Is(firstErr, service.ErrSupplyChainReadonlyTraceForbidden) || !errors.Is(secondErr, service.ErrSupplyChainReadonlyTraceForbidden) {
		t.Fatalf("denied authorizer must not disclose anchor existence: first=%v second=%v", firstErr, secondErr)
	}
}

func TestSupplyChainReadonlyTraceServiceValidatesAnchorAndReturnsSanitizedResult(t *testing.T) {
	ctx := tenant.WithTenantID(context.Background(), 71)
	now := time.Date(2026, 12, 18, 11, 0, 0, 0, time.UTC)
	first := now.Add(-time.Minute)
	snapshot := &repository.SupplyChainReadonlyTraceSnapshot{
		Anchor: repository.SupplyChainReadonlyTraceAnchor{TaskID: "task-71"},
		Tasks: []repository.SupplyChainReadonlyTraceTask{{
			ID: "task-71", EventID: "event-71", HubID: 81, ChannelAccountID: "acc-71",
			AgentID: 901, ConfigurationVersion: 2, AuthorizationID: "scope-71", AuthorizationVersion: 3,
			AccountGroupID: "group-71", AccountGroupVersion: 4, Status: model.SupplyChainStatusComplete,
			Attempts: 1, FailureCode: "", LeaseUntil: &first, CreatedAt: first, UpdatedAt: now,
		}},
		MessageHubs: []repository.SupplyChainReadonlyTraceHub{{
			ID: 81, GroupCode: "feishu", MsgID: "msg-71", AccountID: "acc-71",
			ConversationID: "conv-71", Direction: "inbound", Status: "received", TraceID: "trace-71", CreatedAt: first,
		}},
		Items: []repository.SupplyChainReadonlyTraceItem{{
			ID: "item-71", Role: model.SupplyChainRoleBuyer, Status: model.SupplyChainStatusActive,
			SourceAccountID: "acc-71", PrincipalType: "self", CurrentRevision: 2, CreatedAt: first, UpdatedAt: now,
			Revisions: []repository.SupplyChainReadonlyTraceRevision{{
				ItemID: "item-71", Revision: 2, ExtractionTaskID: "task-71", ModelVersion: "model-71",
				ContentHash: "hash-71", CreatedAt: now,
			}},
			Evidence: []repository.SupplyChainReadonlyTraceEvidence{{
				ID: "evidence-71", ItemID: "item-71", ItemRevision: 2, SourceType: "system_message",
				ChannelAccountID: "acc-71", ConversationID: "conv-71", SystemMessageID: 81,
				SupportedField: "title", ContentHash: "hash-evidence-71", OccurredAt: first, CreatedAt: first,
			}},
		}},
		Pairs: []repository.SupplyChainReadonlyTracePair{{
			ID: "pair-71", BuyerItemID: "item-71", BuyerRevision: 2, SellerItemID: "item-72", SellerRevision: 1,
			FitClass: "fit", Status: "notified", CreatedAt: first, UpdatedAt: now,
		}},
		Notifications: []repository.SupplyChainReadonlyTraceNotification{{
			ID: "notification-71", PairID: "pair-71", ChannelAccountID: "acc-71", GroupVersion: 4,
			ViewLevel: "safe_task", TemplateVersion: 2, Status: "pending", CreatedAt: first,
			Recipients: []repository.SupplyChainReadonlyTraceRecipient{{
				ID: 41, NotificationID: "notification-71", EmployeeUserID: 501,
				IdentityVersion: 5, HasChannelIdentity: true, CreatedAt: first,
			}},
			Deliveries: []repository.SupplyChainReadonlyTraceDelivery{{
				ID: 51, RecipientID: 41, Status: "pending", AttemptCount: 0, CreatedAt: first, UpdatedAt: first,
			}},
			History: []repository.SupplyChainReadonlyTraceDeliveryHistory{{
				ID: 61, DeliveryID: 51, RecipientID: 41, Outcome: "accepted", PreviousStatus: "pending",
				NextStatus: "pending", Attempts: 0, AuditAction: "dispatch_planned", ActorUserID: 601, OccurredAt: first, CreatedAt: first,
			}},
		}},
		GroupMembers: []repository.SupplyChainReadonlyTraceGroupMember{{
			GroupID: "group-71", GroupVersion: 4, ChannelAccountID: "acc-71", EmployeeUserID: 501,
			HasChannelIdentity: true, IdentitySource: "feishu", CreatedAt: first,
		}},
		EmployeeActions: []repository.SupplyChainReadonlyTraceEmployeeAction{{
			ID: "action-71", NotificationID: "notification-71", PairID: "pair-71", ActorUserID: 501,
			Action: "opened", EvidenceID: "evidence-71", OccurredAt: first,
		}},
		TraceEvents: []repository.SupplyChainReadonlyTraceTraceEvent{{
			ID: "trace-event-71", CorrelationID: "event-71", TaskID: "task-71", Node: "extract",
			State: "completed", ElapsedMS: 12, CreatedAt: first,
		}},
		MessageTraces: []repository.SupplyChainReadonlyTraceMessageTrace{{
			ID: 71, TraceID: "trace-71", ConversationID: "conv-71", AccountID: "acc-71", GroupCode: "feishu",
			Node: "dispatch", NodeOrder: 1, Direction: "inbound", MsgID: "msg-71", DurationMs: 15,
			Status: "ok", CreatedAt: first,
		}},
		Audits: []repository.SupplyChainReadonlyTraceAudit{{
			Category: "scope", ID: "scope-audit-71", Action: "grant", ActorUserID: 701,
			AuthorizationID: "scope-71", GroupID: "group-71", ScopeVersion: 3, GroupVersion: 4, OccurredAt: first,
		}},
	}
	authorizer := &readonlyTraceAuthorizerStub{allowed: true}
	repo := &readonlyTraceRepositoryStub{}
	traceService := service.NewSupplyChainReadonlyTraceService(repo, authorizer)
	for _, request := range []service.SupplyChainReadonlyTraceRequest{
		{TenantID: 71},
		{TenantID: 71, EventID: "   ", MsgID: " ", TaskID: "\t"},
	} {
		if result, err := traceService.GetSupplyChainReadonlyTrace(ctx, 23, request); !errors.Is(err, service.ErrSupplyChainReadonlyTraceInvalidAnchor) || result != nil {
			t.Fatalf("missing anchor must fail invalid, got result=%+v err=%v", result, err)
		}
	}
	if repo.calls != 0 {
		t.Fatalf("invalid anchor must not reach repository, got %d calls", repo.calls)
	}
	repo.err = repository.ErrSupplyChainReadonlyTraceNotFound
	if result, err := traceService.GetSupplyChainReadonlyTrace(ctx, 23, service.SupplyChainReadonlyTraceRequest{TenantID: 71, TaskID: "missing"}); !errors.Is(err, service.ErrSupplyChainReadonlyTraceNotFound) || result != nil {
		t.Fatalf("not found must propagate, got result=%+v err=%v", result, err)
	}
	repo.err = repository.ErrSupplyChainReadonlyTraceUnavailable
	if result, err := traceService.GetSupplyChainReadonlyTrace(ctx, 23, service.SupplyChainReadonlyTraceRequest{TenantID: 71, TaskID: "task-71"}); !errors.Is(err, service.ErrSupplyChainReadonlyTraceUnavailable) || result != nil {
		t.Fatalf("repository failure must be technical fault, got result=%+v err=%v", result, err)
	}
	repo.err = nil
	repo.snapshot = snapshot
	result, err := traceService.GetSupplyChainReadonlyTrace(ctx, 23, service.SupplyChainReadonlyTraceRequest{
		TenantID: 71, TaskID: " task-71 ", EventID: " event-71 ",
	})
	if err != nil {
		t.Fatalf("valid trace request failed: %v", err)
	}
	if authorizer.calls == 0 || authorizer.tenantID != 71 || authorizer.userID != 23 {
		t.Fatalf("authorizer not called with actor identity: %+v", authorizer)
	}
	if repo.tenantID != 71 || repo.anchor.TaskID != "task-71" || repo.anchor.EventID != "event-71" {
		t.Fatalf("anchor not normalized into repository call: tenant=%d anchor=%+v", repo.tenantID, repo.anchor)
	}
	if result.TenantID != 71 || len(result.Tasks) != 1 || result.Tasks[0].ID != "task-71" ||
		len(result.Notifications) != 1 || result.Notifications[0].Status != "pending" ||
		result.Notifications[0].Deliveries[0].Status != "pending" || !result.Notifications[0].Recipients[0].HasChannelIdentity ||
		len(result.GroupMembers) != 1 || len(result.EmployeeActions) != 1 || len(result.MessageTraces) != 1 || len(result.Audits) != 1 {
		t.Fatalf("unexpected mapped trace result: %+v", result)
	}
	raw, err := json.Marshal(result)
	if err != nil {
		t.Fatal(err)
	}
	serialized := string(raw)
	for _, forbiddenKey := range []string{"\"channel_identity\":", "\"quote_reference\":", "\"reason\":", "\"customer_id\":", "\"content\":", "\"description\":", "\"title\":", "\"detail\":"} {
		if strings.Contains(serialized, forbiddenKey) {
			t.Fatalf("sanitized trace result exposes forbidden field %q: %s", forbiddenKey, serialized)
		}
	}
	nilStore := service.NewSupplyChainReadonlyTraceService(nil, authorizer)
	if result, err := nilStore.GetSupplyChainReadonlyTrace(ctx, 23, service.SupplyChainReadonlyTraceRequest{TenantID: 71, TaskID: "task-71"}); !errors.Is(err, service.ErrSupplyChainReadonlyTraceUnavailable) || result != nil {
		t.Fatalf("nil repository must fail closed, got result=%+v err=%v", result, err)
	}
}
