package controller

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
	"time"

	"hivemtk-user/internal/channelbot/core"
	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/service"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
)

const confirmedWhatsAppBody = `{
  "confirmation_id":"0399763d-17aa-43b7-a17a-4f887c8322ee",
  "tenant_id":"32","user_id":"41","account_id":"00a00000-0000-4000-8000-000000000002",
  "sender_name":"甲账号","sender_phone_id":"106",
  "template_id":"welcome","template_name":"欢迎","template_content":"你好 {{.name}} {{.phone}} {{.company}} {{.name}}",
  "recipients":[{"lead_id":"lead-a","name":"甲","phone":"+15550001002","company":"A&B"}]
}`

type confirmedWhatsAppFixture struct {
	*service.WhatsappService
	*service.MessageQueueService
	*service.WhatsAppTemplateService
	*service.ClueService
	account     model.WhatsappAccount
	template    model.WhatsappMessageTemplate
	clues       []*model.Clue
	lookups     []string
	queued      []model.QueuedMessage
	batches     int
	queueError  error
	afterQueue  func()
	sent        []string
	boundPhone  string
	receipt     string
	sendError   error
	finished    chan bool
	controller  *GroupMessagingController
	queueStatus model.QueueStatus
}

func newConfirmedWhatsAppFixture() *confirmedWhatsAppFixture {
	fixture := &confirmedWhatsAppFixture{
		account: model.WhatsappAccount{TenantID: 32, ID: uuid.MustParse("00a00000-0000-4000-8000-000000000002"),
			Name: "甲账号", Type: "cloud", PhoneID: "106", Token: "synthetic", Status: model.WhatsappStatusOnline},
		template: model.WhatsappMessageTemplate{TenantID: 32, ID: "welcome", Name: "欢迎", IsActive: true,
			Content: "你好 {{.name}} {{.phone}} {{.company}} {{.name}}"},
		clues:    []*model.Clue{{TenantID: 32, ID: "lead-a", Name: "甲", Account: "+15550001002", Address: "A&B"}},
		receipt:  "synthetic",
		finished: make(chan bool, 1),
	}
	fixture.controller = &GroupMessagingController{whatsappService: fixture, clueSvc: fixture, templateService: fixture, messageQueue: fixture}
	return fixture
}

func (fixture *confirmedWhatsAppFixture) ListAccounts(context.Context) ([]*model.WhatsappAccount, error) {
	other := fixture.account
	other.ID, other.PhoneID, other.Name = uuid.New(), "105", "其他账号"
	foreign := other
	foreign.TenantID, foreign.ID, foreign.Name = 42, uuid.New(), "其他租户"
	offline := other
	offline.Status, offline.ID, offline.Name = model.WhatsappStatusOffline, uuid.New(), "离线账号"
	return []*model.WhatsappAccount{&other, &foreign, &offline, &fixture.account}, nil
}

func (fixture *confirmedWhatsAppFixture) GetAccount(_ context.Context, id uuid.UUID) (*model.WhatsappAccount, error) {
	if id != fixture.account.ID {
		return nil, nil
	}
	return &fixture.account, nil
}

func (fixture *confirmedWhatsAppFixture) GetTemplate(context.Context, string) (*model.WhatsappMessageTemplate, error) {
	return &fixture.template, nil
}

func (fixture *confirmedWhatsAppFixture) GetByIDs(_ context.Context, ids []string) ([]*model.Clue, error) {
	fixture.lookups = ids
	return fixture.clues, nil
}

func (fixture *confirmedWhatsAppFixture) AddBatch(_ context.Context, messages []model.QueuedMessage) (string, error) {
	fixture.batches++
	fixture.queued = messages
	if fixture.afterQueue != nil {
		fixture.afterQueue()
	}
	return "queue_test", fixture.queueError
}

func (fixture *confirmedWhatsAppFixture) WithConfirmedAccount(account model.WhatsappAccount) service.WhatsAppTextSender {
	fixture.boundPhone = account.PhoneID
	return fixture
}

func (fixture *confirmedWhatsAppFixture) SendTextMessage(ctx context.Context, id uuid.UUID, jid, text string) (string, error) {
	if scope, ok := tenant.FromContext(ctx); !ok || scope != 32 {
		return "", errors.New("缺少租户")
	}
	fixture.sent = append(fixture.sent, id.String(), jid, text)
	return fixture.receipt, fixture.sendError
}

func (fixture *confirmedWhatsAppFixture) GetWhatsappClues(context.Context) ([]*model.Clue, int64, error) {
	return fixture.clues, int64(len(fixture.clues)), nil
}

func (fixture *confirmedWhatsAppFixture) UpdateStatus(_ context.Context, queueID, messageID string, outcome string) {
	fixture.queueStatus.Status = outcome
	fixture.finished <- outcome == "sent" && queueID == "queue_test" && messageID == fixture.queued[0].ID
}

func (fixture *confirmedWhatsAppFixture) GetStatus(context.Context, string) model.QueueStatus {
	return fixture.queueStatus
}

func (fixture *confirmedWhatsAppFixture) ListStatuses(ctx context.Context, page, limit int) ([]model.QueueStatus, int64, error) {
	if page != 26 || limit != 20 {
		return nil, 0, errors.New("非预期页码")
	}
	return []model.QueueStatus{{QueueID: "queue_501", Total: 1, Status: "pending"}}, 501, fixture.queueError
}

func TestWhatsAppConfirmedHistoryBeyondFirst500(t *testing.T) {
	fixture := newConfirmedWhatsAppFixture()
	load := func() *httptest.ResponseRecorder {
		response := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(response)
		c.Request = httptest.NewRequest(http.MethodGet, "/?page=26&limit=20", nil).WithContext(tenant.WithTenantID(context.Background(), 32))
		fixture.controller.GetSendRecords(c)
		return response
	}
	response := load()
	if response.Code != 200 || !strings.Contains(response.Body.String(), `"total":501`) || !strings.Contains(response.Body.String(), `"queue_id":"queue_501"`) {
		t.Errorf("第 26 页缺少发送记录 %s", response.Body)
	}
	fixture.queueError = errors.New("synthetic database error")
	if response := load(); response.Code != 500 || strings.Contains(response.Body.String(), "synthetic database error") {
		t.Errorf("加载失败需要明确报错并隐藏内部信息 %d %s", response.Code, response.Body)
	}
}

func TestWhatsAppConfirmedProgressReportsUncertain(t *testing.T) {
	fixture := newConfirmedWhatsAppFixture()
	fixture.queueStatus = model.QueueStatus{QueueID: "queue_test", Status: "uncertain", Total: 4, Sent: 2, Failed: 1}
	response := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(response)
	c.Request = httptest.NewRequest(http.MethodGet, "/", nil)
	c.Params = gin.Params{{Key: "id", Value: "queue_test"}}
	fixture.controller.GetJobProgress(c)
	if !strings.Contains(response.Body.String(), `"status":"uncertain"`) || !strings.Contains(response.Body.String(), `"uncertain":1`) {
		t.Fatalf("进度不能一直显示处理中 %s", response.Body)
	}
}

func (fixture *confirmedWhatsAppFixture) request(body string) *httptest.ResponseRecorder {
	response := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(response)
	c.Set("user_id", uint(41))
	c.Set("role", "admin")
	c.Request = httptest.NewRequest(http.MethodPost, "/", strings.NewReader(body)).WithContext(tenant.WithTenantID(context.Background(), 32))
	c.Request.Header.Set("Content-Type", "application/json")
	if body == "" {
		fixture.controller.ListConfirmedSenders(c)
	} else {
		fixture.controller.SendConfirmed(c)
	}
	return response
}

func TestWhatsAppConfirmedSenderOptions(t *testing.T) {
	fixture := newConfirmedWhatsAppFixture()
	response := fixture.request("")
	var envelope struct{ Data []map[string]string }
	if response.Code != 200 || json.Unmarshal(response.Body.Bytes(), &envelope) != nil || len(envelope.Data) != 2 {
		t.Fatalf("预期仅返回当前租户的两个可用账号，实际 %s", response.Body)
	}
	if !reflect.DeepEqual(envelope.Data[1], map[string]string{"id": fixture.account.ID.String(), "name": "甲账号", "phone_id": "106"}) || strings.Contains(response.Body.String(), "synthetic") {
		t.Fatal("账号选项必须只有 ID、名称与发送标识")
	}
}

func TestWhatsAppConfirmedRejectsBeforeEnqueue(t *testing.T) {
	for _, test := range []struct {
		name, before, after string
		mutate              func(*confirmedWhatsAppFixture)
	}{
		{"缺少账号", `"account_id"`, `"other"`, nil},
		{"无确认编号", `"confirmation_id":"0399763d-17aa-43b7-a17a-4f887c8322ee",`, "", nil},
		{"冲突的收件人字段", `"recipients":`, `"recipients":[],"recipients":`, nil},
		{"冲突的号码字段", `"phone":`, `"phone":"+15550001003","phone":`, nil},
		{"身份变化", `"41"`, `"42"`, nil},
		{"租户变化", `"32"`, `"42"`, nil},
		{"缺少号码", `"+15550001002"`, `""`, nil},
		{"定时", `"recipients":`, `"schedule_at":"2036-01-01T00:00:00Z","recipients":`, nil},
		{"旧名单冲突", `"recipients":`, `"lead_ids":["lead-b"],"recipients":`, nil},
		{"额外请求体", `}]`, `}]} {"other":[{}`, nil},
		{"目标不全", `}]`, `},{"lead_id":"lead-b","name":"乙","phone":"+15550001003","company":""}]`, nil},
		{"线索重复", `}]`, `},{"lead_id":"lead-a","name":"甲","phone":"+15550001002","company":"A&B"}]`, nil},
		{"号码重复", `}]`, `},{"lead_id":"lead-b","name":"乙","phone":"15550001002","company":""}]`, func(f *confirmedWhatsAppFixture) {
			f.clues = append(f.clues, &model.Clue{TenantID: 32, ID: "lead-b", Name: "乙", Account: "15550001002"})
		}},
		{"线索缺失", "", "", func(f *confirmedWhatsAppFixture) { f.clues = nil }},
		{"线索跨租户", "", "", func(f *confirmedWhatsAppFixture) { f.clues[0].TenantID++ }},
		{"非个人线索", "", "", func(f *confirmedWhatsAppFixture) { f.clues[0].IsGroup = true }},
		{"群组会话", "", "", func(f *confirmedWhatsAppFixture) { f.clues[0].ConversationType = "group" }},
		{"归档线索", "", "", func(f *confirmedWhatsAppFixture) { archived := int64(1); f.clues[0].ArchivedAt = &archived }},
		{"线索状态为归档", "", "", func(f *confirmedWhatsAppFixture) { f.clues[0].Status = "archived" }},
		{"联系人变化", "", "", func(f *confirmedWhatsAppFixture) { f.clues[0].Name = "乙" }},
		{"号码变化", "", "", func(f *confirmedWhatsAppFixture) { f.clues[0].Account = "+15550001009" }},
		{"无效号码", "+15550001002", "lead:internal", func(f *confirmedWhatsAppFixture) { f.clues[0].Account = "lead:internal" }},
		{"替换账号", "", "", func(f *confirmedWhatsAppFixture) { f.account.ID = uuid.New() }},
		{"账号跨租户", "", "", func(f *confirmedWhatsAppFixture) { f.account.TenantID++ }},
		{"账号变更", "", "", func(f *confirmedWhatsAppFixture) { f.account.PhoneID = "other" }},
		{"缺少云配置", "", "", func(f *confirmedWhatsAppFixture) { f.account.Token = "" }},
		{"模板停用", "", "", func(f *confirmedWhatsAppFixture) { f.template.IsActive = false }},
		{"模板跨租户", "", "", func(f *confirmedWhatsAppFixture) { f.template.TenantID++ }},
		{"模板已变", "", "", func(f *confirmedWhatsAppFixture) { f.template.Content = "已替换" }},
		{"空白正文", "你好 {{.name}} {{.phone}} {{.company}} {{.name}}", "{{.email}}", func(f *confirmedWhatsAppFixture) { f.template.Content = "{{.email}}" }},
		{"无效模板", "{{.name}}", "{{name}}", func(f *confirmedWhatsAppFixture) {
			f.template.Content = strings.ReplaceAll(f.template.Content, "{{.name}}", "{{name}}")
		}},
		{"队列忙", "", "", func(f *confirmedWhatsAppFixture) { f.controller.queueRunning.Store(true) }},
	} {
		t.Run(test.name, func(t *testing.T) {
			fixture := newConfirmedWhatsAppFixture()
			if test.mutate != nil {
				test.mutate(fixture)
			}
			response := fixture.request(strings.ReplaceAll(confirmedWhatsAppBody, test.before, test.after))
			if response.Code < 400 || response.Code >= 500 || len(fixture.queued) != 0 {
				t.Fatalf("应整批拒绝，实际状态 %d，入队 %d 条", response.Code, len(fixture.queued))
			}
		})
	}
}

func TestWhatsAppConfirmedPinsExactTargets(t *testing.T) {
	fixture := newConfirmedWhatsAppFixture()
	response := fixture.request(confirmedWhatsAppBody)
	if response.Code != http.StatusAccepted || !strings.Contains(response.Body.String(), `"queue_id":"queue_test"`) || !strings.Contains(response.Body.String(), `"count":1`) {
		t.Fatalf("应仅受理确认名单，实际 %d %s", response.Code, response.Body)
	}
	select {
	case success := <-fixture.finished:
		if !success {
			t.Fatal("模拟发送状态与队列或消息不符")
		}
	case <-time.After(2 * time.Second):
		t.Fatal("未处理已确认的消息")
	}
	if !reflect.DeepEqual(fixture.lookups, []string{"lead-a"}) || len(fixture.queued) != 1 || fixture.queued[0].PhoneNumber != "+15550001002" {
		t.Fatal("队列必须只包含已确认的线索和号码")
	}
	if fixture.boundPhone != "106" || !reflect.DeepEqual(fixture.sent, []string{fixture.account.ID.String(), "15550001002@s.whatsapp.net", "你好 甲 +15550001002 A&B 甲"}) {
		t.Fatalf("模拟收到的账号、号码或模板文本不符：%v", fixture.sent)
	}
}

func TestWhatsAppConfirmedEnqueueFailureReleasesLock(t *testing.T) {
	fixture := newConfirmedWhatsAppFixture()
	fixture.queueError = errors.New("queue unavailable")
	response := fixture.request(confirmedWhatsAppBody)
	if response.Code != 500 || fixture.controller.queueRunning.Load() || len(fixture.sent) != 0 {
		t.Fatal("入队失败不得发送或继续占用群发锁")
	}
}

func TestWhatsAppConfirmedReceiptClassification(t *testing.T) {
	for _, test := range []struct {
		name, receipt string
		err           error
		want          string
	}{
		{"无回执", "  ", nil, "uncertain"},
		{"超时", "", context.DeadlineExceeded, "uncertain"},
		{"服务端异常", "", &core.APIError{Channel: "whatsapp", StatusCode: 503}, "uncertain"},
		{"明确拒绝", "", &core.APIError{Channel: "whatsapp", StatusCode: 400, Code: "100"}, "failed"},
		{"本地限流", "", &service.ChannelError{Category: service.CategoryRateLimited}, "failed"},
		{"有效回执", "wamid.synthetic", nil, "sent"},
	} {
		t.Run(test.name, func(t *testing.T) {
			fixture := newConfirmedWhatsAppFixture()
			fixture.receipt, fixture.sendError = test.receipt, test.err
			if response := fixture.request(confirmedWhatsAppBody); response.Code != http.StatusAccepted {
				t.Fatalf("受理失败 %d", response.Code)
			}
			select {
			case sent := <-fixture.finished:
				if sent != (test.want == "sent") || fixture.queueStatus.Status != test.want || len(fixture.sent) != 3 {
					t.Fatalf("记录 %q，期望 %q，发送 %d 次", fixture.queueStatus.Status, test.want, len(fixture.sent)/3)
				}
			case <-time.After(2 * time.Second):
				t.Fatal("未记录发送结果")
			}
		})
	}
}

func TestWhatsAppConfirmedLegacyQueueReservation(t *testing.T) {
	for _, bulk := range []bool{false, true} {
		fixture := newConfirmedWhatsAppFixture()
		request := func() int {
			response := httptest.NewRecorder()
			c, _ := gin.CreateTestContext(response)
			c.Request = httptest.NewRequest(http.MethodPost, "/", strings.NewReader(`{"template_id":"welcome","lead_ids":["lead-a"]}`)).WithContext(tenant.WithTenantID(context.Background(), 32))
			if bulk {
				fixture.controller.BulkSend(c)
			} else {
				fixture.controller.SelectGroupAndSendMessage(c)
			}
			return response.Code
		}
		fixture.controller.queueRunning.Store(true)
		if status := request(); status != 409 || fixture.batches != 0 || !fixture.controller.queueRunning.Load() {
			t.Errorf("bulk=%v 队列冲突返回 %d，写入 %d 批", bulk, status, fixture.batches)
		}
		fixture.controller.queueRunning.Store(false)
		fixture.queueError = errors.New("queue unavailable")
		if request() != 500 || fixture.controller.queueRunning.Load() {
			t.Errorf("bulk=%v 入队错误后必须释放队列", bulk)
		}
	}
}

func TestWhatsAppConfirmedWorkerKeepsReviewedTargets(t *testing.T) {
	for _, test := range []struct {
		name       string
		afterQueue func(*confirmedWhatsAppFixture)
		wantSent   bool
	}{
		{"发件配置变化禁止改用其他账号", func(f *confirmedWhatsAppFixture) { f.account.PhoneID = "107" }, false},
		{"发件账号删除禁止改用其他账号", func(f *confirmedWhatsAppFixture) { f.account.ID = uuid.New() }, false},
		{"线索号码变化使用核对快照", func(f *confirmedWhatsAppFixture) { f.clues[0].Account = "+15550001009" }, true},
		{"持久层副本变化不改变投递快照", func(f *confirmedWhatsAppFixture) { f.queued[0].PhoneNumber = "+15550001009" }, true},
	} {
		t.Run(test.name, func(t *testing.T) {
			fixture := newConfirmedWhatsAppFixture()
			fixture.afterQueue = func() { test.afterQueue(fixture) }
			if response := fixture.request(confirmedWhatsAppBody); response.Code != http.StatusAccepted {
				t.Fatalf("核对通过后应受理，实际 %d", response.Code)
			}
			select {
			case success := <-fixture.finished:
				if success != test.wantSent || (!success && len(fixture.sent) != 0) {
					t.Fatal("实际发送与已核对账号不符")
				}
				if success && fixture.sent[1] != "15550001002@s.whatsapp.net" {
					t.Fatal("不得投递到核对快照之外的号码")
				}
			case <-time.After(2 * time.Second):
				t.Fatal("缺少模拟发送结果")
			}
		})
	}
}

func TestWhatsAppConfirmedRejectsUnboundHistory(t *testing.T) {
	fixture := newConfirmedWhatsAppFixture()
	fixture.queued = []model.QueuedMessage{{ID: "history", PhoneNumber: "+15550001002", Content: "历史消息", Status: "pending"}}
	sender, _ := service.WhatsAppSenderOption(32, &fixture.account)
	ctx := tenant.WithTenantID(context.Background(), 32)
	fixture.controller.processConfirmedMessages(ctx, "queue_test", sender, fixture.queued)
	if len(fixture.sent) != 0 || len(fixture.finished) != 0 {
		t.Fatal("无法证明原始投递身份的历史记录不得重放或修改状态")
	}
}

func TestWhatsAppConfirmedRejectsRepeatedSubmission(t *testing.T) {
	fixture := newConfirmedWhatsAppFixture()
	if response := fixture.request(confirmedWhatsAppBody); response.Code != http.StatusAccepted {
		t.Fatalf("首次确认为 %d，期望受理", response.Code)
	}
	select {
	case <-fixture.finished:
	case <-time.After(2 * time.Second):
		t.Fatal("首批未结束")
	}
	deadline := time.Now().Add(time.Second)
	for fixture.controller.queueRunning.Load() {
		if time.Now().After(deadline) {
			t.Fatal("首批完成后仍在占用队列")
		}
		time.Sleep(time.Millisecond)
	}
	if response := fixture.request(confirmedWhatsAppBody); response.Code != http.StatusConflict || fixture.batches != 1 {
		t.Fatalf("相同确认编号重复请求，状态 %d，共入队 %d 批", response.Code, fixture.batches)
	}
}

func TestWhatsAppConfirmedLegacyCompatibility(t *testing.T) {
	for _, test := range []struct {
		name, body string
		want       int
	}{
		{"旧客户端 camelCase", `{"leadIds":["lead-a"],"templateId":"welcome","accountId":"legacy","scheduleAt":null}`, 200},
		{"旧客户端 snake_case", `{"lead_ids":["lead-a"],"template_id":"welcome"}`, 200},
		{"旧客户端未来定时", `{"leadIds":["lead-a"],"templateId":"welcome","scheduleAt":"2099-01-01T00:00:00Z"}`, 400},
		{"精确请求错投旧路径", confirmedWhatsAppBody, 400},
	} {
		t.Run(test.name, func(t *testing.T) {
			fixture := newConfirmedWhatsAppFixture()
			response := httptest.NewRecorder()
			c, _ := gin.CreateTestContext(response)
			c.Request = httptest.NewRequest(http.MethodPost, "/whatsapp/group-messaging/send", strings.NewReader(test.body)).WithContext(tenant.WithTenantID(context.Background(), 32))
			fixture.controller.SelectGroupAndSendMessage(c)
			if response.Code != test.want {
				t.Fatalf("旧接口状态 %d，期望 %d", response.Code, test.want)
			}
			if test.want == 400 {
				if fixture.batches != 0 {
					t.Fatal("不兼容请求不得入队")
				}
				return
			}
			if fixture.batches != 1 || len(fixture.queued) != 1 || fixture.queued[0].LeadID != "lead-a" || fixture.queued[0].PhoneNumber != "+15550001002" {
				t.Fatal("旧接口未按原始选择入队")
			}
			select {
			case success := <-fixture.finished:
				if !success {
					t.Fatal("旧客户端模拟投递失败")
				}
			case <-time.After(2 * time.Second):
				t.Fatal("没有旧客户端模拟投递结果")
			}
		})
	}
}

func (fixture *confirmedWhatsAppFixture) GetQueue(context.Context, string) []model.QueuedMessage {
	return fixture.queued
}

func (fixture *confirmedWhatsAppFixture) LoginStatus(context.Context, uuid.UUID) (bool, error) {
	return true, nil
}

func TestWhatsAppConfirmedLegacyWorkerRejectsUnboundHistory(t *testing.T) {
	fixture := newConfirmedWhatsAppFixture()
	fixture.queued = []model.QueuedMessage{{ID: "historical", Status: "pending", PhoneNumber: "+15550001002", Content: "历史消息"}}
	fixture.controller.processMessageQueue(tenant.WithTenantID(context.Background(), 32), "queue_test")
	if len(fixture.sent) != 0 || len(fixture.finished) != 0 {
		t.Fatal("不能用默认账号补发缺少原始身份的历史队列")
	}
}
