package service

import (
	"context"
	"encoding/json"
	"errors"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"hivemtk-user/internal/model"
)

func supplyChainConciseTemplateVariables() []SupplyChainNotificationVariableSchema {
	return []SupplyChainNotificationVariableSchema{
		{Name: SupplyChainNotificationVariableBuyerLead, Type: SupplyChainNotificationVariableTypeText, Required: true, Sensitivity: SupplyChainNotificationSensitivityInternal, MinLength: 1, MaxLength: 200000},
		{Name: SupplyChainNotificationVariableSellerLead, Type: SupplyChainNotificationVariableTypeText, Required: true, Sensitivity: SupplyChainNotificationSensitivityInternal, MinLength: 1, MaxLength: 200000},
		{Name: SupplyChainNotificationDispatchVariableDetailURL, Type: SupplyChainNotificationVariableTypeLink, Required: true, Sensitivity: SupplyChainNotificationSensitivityInternal, MinLength: 1, MaxLength: 512},
		{Name: SupplyChainNotificationVariableBuyerEvidenceURL, Type: SupplyChainNotificationVariableTypeLink, Required: true, Sensitivity: SupplyChainNotificationSensitivityInternal, MinLength: 1, MaxLength: 512},
		{Name: SupplyChainNotificationVariableSellerEvidenceURL, Type: SupplyChainNotificationVariableTypeLink, Required: true, Sensitivity: SupplyChainNotificationSensitivityInternal, MinLength: 1, MaxLength: 512},
		{Name: SupplyChainNotificationVariableBuyerConversationURL, Type: SupplyChainNotificationVariableTypeLink, Required: true, Sensitivity: SupplyChainNotificationSensitivityInternal, MinLength: 1, MaxLength: 512},
		{Name: SupplyChainNotificationVariableSellerConversationURL, Type: SupplyChainNotificationVariableTypeLink, Required: true, Sensitivity: SupplyChainNotificationSensitivityInternal, MinLength: 1, MaxLength: 512},
	}
}

func supplyChainConciseTemplateBody() string {
	return "{{ buyer_lead }}\n{{ seller_lead }}\n详情：{{ detail_url }}\n买方证据：{{ buyer_evidence_url }}\n卖方证据：{{ seller_evidence_url }}\n买方会话：{{ buyer_conversation_url }}\n卖方会话：{{ seller_conversation_url }}"
}

func supplyChainConciseTemplate() SupplyChainNotificationTemplate {
	return SupplyChainNotificationTemplate{
		TenantID: 71, Channel: SupplyChainNotificationChannelWeCom, Version: 1,
		Title: "供应链撮合线索", Body: supplyChainConciseTemplateBody(),
		Variables: supplyChainConciseTemplateVariables(), SensitivityPolicy: SupplyChainNotificationSensitivityPolicyFullLead,
		RenderMode: SupplyChainNotificationRenderModeMultipart,
	}
}

func activateSupplyChainConciseTemplateWithVariables(t *testing.T, fixture *supplyChainRuntimeFixture, body string, variables []SupplyChainNotificationVariableSchema) {
	t.Helper()
	raw, err := json.Marshal(variables)
	if err != nil {
		t.Fatal(err)
	}
	result := fixture.db.WithContext(fixture.ctx).Model(&model.SupplyChainNotificationTemplateRevision{}).
		Where("tenant_id = ? AND template_key = ? AND version = ?", fixture.tenantID, "wecom", 1).
		Updates(map[string]any{
			"title": "供应链撮合线索", "body": body,
			"variable_schema_json": string(raw), "sensitivity_policy": "full_lead", "render_mode": "multipart",
		})
	if result.Error != nil || result.RowsAffected != 1 {
		t.Fatalf("activate concise template: rows=%d err=%v", result.RowsAffected, result.Error)
	}
}

func activateSupplyChainConciseTemplate(t *testing.T, fixture *supplyChainRuntimeFixture, body string) {
	t.Helper()
	if body == "" {
		body = supplyChainConciseTemplateBody()
	}
	activateSupplyChainConciseTemplateWithVariables(t, fixture, body, supplyChainConciseTemplateVariables())
}

func TestSupplyChainNotificationTemplateConcisePolicyValidationAndPreview(t *testing.T) {
	template := supplyChainConciseTemplate()
	if err := validateSupplyChainNotificationRuntimeTemplate(template, SupplyChainNotificationSensitivityPolicyFullLead); err != nil {
		t.Fatalf("concise full_lead template must validate: %v", err)
	}
	safeTask := template
	safeTask.SensitivityPolicy = SupplyChainNotificationSensitivityPolicySafeTask
	if err := validateSupplyChainNotificationRuntimeTemplate(safeTask, SupplyChainNotificationSensitivityPolicySafeTask); !errors.Is(err, ErrSupplyChainNotificationTemplateInvalidSchema) {
		t.Fatalf("safe_task with concise variables must fail closed, got %v", err)
	}
	for _, test := range []struct {
		name   string
		nameID string
		typ    SupplyChainNotificationVariableType
	}{
		{"buyer lead link type", SupplyChainNotificationVariableBuyerLead, SupplyChainNotificationVariableTypeLink},
		{"seller lead integer type", SupplyChainNotificationVariableSellerLead, SupplyChainNotificationVariableTypeInteger},
		{"buyer evidence text type", SupplyChainNotificationVariableBuyerEvidenceURL, SupplyChainNotificationVariableTypeText},
		{"seller conversation string type", SupplyChainNotificationVariableSellerConversationURL, SupplyChainNotificationVariableTypeString},
	} {
		t.Run(test.name, func(t *testing.T) {
			invalid := template
			invalid.Variables = append([]SupplyChainNotificationVariableSchema(nil), template.Variables...)
			for index := range invalid.Variables {
				if invalid.Variables[index].Name == test.nameID {
					invalid.Variables[index].Type = test.typ
				}
			}
			if err := validateSupplyChainNotificationRuntimeTemplate(invalid, SupplyChainNotificationSensitivityPolicyFullLead); !errors.Is(err, ErrSupplyChainNotificationTemplateInvalidSchema) {
				t.Fatalf("wrong concise variable type must fail closed, got %v", err)
			}
		})
	}

	registry := NewSupplyChainNotificationTemplateRegistry()
	if err := registry.CreateVersion(template); err != nil {
		t.Fatalf("create concise template: %v", err)
	}
	if err := registry.PublishVersion(71, SupplyChainNotificationChannelWeCom, 1); err != nil {
		t.Fatal(err)
	}
	fields := []SupplyChainNotificationFieldValue{
		{Name: SupplyChainNotificationVariableBuyerLead, Value: "买方\n客户：买方客户", Sensitivity: SupplyChainNotificationSensitivityInternal, Authorized: true},
		{Name: SupplyChainNotificationVariableSellerLead, Value: "卖方\n客户：卖方客户", Sensitivity: SupplyChainNotificationSensitivityInternal, Authorized: true},
		{Name: SupplyChainNotificationDispatchVariableDetailURL, Value: "https://work.example.com/#/supply-chain/notifications/event-1/recipients/1", Sensitivity: SupplyChainNotificationSensitivityInternal, Authorized: true},
		{Name: SupplyChainNotificationVariableBuyerEvidenceURL, Value: "https://work.example.com/#/customer360/list?id=customer-buyer&tab=communications", Sensitivity: SupplyChainNotificationSensitivityInternal, Authorized: true},
		{Name: SupplyChainNotificationVariableSellerEvidenceURL, Value: "https://work.example.com/#/customer360/list?id=customer-seller&tab=communications", Sensitivity: SupplyChainNotificationSensitivityInternal, Authorized: true},
		{Name: SupplyChainNotificationVariableBuyerConversationURL, Value: "https://work.example.com/#/messageHub/list?account_id=1&conversation_id=conv-buyer&sender_id=author-buyer", Sensitivity: SupplyChainNotificationSensitivityInternal, Authorized: true},
		{Name: SupplyChainNotificationVariableSellerConversationURL, Value: "https://work.example.com/#/messageHub/list?account_id=2&conversation_id=conv-seller&sender_id=author-seller", Sensitivity: SupplyChainNotificationSensitivityInternal, Authorized: true},
	}
	rendered, err := registry.PreviewVersion(71, SupplyChainNotificationChannelWeCom, 1, SupplyChainNotificationSafeViewModel{
		TenantID: 71, NotificationID: "n-concise", EventID: "event-concise", Fields: fields,
	})
	if err != nil {
		t.Fatalf("preview concise template: %v", err)
	}
	for _, expected := range []string{
		"客户：买方客户", "客户：卖方客户", "event-1/recipients/1", "customer-buyer&tab=communications",
		"customer-seller&tab=communications", "conversation_id=conv-buyer", "conversation_id=conv-seller",
	} {
		if !strings.Contains(rendered.Body, expected) {
			t.Fatalf("concise preview missing %q in %s", expected, rendered.Body)
		}
	}
	for _, part := range rendered.Parts {
		content := part.Title + "\n" + part.Body
		if utf8.RuneCountInString(content) > 900 || len(content) > 1800 {
			t.Fatalf("concise wecom page exceeds budget: runes=%d bytes=%d", utf8.RuneCountInString(content), len(content))
		}
		if part.Total == 1 && strings.Contains(part.Title, "页）") {
			t.Fatalf("single page title must not include page marker: %q", part.Title)
		}
	}
	feishuTemplate := template
	feishuTemplate.Channel = SupplyChainNotificationChannelFeishu
	feishuRegistry := NewSupplyChainNotificationTemplateRegistry()
	if err := feishuRegistry.CreateVersion(feishuTemplate); err != nil {
		t.Fatalf("create concise feishu template: %v", err)
	}
	if err := feishuRegistry.PublishVersion(71, SupplyChainNotificationChannelFeishu, 1); err != nil {
		t.Fatal(err)
	}
	feishuRendered, err := feishuRegistry.PreviewVersion(71, SupplyChainNotificationChannelFeishu, 1, SupplyChainNotificationSafeViewModel{
		TenantID: 71, NotificationID: "n-concise-feishu", EventID: "event-concise-feishu", Fields: fields,
	})
	if err != nil {
		t.Fatalf("preview concise feishu template: %v", err)
	}
	if len(feishuRendered.Parts) == 0 || len(feishuRendered.Parts) > supplyChainNotificationMultipartMaxPages {
		t.Fatalf("concise feishu parts out of range: %d", len(feishuRendered.Parts))
	}
	for _, part := range feishuRendered.Parts {
		content := part.Title + "\n" + part.Body
		if utf8.RuneCountInString(content) > 1000 {
			t.Fatalf("concise feishu page exceeds rune budget: runes=%d", utf8.RuneCountInString(content))
		}
	}

	linkCases := []struct {
		name     string
		variable SupplyChainNotificationVariableSchema
		invalid  []string
		valid    string
	}{
		{
			name: "evidence link",
			variable: SupplyChainNotificationVariableSchema{
				Name: SupplyChainNotificationVariableBuyerEvidenceURL, Type: SupplyChainNotificationVariableTypeLink, Required: true,
				Sensitivity: SupplyChainNotificationSensitivityInternal, MinLength: 1, MaxLength: 512,
			},
			invalid: []string{
				"/customer360/list?id=c&tab=communications",
				"http://work.example.com/#/customer360/list?id=c&tab=communications",
				"https://user:pass@work.example.com/#/customer360/list?id=c&tab=communications",
				"https://work.example.com/#/customer360/list?id=c&tab=communications&token=secret",
				"https://work.example.com/#/customer360/list/../x?id=c&tab=communications",
				"https://work.example.com/#/messageHub/list?account_id=1&conversation_id=c&sender_id=a",
			},
			valid: "https://work.example.com/#/customer360/list?id=c&tab=communications",
		},
		{
			name: "conversation link",
			variable: SupplyChainNotificationVariableSchema{
				Name: SupplyChainNotificationVariableBuyerConversationURL, Type: SupplyChainNotificationVariableTypeLink, Required: true,
				Sensitivity: SupplyChainNotificationSensitivityInternal, MinLength: 1, MaxLength: 512,
			},
			invalid: []string{
				"/messageHub/list?account_id=1&conversation_id=c&sender_id=a",
				"http://work.example.com/#/messageHub/list?account_id=1&conversation_id=c&sender_id=a",
				"https://user:pass@work.example.com/#/messageHub/list?account_id=1&conversation_id=c&sender_id=a",
				"https://work.example.com/#/messageHub/list?account_id=1&conversation_id=c&sender_id=a&auth=x",
				"https://work.example.com/#/messageHub/list/../x?account_id=1&conversation_id=c&sender_id=a",
				"https://work.example.com/#/customer360/list?id=c&tab=communications",
			},
			valid: "https://work.example.com/#/messageHub/list?account_id=1&conversation_id=c&sender_id=a",
		},
	}
	for _, test := range linkCases {
		t.Run(test.name, func(t *testing.T) {
			single := SupplyChainNotificationTemplate{
				TenantID: 71, Channel: SupplyChainNotificationChannelWeCom, Version: 1,
				Title: "供应链撮合线索", Body: "{{ " + test.variable.Name + " }}",
				Variables:         []SupplyChainNotificationVariableSchema{test.variable},
				SensitivityPolicy: SupplyChainNotificationSensitivityPolicyFullLead,
			}
			singleRegistry := NewSupplyChainNotificationTemplateRegistry()
			if err := singleRegistry.CreateVersion(single); err != nil {
				t.Fatalf("create single concise link template: %v", err)
			}
			if err := singleRegistry.PublishVersion(71, SupplyChainNotificationChannelWeCom, 1); err != nil {
				t.Fatal(err)
			}
			preview := func(value string) error {
				_, err := singleRegistry.PreviewVersion(71, SupplyChainNotificationChannelWeCom, 1, SupplyChainNotificationSafeViewModel{
					TenantID: 71, NotificationID: "n-link", EventID: "e-link",
					Fields: []SupplyChainNotificationFieldValue{{
						Name: test.variable.Name, Value: value,
						Sensitivity: SupplyChainNotificationSensitivityInternal, Authorized: true,
					}},
				})
				return err
			}
			if err := preview(test.valid); err != nil {
				t.Fatalf("valid link %q must render: %v", test.valid, err)
			}
			for _, invalidValue := range test.invalid {
				if err := preview(invalidValue); !errors.Is(err, ErrSupplyChainNotificationLinkInvalid) {
					t.Fatalf("invalid link %q must fail with link invalid, got %v", invalidValue, err)
				}
			}
		})
	}
}

type supplyChainConciseTemplateRepositoryStub struct {
	*supplyChainNotificationTemplateRepositoryStub
	revisions []model.SupplyChainNotificationTemplateRevision
}

func (stub *supplyChainConciseTemplateRepositoryStub) ListRevisions(context.Context, uint, string) ([]model.SupplyChainNotificationTemplateRevision, error) {
	if stub.listErr != nil {
		return nil, stub.listErr
	}
	return stub.revisions, nil
}

func TestSupplyChainNotificationTemplateServiceConciseVariablesCreatePublishPreview(t *testing.T) {
	template := supplyChainConciseTemplate()
	rawVariables, err := json.Marshal(template.Variables)
	if err != nil {
		t.Fatal(err)
	}
	revision := model.SupplyChainNotificationTemplateRevision{
		ID: "template-revision-concise", TenantID: 71, TemplateKey: "wecom", Version: 2,
		Title: template.Title, Body: template.Body, VariableSchemaJSON: string(rawVariables),
		SensitivityPolicy: "full_lead", RenderMode: "multipart", Status: "active",
	}
	baseStub := &supplyChainNotificationTemplateRepositoryStub{revision: &revision}
	repositoryStub := &supplyChainConciseTemplateRepositoryStub{
		supplyChainNotificationTemplateRepositoryStub: baseStub,
		revisions: []model.SupplyChainNotificationTemplateRevision{revision},
	}
	templateService := newSupplyChainNotificationTemplateServiceForTest(baseStub, nil)
	request := SupplyChainNotificationTemplateCreateRequest{
		TenantID: 71, TemplateKey: "wecom", Version: 2, Title: template.Title, Body: template.Body,
		Variables: template.Variables, SensitivityPolicy: "full_lead", RenderMode: "multipart", Reason: "concise template",
	}
	if _, err := templateService.Create(supplyChainNotificationTemplateTestContext(), 9, request); err != nil {
		t.Fatalf("concise template create must succeed: %v", err)
	}
	if baseStub.createCalls != 1 {
		t.Fatalf("concise create must persist once, calls=%d", baseStub.createCalls)
	}
	safeTaskRequest := request
	safeTaskRequest.SensitivityPolicy = "safe_task"
	if _, err := templateService.Create(supplyChainNotificationTemplateTestContext(), 9, safeTaskRequest); !errors.Is(err, ErrSupplyChainNotificationTemplateInvalidSchema) {
		t.Fatalf("safe_task concise create must fail closed, got %v", err)
	}
	if release, err := templateService.Publish(supplyChainNotificationTemplateTestContext(), 71, 9, "wecom", 2, "publish concise"); err != nil || release == nil || release.ToVersion != 2 {
		t.Fatalf("concise publish must succeed: release=%+v err=%v", release, err)
	}
	previewService := NewSupplyChainNotificationTemplateService(repositoryStub, &supplyChainNotificationTemplateAdminCheckerStub{admin: true})
	rendered, err := previewService.Preview(supplyChainNotificationTemplateTestContext(), 71, 9, "wecom", 2, SupplyChainNotificationSafeViewModel{
		TenantID: 71, NotificationID: "n-preview", EventID: "e-preview",
		Fields: []SupplyChainNotificationFieldValue{
			{Name: SupplyChainNotificationVariableBuyerLead, Value: "买方摘要", Sensitivity: SupplyChainNotificationSensitivityInternal, Authorized: true},
			{Name: SupplyChainNotificationVariableSellerLead, Value: "卖方摘要", Sensitivity: SupplyChainNotificationSensitivityInternal, Authorized: true},
			{Name: SupplyChainNotificationDispatchVariableDetailURL, Value: "https://work.example.com/#/supply-chain/notifications/e-preview/recipients/1", Sensitivity: SupplyChainNotificationSensitivityInternal, Authorized: true},
			{Name: SupplyChainNotificationVariableBuyerEvidenceURL, Value: "https://work.example.com/#/customer360/list?id=buyer&tab=communications", Sensitivity: SupplyChainNotificationSensitivityInternal, Authorized: true},
			{Name: SupplyChainNotificationVariableSellerEvidenceURL, Value: "https://work.example.com/#/customer360/list?id=seller&tab=communications", Sensitivity: SupplyChainNotificationSensitivityInternal, Authorized: true},
			{Name: SupplyChainNotificationVariableBuyerConversationURL, Value: "https://work.example.com/#/messageHub/list?account_id=1&conversation_id=c1&sender_id=a1", Sensitivity: SupplyChainNotificationSensitivityInternal, Authorized: true},
			{Name: SupplyChainNotificationVariableSellerConversationURL, Value: "https://work.example.com/#/messageHub/list?account_id=2&conversation_id=c2&sender_id=a2", Sensitivity: SupplyChainNotificationSensitivityInternal, Authorized: true},
		},
	})
	if err != nil {
		t.Fatalf("concise service preview must succeed: %v", err)
	}
	if !strings.Contains(rendered.Body, "买方摘要") || !strings.Contains(rendered.Body, "卖方摘要") {
		t.Fatalf("concise preview rendered unexpected body: %s", rendered.Body)
	}
}

func prepareSupplyChainConciseOutbox(t *testing.T, body string) (*supplyChainRuntimeFixture, []model.SupplyChainOutboxDelivery) {
	t.Helper()
	t.Setenv("FRONTEND_URL", "https://work.example.com/")
	SetGlobalForTest(nil)
	t.Cleanup(func() { SetGlobalForTest(nil) })
	fixture := newSupplyChainAutoOwnerOutboxFixture(t)
	activateSupplyChainConciseTemplate(t, fixture, body)
	if err := fixture.db.WithContext(fixture.ctx).Model(&model.Customer{}).
		Where("tenant_id = ? AND id = ?", fixture.tenantID, fixture.buyerCustomer.ID).
		Updates(map[string]any{"phone": "13800001111", "email": "buyer@example.com"}).Error; err != nil {
		t.Fatal(err)
	}
	for _, itemID := range []string{fixture.buyerItem.ID, fixture.sellerItem.ID} {
		if err := fixture.db.WithContext(fixture.ctx).Model(&model.SupplyChainItemRevision{}).
			Where("tenant_id = ? AND item_id = ? AND revision = ?", fixture.tenantID, itemID, 1).
			Update("specifications_json", `{"raw":"高清"}`).Error; err != nil {
			t.Fatal(err)
		}
	}
	fixture.create(&model.CustomerTag{ID: "concise-tag-buyer", TenantID: fixture.tenantID, Name: "高意向", Category: model.TagCategoryBehavioral, Source: model.TagSourceAuto})
	fixture.create(&model.CustomerTagAssignment{
		TenantID: fixture.tenantID, ID: "concise-tag-assignment-buyer", CustomerID: fixture.buyerCustomer.ID,
		Tag: "高意向", Category: "behavioral", Source: "auto", Sources: map[string]model.CRMTagSource{},
	})
	deliveries := fixture.publishPendingOutboxDeliveries(t, 1)
	supplyChainAddExtraContentItem(t, fixture, model.SupplyChainRoleBuyer, "worker-buyer-unrelated", "买方无关条目", "买方无关描述")
	supplyChainAddExtraContentItem(t, fixture, model.SupplyChainRoleSeller, "worker-seller-unrelated", "卖方无关条目", "卖方无关描述")
	if err := fixture.db.WithContext(fixture.ctx).Model(&model.SupplyChainMatchPair{}).
		Where("tenant_id = ? AND id = ?", fixture.tenantID, fixture.pairID()).
		Updates(map[string]any{"fit_class": "fit", "qualification_json": `{"hard":"pass"}`, "price_reason": "匹配说明"}).Error; err != nil {
		t.Fatal(err)
	}
	return fixture, deliveries
}

func TestSupplyChainOutboxDispatcherConciseLeadRendersPairedOnlyWithDeepLinks(t *testing.T) {
	fixture, deliveries := prepareSupplyChainConciseOutbox(t, "")
	sender := &supplyChainDispatcherSenderStub{}
	now := fixture.now.Add(time.Minute)
	dispatcher := NewSupplyChainOutboxDispatcher(fixture.dispatcherConfig(sender, &supplyChainWorkerVisibilityStub{deny: true}, now))
	report, err := dispatcher.RunOnce(fixture.context(), fixture.tenantID)
	if err != nil {
		t.Fatalf("dispatch concise lead: %v", err)
	}
	if report.Sent != 1 || report.Denied != 0 || report.Failed != 0 || len(sender.requests) == 0 {
		t.Fatalf("unexpected concise dispatch report=%+v requests=%d", report, len(sender.requests))
	}
	if len(sender.requests) > supplyChainNotificationMultipartMaxPages {
		t.Fatalf("concise notification exceeds max pages: requests=%d", len(sender.requests))
	}
	allTitles := make([]string, 0, len(sender.requests))
	allBodies := make([]string, 0, len(sender.requests))
	for index, request := range sender.requests {
		if request.PartIndex != uint(index+1) || request.PartCount != uint(len(sender.requests)) {
			t.Fatalf("concise parts must be sequential: index=%d request=%+v", index, request)
		}
		content := request.Title + "\n" + request.Body
		if utf8.RuneCountInString(content) > 1000 || len(content) > 1800 {
			t.Fatalf("concise wecom part exceeds budget: runes=%d bytes=%d", utf8.RuneCountInString(content), len(content))
		}
		allTitles = append(allTitles, request.Title)
		allBodies = append(allBodies, request.Body)
	}
	combined := strings.Join(allTitles, "\n") + "\n" + strings.Join(allBodies, "\n")
	if len(sender.requests) != 1 {
		t.Fatalf("routine concise notification must fit one wecom page: requests=%d\n%s", len(sender.requests), combined)
	}
	var recipient model.SupplyChainNotificationRecipient
	if err := fixture.db.WithContext(fixture.ctx).Where("tenant_id = ? AND id = ?", fixture.tenantID, deliveries[0].RecipientID).First(&recipient).Error; err != nil {
		t.Fatal(err)
	}
	detailURL := "https://work.example.com/#/supply-chain/notifications/" + recipient.NotificationID + "/recipients/" + conciseTestUintString(recipient.ID)
	buyerAccountID := quoteSupplyChainTestQueryValue(fixture.buyerAccountID)
	sellerAccountID := quoteSupplyChainTestQueryValue(fixture.sellerAccountID)
	buyerEvidenceURL := "https://work.example.com/#/customer360/list?id=" + quoteSupplyChainTestQueryValue(fixture.buyerCustomer.ID) +
		"&tab=communications&account_id=" + buyerAccountID +
		"&session_id=" + quoteSupplyChainTestQueryValue(fixture.buyerHub.ConversationID) +
		"&message_id=" + conciseTestUintString(uint64(fixture.buyerHub.ID)) +
		"&author_id=" + quoteSupplyChainTestQueryValue(fixture.buyerHub.SenderID)
	sellerEvidenceURL := "https://work.example.com/#/customer360/list?id=" + quoteSupplyChainTestQueryValue(fixture.sellerCustomer.ID) +
		"&tab=communications&account_id=" + sellerAccountID +
		"&session_id=" + quoteSupplyChainTestQueryValue(fixture.sellerHub.ConversationID) +
		"&message_id=" + conciseTestUintString(uint64(fixture.sellerHub.ID)) +
		"&author_id=" + quoteSupplyChainTestQueryValue(fixture.sellerHub.SenderID)
	buyerConversationURL := "https://work.example.com/#/messageHub/list?account_id=" + buyerAccountID +
		"&conversation_id=" + quoteSupplyChainTestQueryValue(fixture.buyerHub.ConversationID) +
		"&sender_id=" + quoteSupplyChainTestQueryValue(fixture.buyerHub.SenderID)
	sellerConversationURL := "https://work.example.com/#/messageHub/list?account_id=" + sellerAccountID +
		"&conversation_id=" + quoteSupplyChainTestQueryValue(fixture.sellerHub.ConversationID) +
		"&sender_id=" + quoteSupplyChainTestQueryValue(fixture.sellerHub.SenderID)
	for _, expected := range []string{
		"买方", "客户：买方客户", "渠道：企业微信", "账号：买方账号", "需求清单：",
		"标题：抖音信息流投放", "规格：高清", "数量：1", "价格：报价", "时间：2026-12-20至2026-12-28",
		"地点：上海（线下）",
		"卖方", "客户：卖方客户", "账号：卖方账号", "服务清单：", "标题：抖音信息流投放承接",
		"6000", "8000", "7000", "2026-12-28", "上海",
		detailURL, buyerEvidenceURL, sellerEvidenceURL, buyerConversationURL, sellerConversationURL,
	} {
		if !strings.Contains(combined, expected) {
			t.Fatalf("concise lead missing %q in content:\n%s", expected, combined)
		}
	}
	if strings.Contains(combined, "{{") || strings.Contains(combined, "}}") {
		t.Fatal("concise lead must not retain placeholders")
	}
	if len(allBodies) == 1 {
		feishuParts, err := supplyChainNotificationPaginateMultipart(SupplyChainNotificationChannelFeishu, "供应链撮合线索", allBodies[0])
		if err != nil || len(feishuParts) != 1 {
			t.Fatalf("routine concise notification must fit one feishu page: parts=%d err=%v", len(feishuParts), err)
		}
	}
	for _, expectedURL := range []string{detailURL, buyerEvidenceURL, sellerEvidenceURL, buyerConversationURL, sellerConversationURL} {
		if !strings.HasPrefix(expectedURL, "https://") || !strings.Contains(expectedURL, "/#/") {
			t.Fatalf("link must be absolute https hash route: %s", expectedURL)
		}
		lines := 0
		for _, line := range strings.Split(combined, "\n") {
			if strings.Contains(line, expectedURL) {
				lines++
			}
		}
		if lines != 1 {
			t.Fatalf("link must stay intact on one line: url=%s lines=%d content=%s", expectedURL, lines, combined)
		}
	}
	withoutURLs := regexp.MustCompile(`https://[^\s]+`).ReplaceAllString(combined, "")
	for _, forbidden := range []string{
		fixture.buyerItem.ID, fixture.sellerItem.ID, "worker-buyer-unrelated", "worker-seller-unrelated",
		"worker-buyer-unrelated-conversation", "worker-seller-unrelated-conversation",
		fixture.buyerEvidence.ID, fixture.sellerEvidence.ID, fixture.pairID(),
		fixture.buyerCustomer.ID, fixture.sellerCustomer.ID,
		"买方无关条目", "卖方无关条目", "买方无关描述", "卖方无关描述",
		"高意向", "behavioral", "auto", "13800001111", "buyer@example.com",
		"customer_id", "item_id", "pair_id", "evidence_id", "account_id", "session_id", "message_id", "author_id",
		"条目ID", "当前版本", "角色：", "状态：", "授权通知组", "配对ID", "证据ID", "客户ID", "渠道账号ID", "来源证据", "匹配结论",
		"fit_class", "匹配说明",
		"quantity_unknown", "kind=", "billing_period", "billing_basis", "delivery_mode", "onsite_required",
		"onsite_only", "location_unknown", "principal_relation", "unknown=", "min_quantity", "max_quantity",
		"min_amount", "max_amount", "tax_included", "{", "}",
	} {
		if strings.Contains(withoutURLs, forbidden) {
			t.Fatalf("concise lead leaked forbidden text %q:\n%s", forbidden, withoutURLs)
		}
	}
}

func TestSupplyChainOutboxDispatcherConciseSinglePageAndManualFallback(t *testing.T) {
	t.Run("single page has no page marker", func(t *testing.T) {
		fixture, _ := prepareSupplyChainConciseOutbox(t, "{{ buyer_lead }}\n{{ seller_lead }}\n详情：{{ detail_url }}")
		activateSupplyChainConciseTemplateWithVariables(t,
			fixture,
			"{{ buyer_lead }}\n{{ seller_lead }}\n详情：{{ detail_url }}",
			[]SupplyChainNotificationVariableSchema{
				{Name: SupplyChainNotificationVariableBuyerLead, Type: SupplyChainNotificationVariableTypeText, Required: true, Sensitivity: SupplyChainNotificationSensitivityInternal, MinLength: 1, MaxLength: 200000},
				{Name: SupplyChainNotificationVariableSellerLead, Type: SupplyChainNotificationVariableTypeText, Required: true, Sensitivity: SupplyChainNotificationSensitivityInternal, MinLength: 1, MaxLength: 200000},
				{Name: SupplyChainNotificationDispatchVariableDetailURL, Type: SupplyChainNotificationVariableTypeLink, Required: true, Sensitivity: SupplyChainNotificationSensitivityInternal, MinLength: 1, MaxLength: 512},
			})
		sender := &supplyChainDispatcherSenderStub{}
		dispatcher := NewSupplyChainOutboxDispatcher(fixture.dispatcherConfig(sender, &supplyChainWorkerVisibilityStub{deny: true}, fixture.now.Add(time.Minute)))
		report, err := dispatcher.RunOnce(fixture.context(), fixture.tenantID)
		if err != nil || report.Sent != 1 || len(sender.requests) != 1 {
			t.Fatalf("single page concise dispatch: report=%+v err=%v requests=%d", report, err, len(sender.requests))
		}
		request := sender.requests[0]
		if request.PartCount != 1 || request.PartIndex != 1 || request.Title != "供应链撮合线索" || strings.Contains(request.Title, "页）") {
			t.Fatalf("single page title must stay static without page marker: %+v", request)
		}
	})
	t.Run("manual evidence keeps only customer tab and falls back conversation", func(t *testing.T) {
		fixture, deliveries := prepareSupplyChainConciseOutbox(t, "")
		if err := fixture.db.WithContext(fixture.ctx).Model(&model.SupplyChainItemEvidence{}).
			Where("tenant_id = ? AND id = ?", fixture.tenantID, fixture.buyerEvidence.ID).
			Updates(map[string]any{
				"source_type": "manual", "system_message_id": 0, "external_event_id": "",
				"conversation_id": "", "author_id": "manual-author", "supported_field": "title",
				"quote_reference": "手工录入需求",
			}).Error; err != nil {
			t.Fatal(err)
		}
		sender := &supplyChainDispatcherSenderStub{}
		dispatcher := NewSupplyChainOutboxDispatcher(fixture.dispatcherConfig(sender, &supplyChainWorkerVisibilityStub{deny: true}, fixture.now.Add(time.Minute)))
		report, err := dispatcher.RunOnce(fixture.context(), fixture.tenantID)
		if err != nil || report.Sent != 1 || len(sender.requests) == 0 {
			var histories []model.SupplyChainOutboxDeliveryHistory
			_ = fixture.db.WithContext(fixture.ctx).Where("tenant_id = ?", fixture.tenantID).Find(&histories).Error
			t.Fatalf("manual evidence concise dispatch: report=%+v err=%v requests=%d histories=%+v", report, err, len(sender.requests), histories)
		}
		var recipient model.SupplyChainNotificationRecipient
		if err := fixture.db.WithContext(fixture.ctx).Where("tenant_id = ? AND id = ?", fixture.tenantID, deliveries[0].RecipientID).First(&recipient).Error; err != nil {
			t.Fatal(err)
		}
		detailURL := "https://work.example.com/#/supply-chain/notifications/" + recipient.NotificationID + "/recipients/" + conciseTestUintString(recipient.ID)
		manualEvidenceURL := "https://work.example.com/#/customer360/list?id=" + quoteSupplyChainTestQueryValue(fixture.buyerCustomer.ID) + "&tab=communications"
		combined := ""
		for _, request := range sender.requests {
			combined += request.Title + "\n" + request.Body + "\n"
		}
		if !strings.Contains(combined, manualEvidenceURL) {
			t.Fatalf("manual evidence link missing %q in:\n%s", manualEvidenceURL, combined)
		}
		if strings.Contains(combined, manualEvidenceURL+"&") {
			t.Fatalf("manual evidence link must not include conversation params: %s", combined)
		}
		expectedBuyerConversationFallback := "买方会话：" + detailURL
		if !strings.Contains(combined, expectedBuyerConversationFallback) {
			t.Fatalf("manual conversation link must fall back to detail url %q in:\n%s", expectedBuyerConversationFallback, combined)
		}
	})
}

func TestSupplyChainNotificationConciseLinkEscapesQueryAndFallsBack(t *testing.T) {
	t.Setenv("FRONTEND_URL", "https://work.example.com")
	SetGlobalForTest(nil)
	t.Cleanup(func() { SetGlobalForTest(nil) })
	ctx := context.Background()
	detailLink := "https://work.example.com/#/supply-chain/notifications/event-1/recipients/1"
	evidence := []model.SupplyChainItemEvidence{{
		SourceType: "system_message", ChannelAccountID: "acc&id=1", ConversationID: "conv/1?x=2",
		SystemMessageID: 77, AuthorID: "author a",
	}}
	link := supplyChainNotificationEvidenceLink(ctx, "cust&x=1", evidence, detailLink, SupplyChainNotificationVariableBuyerEvidenceURL)
	if !validSupplyChainNotificationFullLeadLinkForVariable(SupplyChainNotificationVariableBuyerEvidenceURL, link) {
		t.Fatalf("escaped evidence link must be valid: %s", link)
	}
	rawQuery := link[strings.Index(link, "?")+1:]
	values, err := url.ParseQuery(rawQuery)
	if err != nil {
		t.Fatalf("parse escaped evidence query: %v", err)
	}
	expectedQuery := map[string]string{
		"id": "cust&x=1", "tab": "communications", "account_id": "acc&id=1",
		"session_id": "conv/1?x=2", "message_id": "77", "author_id": "author a",
	}
	for key, expected := range expectedQuery {
		if values.Get(key) != expected {
			t.Fatalf("evidence query %s=%q want %q url=%s", key, values.Get(key), expected, link)
		}
	}
	conversationLink := supplyChainNotificationConversationLink(ctx, evidence, detailLink, SupplyChainNotificationVariableBuyerConversationURL)
	if !validSupplyChainNotificationFullLeadLinkForVariable(SupplyChainNotificationVariableBuyerConversationURL, conversationLink) {
		t.Fatalf("escaped conversation link must be valid: %s", conversationLink)
	}
	conversationQuery, err := url.ParseQuery(conversationLink[strings.Index(conversationLink, "?")+1:])
	if err != nil {
		t.Fatalf("parse escaped conversation query: %v", err)
	}
	for key, expected := range map[string]string{"account_id": "acc&id=1", "conversation_id": "conv/1?x=2", "sender_id": "author a"} {
		if conversationQuery.Get(key) != expected {
			t.Fatalf("conversation query %s=%q want %q url=%s", key, conversationQuery.Get(key), expected, conversationLink)
		}
	}
	manual := []model.SupplyChainItemEvidence{{SourceType: "manual", AuthorID: "manual-author"}}
	manualLink := supplyChainNotificationEvidenceLink(ctx, "cust-manual", manual, detailLink, SupplyChainNotificationVariableBuyerEvidenceURL)
	expectedManual := "https://work.example.com/#/customer360/list?id=cust-manual&tab=communications"
	if manualLink != expectedManual {
		t.Fatalf("manual evidence link mismatch: got %q want %q", manualLink, expectedManual)
	}
	if fallback := supplyChainNotificationConversationLink(ctx, manual, detailLink, SupplyChainNotificationVariableBuyerConversationURL); fallback != detailLink {
		t.Fatalf("manual conversation link must fall back to detail: got %q", fallback)
	}
	if fallback := supplyChainNotificationEvidenceLink(ctx, "cust-empty", nil, detailLink, SupplyChainNotificationVariableBuyerEvidenceURL); fallback != detailLink {
		t.Fatalf("missing evidence link must fall back to detail: got %q", fallback)
	}
	unsafe := []model.SupplyChainItemEvidence{{
		SourceType: "system_message", ChannelAccountID: "acc", ConversationID: "conv", SystemMessageID: 1, AuthorID: "author",
	}}
	if fallback := supplyChainNotificationEvidenceLink(ctx, "cust&token=leak", unsafe, detailLink, SupplyChainNotificationVariableBuyerEvidenceURL); fallback != detailLink {
		t.Fatalf("unsafe escaped query must fall back to detail: got %q", fallback)
	}
	primary := []model.SupplyChainItemEvidence{
		{SourceType: "manual", AuthorID: "manual-author"},
		{SourceType: "external_event", ChannelAccountID: "acc-2", ConversationID: "conv-2", ExternalEventID: "ext-2", AuthorID: "author-2"},
	}
	primaryLink := supplyChainNotificationEvidenceLink(ctx, "cust-primary", primary, detailLink, SupplyChainNotificationVariableBuyerEvidenceURL)
	if !strings.Contains(primaryLink, "account_id=acc-2") || !strings.Contains(primaryLink, "message_id=ext-2") {
		t.Fatalf("system/external evidence must be preferred over manual: %s", primaryLink)
	}
}

func TestSupplyChainCompactLeadHumanizesStructuredFields(t *testing.T) {
	lead := supplyChainFormatCompactLead(
		"买方",
		&model.Customer{Name: "买方客户"},
		nil,
		"需求清单",
		model.SupplyChainItemRevision{
			Title:                "抖音信息流投放",
			SpecificationsJSON:   `{"raw":"高清","region":"上海","empty":"","quantity_unknown":true}`,
			QuantityDeliveryJSON: `{"quantity":"20","unit":"位达人","quantity_unknown":true}`,
			PriceJSON:            `{"kind":"budget","amount":"260","currency":"CNY","unit":"元","billing_period":"hour","billing_basis":"hour","tax_included":"unknown","raw":""}`,
			TimeWindowJSON:       `{"raw":"下个月","unknown":true}`,
			LocationRemoteJSON:   `{"location":"上海浦东","delivery_mode":"onsite_required","location_unknown":false}`,
			ConstraintsJSON:      `{"preferences":["周末"],"attributes":["美业"],"hard_constraints":["必须上海"],"principal_relation":"self","quantity_unknown":true,"location_unknown":true}`,
		},
	)
	for _, expected := range []string{
		"客户：买方客户", "规格：高清", "region：上海", "数量：20位达人", "价格：预算260元/小时",
		"时间：下个月", "地点：上海浦东（线下）", "约束：周末、美业、必须上海",
	} {
		if !strings.Contains(lead, expected) {
			t.Fatalf("compact lead missing %q:\n%s", expected, lead)
		}
	}
	for _, forbidden := range []string{
		"quantity_unknown", "kind", "billing_period", "billing_basis", "tax_included",
		"delivery_mode", "onsite_required", "location_unknown", "principal_relation",
		"unknown=", "=", "{", "}",
	} {
		if strings.Contains(lead, forbidden) {
			t.Fatalf("compact lead leaked %q:\n%s", forbidden, lead)
		}
	}
}

func TestSupplyChainCompactFieldFormattersHumanizeVariants(t *testing.T) {
	for _, test := range []struct {
		name string
		got  string
		want string
	}{
		{"quote range", supplyChainCompactFormatPrice(`{"kind":"quote","min_amount":"6000","max_amount":"8000","currency":"CNY","unit":"项目","billing_period":"project"}`), "报价最低6000元，最高8000元/项目"},
		{"budget amount month", supplyChainCompactFormatPrice(`{"kind":"budget","amount":"18000","currency":"CNY","unit":"元","billing_period":"month"}`), "预算18000元/月"},
		{"negotiables", supplyChainCompactFormatPrice(`{"kind":"negotiable"}`), "面议"},
		{"free", supplyChainCompactFormatPrice(`{"kind":"free"}`), "免费"},
		{"unknown price omitted", supplyChainCompactFormatPrice(`{"kind":"unknown"}`), ""},
		{"quantity range", supplyChainCompactFormatQuantity(`{"min_quantity":"20","max_quantity":"30","unit":"位达人"}`), "20-30位达人"},
		{"quantity folded", supplyChainCompactFormatQuantity(`{"min_quantity":"20","max_quantity":"20","unit":"位达人"}`), "20位达人"},
		{"quantity unknown only", supplyChainCompactFormatQuantity(`{"quantity_unknown":true}`), ""},
		{"location onsite only", supplyChainCompactFormatLocationRemote(`{"location":"上海浦东","delivery_mode":"onsite_only"}`), "上海浦东（线下）"},
		{"location remote allowed", supplyChainCompactFormatLocationRemote(`{"location":"上海浦东","delivery_mode":"remote_allowed"}`), "上海浦东（可线上）"},
		{"location remote only", supplyChainCompactFormatLocationRemote(`{"location":"上海浦东","delivery_mode":"remote_only"}`), "上海浦东（仅线上）"},
		{"location unknown mode omitted", supplyChainCompactFormatLocationRemote(`{"location":"上海浦东","delivery_mode":"unknown"}`), "上海浦东"},
		{"time unknown only", supplyChainCompactFormatTimeWindow(`{"unknown":true}`), ""},
		{"constraints raw fallback", supplyChainCompactFormatConstraints(`{"raw":"周末交付"}`), "周末交付"},
		{"generic flatten skips flags", supplyChainCompactRawFallback(`{"location":"上海","quantity_unknown":true,"kind":"budget","principal_relation":"self"}`), "地点：上海"},
	} {
		if test.got != test.want {
			t.Fatalf("%s: got %q want %q", test.name, test.got, test.want)
		}
	}
}

func TestSupplyChainConciseLongContentPaginatesWithoutBreakingLinks(t *testing.T) {
	longText := strings.Repeat("超长需求内容", 40)
	revision := model.SupplyChainItemRevision{
		Title:                longText,
		SpecificationsJSON:   `{"raw":"` + longText + `"}`,
		QuantityDeliveryJSON: `{"min_quantity":"20","max_quantity":"30","unit":"位达人"}`,
		PriceJSON:            `{"raw":"` + longText + `"}`,
		TimeWindowJSON:       `{"raw":"` + longText + `"}`,
		LocationRemoteJSON:   `{"location":"上海浦东","delivery_mode":"remote_allowed"}`,
		ConstraintsJSON:      `{"hard_constraints":["` + longText + `"]}`,
	}
	buyerLead := supplyChainFormatCompactLead("买方", &model.Customer{Name: longText}, nil, "需求清单", revision)
	sellerLead := supplyChainFormatCompactLead("卖方", &model.Customer{Name: longText}, nil, "服务清单", revision)
	detailURL := "https://work.example.com/#/supply-chain/notifications/" + strings.Repeat("e", 80) + "/recipients/123"
	buyerEvidenceURL := "https://work.example.com/#/customer360/list?id=" + strings.Repeat("b", 40) + "&tab=communications&account_id=" + strings.Repeat("1", 20) + "&session_id=" + strings.Repeat("c", 40) + "&message_id=" + strings.Repeat("2", 20) + "&author_id=" + strings.Repeat("a", 40)
	sellerEvidenceURL := "https://work.example.com/#/customer360/list?id=" + strings.Repeat("s", 40) + "&tab=communications&account_id=" + strings.Repeat("3", 20) + "&session_id=" + strings.Repeat("d", 40) + "&message_id=" + strings.Repeat("4", 20) + "&author_id=" + strings.Repeat("z", 40)
	buyerConversationURL := "https://work.example.com/#/messageHub/list?account_id=" + strings.Repeat("1", 20) + "&conversation_id=" + strings.Repeat("c", 40) + "&sender_id=" + strings.Repeat("a", 40)
	sellerConversationURL := "https://work.example.com/#/messageHub/list?account_id=" + strings.Repeat("3", 20) + "&conversation_id=" + strings.Repeat("d", 40) + "&sender_id=" + strings.Repeat("z", 40)
	urls := []string{detailURL, buyerEvidenceURL, sellerEvidenceURL, buyerConversationURL, sellerConversationURL}
	body := buyerLead + "\n" + sellerLead + "\n详情：" + detailURL + "\n买方证据：" + buyerEvidenceURL +
		"\n卖方证据：" + sellerEvidenceURL + "\n买方会话：" + buyerConversationURL + "\n卖方会话：" + sellerConversationURL
	if !strings.Contains(body, "…") {
		t.Fatalf("truncated compact content must keep ellipsis: %s", body)
	}
	for _, channel := range []SupplyChainNotificationTemplateChannel{SupplyChainNotificationChannelWeCom, SupplyChainNotificationChannelFeishu} {
		parts, err := supplyChainNotificationPaginateMultipart(channel, "供应链撮合线索", body)
		if err != nil {
			t.Fatalf("paginate long concise content for %s: %v", channel, err)
		}
		if len(parts) < 2 || len(parts) > supplyChainNotificationMultipartMaxPages {
			t.Fatalf("long concise content must split safely for %s: parts=%d", channel, len(parts))
		}
		runeLimit, byteLimit, _ := supplyChainNotificationMultipartBudget(channel)
		combined := ""
		for _, part := range parts {
			content := part.Title + "\n" + part.Body
			if utf8.RuneCountInString(content) > runeLimit || (byteLimit > 0 && len(content) > byteLimit) {
				t.Fatalf("long concise part exceeds %s budget: runes=%d bytes=%d", channel, utf8.RuneCountInString(content), len(content))
			}
			combined += part.Title + "\n" + part.Body + "\n"
		}
		for _, expectedURL := range urls {
			lines := 0
			for _, line := range strings.Split(combined, "\n") {
				if strings.Contains(line, expectedURL) {
					lines++
				}
			}
			if lines != 1 {
				t.Fatalf("long concise link must stay intact for %s: url=%s lines=%d", channel, expectedURL, lines)
			}
		}
	}
}

func quoteSupplyChainTestQueryValue(value string) string {
	return url.QueryEscape(value)
}

func conciseTestUintString(value uint64) string {
	return strconv.FormatUint(value, 10)
}
