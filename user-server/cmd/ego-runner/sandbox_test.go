package main

import (
	"context"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"testing"
)

// S061 F-S061-04：runner 没有运行时沙箱，静态扫描也不是唯一防线——
//   (b) 子进程环境必须走 allow-list，宿主机密钥不得进入 ego-browser 进程；
//   (c) 无 R4/T13 沙箱时 market 资产默认拒绝，显式 opt-in 才放行，draft 路径保留。
//
// 这组用例不启动 ego-browser、不打 WS，只钉环境构造与装配闸的语义。

// envCanary 是一眼可辨的假密钥：它只存在于父进程环境，绝不允许出现在子进程 Env。
const envCanary = "sk-canary-T-P1-0117-9f3d7c1e-do-not-leak"

func envHasName(env []string, want string) bool {
	for _, kv := range env {
		name, _, ok := strings.Cut(kv, "=")
		if !ok {
			continue
		}
		if runtime.GOOS == "windows" {
			if strings.EqualFold(name, want) {
				return true
			}
			continue
		}
		if name == want {
			return true
		}
	}
	return false
}

func assertNoCanary(t *testing.T, env []string) {
	t.Helper()
	for _, kv := range env {
		if strings.Contains(kv, envCanary) {
			t.Fatalf("子进程环境泄露了宿主 canary: %s", kv)
		}
	}
}

func TestSanitizedChildEnvStripsHostSecrets(t *testing.T) {
	secretNames := []string{
		"OPENAI_API_KEY", "ANTHROPIC_API_KEY", "HIVEMTK_DB_DSN",
		"AWS_SECRET_ACCESS_KEY", "GITHUB_TOKEN", "EGO_RUNNER_TOKEN",
		// opt-in 开关是 runner 自身的控制面，不是子进程运行所需——同样不传
		egoAllowUnsandboxedMarketEnv,
	}
	for _, name := range secretNames {
		t.Setenv(name, envCanary)
	}

	env := sanitizedChildEnv()
	assertNoCanary(t, env)
	for _, kv := range env {
		name, _, _ := strings.Cut(kv, "=")
		if !childEnvNameAllowed(name) {
			t.Errorf("allow-list 外的变量进入子进程环境: %s", name)
		}
	}
	if envHasName(env, egoAllowUnsandboxedMarketEnv) {
		t.Errorf("%s 是 runner 控制面开关，不得传给资产子进程", egoAllowUnsandboxedMarketEnv)
	}
	// PATH 是定位 node/ego-browser 子工具的必需项（宿主存在时必须保留）。
	if os.Getenv("PATH") != "" && !envHasName(env, "PATH") {
		t.Error("PATH 在宿主存在但未保留——ego-browser/node 将无法定位子工具")
	}
}

func TestSafeEgoCommandSetsSanitizedEnv(t *testing.T) {
	t.Setenv("OPENAI_API_KEY", envCanary)
	cmd, err := safeEgoCommand(context.Background(), "node", "--version")
	if err != nil {
		t.Fatalf("safeEgoCommand: %v", err)
	}
	if cmd.Env == nil {
		t.Fatal("Cmd.Env == nil：子进程会继承宿主机全部环境（含密钥），必须显式 allow-list")
	}
	assertNoCanary(t, cmd.Env)
	for _, kv := range cmd.Env {
		name, _, _ := strings.Cut(kv, "=")
		if !childEnvNameAllowed(name) {
			t.Errorf("allow-list 外的变量进入子进程 Env: %s", name)
		}
	}
}

// TestChildProcessEnvEndToEnd 用真实子进程转储环境，验证 OS 层拿到的就是过滤后的集合。
// （cmd.Env 断言是代码层；这里是跨进程的实证。）
func TestChildProcessEnvEndToEnd(t *testing.T) {
	t.Setenv("OPENAI_API_KEY", envCanary)
	bin, args := "env", []string(nil)
	if runtime.GOOS == "windows" {
		bin, args = "cmd", []string{"/c", "set"}
	}
	cmd := exec.Command(bin, args...)
	cmd.Env = sanitizedChildEnv()
	out, err := cmd.Output()
	if err != nil {
		t.Skipf("无法启动环境转储子进程（%s）: %v", bin, err)
	}
	if strings.Contains(string(out), envCanary) {
		t.Fatalf("真实子进程环境含宿主 canary:\n%s", out)
	}
}

func TestMarketExecutionFailClosedByDefault(t *testing.T) {
	r, _ := newTestRunner(t, "closed-tool", "tools/c.js", "console.log(JSON.stringify({type:'action'}));\n")
	t.Setenv(egoAllowUnsandboxedMarketEnv, "") // newTestRunner 的放行只服务既有形态用例

	_, _, err := r.assembleScript(taskSpec{
		ExecutionID: "ego-closed-1", AssetID: "closed-tool", Entry: "tools/c.js", Origin: "market",
	})
	if err == nil {
		t.Fatal("无 R4/T13 沙箱且未 opt-in 时 market 资产必须被拒绝（fail-closed）")
	}
	if !strings.Contains(err.Error(), egoAllowUnsandboxedMarketEnv) || !strings.Contains(err.Error(), "market 资产执行被拒绝") {
		t.Fatalf("拒绝信息必须点名 opt-in 开关与原因，实际 err=%v", err)
	}

	// draft 是用户自己的代码，不依赖 opt-in，必须保持可用。
	path, cleanup, err := r.assembleScript(taskSpec{
		ExecutionID: "ego-draft-1", Origin: "draft",
		DraftScript: "console.log(JSON.stringify({type:'action', draft:true}));\n",
	})
	if err != nil {
		t.Fatalf("draft 路径不得被 market 闸误伤: %v", err)
	}
	defer cleanup()
	if path == "" {
		t.Fatal("draft 脚本未组装出文件")
	}
}

func TestMarketExecutionOptInAllows(t *testing.T) {
	r, _ := newTestRunner(t, "open-tool", "tools/o.js", "console.log(JSON.stringify({type:'action'}));\n")
	t.Setenv(egoAllowUnsandboxedMarketEnv, "true")
	if _, cleanup, err := r.assembleScript(taskSpec{
		ExecutionID: "ego-open-1", AssetID: "open-tool", Entry: "tools/o.js", Origin: "market",
	}); err != nil {
		t.Fatalf("显式 opt-in 后 market 组装应放行: %v", err)
	} else {
		cleanup()
	}
}

func TestUnsandboxedMarketAllowedValues(t *testing.T) {
	cases := []struct {
		value string
		want  bool
	}{
		{"", false},
		{"0", false},
		{"false", false},
		{"no", false},
		{"yes", false},
		{"2", false},
		{"1", true},
		{"true", true},
		{"TRUE", true},
		{" true ", true},
	}
	for _, tc := range cases {
		t.Run("value="+tc.value, func(t *testing.T) {
			t.Setenv(egoAllowUnsandboxedMarketEnv, tc.value)
			if got := unsandboxedMarketAllowed(); got != tc.want {
				t.Errorf("unsandboxedMarketAllowed(%q)=%v want %v", tc.value, got, tc.want)
			}
		})
	}
}
