package controller

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/testutil"
	"hivemtk-user/internal/service"
)

func TestCustomerImportJob_ExecuteConfirmation(t *testing.T) {
	previousMode := tenant.CurrentMode()
	tenant.SetMode(tenant.ModeOn)
	t.Cleanup(func() { tenant.SetMode(previousMode) })
	t.Setenv("IMPORT_JOB_DIR", t.TempDir())
	database := testutil.NewTestDB(t, &model.SystemUser{}, &model.Customer{}, &model.OperationLog{}, &model.CustomerImportJob{})
	ctx := tenant.WithTenantID(context.Background(), 6584)
	admin := &model.SystemUser{TenantID: 6584, Username: "import-test", Role: model.SystemUserRoleAdmin, DataScope: model.DataScopeAll}
	if err := database.WithContext(ctx).Create(admin).Error; err != nil {
		t.Fatal(err)
	}
	ctrl := NewCustomerImportJobController()
	router := gin.New()
	router.Use(func(c *gin.Context) {
		c.Request = c.Request.WithContext(ctx)
		c.Set("user_id", admin.ID)
	})
	ctrl.RegisterRoutes(router.Group("/api"))
	checked, err := ctrl.svc.PrecheckScoped(ctx, admin.ID, "sample.csv", strings.NewReader("phone\n123\n"), "customer", "error", "{}")
	if err != nil || checked.ValidRows != 1 {
		t.Fatalf("预检失败: %+v %v", checked, err)
	}
	if err := database.WithContext(ctx).Create(&model.Customer{TenantID: 6584, Phone: "123", UnifiedID: "import-sample"}).Error; err != nil {
		t.Fatal(err)
	}
	loadJob := func() *model.CustomerImportJob {
		t.Helper()
		job, err := ctrl.svc.Get(ctx, checked.JobID)
		if err != nil {
			t.Fatal(err)
		}
		return job
	}
	confirmation := func(action string, stamp time.Time) string {
		return fmt.Sprintf(`{"action":%q,"expected_updated_at":%q}`, action, stamp.Format(time.RFC3339Nano))
	}
	post := func(body string, want int) {
		t.Helper()
		request := httptest.NewRequest(http.MethodPost, "/api/customer-import-jobs/"+checked.JobID+"/execute", strings.NewReader(body))
		request.Header.Set("Content-Type", "application/json")
		response := httptest.NewRecorder()
		router.ServeHTTP(response, request)
		if response.Code != want {
			t.Errorf("body=%s want=%d got=%d %s", body, want, response.Code, response.Body.String())
		}
		if want == http.StatusOK {
			var result struct {
				Report service.ImportExecuteReport `json:"data"`
			}
			if err := json.Unmarshal(response.Body.Bytes(), &result); err != nil || result.Report.JobID != checked.JobID || result.Report.Status != "failed" || result.Report.FailedRows != 1 {
				t.Fatalf("错误的执行回执: %s", response.Body.String())
			}
		}
	}
	initial := loadJob()
	encoded, err := json.Marshal(checked)
	if err != nil {
		t.Fatal(err)
	}
	var receipt struct {
		UpdatedAt time.Time `json:"updated_at"`
	}
	if err := json.Unmarshal(encoded, &receipt); err != nil || receipt.UpdatedAt.IsZero() || !receipt.UpdatedAt.Equal(initial.UpdatedAt) {
		t.Fatalf("预检版本与数据库不符: receipt=%v stored=%v err=%v", receipt.UpdatedAt, initial.UpdatedAt, err)
	}
	execute := confirmation("execute", receipt.UpdatedAt)
	for _, body := range []string{"", "{}", `{"action":"execute"}`, confirmation("", initial.UpdatedAt), confirmation("rerun", initial.UpdatedAt), confirmation("retry", initial.UpdatedAt), confirmation("execute", initial.UpdatedAt.Add(-time.Microsecond)), confirmation("execute", time.Time{})} {
		post(body, http.StatusBadRequest)
	}
	if job := loadJob(); job.Status != initial.Status || !job.UpdatedAt.Equal(initial.UpdatedAt) {
		t.Fatalf("无效确认改变了预检任务: %+v", job)
	}
	post(execute, http.StatusOK)
	failed := loadJob()
	post(execute, http.StatusBadRequest)
	post(confirmation("execute", failed.UpdatedAt), http.StatusBadRequest)
	post(confirmation("retry", initial.UpdatedAt), http.StatusBadRequest)
	if job := loadJob(); job.Status != "failed" || !job.UpdatedAt.Equal(failed.UpdatedAt) || job.ErrorReport != failed.ErrorReport {
		t.Fatalf("迟到请求覆盖了首次失败: %+v", job)
	}
	retry := confirmation("retry", failed.UpdatedAt)
	post(retry, http.StatusOK)
	retried := loadJob()
	post(retry, http.StatusBadRequest)
	if job := loadJob(); !retried.UpdatedAt.After(failed.UpdatedAt) || !job.UpdatedAt.Equal(retried.UpdatedAt) || job.FailedRows != 1 || job.ErrorReport != retried.ErrorReport {
		t.Fatalf("重复重试覆盖了最新结果: %+v", job)
	}
	var logs []model.OperationLog
	if err := database.WithContext(ctx).Where("resource_id = ?", checked.JobID).Order("id").Find(&logs).Error; err != nil {
		t.Fatal(err)
	}
	var actions, batches []string
	for _, entry := range logs {
		if entry.UserID != admin.ID || entry.TenantID != admin.TenantID || entry.Resource != "customer_import_job" {
			t.Fatalf("审计主体或批次错误: %+v", entry)
		}
		switch entry.Module {
		case "customer_import":
			actions = append(actions, entry.Action)
		case "crm":
			batches = append(batches, entry.Action)
		default:
			t.Fatalf("非预期审计记录: %+v", entry)
		}
	}
	if strings.Join(actions, ",") != "execute,retry" || strings.Join(batches, ",") != "customer_import_precheck,customer_import,customer_import" {
		t.Fatalf("确认动作=%v 批次审计=%v", actions, batches)
	}
}
