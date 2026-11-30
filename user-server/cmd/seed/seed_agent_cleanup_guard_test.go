package main

import (
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"testing"
)

// seedGuardGoCodeOnly 返回剥掉注释后的源码。
//
// 与 internal/service 的 goCodeOnly 同规格：本守卫判的是 cleanByCondition 的
// 实参，而 seed_ai_agents.go 文件头/注释里必然会解释"旧实现是 WHERE 1=1"，
// 整文件文本匹配会把它当成违规，于是大家学会的是"别在注释里写表名"——
// 那条规则拦不住回退，只会关掉证据。解析失败时退回原文（判得更严）。
func seedGuardGoCodeOnly(t *testing.T, path string, src []byte) string {
	t.Helper()
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, path, src, parser.ParseComments)
	if err != nil {
		return string(src)
	}
	out := append([]byte(nil), src...)
	for _, cg := range f.Comments {
		lo, hi := int(cg.Pos())-1, int(cg.End())-1
		if lo < 0 || hi > len(out) || lo >= hi {
			continue
		}
		for i := lo; i < hi; i++ {
			if out[i] != '\n' {
				out[i] = ' '
			}
		}
	}
	return string(out)
}

func seedGuardSource(t *testing.T) string {
	t.Helper()
	_, thisFile, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("无法定位当前测试文件，进而无法读取 seed_ai_agents.go")
	}
	path := filepath.Join(filepath.Dir(thisFile), "seed_ai_agents.go")
	src, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("读取 %s 失败: %v", path, err)
	}
	return seedGuardGoCodeOnly(t, path, src)
}

var (
	customerServiceAgentCleanCallRE = regexp.MustCompile(`(?s)cleanByCondition\(\s*database\s*,\s*&model\.CustomerServiceAgent\{\}\s*,\s*([^)]*)\)`)
	channelBindingCleanCallRE       = regexp.MustCompile(`(?s)cleanByCondition\(\s*database\s*,\s*&model\.ChannelAgentBinding\{\}\s*,\s*([^)]*)\)`)
)

// seedGuardPredicateName 提取指定表的清理谓词并钉住它是 seed 归属谓词。
// wantPlaceholders 是谓词里的 ? 数量；多传/少传绑定参数会让清理行为静默改写。
func seedGuardPredicateName(t *testing.T, code string, re *regexp.Regexp, wantName string, wantPlaceholders int) string {
	t.Helper()
	matches := re.FindAllStringSubmatch(code, -1)
	if len(matches) == 0 {
		t.Fatalf("源码中没有对 %s 的 cleanByCondition 调用，守卫失去前提", wantName)
	}
	name := ""
	for i, m := range matches {
		args := strings.Split(m[1], ",")
		got := strings.TrimSpace(args[0])
		if i == 0 {
			name = got
		} else if got != name {
			t.Errorf("同一表出现多个清理谓词 %q / %q，需逐一核对归属", name, got)
		}
		if strings.Contains(strings.ToLower(got), "1=1") {
			t.Errorf("清理谓词为 %q：整表删除会抹掉真实租户的路由数据（S114 F-01/F-02）", got)
		}
		if got != wantName {
			t.Errorf("清理谓词 = %q，应为 seed 归属谓词 %q；回退整表清理会使本用例变红", got, wantName)
		}
		if len(args) != wantPlaceholders+1 {
			t.Errorf("清理实参个数 = %d，谓词 %q 有 %d 个 ?，应为 %d 个实参",
				len(args), got, wantPlaceholders, wantPlaceholders+1)
		}
	}
	return name
}

// TestSeedAgentCleanupGuard_CleanUsesScopedPredicates 静态判据：清理调用必须
// 指向 seed 归属谓词，且活码里不得残留整表清理标记。
func TestSeedAgentCleanupGuard_CleanUsesScopedPredicates(t *testing.T) {
	code := seedGuardSource(t)

	cs := seedGuardPredicateName(t, code, customerServiceAgentCleanCallRE,
		"customerServiceAgentSeedPredicate", strings.Count(customerServiceAgentSeedPredicate, "?"))
	cb := seedGuardPredicateName(t, code, channelBindingCleanCallRE,
		"channelBindingSeedPredicate", strings.Count(channelBindingSeedPredicate, "?"))
	if cs == "" || cb == "" {
		t.Fatal("清理谓词为空")
	}

	lower := strings.ToLower(code)
	for _, marker := range []string{"where 1=1", `"1=1"`, `'1=1'`} {
		if strings.Contains(lower, marker) {
			t.Errorf("活码中出现整表清理标记 %q；旧实现会在每次 seed 时物理删除所有租户的挂载/绑定", marker)
		}
	}
}

// TestSeedAgentCleanupGuard_PredicatesAreSeedScoped 纯函数判据：谓词是编译期常量，
// 可直接在内存里核对它带有 seed 归属（智能体/坐席状态/账号）条件。
func TestSeedAgentCleanupGuard_PredicatesAreSeedScoped(t *testing.T) {
	cases := []struct {
		name             string
		predicate        string
		mustContain      []string
		wantPlaceholders int
	}{
		{
			name:      "customerServiceAgentSeedPredicate",
			predicate: customerServiceAgentSeedPredicate,
			mustContain: []string{
				"ai_agent_id IN", "agent_code LIKE ?",
				"agent_status_id IN", "agent_name LIKE ?",
			},
			wantPlaceholders: 2,
		},
		{
			name:      "channelBindingSeedPredicate",
			predicate: channelBindingSeedPredicate,
			mustContain: []string{
				"account_id LIKE ?", "account_id = ?",
				"agent_id IN", "agent_code LIKE ?",
			},
			wantPlaceholders: 3,
		},
	}
	for _, tc := range cases {
		if tc.predicate == "" || strings.Contains(strings.ToLower(tc.predicate), "1=1") {
			t.Errorf("%s = %q：不是 seed 归属谓词", tc.name, tc.predicate)
		}
		for _, frag := range tc.mustContain {
			if !strings.Contains(tc.predicate, frag) {
				t.Errorf("%s = %q 缺少归属条件 %q", tc.name, tc.predicate, frag)
			}
		}
		if n := strings.Count(tc.predicate, "?"); n != tc.wantPlaceholders {
			t.Errorf("%s 的占位符个数 = %d，应为 %d", tc.name, n, tc.wantPlaceholders)
		}
	}
}
