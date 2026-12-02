package controller

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/testutil"
	"hivemtk-user/internal/service"
)

func newConfigParamWriteFixture(t *testing.T) (*gin.Engine, *gorm.DB, *service.ConfigParamService) {
	t.Helper()
	database := testutil.NewTestDBOrSkip(t,
		&model.ConfigParam{}, &model.ConfigParamGroup{}, &model.ConfigParamAuditLog{})

	defs := service.DefaultParamDefs()
	rows := make([]model.ConfigParam, 0, len(defs))
	for _, def := range defs {
		rows = append(rows, model.ConfigParam{
			Group:            def.Group,
			Key:              def.Key,
			Name:             def.Name,
			Description:      def.Description,
			ValueType:        def.ValueType,
			Value:            def.DefaultValue,
			DefaultValue:     def.DefaultValue,
			Min:              def.Min,
			Max:              def.Max,
			Step:             def.Step,
			Unit:             def.Unit,
			Risk:             def.Risk,
			Deprecated:       def.Deprecated,
			DeprecatedReason: def.DeprecatedReason,
			ReadOnly:         def.ReadOnly,
			Restart:          def.Restart,
			Category:         def.Category,
		})
	}
	if err := database.CreateInBatches(rows, 100).Error; err != nil {
		t.Fatalf("灌参数行失败：%v", err)
	}

	svc := service.NewConfigParamService()
	ctrl := NewConfigParamController(svc)
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.GET("/api/manage/config-params", ctrl.List)
	r.GET("/api/manage/config-params/audit-logs", ctrl.AuditLogs)
	r.PUT("/api/manage/config-params/:group/:key", ctrl.Update)
	r.POST("/api/manage/config-params/:group/:key/reset", ctrl.ResetToDefault)
	r.POST("/api/manage/config-params/:group/reset", ctrl.BulkResetGroup)
	return r, database, svc
}

type envelope struct {
	Code    int             `json:"code"`
	Message string          `json:"message"`
	Data    json.RawMessage `json:"data"`
}

func doEnvelope(t *testing.T, r *gin.Engine, method, path, body string) envelope {
	t.Helper()
	req, err := http.NewRequest(method, path, bytes.NewBufferString(body))
	if err != nil {
		t.Fatalf("new request: %v", err)
	}
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("%s %s 状态码 = %d（管理端约定恒 200），体 = %s", method, path, w.Code, w.Body.String())
	}
	var e envelope
	if err := json.Unmarshal(w.Body.Bytes(), &e); err != nil {
		t.Fatalf("%s %s 响应不是 JSON：%v 体=%s", method, path, err, w.Body.String())
	}
	return e
}

func doJSON(t *testing.T, r *gin.Engine, method, path, body string) (int, string) {
	t.Helper()
	e := doEnvelope(t, r, method, path, body)
	return e.Code, e.Message
}

func storedValue(t *testing.T, db *gorm.DB, group, key string) string {
	t.Helper()
	var p model.ConfigParam
	if err := db.Where(&model.ConfigParam{Group: group, Key: key}).First(&p).Error; err != nil {
		t.Fatalf("读回 %s.%s 失败：%v", group, key, err)
	}
	return p.Value
}

func putValue(t *testing.T, r *gin.Engine, group, key, rawJSONValue string) (int, string) {
	t.Helper()
	return doJSON(t, r, http.MethodPut,
		fmt.Sprintf("/api/manage/config-params/%s/%s", group, key),
		`{"value":`+rawJSONValue+`}`)
}

func TestUpdateAcceptsEveryScalarJSONShape(t *testing.T) {
	r, db, svc := newConfigParamWriteFixture(t)
	_ = svc
	cases := []struct {
		name  string
		group string
		key   string
		raw   string
		want  string
	}{
		{"int 数字载荷（前端 el-input-number 的形状）", "knowledge", "max_upload_file_size", "8388608", "8388608"},
		{"int 字符串载荷", "bridge", "ingest_max_messages", `"500"`, "500"},
		{"float 数字载荷", "agent_llm", "temperature", "0.7", "0.7"},
		{"duration 数字载荷（裸数字按秒）", "bridge", "online_grace_window", "30", "30"},
		{"duration 带单位字符串载荷", "bridge", "online_grace_window", `"30s"`, "30s"},
		{"bool 布尔载荷（前端 el-switch 的形状）", "cache", "faq_answer_enabled", "false", "false"},
		{"bool 字符串载荷", "cache", "faq_answer_enabled", `"true"`, "true"},
		{"string 字符串载荷", "lead", "industry_profile", `"制造业咨询"`, "制造业咨询"},
		{"大整数不许变成指数记法", "knowledge", "max_upload_file_size", "67108864", "67108864"},
	}
	for _, tc := range cases {
		code, msg := putValue(t, r, tc.group, tc.key, tc.raw)
		if code != 0 {
			t.Errorf("%s：PUT %s.%s = %s 被拒（code=%d msg=%q）", tc.name, tc.group, tc.key, tc.raw, code, msg)
			continue
		}
		if got := storedValue(t, db, tc.group, tc.key); got != tc.want {
			t.Errorf("%s：库里 = %q，期望 %q", tc.name, got, tc.want)
		}
	}
}

func TestUpdateRejectsNonScalarAndUnparsablePayloads(t *testing.T) {
	r, db, _ := newConfigParamWriteFixture(t)
	const group, key = "knowledge", "max_upload_file_size"
	before := storedValue(t, db, group, key)

	cases := []struct {
		name string
		body string
	}{
		{"缺 value 字段", `{}`},
		{"value 为 null", `{"value":null}`},
		{"value 为对象", `{"value":{"a":1}}`},
		{"value 为数组", `{"value":[1,2]}`},
		{"value 为 int 参数写非数字", `{"value":"abc"}`},
		{"int 越下界", `{"value":1}`},
		{"int 越上界", `{"value":700000000}`},
		{"空 body", ``},
	}
	for _, tc := range cases {
		e := doEnvelope(t, r, http.MethodPut, "/api/manage/config-params/"+group+"/"+key, tc.body)
		if e.Code == 0 {
			t.Errorf("%s：本该拒掉，却回 code 0（体=%v）", tc.name, e)
		}
		if got := storedValue(t, db, group, key); got != before {
			t.Errorf("%s：被拒之后库里值却变了：%q → %q", tc.name, before, got)
		}
	}
}

func TestUpdateRejectsRetiredIngestBodyLimit(t *testing.T) {
	r, db, _ := newConfigParamWriteFixture(t)
	const group, key = "bridge", "ingest_max_body_bytes"
	before := storedValue(t, db, group, key)
	code, msg := putValue(t, r, group, key, "8388608")
	if code == 0 {
		t.Fatal("已下架的请求体上限仍可编辑")
	}
	if !strings.Contains(msg, "下架") {
		t.Errorf("拒绝理由应说明已下架，实际 %q", msg)
	}
	if got := storedValue(t, db, group, key); got != before {
		t.Errorf("被拒后历史值改变：%q → %q", before, got)
	}
	var n int64
	if err := db.Model(&model.ConfigParamAuditLog{}).
		Where("param_group = ? AND param_key = ?", group, key).Count(&n).Error; err != nil {
		t.Fatalf("查审计失败：%v", err)
	}
	if n != 0 {
		t.Errorf("被拒的下架参数产生了 %d 条写入审计", n)
	}
}

func TestUpdateRejectsBoolParamGarbage(t *testing.T) {
	r, db, _ := newConfigParamWriteFixture(t)
	const group, key = "cache", "faq_answer_enabled"
	if _, msg := putValue(t, r, group, key, `"banana"`); msg == "" {
		t.Fatal("bool 参数写入非布尔值却没报错")
	}
	if code, _ := putValue(t, r, group, key, `"banana"`); code == 0 {
		t.Errorf("bool 参数写入 \"banana\" 被收下，库里现值 %q", storedValue(t, db, group, key))
	}
	if code, msg := putValue(t, r, group, key, "true"); code != 0 {
		t.Fatalf("正控制失败：bool=true 应可写，实际 code=%d msg=%q", code, msg)
	}
	if got := storedValue(t, db, group, key); got != "true" {
		t.Errorf("正控制：库里 = %q，期望 true", got)
	}
}

func TestUpdateReadOnlyParamSaysReadOnly(t *testing.T) {
	r, _, _ := newConfigParamWriteFixture(t)
	code, msg := putValue(t, r, "knowledge", "embedding_dimension", "2048")
	if code == 0 {
		t.Fatal("只读参数被写成功了")
	}
	if !strings.Contains(msg, "只读") {
		t.Errorf("只读参数的拒绝理由应说明「只读」，实际 msg=%q", msg)
	}
	if strings.Contains(strings.ToLower(msg), "record not found") {
		t.Errorf("只读参数报成了 record not found（参数明明在列表里）：%q", msg)
	}
}

func TestUpdateResetsCacheAndReaderSeesNewValue(t *testing.T) {
	r, _, svc := newConfigParamWriteFixture(t)
	ctx := t.Context()
	const group, key = "bridge", "ingest_max_messages"
	if got := svc.GetInt(ctx, group, key, 1); got != 200 {
		t.Fatalf("前置：初值应为种子默认 200，实际 %d", got)
	}
	if code, msg := putValue(t, r, group, key, "500"); code != 0 {
		t.Fatalf("写入失败 code=%d msg=%q", code, msg)
	}
	if got := svc.GetInt(ctx, group, key, 1); got != 500 {
		t.Errorf("写入后同进程读侧 = %d，期望 500（缓存没随写入失效）", got)
	}
}

func TestResetWritesDefaultAndAudits(t *testing.T) {
	r, db, _ := newConfigParamWriteFixture(t)
	const group, key = "bridge", "ingest_max_messages"
	if code, msg := putValue(t, r, group, key, "500"); code != 0 {
		t.Fatalf("前置写入失败 code=%d msg=%q", code, msg)
	}
	code, msg := doJSON(t, r, http.MethodPost, "/api/manage/config-params/"+group+"/"+key+"/reset", "")
	if code != 0 {
		t.Fatalf("重置失败 code=%d msg=%q", code, msg)
	}
	if got := storedValue(t, db, group, key); got != "200" {
		t.Errorf("重置后库里 = %q，期望回到默认 200", got)
	}
	var n int64
	if err := db.Model(&model.ConfigParamAuditLog{}).
		Where("param_group = ? AND param_key = ? AND action = ?", group, key, "reset").
		Count(&n).Error; err != nil {
		t.Fatalf("查审计失败：%v", err)
	}
	if n != 1 {
		t.Errorf("reset 审计行数 = %d，期望 1", n)
	}
}

func TestResetRejectsReadOnly(t *testing.T) {
	r, db, _ := newConfigParamWriteFixture(t)
	const group, key = "knowledge", "embedding_dimension"
	code, msg := doJSON(t, r, http.MethodPost, "/api/manage/config-params/"+group+"/"+key+"/reset", "")
	if code == 0 {
		t.Errorf("只读参数被单条重置接受了（库里 = %q）", storedValue(t, db, group, key))
	}
	if !strings.Contains(msg, "只读") {
		t.Errorf("只读参数重置的拒绝理由应说明「只读」，实际 %q", msg)
	}
}

func TestBulkResetGroup(t *testing.T) {
	r, db, _ := newConfigParamWriteFixture(t)
	const group = "bridge"
	for key, v := range map[string]string{"ingest_max_messages": "10", "online_grace_window": "10"} {
		if code, msg := putValue(t, r, group, key, v); code != 0 {
			t.Fatalf("前置写入 %s=%s 失败 code=%d msg=%q", key, v, code, msg)
		}
		if got := storedValue(t, db, group, key); got != v {
			t.Fatalf("前置写入未落库 %s：%q", key, got)
		}
	}
	if code, _ := putValue(t, r, group, "ingest_max_messages", "1"); code == 0 {
		t.Error("越界值 1（min=10）写进了 ingest_max_messages，下面的重置判据失去意义")
	}
	code, msg := doJSON(t, r, http.MethodPost, "/api/manage/config-params/"+group+"/reset", "")
	if code != 0 {
		t.Fatalf("整组重置失败 code=%d msg=%q", code, msg)
	}
	for key, want := range map[string]string{"ingest_max_messages": "200", "online_grace_window": "30"} {
		if got := storedValue(t, db, group, key); got != want {
			t.Errorf("整组重置后 %s = %q，期望默认 %q", key, got, want)
		}
	}
	var n int64
	if err := db.Model(&model.ConfigParamAuditLog{}).
		Where("param_group = ? AND action = ?", group, "bulk_reset").Count(&n).Error; err != nil {
		t.Fatalf("查审计失败：%v", err)
	}
	if n != 2 {
		t.Errorf("bulk_reset 审计行数 = %d，期望 2（只给真正回到默认值的行留痕）", n)
	}
}

func TestAuditLogKeepsPlainValuesOnRead(t *testing.T) {
	r, _, _ := newConfigParamWriteFixture(t)
	const group, key = "bridge", "ingest_max_messages"
	if code, msg := putValue(t, r, group, key, "500"); code != 0 {
		t.Fatalf("写入失败 code=%d msg=%q", code, msg)
	}
	e := doEnvelope(t, r, http.MethodGet, "/api/manage/config-params/audit-logs?limit=10", "")
	if e.Code != 0 {
		t.Fatalf("AuditLogs code=%d msg=%q", e.Code, e.Message)
	}
	var logs []model.ConfigParamAuditLog
	if err := json.Unmarshal(e.Data, &logs); err != nil {
		t.Fatalf("审计列表解析失败：%v 体=%s", err, string(e.Data))
	}
	if len(logs) == 0 {
		t.Fatal("审计列表为空，写入没有留痕")
	}
	found := false
	for _, l := range logs {
		if l.ParamGroup != group || l.ParamKey != key {
			continue
		}
		found = true
		if l.OldValue != "200" || l.NewValue != "500" {
			t.Errorf("审计值 = %q → %q，期望 200 → 500（解密或落列有问题）", l.OldValue, l.NewValue)
		}
	}
	if !found {
		t.Errorf("审计列表里没有 %s.%s 这条（共 %d 行）", group, key, len(logs))
	}
}

func TestEveryWritableParamAcceptsItsOwnDefault(t *testing.T) {
	r, db, _ := newConfigParamWriteFixture(t)
	var tried, skipped int
	for _, def := range service.DefaultParamDefs() {
		if def.ReadOnly || def.Deprecated {
			skipped++
			continue
		}
		var raw string
		switch def.ValueType {
		case "int", "float", "duration":
			if _, err := strconv.ParseFloat(def.DefaultValue, 64); err == nil {
				raw = def.DefaultValue
			}
		case "bool":
			if b, err := strconv.ParseBool(def.DefaultValue); err == nil &&
				strconv.FormatBool(b) == def.DefaultValue {
				raw = def.DefaultValue
			}
		}
		if raw == "" {
			b, err := json.Marshal(def.DefaultValue)
			if err != nil {
				t.Fatalf("marshal %s.%s: %v", def.Group, def.Key, err)
			}
			raw = string(b)
		}
		code, msg := putValue(t, r, def.Group, def.Key, raw)
		if code != 0 {
			t.Errorf("%s.%s（type=%s）写不回自身默认值 %s：code=%d msg=%q",
				def.Group, def.Key, def.ValueType, raw, code, msg)
			continue
		}
		if got := storedValue(t, db, def.Group, def.Key); got != def.DefaultValue {
			t.Errorf("%s.%s 落库值 = %q，期望 %q（载荷 %s）", def.Group, def.Key, got, def.DefaultValue, raw)
			continue
		}
		tried++
	}
	if tried == 0 {
		t.Fatal("一条可写参数都没测到（夹具或种子表坏了）")
	}
	t.Logf("写入面覆盖：可写 %d 条全部通过，跳过只读/下架 %d 条", tried, skipped)
}
