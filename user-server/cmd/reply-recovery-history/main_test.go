package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"strings"
	"testing"

	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/repository"
)

type historyRepositoryCall struct {
	action string
	tenant uint
	actor  uint
}

type historyRepositoryResponses struct {
	testing    *testing.T
	reads      []*repository.ReplyRecoveryHistoryBoundary
	written    *repository.ReplyRecoveryHistoryBoundary
	err        error
	calls      []historyRepositoryCall
	auditError error
	writeError error
	readErrors []error
}

func (responses *historyRepositoryResponses) record(ctx context.Context, action string, tenantID, actorID uint) {
	responses.testing.Helper()
	actual, ok := tenant.FromContext(ctx)
	if !ok || actual != tenantID || tenant.IsSystemScope(ctx) {
		responses.testing.Fatalf("必须传递单一租户上下文：tenant=%d actual=%d", tenantID, actual)
	}
	responses.calls = append(responses.calls, historyRepositoryCall{action, tenantID, actorID})
}

func (responses *historyRepositoryResponses) ReadReplyRecoveryHistoryBoundary(ctx context.Context, tenantID uint) (*repository.ReplyRecoveryHistoryBoundary, error) {
	responses.record(ctx, "read", tenantID, 0)
	if responses.err != nil {
		return nil, responses.err
	}
	if len(responses.readErrors) > 0 {
		err := responses.readErrors[0]
		responses.readErrors = responses.readErrors[1:]
		if err != nil {
			return nil, err
		}
	}
	if len(responses.reads) == 0 {
		responses.testing.Fatal("发生未安排的仓储读取")
	}
	boundary := responses.reads[0]
	responses.reads = responses.reads[1:]
	return boundary, nil
}

func (responses *historyRepositoryResponses) HoldReplyRecoveryHistory(ctx context.Context, tenantID, actorID uint) (*repository.ReplyRecoveryHistoryBoundary, error) {
	responses.record(ctx, "hold", tenantID, actorID)
	return responses.written, responses.writeError
}

func (responses *historyRepositoryResponses) FreezeReplyRecoveryHistory(ctx context.Context, tenantID, actorID uint) (*repository.ReplyRecoveryHistoryBoundary, error) {
	responses.record(ctx, "freeze", tenantID, actorID)
	return responses.written, responses.writeError
}

func (responses *historyRepositoryResponses) CheckReplyRecoveryHistoryAudit(ctx context.Context, tenantID uint, boundary *repository.ReplyRecoveryHistoryBoundary, actorID uint) error {
	responses.record(ctx, "audit", tenantID, actorID)
	if !sameHistoryBoundary(boundary, responses.written) {
		responses.testing.Fatal("审计必须核对写入后读回的边界")
	}
	return responses.auditError
}

func TestReplyRecoveryHistoryCommand_RejectsArgumentsBeforeOpeningRuntime(t *testing.T) {
	for _, arguments := range [][]string{
		nil,
		{"--tenant=18"},
		{"--action=read"},
		{"--action=read", "--tenant=0"},
		{"--action=read", "--tenant=-18"},
		{"--action=read", "--tenant=018"},
		{"--action=read", "--tenant=18446744073709551616"},
		{"--action=hold", "--tenant=18"},
		{"--action=freeze", "--tenant=18", "--actor=0"},
		{"--action=hold", "--tenant=18", "--actor=-1"},
		{"--action=read", "--tenant=18", "--actor=1"},
		{"--action=read", "--tenant=18", "--actor="},
		{"--action=replay-secret", "--tenant=18", "--actor=1"},
		{"--action=read", "--tenant=18", "credential-secret"},
		{"--action=read", "--tenant=18", "--password=credential-secret"},
	} {
		t.Run(strings.Join(arguments, " "), func(t *testing.T) {
			opened := false
			var stdout, stderr bytes.Buffer
			open := func(context.Context) (historyRuntime, error) {
				opened = true
				return historyRuntime{}, nil
			}
			if code := runHistoryCommand(context.Background(), arguments, &stdout, &stderr, open); code != 2 || opened || stdout.Len() != 0 {
				t.Fatalf("非法参数必须在装配前拒绝：code=%d opened=%v stdout=%q", code, opened, stdout.String())
			}
			if strings.Contains(stderr.String(), "secret") || stderr.Len() == 0 {
				t.Fatalf("参数错误必须有固定脱敏提示：%q", stderr.String())
			}
		})
	}
}

func TestReplyRecoveryHistoryCommand_DispatchesAndReadsBackWithoutImplementingBoundaryRules(t *testing.T) {
	hold := &repository.ReplyRecoveryHistoryBoundary{Version: 1, Phase: "hold", MaxHubID: "0"}
	frozen := &repository.ReplyRecoveryHistoryBoundary{Version: 1, Phase: "frozen", MaxHubID: "9007199254740993"}
	for _, scenario := range []struct {
		name     string
		action   string
		reads    []*repository.ReplyRecoveryHistoryBoundary
		written  *repository.ReplyRecoveryHistoryBoundary
		phase    string
		maximum  string
		repeated *bool
		calls    []historyRepositoryCall
	}{
		{"absent", "read", []*repository.ReplyRecoveryHistoryBoundary{nil}, nil, "absent", "", nil, []historyRepositoryCall{{"read", 18, 0}}},
		{"read-hold", "read", []*repository.ReplyRecoveryHistoryBoundary{hold}, nil, "hold", "0", nil, []historyRepositoryCall{{"read", 18, 0}}},
		{"hold", "hold", []*repository.ReplyRecoveryHistoryBoundary{nil, hold}, hold, "hold", "0", boolPointer(false), []historyRepositoryCall{{"read", 18, 0}, {"hold", 18, 42}, {"read", 18, 0}, {"audit", 18, 42}}},
		{"freeze", "freeze", []*repository.ReplyRecoveryHistoryBoundary{hold, frozen}, frozen, "frozen", frozen.MaxHubID, boolPointer(false), []historyRepositoryCall{{"read", 18, 0}, {"freeze", 18, 42}, {"read", 18, 0}, {"audit", 18, 42}}},
		{"repeat-freeze", "freeze", []*repository.ReplyRecoveryHistoryBoundary{frozen, frozen}, frozen, "frozen", frozen.MaxHubID, boolPointer(true), []historyRepositoryCall{{"read", 18, 0}, {"freeze", 18, 42}, {"read", 18, 0}, {"audit", 18, 0}}},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			responses := &historyRepositoryResponses{testing: t, reads: scenario.reads, written: scenario.written}
			closed := false
			open := func(context.Context) (historyRuntime, error) {
				return historyRuntime{repository: responses, instance: "db.internal:8202", database: "user_db", close: func() error { closed = true; return nil }}, nil
			}
			arguments := []string{"--action=" + scenario.action, "--tenant=18"}
			if scenario.action != "read" {
				arguments = append(arguments, "--actor=42")
			}
			var stdout, stderr bytes.Buffer
			if code := runHistoryCommand(context.Background(), arguments, &stdout, &stderr, open); code != 0 || stderr.Len() != 0 || !closed {
				t.Fatalf("命令应正常关闭连接：code=%d stderr=%q closed=%v", code, stderr.String(), closed)
			}
			var output historyCommandOutput
			if err := json.Unmarshal(stdout.Bytes(), &output); err != nil {
				t.Fatal(err)
			}
			if output.Instance != "db.internal:8202" || output.Database != "user_db" || output.Tenant != 18 || output.Phase != scenario.phase || output.MaxHubID != scenario.maximum || !reflect.DeepEqual(output.RepeatedSame, scenario.repeated) {
				t.Fatalf("只应输出目标与仓储读回边界：%s", stdout.String())
			}
			if !reflect.DeepEqual(responses.calls, scenario.calls) {
				t.Fatalf("分派或读回不符：%+v", responses.calls)
			}
			var fields map[string]json.RawMessage
			if err := json.Unmarshal(stdout.Bytes(), &fields); err != nil || len(fields) != 6 {
				t.Fatalf("输出字段必须严格限制为六项：%s", stdout.String())
			}
		})
	}
}

func TestReplyRecoveryHistoryCommand_CloseFailureSuppressesSuccessfulOutput(t *testing.T) {
	responses := &historyRepositoryResponses{testing: t, reads: []*repository.ReplyRecoveryHistoryBoundary{nil}}
	open := func(context.Context) (historyRuntime, error) {
		return historyRuntime{
			repository: responses,
			close:      func() error { return errors.New("connection close failed") },
		}, nil
	}
	var stdout, stderr bytes.Buffer
	if code := runHistoryCommand(context.Background(), []string{"--action=read", "--tenant=18"}, &stdout, &stderr, open); code != 1 || stdout.Len() != 0 || !strings.Contains(stderr.String(), "关闭") || strings.Contains(stderr.String(), "connection") {
		t.Fatalf("连接关闭失败不得输出成功或底层错误：code=%d stdout=%q stderr=%q", code, stdout.String(), stderr.String())
	}
}

func TestReplyRecoveryHistoryCommand_RedactsErrorsAndPanics(t *testing.T) {
	for _, panicRuntime := range []bool{false, true} {
		var stdout, stderr bytes.Buffer
		open := func(context.Context) (historyRuntime, error) {
			if panicRuntime {
				panic("dsn=password=credential-secret message=customer-secret")
			}
			return historyRuntime{}, errors.New("dsn=password=credential-secret message=customer-secret")
		}
		if code := runHistoryCommand(context.Background(), []string{"--action=read", "--tenant=18"}, &stdout, &stderr, open); code != 1 || stdout.Len() != 0 || stderr.Len() == 0 || strings.Contains(stderr.String(), "secret") {
			t.Fatalf("运行失败不能泄露底层错误：code=%d stdout=%q stderr=%q", code, stdout.String(), stderr.String())
		}
	}
}

func TestReplyRecoveryHistoryCommand_FailedOrMismatchedReadbackHasNoSuccessOutput(t *testing.T) {
	hold := &repository.ReplyRecoveryHistoryBoundary{Version: 1, Phase: "hold", MaxHubID: "0"}
	for _, repositoryError := range []error{nil, errors.New("password=credential-secret")} {
		responses := &historyRepositoryResponses{testing: t, reads: []*repository.ReplyRecoveryHistoryBoundary{nil, nil}, written: hold, err: repositoryError}
		closed := false
		open := func(context.Context) (historyRuntime, error) {
			return historyRuntime{repository: responses, instance: "db.internal:8202", database: "user_db", close: func() error { closed = true; return nil }}, nil
		}
		var stdout, stderr bytes.Buffer
		if code := runHistoryCommand(context.Background(), []string{"--action=hold", "--tenant=18", "--actor=42"}, &stdout, &stderr, open); code != 1 || stdout.Len() != 0 || !closed || strings.Contains(stderr.String(), "secret") {
			t.Fatalf("失败或读回不符时不得报告成功：code=%d stdout=%q stderr=%q closed=%v", code, stdout.String(), stderr.String(), closed)
		}
	}
}

func boolPointer(value bool) *bool {
	return &value
}

func TestReplyRecoveryHistoryCommand_AuditReadbackFailureSuppressesSuccess(t *testing.T) {
	hold := &repository.ReplyRecoveryHistoryBoundary{Version: 1, Phase: "hold", MaxHubID: "0"}
	responses := &historyRepositoryResponses{testing: t, reads: []*repository.ReplyRecoveryHistoryBoundary{nil, hold}, written: hold, auditError: errors.New("audit password=credential-secret")}
	open := func(context.Context) (historyRuntime, error) {
		return historyRuntime{repository: responses}, nil
	}
	var stdout, stderr bytes.Buffer
	if code := runHistoryCommand(context.Background(), []string{"--action=hold", "--tenant=18", "--actor=42"}, &stdout, &stderr, open); code != 1 || stdout.Len() != 0 || !strings.Contains(stderr.String(), "审计") || strings.Contains(stderr.String(), "secret") {
		t.Fatalf("审计读回失败不得报告成功或泄密：code=%d stdout=%q stderr=%q", code, stdout.String(), stderr.String())
	}
}

func TestReplyRecoveryHistoryCommand_WriteAndReadbackErrorsAreRedacted(t *testing.T) {
	hold := &repository.ReplyRecoveryHistoryBoundary{Version: 1, Phase: "hold", MaxHubID: "0"}
	for _, stage := range []string{"write", "readback"} {
		t.Run(stage, func(t *testing.T) {
			responses := &historyRepositoryResponses{testing: t, reads: []*repository.ReplyRecoveryHistoryBoundary{nil, hold}, written: hold}
			injected := errors.New("dsn=password=credential-secret message=customer-secret")
			if stage == "write" {
				responses.writeError = injected
			} else {
				responses.readErrors = []error{nil, injected}
			}
			open := func(context.Context) (historyRuntime, error) {
				return historyRuntime{repository: responses}, nil
			}
			var stdout, stderr bytes.Buffer
			if code := runHistoryCommand(context.Background(), []string{"--action=hold", "--tenant=18", "--actor=42"}, &stdout, &stderr, open); code != 1 || stdout.Len() != 0 || stderr.Len() == 0 || strings.Contains(stderr.String(), "secret") {
				t.Fatalf("%s 失败不能成功输出或泄密：code=%d stdout=%q stderr=%q", stage, code, stdout.String(), stderr.String())
			}
		})
	}
}
