package service

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
	"sync"
	"testing"
)

// TestImportJobNoSharedAuthState 静态锁：导入授权状态必须按请求构造并随参数传递，
// 不允许写回共享的 service receiver（控制器全进程共用一个 service 实例）。
func TestImportJobNoSharedAuthState(t *testing.T) {
	const file = "customer_import_job.go"
	raw, err := os.ReadFile(file)
	if err != nil {
		t.Fatalf("读 %s 失败: %v", file, err)
	}
	code := goCodeOnly(t, file, raw)

	// 注释里会复盘旧实现的 bug，只扫代码本体；去掉空白以兼容不同的空格风格。
	compactCode := strings.Join(strings.Fields(code), "")
	for _, bad := range []string{
		"s.executeScope=",
		"s.hasScope=",
		"s.rowScopeCheck=",
		"s.precheckActor=",
	} {
		if strings.Contains(compactCode, bad) {
			t.Errorf("%s 又把请求级授权状态写回 receiver（%s）：并发导入会跨请求串台", file, bad)
		}
	}

	body := importScopeFuncBody(t, code, "ExecuteScoped")
	compactBody := strings.Join(strings.Fields(body), "")
	for _, want := range []string{
		"importRowGuard{",
		"scope:scope",
		"actorID:actorID",
	} {
		if !strings.Contains(compactBody, want) {
			t.Errorf("ExecuteScoped 必须按参数构造请求级 guard（缺 %q），实际：%s", want, strings.TrimSpace(body))
		}
	}
}

// importScopeFuncBody 返回 code 中 CustomerImportJobService.<name> 的源码体
// （从 func 声明起，到下一个 func 声明前），用于把判据限定在具体方法里。
func importScopeFuncBody(t *testing.T, code, name string) string {
	t.Helper()
	prefix := "func (s *CustomerImportJobService) " + name + "("
	start := strings.Index(code, prefix)
	if start < 0 {
		t.Fatalf("源码里找不到方法 %s", prefix)
	}
	rest := code[start+len(prefix):]
	end := strings.Index(rest, "\nfunc ")
	if end < 0 {
		return code[start:]
	}
	return code[start : start+len(prefix)+end]
}

// TestImportJobConcurrentScope 行为锁：两个不同 scope/actor 的 guard 交错执行，
// 每行校验结果只能取决于该 guard 自己的参数，不能互相覆盖。checkRow 在不带
// company_id 的行上只走纯函数权限判断（AllowsWrite/CanAccess），无需测试库。
func TestImportJobConcurrentScope(t *testing.T) {
	ctx := context.Background()
	perm := NewCustomerPermissionService() // 只读共享，用来放大“串台”风险

	scopeA := CustomerDataScope{UserID: 7, RestrictedAccounts: true, AccountIDs: []string{"acct-a"}}
	scopeB := CustomerDataScope{UserID: 8, RestrictedAccounts: true, AccountIDs: []string{"acct-b"}}
	guardA := &importRowGuard{scope: scopeA, permission: perm, actorID: 7}
	guardB := &importRowGuard{scope: scopeB, permission: perm, actorID: 8}

	rowA := map[string]string{"source_account_id": "acct-a", "owner_user_id": "7"}
	rowB := map[string]string{"source_account_id": "acct-b", "owner_user_id": "8"}

	const rounds = 100
	var wg sync.WaitGroup
	failures := make(chan string, rounds*4)
	check := func(label string, g *importRowGuard, row map[string]string, wantErr bool) {
		defer wg.Done()
		err := g.checkRow(ctx, row)
		if wantErr {
			if !errors.Is(err, ErrImportJobForbidden) {
				failures <- fmt.Sprintf("%s: 期望拒绝，实际 err=%v", label, err)
			}
			return
		}
		if err != nil {
			failures <- fmt.Sprintf("%s: 期望放行，实际 err=%v", label, err)
		}
	}
	for i := 0; i < rounds; i++ {
		wg.Add(4)
		go check("guardA/rowA", guardA, rowA, false)
		go check("guardA/rowB", guardA, rowB, true)
		go check("guardB/rowB", guardB, rowB, false)
		go check("guardB/rowA", guardB, rowA, true)
	}
	wg.Wait()
	close(failures)
	for msg := range failures {
		t.Error(msg)
	}
}
