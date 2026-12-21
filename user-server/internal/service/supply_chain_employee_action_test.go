package service_test

import (
	"context"
	"errors"
	"testing"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/repository"
	"hivemtk-user/internal/service"
)

type employeeActionRecordingRepository struct {
	calls int
	write repository.SupplyChainEmployeeEventWrite
}

func (stub *employeeActionRecordingRepository) RecordEmployeeAction(_ context.Context, _ uint, _ string, write repository.SupplyChainEmployeeEventWrite) (*model.SupplyChainEmployeeAction, error) {
	stub.calls++
	stub.write = write
	return &model.SupplyChainEmployeeAction{Action: write.Action}, nil
}

func TestSupplyChainEmployeeActionService_ValidatesTenantActorAndDismissReason(t *testing.T) {
	tenant.SetMode(tenant.ModeOn)
	t.Cleanup(func() {
		tenant.ResetRegistryForTest()
		tenant.SetMode(tenant.ModeOff)
	})
	ctx := tenant.WithTenantID(context.Background(), 19)
	repositoryStub := &employeeActionRecordingRepository{}
	contextStub := &employeeActionContextAuthorizerStub{allowed: true}
	actionService := service.NewSupplyChainEmployeeActionService(repositoryStub, contextStub)
	request := service.SupplyChainEmployeeActionRequest{
		TenantID: 19, NotificationID: "notification-1", ActorUserID: 23,
		Action: "opened", CustomerID: "customer-1", Reason: "查看",
	}
	if _, err := actionService.RecordSupplyChainEmployeeAction(ctx, request); err != nil {
		t.Fatal(err)
	}
	if repositoryStub.calls != 1 || repositoryStub.write.Action != "opened" {
		t.Fatal("合法事件应委派到仓库")
	}
	if contextStub.contextCalls != 1 || contextStub.lastTentant != 19 || contextStub.lastNotification != "notification-1" {
		t.Fatalf("必须校验完整上下文: %+v", contextStub)
	}
	dismissRequest := request
	dismissRequest.Action = "dismissed"
	dismissRequest.Reason = ""
	if _, err := actionService.RecordSupplyChainEmployeeAction(ctx, dismissRequest); !errors.Is(err, service.ErrSupplyChainEmployeeActionInvalid) {
		t.Fatalf("忽略动作缺少原因应拒绝，实际错误: %v", err)
	}
	dismissRequest.Reason = "不匹配"
	if _, err := actionService.RecordSupplyChainEmployeeAction(ctx, dismissRequest); err != nil {
		t.Fatal(err)
	}
	for _, invalidRequest := range []service.SupplyChainEmployeeActionRequest{
		{TenantID: 20, NotificationID: "notification-1", ActorUserID: 23, Action: "opened", CustomerID: "customer-1"},
		{TenantID: 19, NotificationID: "notification-1", ActorUserID: 0, Action: "opened", CustomerID: "customer-1"},
		{TenantID: 19, NotificationID: "notification-1", ActorUserID: 23, Action: "replayed", CustomerID: "customer-1"},
	} {
		if _, err := actionService.RecordSupplyChainEmployeeAction(ctx, invalidRequest); !errors.Is(err, service.ErrSupplyChainEmployeeActionUnavailable) && !errors.Is(err, service.ErrSupplyChainEmployeeActionInvalid) {
			t.Fatalf("非法事件必须失败关闭，实际错误: %v", err)
		}
	}
	if repositoryStub.calls != 2 {
		t.Fatalf("校验失败不应调用仓库，调用次数 %d", repositoryStub.calls)
	}
	evidenceRequest := request
	evidenceRequest.Action = "evidence_accessed"
	evidenceRequest.EvidenceID = "evidence-1"
	if _, err := actionService.RecordSupplyChainEmployeeAction(ctx, evidenceRequest); !errors.Is(err, service.ErrSupplyChainEmployeeActionUnavailable) {
		t.Fatalf("没有来源权限证明时不得记录证据访问，实际错误: %v", err)
	}
	deliveredRequest := request
	deliveredRequest.Action = "delivered"
	if _, err := actionService.RecordSupplyChainEmployeeAction(ctx, deliveredRequest); !errors.Is(err, service.ErrSupplyChainEmployeeActionInvalid) {
		t.Fatalf("客户端不得伪造系统投递事件，实际错误: %v", err)
	}
}

type employeeActionResolverStub struct {
	employeeActionContextAuthorizerStub
	customer string
	err      error
	calls    int
}

func (stub *employeeActionResolverStub) ResolveSupplyChainEmployeeActionCustomer(_ context.Context, _ service.SupplyChainEmployeeActionAuthorizationRequest) (string, error) {
	stub.calls++
	return stub.customer, stub.err
}

func TestSupplyChainEmployeeActionService_AllowsObservationWithoutDerivedCustomer(t *testing.T) {
	tenant.SetMode(tenant.ModeOn)
	t.Cleanup(func() {
		tenant.ResetRegistryForTest()
		tenant.SetMode(tenant.ModeOff)
	})
	ctx := tenant.WithTenantID(context.Background(), 19)
	repositoryStub := &employeeActionRecordingRepository{}
	authorizerStub := &employeeActionResolverStub{employeeActionContextAuthorizerStub: employeeActionContextAuthorizerStub{allowed: true}}
	actionService := service.NewSupplyChainEmployeeActionService(repositoryStub, authorizerStub)
	for _, action := range []string{"read", "opened", "source_clicked"} {
		request := service.SupplyChainEmployeeActionRequest{
			TenantID: 19, NotificationID: "notification-1", ActorUserID: 23,
			Action: action, BeforeState: "unhandled", AfterState: "unhandled",
		}
		if _, err := actionService.RecordSupplyChainEmployeeAction(ctx, request); err != nil {
			t.Fatalf("观察动作 %s 无可派生客户时应成功: %v", action, err)
		}
	}
	if repositoryStub.calls != 3 || repositoryStub.write.CustomerID != "" || authorizerStub.calls != 3 {
		t.Fatalf("观察动作空客户须保留空客户记录: calls=%d write=%+v resolver=%d", repositoryStub.calls, repositoryStub.write, authorizerStub.calls)
	}
}

type employeeActionAuthorizerStub struct {
	allowed bool
	calls   int
}

func (stub *employeeActionAuthorizerStub) AuthorizeSupplyChainEmployeeEvidence(_ context.Context, _ uint, _ uint, _ string) (bool, error) {
	stub.calls++
	return stub.allowed, nil
}

type employeeActionContextAuthorizerStub struct {
	allowed          bool
	evidenceAllowed  bool
	contextCalls     int
	evidenceCalls    int
	lastTentant      uint
	lastNotification string
}

func (stub *employeeActionContextAuthorizerStub) AuthorizeSupplyChainEmployeeAction(_ context.Context, request service.SupplyChainEmployeeActionAuthorizationRequest) (bool, error) {
	stub.contextCalls++
	stub.lastTentant = request.TenantID
	stub.lastNotification = request.NotificationID
	return stub.allowed, nil
}

func (stub *employeeActionContextAuthorizerStub) AuthorizeSupplyChainEmployeeEvidence(_ context.Context, _ uint, _ uint, _ string) (bool, error) {
	stub.evidenceCalls++
	return stub.evidenceAllowed, nil
}

func TestSupplyChainEmployeeActionService_ReauthorizesEvidenceAccess(t *testing.T) {
	tenant.SetMode(tenant.ModeOn)
	t.Cleanup(func() {
		tenant.ResetRegistryForTest()
		tenant.SetMode(tenant.ModeOff)
	})
	ctx := tenant.WithTenantID(context.Background(), 19)
	repositoryStub := &employeeActionRecordingRepository{}
	authorizerStub := &employeeActionAuthorizerStub{}
	actionService := service.NewSupplyChainEmployeeActionService(repositoryStub, authorizerStub)
	request := service.SupplyChainEmployeeActionRequest{
		TenantID: 19, NotificationID: "notification-1", ActorUserID: 23,
		Action: "evidence_accessed", CustomerID: "customer-1", EvidenceID: "evidence-1", Reason: "查看原话",
	}
	if _, err := actionService.RecordSupplyChainEmployeeAction(ctx, request); !errors.Is(err, service.ErrSupplyChainEmployeeActionUnavailable) {
		t.Fatalf("来源权限拒绝必须失败关闭，实际错误: %v", err)
	}
	if repositoryStub.calls != 0 || authorizerStub.calls != 1 {
		t.Fatalf("拒绝时不得写入动作，仓库调用=%d 授权调用=%d", repositoryStub.calls, authorizerStub.calls)
	}
	authorizerStub.allowed = true
	if _, err := actionService.RecordSupplyChainEmployeeAction(ctx, request); err != nil {
		t.Fatal(err)
	}
	if repositoryStub.calls != 1 {
		t.Fatal("获准后应记录证据访问")
	}
}

func TestSupplyChainEmployeeActionService_KeepsReadEventsOutOfBusinessState(t *testing.T) {
	tenant.SetMode(tenant.ModeOn)
	t.Cleanup(func() {
		tenant.ResetRegistryForTest()
		tenant.SetMode(tenant.ModeOff)
	})
	ctx := tenant.WithTenantID(context.Background(), 19)
	repositoryStub := &employeeActionRecordingRepository{}
	authorizerStub := &employeeActionContextAuthorizerStub{allowed: true}
	actionService := service.NewSupplyChainEmployeeActionService(repositoryStub, authorizerStub)
	for _, action := range []string{"delivered", "read", "opened", "source_clicked"} {
		request := service.SupplyChainEmployeeActionRequest{
			TenantID: 19, NotificationID: "notification-1", ActorUserID: 23,
			Action: action, CustomerID: "customer-1", BeforeState: "pending", AfterState: "contacted",
		}
		if _, err := actionService.RecordSupplyChainEmployeeAction(ctx, request); !errors.Is(err, service.ErrSupplyChainEmployeeActionInvalid) {
			t.Fatalf("观察事件 %s 不得改变业务状态，实际错误: %v", action, err)
		}
	}
	if repositoryStub.calls != 0 {
		t.Fatalf("非法观察事件不得写入，调用次数 %d", repositoryStub.calls)
	}
	missingEvidence := service.SupplyChainEmployeeActionRequest{
		TenantID: 19, NotificationID: "notification-1", ActorUserID: 23,
		Action: "evidence_accessed", CustomerID: "customer-1",
	}
	if _, err := actionService.RecordSupplyChainEmployeeAction(ctx, missingEvidence); !errors.Is(err, service.ErrSupplyChainEmployeeActionInvalid) {
		t.Fatalf("证据访问必须绑定证据标识，实际错误: %v", err)
	}
	if authorizerStub.evidenceCalls != 0 {
		t.Fatalf("缺少证据标识不得调用来源授权，调用次数 %d", authorizerStub.evidenceCalls)
	}
	unchangedRead := service.SupplyChainEmployeeActionRequest{
		TenantID: 19, NotificationID: "notification-1", ActorUserID: 23,
		Action: "opened", CustomerID: "customer-1", BeforeState: "pending", AfterState: "pending",
	}
	if _, err := actionService.RecordSupplyChainEmployeeAction(ctx, unchangedRead); err != nil {
		t.Fatal(err)
	}
	if repositoryStub.calls != 1 {
		t.Fatalf("状态未变的观察事件应记录，调用次数 %d", repositoryStub.calls)
	}
}
