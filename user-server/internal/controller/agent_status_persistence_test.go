package controller_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"

	"hivemtk-user/internal/controller"
	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/testutil"
	"hivemtk-user/internal/repository"
	"hivemtk-user/internal/service"
)

func TestAgentStatusPersistence_CreateAndEdit(t *testing.T) {
	previousMode := tenant.CurrentMode()
	tenant.SetMode(tenant.ModeOn)
	t.Cleanup(func() { tenant.SetMode(previousMode) })
	database := testutil.NewTestDB(t, &model.AIAgent{}, &model.LeadMiningRule{}, &model.CustomerProfileRule{})
	agents := repository.NewAIAgentRepositoryWithDB(database)
	leadRules := repository.NewLeadMiningRuleRepositoryWithDB(database)
	profileRules := repository.NewCustomerProfileRuleRepositoryWithDB(database)
	leads := controller.NewLeadMiningAgentController(service.NewLeadMiningAgentServiceWithRepos(agents, leadRules))
	profiles := controller.NewCustomerProfileAgentController(service.NewCustomerProfileAgentServiceWithRepos(agents, profileRules))
	router := gin.New()
	for _, endpoint := range []struct {
		name      string
		agentType model.AgentType
		create    gin.HandlerFunc
		update    gin.HandlerFunc
		get       gin.HandlerFunc
		list      gin.HandlerFunc
	}{
		{"lead-mining-agents", model.AgentTypeLeadMining, leads.Create, leads.Update, leads.Get, leads.List},
		{"customer-profile-agents", model.AgentTypeCustomerProfile, profiles.Create, profiles.Update, profiles.Get, profiles.List},
	} {
		t.Run(endpoint.name, func(t *testing.T) {
			path := "/api/manage/" + endpoint.name
			router.POST(path, endpoint.create)
			router.PUT(path+"/:id", endpoint.update)
			router.GET(path+"/:id", endpoint.get)
			router.GET(path, endpoint.list)
			writeAndRead := func(t *testing.T, id uint, body string, wantStatus int, wantEnabled bool) uint {
				t.Helper()
				ctx := tenant.OnlyTenant(t.Context(), 73)
				method, url := http.MethodPost, path
				if id != 0 {
					method, url = http.MethodPut, path+"/"+strconv.FormatUint(uint64(id), 10)
				}
				request := httptest.NewRequestWithContext(ctx, method, url, strings.NewReader(body))
				request.Header.Set("Content-Type", "application/json")
				recorder := httptest.NewRecorder()
				router.ServeHTTP(recorder, request)
				var response struct {
					Code  int `json:"code"`
					Agent struct {
						ID          uint  `json:"id"`
						Status      *int  `json:"status"`
						RuleID      int64 `json:"rule_id"`
						RuleEnabled *bool `json:"rule_enabled"`
					} `json:"data"`
				}
				if err := json.Unmarshal(recorder.Body.Bytes(), &response); err != nil || recorder.Code != http.StatusOK || response.Code != 0 {
					t.Fatalf("%s 应成功保存，实际 HTTP %d，业务码 %d，解析错误 %v", method, recorder.Code, response.Code, err)
				}
				view := response.Agent
				if view.ID == 0 || (id != 0 && id != view.ID) || view.RuleID == 0 || view.Status == nil || view.RuleEnabled == nil {
					t.Fatalf("应返回对应智能体、规则及两项开关，实际 %+v", view)
				}
				agent, err := agents.GetByID(ctx, view.ID)
				if err != nil || agent == nil || agent.AgentType != string(endpoint.agentType) || agent.TenantID != 73 {
					t.Fatalf("无法回读当前租户的 %s 智能体 %d，错误 %v", endpoint.agentType, view.ID, err)
				}
				var storedEnabled bool
				if endpoint.agentType == model.AgentTypeLeadMining {
					rule, err := leadRules.GetByScope(ctx, "agent", view.ID)
					if err != nil || rule == nil || rule.ID != view.RuleID {
						t.Fatalf("应回读线索规则 %d，实际 %v，错误 %v", view.RuleID, rule, err)
					}
					storedEnabled = rule.Enabled
				} else {
					rule, err := profileRules.GetByScope(ctx, "agent", view.ID)
					if err != nil || rule == nil || rule.ID != view.RuleID {
						t.Fatalf("应回读画像规则 %d，实际 %v，错误 %v", view.RuleID, rule, err)
					}
					storedEnabled = rule.Enabled
				}
				if agent.Status != wantStatus || storedEnabled != wantEnabled || *view.Status != wantStatus || *view.RuleEnabled != wantEnabled {
					t.Fatalf("%s %s 期望状态和规则为 %d/%t，实际响应 %d/%t，库中 %d/%t", method, body, wantStatus, wantEnabled, *view.Status, *view.RuleEnabled, agent.Status, storedEnabled)
				}
				return view.ID
			}
			t.Run("disabled_agent", func(t *testing.T) {
				writeAndRead(t, 0, `{"name":"停用智能体","status":0}`, 0, true)
			})
			t.Run("disabled_rule", func(t *testing.T) {
				writeAndRead(t, 0, `{"name":"关闭规则","rule_enabled":false}`, 1, false)
			})
			t.Run("both_disabled", func(t *testing.T) {
				id := writeAndRead(t, 0, `{"name":"全部关闭","status":0,"rule_enabled":false}`, 0, false)
				type agentSwitches struct {
					ID          uint  `json:"id"`
					Status      *int  `json:"status"`
					RuleEnabled *bool `json:"rule_enabled"`
				}
				read := func(url string, target any) {
					t.Helper()
					ctx := tenant.OnlyTenant(t.Context(), 73)
					recorder := httptest.NewRecorder()
					router.ServeHTTP(recorder, httptest.NewRequestWithContext(ctx, http.MethodGet, url, nil))
					if err := json.Unmarshal(recorder.Body.Bytes(), target); err != nil || recorder.Code != http.StatusOK {
						t.Fatalf("回读 %s 返回 %d，解析错误 %v", url, recorder.Code, err)
					}
				}
				var detail struct {
					Agent agentSwitches `json:"data"`
				}
				var list struct {
					Agents []agentSwitches `json:"data"`
				}
				read(path+"/"+strconv.FormatUint(uint64(id), 10), &detail)
				read(path+"?keyword=全部关闭", &list)
				if len(list.Agents) != 1 {
					t.Fatalf("当前类型应只匹配一个已停用智能体，实际 %d", len(list.Agents))
				}
				for _, view := range []agentSwitches{detail.Agent, list.Agents[0]} {
					if view.ID != id || view.Status == nil || *view.Status != 0 || view.RuleEnabled == nil || *view.RuleEnabled {
						t.Fatalf("已停用的智能体或规则在重新加载后发生变化 %+v", view)
					}
				}
			})
			t.Run("defaults_and_independent_edits", func(t *testing.T) {
				id := writeAndRead(t, 0, `{"name":"默认启用"}`, 1, true)
				writeAndRead(t, id, `{"name":"全部停用","status":0,"rule_enabled":false}`, 0, false)
				writeAndRead(t, id, `{"name":"仅改名"}`, 0, false)
				writeAndRead(t, id, `{"name":"仅启用智能体","status":1}`, 1, false)
				writeAndRead(t, id, `{"name":"仅启用规则","rule_enabled":true}`, 1, true)
			})
		})
	}
}
