package controller

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strconv"
	"testing"
	"time"

	"github.com/gin-gonic/gin"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/testutil"
	"hivemtk-user/internal/repository"
	"hivemtk-user/internal/service"
)

func TestAgentQualityReviewControllerScopeIdempotencyAndEvidence(t *testing.T) {
	gin.SetMode(gin.TestMode)
	ctx := tenant.OnlyTenant(context.Background(), 7)
	db := testutil.NewTestDB(t, &model.AgentQualitySample{}, &model.AgentReviewVerdict{}).WithContext(ctx)
	now := time.Unix(1700605000, 0).UTC()
	createSample := func(accountID, sourceUserID uint) model.AgentQualitySample {
		sample := model.AgentQualitySample{
			TenantID: 7, WindowKey: "2026-W51", WindowStart: now.Add(-7 * 24 * time.Hour), WindowEnd: now,
			Module: model.AgentQualityModuleLead, Layer: "lead_hit", ObjectType: "judgement", ObjectID: "judgement-" + strconv.FormatUint(uint64(accountID), 10) + "-" + strconv.FormatUint(uint64(sourceUserID), 10),
			AccountID: accountID, GroupCode: "qq", Scene: "demand", PolicyVersion: 2,
			PopulationMode: model.AgentQualityPopulationImmutable, PopulationSize: 1, SampleSize: 1,
			InclusionProbability: 1, Seed: "seed", SampleKey: "key", Selected: true, Purpose: "weekly",
			AuditAt: now, SampledAt: now, Version: 1, SourceUserID: sourceUserID,
			EvidenceHubIDs: model.JSONInts{101}, EvidenceRefs: model.JSONStrings{"hub-101"},
		}
		if err := db.Create(&sample).Error; err != nil {
			t.Fatal(err)
		}
		return sample
	}
	allowed := createSample(42, 0)
	otherAccount := createSample(99, 0)
	selfSample := createSample(42, 4)
	resolver := func(_ context.Context, userID uint) (service.CustomerDataScope, error) {
		switch userID {
		case 1:
			return service.CustomerDataScope{UserID: 1, AllAccounts: true}, nil
		case 2, 4:
			return service.CustomerDataScope{UserID: userID, RestrictedAccounts: true, AccountIDs: []string{"42"}}, nil
		case 3:
			return service.CustomerDataScope{UserID: 3, RestrictedAccounts: true, AccountIDs: []string{"43"}}, nil
		default:
			return service.CustomerDataScope{UserID: userID, RestrictedAccounts: true}, nil
		}
	}
	reviewService := service.NewAgentQualityReviewService(repository.NewAgentQualitySampleRepository(db), resolver)
	reviewController := NewAgentQualityReviewController(reviewService)
	engine := gin.New()
	engine.Use(func(c *gin.Context) {
		userID, _ := strconv.ParseUint(c.GetHeader("X-Test-User"), 10, 64)
		c.Set("user_id", uint(userID))
		c.Request = c.Request.WithContext(tenant.OnlyTenant(c.Request.Context(), 7))
		c.Next()
	})
	engine.GET("/api/agent-quality/reviews", reviewController.List)
	engine.POST("/api/agent-quality/reviews/:id/verdicts", reviewController.CreateVerdict)
	do := func(method, target, user string, body any) (int, map[string]any) {
		var reader *bytes.Reader
		if body != nil {
			encoded, err := json.Marshal(body)
			if err != nil {
				t.Fatal(err)
			}
			reader = bytes.NewReader(encoded)
		} else {
			reader = bytes.NewReader(nil)
		}
		request := httptest.NewRequest(method, target, reader)
		request.Header.Set("Content-Type", "application/json")
		if user != "" {
			request.Header.Set("X-Test-User", user)
		}
		recorder := httptest.NewRecorder()
		engine.ServeHTTP(recorder, request)
		decoded := map[string]any{}
		_ = json.Unmarshal(recorder.Body.Bytes(), &decoded)
		return recorder.Code, decoded
	}
	validBody := map[string]any{
		"account_id": 42, "round": 1, "version": 1, "verdict": "pass", "reason_code": "accurate",
		"dimensions":    map[string]any{"relevance": map[string]any{"verdict": "pass"}},
		"evidence_refs": []string{"101", "hub-101"},
		"lead_items":    []map[string]any{{"demand_key": "d1", "valid": true, "recognized": true, "formal": true, "notified": false}},
		"request_id":    "req-1",
	}
	target := "/api/agent-quality/reviews/" + strconv.FormatUint(uint64(allowed.ID), 10) + "/verdicts"
	status, body := do(http.MethodPost, target, "2", validBody)
	if status != http.StatusOK {
		t.Fatalf("首次提交失败 status=%d body=%v", status, body)
	}
	data, _ := body["data"].(map[string]any)
	if data["idempotent"] != false {
		t.Fatalf("首次提交不应幂等标记: %v", data)
	}
	verdict, _ := data["verdict"].(map[string]any)
	review, _ := data["review"].(map[string]any)
	if verdict["revision"] != float64(1) || review["version"] != float64(2) || review["status"] != "resolved" {
		t.Fatalf("首次复核响应错误: verdict=%v review=%v", verdict, review)
	}
	status, body = do(http.MethodPost, target, "2", validBody)
	if status != http.StatusOK {
		t.Fatalf("幂等重放失败 status=%d body=%v", status, body)
	}
	data, _ = body["data"].(map[string]any)
	if data["idempotent"] != true {
		t.Fatalf("相同请求应幂等: %v", data)
	}
	verdict, _ = data["verdict"].(map[string]any)
	if verdict["revision"] != float64(1) {
		t.Fatalf("幂等重放不应新增修订: %v", verdict)
	}
	var verdictCount int64
	if err := db.Model(&model.AgentReviewVerdict{}).Where("review_id = ?", allowed.ID).Count(&verdictCount).Error; err != nil || verdictCount != 1 {
		t.Fatalf("幂等重放后修订数=%d err=%v", verdictCount, err)
	}
	conflictBody := copyMap(validBody)
	conflictBody["verdict"] = "fail"
	conflictBody["reason_code"] = "wrong"
	if status, body = do(http.MethodPost, target, "2", conflictBody); status != http.StatusConflict {
		t.Fatalf("同请求 ID 变更结论应 409: status=%d body=%v", status, body)
	}
	evidenceBody := copyMap(validBody)
	evidenceBody["request_id"] = "req-evidence"
	evidenceBody["evidence_refs"] = []string{"999"}
	if status, body = do(http.MethodPost, target, "2", evidenceBody); status != http.StatusForbidden {
		t.Fatalf("越权证据应 403: status=%d body=%v", status, body)
	}
	versionBody := copyMap(validBody)
	versionBody["request_id"] = "req-2"
	if status, body = do(http.MethodPost, target, "2", versionBody); status != http.StatusConflict {
		t.Fatalf("旧版本应 409: status=%d body=%v", status, body)
	}
	versionBody["version"] = 2
	if status, body = do(http.MethodPost, target, "2", versionBody); status != http.StatusOK {
		t.Fatalf("新版本提交失败: status=%d body=%v", status, body)
	}
	data, _ = body["data"].(map[string]any)
	verdict, _ = data["verdict"].(map[string]any)
	if verdict["revision"] != float64(2) {
		t.Fatalf("修订号应递增: %v", verdict)
	}
	if status, body = do(http.MethodPost, target, "3", versionBody); status != http.StatusForbidden {
		t.Fatalf("跨账号提交应 403: status=%d body=%v", status, body)
	}
	selfTarget := "/api/agent-quality/reviews/" + strconv.FormatUint(uint64(selfSample.ID), 10) + "/verdicts"
	selfBody := copyMap(validBody)
	selfBody["request_id"] = "req-self"
	if status, body = do(http.MethodPost, selfTarget, "4", selfBody); status != http.StatusForbidden {
		t.Fatalf("本人复判自己的样本应 403: status=%d body=%v", status, body)
	}
	otherTarget := "/api/agent-quality/reviews/" + strconv.FormatUint(uint64(otherAccount.ID), 10) + "/verdicts"
	otherBody := copyMap(validBody)
	otherBody["request_id"] = "req-other"
	if status, body = do(http.MethodPost, otherTarget, "2", otherBody); status != http.StatusForbidden {
		t.Fatalf("越权账号样本应 403: status=%d body=%v", status, body)
	}
	invalidBody := copyMap(validBody)
	invalidBody["request_id"] = "req-invalid"
	invalidBody["verdict"] = "unknown"
	if status, body = do(http.MethodPost, target, "2", invalidBody); status != http.StatusBadRequest {
		t.Fatalf("非法结论应 400: status=%d body=%v", status, body)
	}
	if status, body = do(http.MethodPost, target, "", validBody); status != http.StatusForbidden {
		t.Fatalf("无登录身份应 403: status=%d body=%v", status, body)
	}
	status, body = do(http.MethodGet, "/api/agent-quality/reviews?account_id=99", "2", nil)
	if status != http.StatusForbidden {
		t.Fatalf("越权账号列表应 403: status=%d body=%v", status, body)
	}
	status, body = do(http.MethodGet, "/api/agent-quality/reviews?module=lead&status=resolved", "2", nil)
	if status != http.StatusOK {
		t.Fatalf("列表读取失败: status=%d body=%v", status, body)
	}
	data, _ = body["data"].(map[string]any)
	list, _ := data["list"].([]any)
	if len(list) != 1 {
		t.Fatalf("受限账号应只看到账号 42 的样本: %v", data)
	}
	item, _ := list[0].(map[string]any)
	if item["account_id"] != float64(42) || item["id"] != float64(allowed.ID) || item["kind"] != "sample" || item["status"] != "resolved" || item["version"] != float64(3) {
		t.Fatalf("列表项错误: %v", item)
	}
	verdicts, _ := item["verdicts"].([]any)
	if len(verdicts) != 2 {
		t.Fatalf("列表应保留修订历史: %v", item)
	}
	status, body = do(http.MethodGet, "/api/agent-quality/reviews?kind=failure", "1", nil)
	if status != http.StatusOK {
		t.Fatalf("故障复核视图读取失败: status=%d body=%v", status, body)
	}
	data, _ = body["data"].(map[string]any)
	if items, _ := data["list"].([]any); len(items) != 0 {
		t.Fatalf("故障复核与随机样本应隔离: %v", data)
	}
	status, body = do(http.MethodGet, "/api/agent-quality/reviews", "1", nil)
	if status != http.StatusOK {
		t.Fatalf("全量列表失败: status=%d body=%v", status, body)
	}
	data, _ = body["data"].(map[string]any)
	if items, _ := data["list"].([]any); len(items) != 3 {
		t.Fatalf("管理员应看到三个样本: %v", data)
	}
}

func TestAgentQualityReviewBlindSecondAndConflictArbitration(t *testing.T) {
	gin.SetMode(gin.TestMode)
	ctx := tenant.OnlyTenant(context.Background(), 7)
	db := testutil.NewTestDB(t, &model.AgentQualitySample{}, &model.AgentReviewVerdict{}).WithContext(ctx)
	now := time.Unix(1700605000, 0).UTC()
	sample := model.AgentQualitySample{
		TenantID: 7, WindowKey: "2026-W51", WindowStart: now.Add(-7 * 24 * time.Hour), WindowEnd: now,
		Module: model.AgentQualityModuleReply, Layer: "reply_answered", ObjectType: "decision", ObjectID: "blind-decision",
		AccountID: 42, GroupCode: "qq", Scene: "answer", PolicyVersion: 2,
		PopulationMode: model.AgentQualityPopulationImmutable, PopulationSize: 10, SampleSize: 10,
		InclusionProbability: 1, Seed: "seed", SampleKey: "key", Selected: true, Blind: true,
		BlindSeed: "seed:blind", BlindProbability: 0.1, AuditAt: now, SampledAt: now, Version: 1,
		EvidenceHubIDs: model.JSONInts{101}, EvidenceRefs: model.JSONStrings{"hub-101"},
	}
	if err := db.Create(&sample).Error; err != nil {
		t.Fatal(err)
	}
	resolver := func(_ context.Context, userID uint) (service.CustomerDataScope, error) {
		if userID == 1 {
			return service.CustomerDataScope{UserID: 1, AllAccounts: true}, nil
		}
		return service.CustomerDataScope{UserID: userID, RestrictedAccounts: true, AccountIDs: []string{"42"}}, nil
	}
	reviewService := service.NewAgentQualityReviewService(repository.NewAgentQualitySampleRepository(db), resolver)
	reviewController := NewAgentQualityReviewController(reviewService)
	engine := gin.New()
	engine.Use(func(c *gin.Context) {
		userID, _ := strconv.ParseUint(c.GetHeader("X-Test-User"), 10, 64)
		c.Set("user_id", uint(userID))
		c.Request = c.Request.WithContext(tenant.OnlyTenant(c.Request.Context(), 7))
		c.Next()
	})
	engine.GET("/api/agent-quality/reviews", reviewController.List)
	engine.POST("/api/agent-quality/reviews/:id/verdicts", reviewController.CreateVerdict)
	do := func(method, target, user string, body any) (int, map[string]any) {
		var reader *bytes.Reader
		if body != nil {
			encoded, _ := json.Marshal(body)
			reader = bytes.NewReader(encoded)
		} else {
			reader = bytes.NewReader(nil)
		}
		request := httptest.NewRequest(method, target, reader)
		request.Header.Set("Content-Type", "application/json")
		if user != "" {
			request.Header.Set("X-Test-User", user)
		}
		recorder := httptest.NewRecorder()
		engine.ServeHTTP(recorder, request)
		decoded := map[string]any{}
		_ = json.Unmarshal(recorder.Body.Bytes(), &decoded)
		return recorder.Code, decoded
	}
	target := "/api/agent-quality/reviews/" + strconv.FormatUint(uint64(sample.ID), 10) + "/verdicts"
	body := func(round int, version uint, verdict, requestID string) map[string]any {
		return map[string]any{
			"account_id": 42, "round": round, "version": version, "verdict": verdict,
			"reason_code": "checked", "request_id": requestID,
			"evidence_refs": []string{"101"},
		}
	}
	status, response := do(http.MethodPost, target, "2", body(1, 1, "pass", "round-1"))
	if status != http.StatusOK {
		t.Fatalf("首轮复核失败: %d %v", status, response)
	}
	data, _ := response["data"].(map[string]any)
	review, _ := data["review"].(map[string]any)
	if review["status"] != "awaiting_second" {
		t.Fatalf("盲评样本首轮后应等待第二人: %v", review)
	}
	if status, response = do(http.MethodPost, target, "2", body(2, 2, "fail", "round-2-same")); status != http.StatusForbidden {
		t.Fatalf("首轮复核者不得独立复判第二轮: %d %v", status, response)
	}
	status, response = do(http.MethodPost, target, "3", body(2, 2, "fail", "round-2"))
	if status != http.StatusOK {
		t.Fatalf("第二位复核者独立复判失败: %d %v", status, response)
	}
	data, _ = response["data"].(map[string]any)
	review, _ = data["review"].(map[string]any)
	if review["status"] != "conflict" {
		t.Fatalf("两位复核者分歧应单列冲突: %v", review)
	}
	status, response = do(http.MethodGet, "/api/agent-quality/reviews?status=conflict", "2", nil)
	if status != http.StatusOK {
		t.Fatalf("冲突列表读取失败: %d %v", status, response)
	}
	data, _ = response["data"].(map[string]any)
	if items, _ := data["list"].([]any); len(items) != 1 {
		t.Fatalf("冲突列表项数错误: %v", data)
	}
	status, response = do(http.MethodPost, target, "1", body(3, 3, "pass", "round-3"))
	if status != http.StatusOK {
		t.Fatalf("业务负责人裁决失败: %d %v", status, response)
	}
	data, _ = response["data"].(map[string]any)
	review, _ = data["review"].(map[string]any)
	if review["status"] != "resolved" || review["version"] != float64(4) {
		t.Fatalf("裁决后应已解决: %v", review)
	}
	verdicts, _ := review["verdicts"].([]any)
	if len(verdicts) != 3 {
		t.Fatalf("独立复核与裁决记录应全部保留: %v", review)
	}
}

func copyMap(source map[string]any) map[string]any {
	copied := make(map[string]any, len(source))
	for key, value := range source {
		copied[key] = value
	}
	return copied
}

func TestAgentQualityReviewControllerListsFailureRecords(t *testing.T) {
	gin.SetMode(gin.TestMode)
	ctx := tenant.OnlyTenant(context.Background(), 7)
	db := testutil.NewTestDB(t, &model.AgentQualityReview{}, &model.LeadAnalysisCycle{}, &model.LeadAnalysisScope{}).WithContext(ctx)
	now := time.Unix(1700605000, 0).UTC()
	scope := model.LeadAnalysisScope{ScopeID: "scope-42", TenantID: 7, CanonicalAccountID: 42, GroupCode: "qq", Module: "lead", ConversationID: "g-42"}
	if err := db.Create(&scope).Error; err != nil {
		t.Fatal(err)
	}
	cycle := model.LeadAnalysisCycle{CycleID: "cycle-42", TenantID: 7, ScopeID: "scope-42", DeadlineAt: now, LeaseUntil: now, DueAt: now}
	if err := db.Create(&cycle).Error; err != nil {
		t.Fatal(err)
	}
	review := model.AgentQualityReview{TenantID: 7, WorkType: model.AgentWorkTypeLeadAnalysisCycle, WorkID: "cycle-42",
		Stage: model.AgentWorkStageAnalyse, ReasonCode: "parse_failures_exhausted",
		Source: model.AgentQualityReviewSourceFailureIsolation, Status: model.AgentQualityReviewStatusPending,
		Reason: "结构连续失败", CheckpointJSON: "{}"}
	if err := db.Create(&review).Error; err != nil {
		t.Fatal(err)
	}
	resolver := func(_ context.Context, userID uint) (service.CustomerDataScope, error) {
		if userID == 1 {
			return service.CustomerDataScope{UserID: 1, AllAccounts: true}, nil
		}
		return service.CustomerDataScope{UserID: userID, RestrictedAccounts: true, AccountIDs: []string{"42"}}, nil
	}
	reviewService := service.NewAgentQualityReviewService(repository.NewAgentQualitySampleRepository(db), resolver)
	reviewController := NewAgentQualityReviewController(reviewService)
	engine := gin.New()
	engine.Use(func(c *gin.Context) {
		userID, _ := strconv.ParseUint(c.GetHeader("X-Test-User"), 10, 64)
		c.Set("user_id", uint(userID))
		c.Request = c.Request.WithContext(tenant.OnlyTenant(c.Request.Context(), 7))
		c.Next()
	})
	engine.GET("/api/agent-quality/reviews", reviewController.List)
	request := httptest.NewRequest(http.MethodGet, "/api/agent-quality/reviews?kind=failure&module=lead&account_id=42&status=pending&reason=parse_failures_exhausted&limit=10", nil)
	request.Header.Set("X-Test-User", "2")
	recorder := httptest.NewRecorder()
	engine.ServeHTTP(recorder, request)
	if recorder.Code != http.StatusOK {
		t.Fatalf("失败复核列表读取失败: status=%d body=%s", recorder.Code, recorder.Body.String())
	}
	decoded := map[string]any{}
	if err := json.Unmarshal(recorder.Body.Bytes(), &decoded); err != nil {
		t.Fatal(err)
	}
	data, _ := decoded["data"].(map[string]any)
	list, _ := data["list"].([]any)
	if len(list) != 1 {
		t.Fatalf("失败复核列表数量错误: %v", decoded)
	}
	item, _ := list[0].(map[string]any)
	if item["kind"] != "failure" || item["id"] != float64(review.ID) || item["account_id"] != float64(42) || item["module"] != "lead" ||
		item["status"] != "pending" || item["work_type"] != model.AgentWorkTypeLeadAnalysisCycle || item["work_id"] != "cycle-42" ||
		item["reason_code"] != "parse_failures_exhausted" {
		t.Fatalf("失败复核条目错误: %v", item)
	}
	otherRequest := httptest.NewRequest(http.MethodGet, "/api/agent-quality/reviews?kind=failure&account_id=43", nil)
	otherRequest.Header.Set("X-Test-User", "2")
	otherRecorder := httptest.NewRecorder()
	engine.ServeHTTP(otherRecorder, otherRequest)
	if otherRecorder.Code != http.StatusForbidden {
		t.Fatalf("越权账号失败复核应 403: status=%d body=%s", otherRecorder.Code, otherRecorder.Body.String())
	}
}
