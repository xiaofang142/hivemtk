package service

import (
	"context"
	"strconv"
	"strings"
	"testing"

	"hivemtk-user/internal/pkg/featureflag"
	"hivemtk-user/internal/pkg/tenant"
)

const (
	scriptPolicyTemplateID = "script-price-031"
	scriptPolicyContent    = "年度方案专属话术标记031"
)

type scriptPolicyLookup struct {
	calls int
}

func (lookup *scriptPolicyLookup) MatchScript(context.Context, string, string) (*ScriptTemplate, error) {
	lookup.calls++
	return &ScriptTemplate{ID: scriptPolicyTemplateID, Content: scriptPolicyContent}, nil
}

func TestSalesEngine_ScriptMatchPolicy(t *testing.T) {
	for _, scenario := range []struct {
		name              string
		parallel          bool
		enabled           bool
		generationFails   bool
		useFallbackScript bool
	}{
		{name: "串行/关闭话术正常生成"},
		{name: "串行/开启话术正常生成", enabled: true},
		{name: "串行/关闭话术生成失败", generationFails: true},
		{name: "串行/开启话术生成失败", enabled: true, generationFails: true, useFallbackScript: true},
		{name: "并行/关闭话术正常生成", parallel: true},
		{name: "并行/开启话术正常生成", parallel: true, enabled: true},
		{name: "并行/关闭话术生成失败", parallel: true, generationFails: true},
		{name: "并行/开启话术生成失败", parallel: true, enabled: true, generationFails: true},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			t.Cleanup(featureflag.DefaultManager().ReloadAll)
			t.Setenv("FF_PARALLEL", strconv.FormatBool(scenario.parallel))
			featureflag.DefaultManager().ReloadAll()

			lookup := &scriptPolicyLookup{}
			engine := &SalesEngine{scriptLookup: lookup}
			captured := make(chan casualPolicyLLMRequest, 2)
			if !scenario.generationFails {
				engine.dispatcher = casualPolicyDispatcher(t, captured)
			}
			request := &SalesRequest{UserMessage: "请问年度方案怎么收费？", BusLLMSessionID: "llmsess_script_policy"}
			agent := &AgentContext{AgentID: 31, EnableScriptMatch: scenario.enabled, MaxTokens: 128}
			response, err := engine.HandleWithAgent(tenant.WithTenantID(context.Background(), 7), request, agent)
			if err != nil || response == nil || response.Reply == "" {
				t.Fatalf("应取得有效回复，实际响应=%+v，错误=%v", response, err)
			}
			assertScriptPolicyMatch(t, response, lookup.calls, scenario.enabled)

			var ranParallel bool
			var generationStatus string
			for _, step := range response.Steps {
				switch step.Step {
				case PhaseParallel:
					ranParallel = true
				case "6_generate_candidate":
					generationStatus = step.Status
				}
			}
			if ranParallel != scenario.parallel {
				t.Fatalf("期望并行=%t，实际步骤=%+v", scenario.parallel, response.Steps)
			}
			if strings.Contains(response.Reply, scriptPolicyContent) != scenario.useFallbackScript {
				t.Errorf("期望使用话术回退=%t，实际回复=%q", scenario.useFallbackScript, response.Reply)
			}
			if scenario.generationFails {
				if generationStatus != "fail" {
					t.Fatalf("期望生成失败后降级，实际生成状态=%q", generationStatus)
				}
				return
			}
			if generationStatus != "ok" || len(captured) != 1 {
				t.Fatalf("期望本地模型成功生成一次，实际状态=%q，调用次数=%d", generationStatus, len(captured))
			}
			var prompt strings.Builder
			for _, message := range (<-captured).Messages {
				prompt.WriteString(message.Content)
			}
			if !strings.Contains(prompt.String(), request.UserMessage) || strings.Contains(prompt.String(), scriptPolicyContent) != scenario.enabled {
				t.Errorf("模型应收到客户问题，期望注入话术=%t，实际提示=%q", scenario.enabled, prompt.String())
			}
		})
	}
}

func assertScriptPolicyMatch(t *testing.T, response *SalesResponse, calls int, enabled bool) {
	t.Helper()
	if enabled {
		if calls != 1 || response.ScriptTemplate == nil || response.ScriptTemplate.ID != scriptPolicyTemplateID {
			t.Errorf("开启时应匹配一次并返回模板%s，实际次数=%d，模板=%+v", scriptPolicyTemplateID, calls, response.ScriptTemplate)
		}
	} else if calls != 0 || response.ScriptTemplate != nil {
		t.Errorf("关闭时应跳过匹配且无模板，实际次数=%d，模板=%+v", calls, response.ScriptTemplate)
	}
	for _, step := range response.Steps {
		if step.Step != "5.5_match_script" {
			continue
		}
		extra, _ := step.Extra.(map[string]any)
		if enabled {
			if step.Status != "ok" || extra["script_id"] != scriptPolicyTemplateID {
				t.Errorf("开启时应记录命中模板%s，实际步骤=%+v", scriptPolicyTemplateID, step)
			}
		} else if step.Status != "skip" || extra["script_id"] != nil || strings.Contains(step.Detail, scriptPolicyTemplateID) {
			t.Errorf("关闭时应记录跳过且不携带模板ID，实际步骤=%+v", step)
		}
		return
	}
	t.Fatal("缺少话术匹配步骤")
}
