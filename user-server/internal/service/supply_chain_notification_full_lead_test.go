package service

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/repository"
)

func supplyChainFullLeadTemplateVariables() []SupplyChainNotificationVariableSchema {
	return []SupplyChainNotificationVariableSchema{
		{Name: SupplyChainNotificationDispatchVariableDetailURL, Type: SupplyChainNotificationVariableTypeLink, Required: true, Sensitivity: SupplyChainNotificationSensitivityInternal, MinLength: 1, MaxLength: 512},
		{Name: SupplyChainNotificationVariableBuyerProfile, Type: SupplyChainNotificationVariableTypeText, Required: true, Sensitivity: SupplyChainNotificationSensitivityInternal, MinLength: 1, MaxLength: 200000},
		{Name: SupplyChainNotificationVariableBuyerItems, Type: SupplyChainNotificationVariableTypeText, Required: true, Sensitivity: SupplyChainNotificationSensitivityInternal, MinLength: 1, MaxLength: 200000},
		{Name: SupplyChainNotificationVariableSellerProfile, Type: SupplyChainNotificationVariableTypeText, Required: true, Sensitivity: SupplyChainNotificationSensitivityInternal, MinLength: 1, MaxLength: 200000},
		{Name: SupplyChainNotificationVariableSellerItems, Type: SupplyChainNotificationVariableTypeText, Required: true, Sensitivity: SupplyChainNotificationSensitivityInternal, MinLength: 1, MaxLength: 200000},
		{Name: SupplyChainNotificationVariableMatchSummary, Type: SupplyChainNotificationVariableTypeText, Required: true, Sensitivity: SupplyChainNotificationSensitivityInternal, MinLength: 1, MaxLength: 200000},
	}
}

func supplyChainFullLeadTemplateBody(extra string) string {
	body := "供应链撮合线索\n需求方画像：\n{{ buyer_profile }}\n需求清单：\n{{ buyer_items }}\n服务方画像：\n{{ seller_profile }}\n服务清单：\n{{ seller_items }}\n{{ match_summary }}\n详情链接：{{ detail_url }}"
	if extra != "" {
		body += "\n" + extra
	}
	return body
}

func activateSupplyChainFullLeadTemplate(t *testing.T, fixture *supplyChainRuntimeFixture, extraBody string) {
	t.Helper()
	raw, err := json.Marshal(supplyChainFullLeadTemplateVariables())
	if err != nil {
		t.Fatal(err)
	}
	result := fixture.db.WithContext(fixture.ctx).Model(&model.SupplyChainNotificationTemplateRevision{}).
		Where("tenant_id = ? AND template_key = ? AND version = ?", fixture.tenantID, "wecom", 1).
		Updates(map[string]any{
			"title": "供应链撮合线索", "body": supplyChainFullLeadTemplateBody(extraBody),
			"variable_schema_json": string(raw), "sensitivity_policy": "full_lead", "render_mode": "multipart",
		})
	if result.Error != nil || result.RowsAffected != 1 {
		t.Fatalf("activate full lead template: rows=%d err=%v", result.RowsAffected, result.Error)
	}
}

func supplyChainAddExtraContentItem(
	t *testing.T,
	fixture *supplyChainRuntimeFixture,
	side string,
	itemID string,
	title string,
	description string,
) {
	t.Helper()
	var customerID string
	var accountID string
	if side == model.SupplyChainRoleBuyer {
		customerID = fixture.buyerCustomer.ID
		accountID = fixture.buyerAccountID
	} else {
		customerID = fixture.sellerCustomer.ID
		accountID = fixture.sellerAccountID
	}
	hub := model.MessageHub{
		TenantID: fixture.tenantID, GroupCode: "wechat", AccountID: accountID,
		ConversationID: itemID + "-conversation", MsgID: itemID + "-message",
		Direction: "inbound", Status: "received", MsgType: "text",
		SenderID: itemID + "-author", SenderName: "消息发送者", Content: "补充内容",
		Visibility: "private", SentAt: fixture.now, OccurredAt: &fixture.now, TraceID: itemID + "-trace",
	}
	fixture.create(&hub)
	item := model.SupplyChainItem{
		ID: itemID, TenantID: fixture.tenantID, CustomerID: customerID, Role: side,
		SourceAccountID: accountID, PrincipalType: "self", Status: model.SupplyChainStatusActive, CurrentRevision: 1,
	}
	fixture.create(&item)
	revision := model.SupplyChainItemRevision{
		TenantID: fixture.tenantID, ItemID: itemID, Revision: 1,
		Title: title, ProductServiceType: "扩展服务类型", Description: description,
		SpecificationsJSON:   `{"z":"最后","a":{"b":"内层"},"arr":["x","y"]}`,
		QuantityDeliveryJSON: `{"raw":"每月10条"}`,
		PriceJSON:            `{"raw":"预算12000元","currency":"CNY"}`,
		TimeWindowJSON:       `{"raw":"2027年1月"}`,
		LocationRemoteJSON:   `{"raw":"杭州"}`,
		ConstraintsJSON:      `{"raw":"周末交付"}`,
	}
	fixture.create(&revision)
	evidence := model.SupplyChainItemEvidence{
		ID: itemID + "-evidence", TenantID: fixture.tenantID, ItemID: itemID, ItemRevision: 1,
		SourceType: "system_message", ChannelAccountID: accountID,
		ConversationID: hub.ConversationID, SystemMessageID: uint64(hub.ID),
		ExternalEventID: "hub:" + hub.MsgID, AuthorID: hub.SenderID, SupportedField: "title",
		QuoteReference: title + "原话摘录", ContentHash: itemID + "-hash", OccurredAt: fixture.now,
	}
	fixture.create(&evidence)
}

func TestSupplyChainNotificationTemplateFullLeadPolicyAndMultipartPagination(t *testing.T) {
	validVariables := supplyChainFullLeadTemplateVariables()
	template := SupplyChainNotificationTemplate{
		TenantID: 71, Channel: SupplyChainNotificationChannelWeCom, Version: 1,
		Title: "供应链撮合线索", Body: supplyChainFullLeadTemplateBody(""),
		Variables: validVariables, SensitivityPolicy: SupplyChainNotificationSensitivityPolicyFullLead,
		RenderMode: SupplyChainNotificationRenderModeMultipart,
	}
	if err := validateSupplyChainNotificationRuntimeTemplate(template, "full_lead"); err != nil {
		t.Fatalf("full_lead template must validate: %v", err)
	}
	safeTaskTemplate := template
	safeTaskTemplate.SensitivityPolicy = SupplyChainNotificationSensitivityPolicySafeTask
	if err := validateSupplyChainNotificationRuntimeTemplate(safeTaskTemplate, "safe_task"); !errors.Is(err, ErrSupplyChainNotificationTemplateInvalidSchema) {
		t.Fatalf("safe_task with full content variable must fail closed, got %v", err)
	}
	if err := validateSupplyChainNotificationRuntimeTemplate(SupplyChainNotificationTemplate{
		TenantID: 71, Channel: SupplyChainNotificationChannelWeCom, Version: 1, Title: "完整画像",
		Body: "{{ buyer_profile }}",
		Variables: []SupplyChainNotificationVariableSchema{
			{Name: SupplyChainNotificationVariableBuyerProfile, Type: SupplyChainNotificationVariableTypeText, Required: true, Sensitivity: SupplyChainNotificationSensitivityInternal, MinLength: 1, MaxLength: 100000},
		},
	}, "full_lead"); err != nil {
		t.Fatalf("full_lead with full content variable must validate: %v", err)
	}
	if err := validateSupplyChainNotificationRuntimeTemplate(SupplyChainNotificationTemplate{
		TenantID: 71, Channel: SupplyChainNotificationChannelWeCom, Version: 1, Title: "标题",
		Body: "旧摘要 {{ buyer_summary }} {{ detail_url }}",
		Variables: []SupplyChainNotificationVariableSchema{
			{Name: "buyer_summary", Type: SupplyChainNotificationVariableTypeText, Required: true, Sensitivity: SupplyChainNotificationSensitivityInternal, MinLength: 1, MaxLength: 1000},
			{Name: "detail_url", Type: SupplyChainNotificationVariableTypeLink, Required: true, Sensitivity: SupplyChainNotificationSensitivityInternal, MinLength: 1, MaxLength: 512},
		},
	}, "internal"); !errors.Is(err, ErrSupplyChainNotificationTemplateInvalidSchema) {
		t.Fatalf("unknown policy must fail closed, got %v", err)
	}
	registry := NewSupplyChainNotificationTemplateRegistry()
	if err := registry.CreateVersion(template); err != nil {
		t.Fatalf("create full_lead template: %v", err)
	}
	if err := registry.PublishVersion(71, SupplyChainNotificationChannelWeCom, 1); err != nil {
		t.Fatal(err)
	}
	longLines := make([]string, 0, 80)
	for index := 0; index < 80; index++ {
		longLines = append(longLines, "字段"+string(rune('A'+index%26))+"="+strings.Repeat("内容", 20))
	}
	longBody := strings.Join(longLines, "\n") + "\n完整详情链接：https://work.example.com/#/supply-chain/notifications/event-parts/recipients/1"
	longTemplate := template
	longTemplate.Body = "{{ buyer_profile }}\n{{ buyer_items }}\n{{ seller_profile }}\n{{ seller_items }}\n{{ match_summary }}\n{{ detail_url }}\n" + strings.Repeat("补充说明内容", 160) + "\n" + longBody
	registryLong := NewSupplyChainNotificationTemplateRegistry()
	if err := registryLong.CreateVersion(longTemplate); err != nil {
		t.Fatalf("create long template: %v", err)
	}
	if err := registryLong.PublishVersion(71, SupplyChainNotificationChannelWeCom, 1); err != nil {
		t.Fatal(err)
	}
	fields := []SupplyChainNotificationFieldValue{
		{Name: SupplyChainNotificationDispatchVariableDetailURL, Value: "https://work.example.com/#/supply-chain/notifications/event-parts/recipients/1", Sensitivity: SupplyChainNotificationSensitivityInternal, Authorized: true},
		{Name: SupplyChainNotificationVariableBuyerProfile, Value: "买方画像", Sensitivity: SupplyChainNotificationSensitivityInternal, Authorized: true},
		{Name: SupplyChainNotificationVariableBuyerItems, Value: "需求条目", Sensitivity: SupplyChainNotificationSensitivityInternal, Authorized: true},
		{Name: SupplyChainNotificationVariableSellerProfile, Value: "卖方画像", Sensitivity: SupplyChainNotificationSensitivityInternal, Authorized: true},
		{Name: SupplyChainNotificationVariableSellerItems, Value: "服务条目", Sensitivity: SupplyChainNotificationSensitivityInternal, Authorized: true},
		{Name: SupplyChainNotificationVariableMatchSummary, Value: "匹配结论", Sensitivity: SupplyChainNotificationSensitivityInternal, Authorized: true},
	}
	rendered, err := registryLong.PreviewVersion(71, SupplyChainNotificationChannelWeCom, 1, SupplyChainNotificationSafeViewModel{
		TenantID: 71, NotificationID: "n-parts", EventID: "event-parts", Fields: fields,
	})
	if err != nil {
		t.Fatalf("render multipart template: %v", err)
	}
	if rendered.RenderMode != SupplyChainNotificationRenderModeMultipart || len(rendered.Parts) < 2 {
		t.Fatalf("expected multipart parts, got %+v", rendered)
	}
	combined := rendered.Title + "\n" + rendered.Body
	for _, part := range rendered.Parts {
		if part.Total != uint(len(rendered.Parts)) || part.Index == 0 || part.Index > part.Total {
			t.Fatalf("part indexes invalid: %+v", part)
		}
		content := part.Title + "\n" + part.Body
		if utf8.RuneCountInString(content) > 900 || len(content) > 1800 {
			t.Fatalf("wecom part exceeds budget: runes=%d bytes=%d", utf8.RuneCountInString(content), len(content))
		}
		if part.Total > 1 && !strings.Contains(part.Title, "页）") {
			t.Fatalf("part title missing marker: %q", part.Title)
		}
	}
	if !containsAllPartsFragment(rendered.Parts, "https://work.example.com/#/supply-chain/notifications/event-parts/recipients/1") {
		t.Fatal("full url must not be truncated across parts")
	}
	for _, line := range longLines {
		if !strings.Contains(combined, line) {
			t.Fatalf("multipart content lost line %q", line)
		}
	}
	tooLong := template
	tooLong.Body = "{{ buyer_profile }} {{ buyer_items }} {{ seller_profile }} {{ seller_items }} {{ match_summary }} {{ detail_url }}\n" + strings.Repeat("超长内容", 5000)
	registryTooLong := NewSupplyChainNotificationTemplateRegistry()
	if err := registryTooLong.CreateVersion(tooLong); err != nil {
		t.Fatalf("create too long template: %v", err)
	}
	if err := registryTooLong.PublishVersion(71, SupplyChainNotificationChannelWeCom, 1); err != nil {
		t.Fatal(err)
	}
	if _, err := registryTooLong.PreviewVersion(71, SupplyChainNotificationChannelWeCom, 1, SupplyChainNotificationSafeViewModel{
		TenantID: 71, NotificationID: "n-too-long", EventID: "event-too-long", Fields: fields,
	}); !errors.Is(err, ErrSupplyChainNotificationBodyTooLong) {
		t.Fatalf("multipart over 20 pages must fail closed, got %v", err)
	}
	relativeViewModel := SupplyChainNotificationSafeViewModel{
		TenantID: 71, NotificationID: "n-relative", EventID: "event-relative",
		Fields: append([]SupplyChainNotificationFieldValue(nil), fields...),
	}
	relativeViewModel.Fields[0].Value = "/supply-chain/notifications/event-relative/recipients/1"
	if _, err := registry.PreviewVersion(71, SupplyChainNotificationChannelWeCom, 1, relativeViewModel); !errors.Is(err, ErrSupplyChainNotificationLinkInvalid) {
		t.Fatalf("full_lead relative detail url must fail closed, got %v", err)
	}
	if _, err := RenderSupplyChainNotificationTemplate(mustSupplyChainNotificationSnapshot(t, registry, 71, SupplyChainNotificationChannelWeCom), SupplyChainNotificationSafeViewModel{
		TenantID: 71, NotificationID: "n-ok", EventID: "event-ok", Fields: fields,
	}); err != nil {
		t.Fatalf("short full_lead template must render: %v", err)
	}
}

func containsAllPartsFragment(parts []SupplyChainNotificationRenderedPart, fragment string) bool {
	for _, part := range parts {
		if strings.Contains(part.Title+"\n"+part.Body, fragment) {
			return true
		}
	}
	return false
}

func prepareSupplyChainFullLeadOutbox(t *testing.T, extra string) (*supplyChainRuntimeFixture, []model.SupplyChainOutboxDelivery) {
	t.Helper()
	t.Setenv("FRONTEND_URL", "https://work.example.com/")
	SetGlobalForTest(nil)
	t.Cleanup(func() { SetGlobalForTest(nil) })
	fixture := newSupplyChainAutoOwnerOutboxFixture(t)
	activateSupplyChainFullLeadTemplate(t, fixture, extra)
	if err := fixture.db.WithContext(fixture.ctx).Model(&model.Customer{}).
		Where("tenant_id = ? AND id = ?", fixture.tenantID, fixture.buyerCustomer.ID).
		Updates(map[string]any{
			"phone": "13800001111", "email": "buyer@example.com", "wechat_open_id": "wx-buyer-open",
			"douyin_open_id": "dy-buyer-open", "feishu_open_id": "fs-buyer-open", "telegram_username": "tg_buyer",
			"business_type": "本地生活", "requirement_category": "信息流投放",
		}).Error; err != nil {
		t.Fatal(err)
	}
	if err := fixture.db.WithContext(fixture.ctx).Model(&model.Customer{}).
		Where("tenant_id = ? AND id = ?", fixture.tenantID, fixture.sellerCustomer.ID).
		Updates(map[string]any{
			"phone": "13900002222", "email": "seller@example.com", "we_com_external_id": "wecom-seller-ext",
			"douyin_open_id": "dy-seller-open", "requirement_category": "投流服务",
		}).Error; err != nil {
		t.Fatal(err)
	}
	fixture.create(&model.CustomerTag{ID: "full-tag-buyer", TenantID: fixture.tenantID, Name: "高意向", Category: model.TagCategoryBehavioral, Source: model.TagSourceAuto})
	fixture.create(&model.CustomerTagAssignment{
		TenantID: fixture.tenantID, ID: "full-tag-assignment-buyer", CustomerID: fixture.buyerCustomer.ID,
		Tag: "高意向", Category: "behavioral", Source: "auto", Sources: map[string]model.CRMTagSource{},
	})
	deliveries := fixture.publishPendingOutboxDeliveries(t, 1)
	supplyChainAddExtraContentItem(t, fixture, model.SupplyChainRoleBuyer, "worker-buyer-item-2", "买方第二需求", "买方扩展需求描述")
	supplyChainAddExtraContentItem(t, fixture, model.SupplyChainRoleSeller, "worker-seller-item-2", "卖方第二服务", "卖方扩展服务描述")
	if err := fixture.db.WithContext(fixture.ctx).Model(&model.SupplyChainMatchPair{}).
		Where("tenant_id = ? AND id = ?", fixture.tenantID, fixture.pairID()).
		Updates(map[string]any{"fit_class": "fit", "qualification_json": `{"hard":"pass","score":88}`, "price_reason": "预算与报价匹配"}).Error; err != nil {
		t.Fatal(err)
	}
	return fixture, deliveries
}

func TestSupplyChainOutboxDispatcherFullLeadSendsCompleteMultipartNotification(t *testing.T) {
	fixture, deliveries := prepareSupplyChainFullLeadOutbox(t, "完整通知补充说明")
	sender := &supplyChainDispatcherSenderStub{}
	now := fixture.now.Add(time.Minute)
	dispatcher := NewSupplyChainOutboxDispatcher(fixture.dispatcherConfig(sender, &supplyChainWorkerVisibilityStub{deny: true}, now))
	report, err := dispatcher.RunOnce(fixture.context(), fixture.tenantID)
	if err != nil {
		t.Fatalf("dispatch full lead: %v", err)
	}
	if len(sender.requests) < 2 {
		t.Fatalf("full lead content must be delivered in multiple parts, requests=%d report=%+v", len(sender.requests), report)
	}
	if report.Sent != 1 || report.Denied != 0 || report.Failed != 0 {
		t.Fatalf("unexpected report: %+v", report)
	}
	var allTitles, allBodies []string
	expectedPartCount := uint(len(sender.requests))
	for index, request := range sender.requests {
		if request.PartIndex != uint(index+1) || request.PartCount != expectedPartCount {
			t.Fatalf("parts must be sent sequentially: index=%d request=%+v", index, request)
		}
		if request.Channel != SupplyChainNotificationChannelWeCom || request.IdempotencyKey == "" ||
			!strings.HasPrefix(request.IdempotencyKey, deliveries[0].IdempotencyKey+":part:") {
			t.Fatalf("part request must bind idempotency key: %+v", request)
		}
		content := request.Title + "\n" + request.Body
		if utf8.RuneCountInString(content) > 900 || len(content) > 1800 {
			t.Fatalf("wecom part must respect rune and byte budgets: runes=%d bytes=%d", utf8.RuneCountInString(content), len(content))
		}
		allTitles = append(allTitles, request.Title)
		allBodies = append(allBodies, request.Body)
	}
	combined := strings.Join(allTitles, "\n") + "\n" + strings.Join(allBodies, "\n")
	for _, expected := range []string{
		"需求方（买方）", "买方客户", "13800001111", "buyer@example.com", "wx-buyer-open",
		"dy-buyer-open", "fs-buyer-open", "本地生活", "信息流投放", "高意向（分类=behavioral，来源=auto）",
		"买方账号", "需求清单", "抖音信息流投放", "买方第二需求", "a.b=内层", "arr[0]=x", "z=最后",
		"预算12000元", "2027年1月", "杭州", "周末交付", "买方第二需求原话摘录", "system_message",
		"服务方（卖方）", "卖方客户", "13900002222", "seller@example.com", "wecom-seller-ext",
		"卖方账号", "服务清单", "抖音信息流投放承接", "卖方第二服务", "卖方第二服务原话摘录",
		"匹配结论", "fit", "hard=pass", "score=88", "预算与报价匹配", fixture.scope.ID, "匹配数量：1",
		"https://work.example.com/#/supply-chain/notifications/",
	} {
		if !strings.Contains(combined, expected) {
			t.Fatalf("full lead notification missing %q in content:\n%s", expected, combined)
		}
	}
	if strings.Contains(combined, "{{") || strings.Contains(combined, "}}") {
		t.Fatal("rendered full lead notification must not retain placeholders")
	}
	var parts []model.SupplyChainOutboxDeliveryPart
	if err := fixture.db.WithContext(fixture.ctx).Where("tenant_id = ? AND delivery_id = ?", fixture.tenantID, deliveries[0].ID).
		Order("part_index ASC").Find(&parts).Error; err != nil {
		t.Fatal(err)
	}
	if len(parts) != len(sender.requests) {
		t.Fatalf("expected %d persisted parts, got %d", len(sender.requests), len(parts))
	}
	for index, part := range parts {
		if part.PartIndex != uint(index+1) || part.Status != "sent" || part.AttemptCount != 1 ||
			part.ContentHash == "" || len(part.ContentHash) != 64 || part.ContentRuneLength == 0 || part.ContentByteLength == 0 ||
			part.TemplateVersion != 1 || part.RenderMode != "multipart" || part.ClaimToken != "" || part.LeaseUntil != nil {
			t.Fatalf("persisted part metadata invalid: %+v", part)
		}
		if strings.Contains(part.ContentHash, "买方客户") || strings.Contains(part.ContentHash, "13800001111") {
			t.Fatal("part metadata must not store plaintext content")
		}
	}
	var delivery model.SupplyChainOutboxDelivery
	if err := fixture.db.WithContext(fixture.ctx).Where("tenant_id = ? AND id = ?", fixture.tenantID, deliveries[0].ID).First(&delivery).Error; err != nil {
		t.Fatal(err)
	}
	if delivery.Status != "sent" || delivery.ClaimToken != "" || delivery.LeaseUntil != nil {
		t.Fatalf("parent delivery must aggregate sent: %+v", delivery)
	}
	var event model.SupplyChainNotificationEvent
	var recipient model.SupplyChainNotificationRecipient
	if err := fixture.db.WithContext(fixture.ctx).Where("tenant_id = ? AND id = ?", fixture.tenantID, deliveries[0].RecipientID).First(&recipient).Error; err != nil {
		t.Fatal(err)
	}
	if err := fixture.db.WithContext(fixture.ctx).Where("tenant_id = ? AND id = ?", fixture.tenantID, recipient.NotificationID).First(&event).Error; err != nil {
		t.Fatal(err)
	}
	if event.Status != "sent" {
		t.Fatalf("event must aggregate sent, got %q", event.Status)
	}
	var histories []model.SupplyChainOutboxDeliveryHistory
	if err := fixture.db.WithContext(fixture.ctx).Where("tenant_id = ? AND delivery_id = ?", fixture.tenantID, deliveries[0].ID).
		Order("part_index ASC").Find(&histories).Error; err != nil {
		t.Fatal(err)
	}
	if len(histories) != len(parts) {
		t.Fatalf("expected one history per part, got %d", len(histories))
	}
	for _, history := range histories {
		if history.PartIndex == 0 || history.NextStatus != "sent" || history.Outcome != string(SupplyChainDeliveryOutcomeAccepted) ||
			strings.Contains(history.Reason, "买方客户") {
			t.Fatalf("part history invalid or leaked plaintext: %+v", history)
		}
	}
	second, err := dispatcher.RunOnce(fixture.context(), fixture.tenantID)
	if err != nil || second.Listed != 0 || len(sender.requests) != int(expectedPartCount) {
		t.Fatalf("sent multipart delivery must not replay: report=%+v err=%v requests=%d", second, err, len(sender.requests))
	}
}

func TestSupplyChainOutboxDispatcherFullLeadFailsClosedWithoutFrontendURLOrACL(t *testing.T) {
	t.Run("missing frontend url", func(t *testing.T) {
		t.Setenv("FRONTEND_URL", "")
		SetGlobalForTest(nil)
		t.Cleanup(func() { SetGlobalForTest(nil) })
		fixture := newSupplyChainAutoOwnerOutboxFixture(t)
		activateSupplyChainFullLeadTemplate(t, fixture, "")
		fixture.publishPendingOutboxDeliveries(t, 1)
		sender := &supplyChainDispatcherSenderStub{}
		dispatcher := NewSupplyChainOutboxDispatcher(fixture.dispatcherConfig(sender, &supplyChainWorkerVisibilityStub{}, fixture.now.Add(time.Minute)))
		report, err := dispatcher.RunOnce(fixture.context(), fixture.tenantID)
		if err != nil || report.Denied != 1 || len(sender.requests) != 0 {
			t.Fatalf("missing frontend URL must deny full lead: report=%+v err=%v requests=%d", report, err, len(sender.requests))
		}
		for _, delivery := range fixture.outboxDeliveries(t) {
			if delivery.Status != "failed" || delivery.FailureCode != SupplyChainDeliveryFailurePermanent {
				t.Fatalf("missing URL denial must fail terminal: %+v", delivery)
			}
		}
	})
	t.Run("visibility denied", func(t *testing.T) {
		t.Setenv("FRONTEND_URL", "https://work.example.com/")
		SetGlobalForTest(nil)
		t.Cleanup(func() { SetGlobalForTest(nil) })
		fixture := newSupplyChainLegacyGroupRuntimeFixture(t)
		activateSupplyChainFullLeadTemplate(t, fixture, "")
		fixture.publishPendingOutbox(t)
		sender := &supplyChainDispatcherSenderStub{}
		dispatcher := NewSupplyChainOutboxDispatcher(fixture.dispatcherConfig(sender, &supplyChainWorkerVisibilityStub{deny: true}, fixture.now.Add(time.Minute)))
		report, err := dispatcher.RunOnce(fixture.context(), fixture.tenantID)
		if err != nil || report.Denied != 2 || report.Sent != 0 || len(sender.requests) != 0 {
			t.Fatalf("denied visibility must block full lead: report=%+v err=%v requests=%d", report, err, len(sender.requests))
		}
	})
	t.Run("recalled source", func(t *testing.T) {
		t.Setenv("FRONTEND_URL", "https://work.example.com/")
		SetGlobalForTest(nil)
		t.Cleanup(func() { SetGlobalForTest(nil) })
		fixture := newSupplyChainAutoOwnerOutboxFixture(t)
		activateSupplyChainFullLeadTemplate(t, fixture, "")
		fixture.publishPendingOutboxDeliveries(t, 1)
		if err := fixture.db.WithContext(fixture.ctx).Model(&model.MessageHub{}).
			Where("tenant_id = ? AND id = ?", fixture.tenantID, fixture.buyerHub.ID).
			Update("recalled_at", fixture.now).Error; err != nil {
			t.Fatal(err)
		}
		sender := &supplyChainDispatcherSenderStub{}
		dispatcher := NewSupplyChainOutboxDispatcher(fixture.dispatcherConfig(sender, &supplyChainWorkerVisibilityStub{}, fixture.now.Add(time.Minute)))
		report, err := dispatcher.RunOnce(fixture.context(), fixture.tenantID)
		if err != nil || report.Denied != 1 || len(sender.requests) != 0 {
			t.Fatalf("recalled source must deny full lead: report=%+v err=%v requests=%d", report, err, len(sender.requests))
		}
	})
}

func TestSupplyChainOutboxDispatcherMultipartRetriesInOrderAndDoesNotResendSentParts(t *testing.T) {
	fixture, _ := prepareSupplyChainFullLeadOutbox(t, strings.Repeat("顺序分页内容", 120))
	attemptsByPart := map[uint]int{}
	sender := &supplyChainDispatcherSenderStub{send: func(request SupplyChainOutboxSendRequest) (SupplyChainOutboxSendResult, error) {
		attemptsByPart[request.PartIndex]++
		if request.PartIndex == 2 && attemptsByPart[2] == 1 {
			return SupplyChainOutboxSendResult{Outcome: SupplyChainDeliveryOutcomeFailedRetryable, Reason: "synthetic_retryable"}, nil
		}
		return SupplyChainOutboxSendResult{Outcome: SupplyChainDeliveryOutcomeAccepted}, nil
	}}
	now := fixture.now.Add(time.Minute)
	dispatcher := NewSupplyChainOutboxDispatcher(fixture.dispatcherConfig(sender, &supplyChainWorkerVisibilityStub{}, now))
	report, err := dispatcher.RunOnce(fixture.context(), fixture.tenantID)
	if err != nil || report.Retried != 1 || report.Sent != 0 {
		t.Fatalf("retryable part must keep delivery pending: report=%+v err=%v", report, err)
	}
	if len(sender.requests) != 2 || sender.requests[0].PartIndex != 1 || sender.requests[1].PartIndex != 2 {
		t.Fatalf("must stop after retryable part: requests=%+v", sender.requests)
	}
	var deliveries []model.SupplyChainOutboxDelivery
	if err := fixture.db.WithContext(fixture.ctx).Where("tenant_id = ?", fixture.tenantID).Find(&deliveries).Error; err != nil {
		t.Fatal(err)
	}
	if len(deliveries) != 1 || deliveries[0].Status != "pending" || deliveries[0].NextAttemptAt == nil || !deliveries[0].NextAttemptAt.After(now) {
		t.Fatalf("parent retry schedule invalid: %+v", deliveries)
	}
	var parts []model.SupplyChainOutboxDeliveryPart
	if err := fixture.db.WithContext(fixture.ctx).Where("tenant_id = ? AND delivery_id = ?", fixture.tenantID, deliveries[0].ID).
		Order("part_index ASC").Find(&parts).Error; err != nil {
		t.Fatal(err)
	}
	if len(parts) < 3 || parts[0].Status != "sent" || parts[1].Status != "pending" || parts[1].AttemptCount != 1 ||
		parts[2].Status != "pending" || parts[2].AttemptCount != 0 {
		t.Fatalf("part states after retryable part invalid: %+v", parts)
	}
	early := NewSupplyChainOutboxDispatcher(fixture.dispatcherConfig(sender, &supplyChainWorkerVisibilityStub{}, now.Add(10*time.Second)))
	earlyReport, err := early.RunOnce(fixture.context(), fixture.tenantID)
	if err != nil || earlyReport.Listed != 0 || len(sender.requests) != 2 {
		t.Fatalf("retry not due must not send: report=%+v err=%v requests=%d", earlyReport, err, len(sender.requests))
	}
	due := NewSupplyChainOutboxDispatcher(fixture.dispatcherConfig(sender, &supplyChainWorkerVisibilityStub{}, now.Add(2*time.Minute)))
	dueReport, err := due.RunOnce(fixture.context(), fixture.tenantID)
	if err != nil || dueReport.Sent != 1 || len(sender.requests) != len(parts)+1 {
		t.Fatalf("due retry must finish remaining parts: report=%+v err=%v requests=%d", dueReport, err, len(sender.requests))
	}
	part1Requests := 0
	part2Requests := 0
	for _, request := range sender.requests {
		if request.PartIndex == 1 {
			part1Requests++
		}
		if request.PartIndex == 2 {
			part2Requests++
		}
	}
	if part1Requests != 1 || part2Requests != 2 {
		t.Fatalf("sent part must not resend and retried part must get new attempt: part1=%d part2=%d", part1Requests, part2Requests)
	}
	for _, part := range parts {
		var stored model.SupplyChainOutboxDeliveryPart
		if err := fixture.db.WithContext(fixture.ctx).Where("tenant_id = ? AND id = ?", fixture.tenantID, part.ID).First(&stored).Error; err != nil {
			t.Fatal(err)
		}
		if stored.Status != "sent" || stored.ClaimToken != "" || stored.LeaseUntil != nil {
			t.Fatalf("all parts must finish sent: %+v", stored)
		}
	}
}

func TestSupplyChainOutboxDispatcherMultipartUnknownBlocksLaterPartsAndSupportsManualReconciliation(t *testing.T) {
	fixture, _ := prepareSupplyChainFullLeadOutbox(t, strings.Repeat("未知结果阻断内容", 120))
	sender := &supplyChainDispatcherSenderStub{send: func(request SupplyChainOutboxSendRequest) (SupplyChainOutboxSendResult, error) {
		if request.PartIndex == 2 {
			return SupplyChainOutboxSendResult{Outcome: SupplyChainDeliveryOutcomeTimeout, Reason: "synthetic_timeout"}, nil
		}
		return SupplyChainOutboxSendResult{Outcome: SupplyChainDeliveryOutcomeAccepted}, nil
	}}
	now := fixture.now.Add(time.Minute)
	dispatcher := NewSupplyChainOutboxDispatcher(fixture.dispatcherConfig(sender, &supplyChainWorkerVisibilityStub{}, now))
	report, err := dispatcher.RunOnce(fixture.context(), fixture.tenantID)
	if err != nil || report.Unknown != 0 || len(sender.requests) != 2 {
		t.Fatalf("unknown part must stop later parts: report=%+v err=%v requests=%d", report, err, len(sender.requests))
	}
	var deliveries []model.SupplyChainOutboxDelivery
	if err := fixture.db.WithContext(fixture.ctx).Where("tenant_id = ?", fixture.tenantID).Find(&deliveries).Error; err != nil {
		t.Fatal(err)
	}
	if len(deliveries) != 1 {
		t.Fatalf("expected one delivery, got %d", len(deliveries))
	}
	var parts []model.SupplyChainOutboxDeliveryPart
	if err := fixture.db.WithContext(fixture.ctx).Where("tenant_id = ? AND delivery_id = ?", fixture.tenantID, deliveries[0].ID).
		Order("part_index ASC").Find(&parts).Error; err != nil {
		t.Fatal(err)
	}
	if len(parts) < 3 || parts[0].Status != "sent" || parts[1].Status != "unknown" || parts[2].Status != "pending" || parts[2].AttemptCount != 0 {
		t.Fatalf("unknown part must block later parts: %+v", parts)
	}
	second, err := dispatcher.RunOnce(fixture.context(), fixture.tenantID)
	if err != nil || len(sender.requests) != 2 || second.Sent != 0 {
		t.Fatalf("unknown predecessor must not auto replay later parts: second=%+v err=%v requests=%d", second, err, len(sender.requests))
	}
	sender.send = func(SupplyChainOutboxSendRequest) (SupplyChainOutboxSendResult, error) {
		return SupplyChainOutboxSendResult{Outcome: SupplyChainDeliveryOutcomeAccepted}, nil
	}
	outboxService := NewSupplyChainOutboxDeliveryService(repository.NewSupplyChainOutboxDeliveryRepositoryWithDB(fixture.db))
	resolved, history, err := outboxService.ManuallyResolveUnknown(fixture.context(), SupplyChainOutboxManualResolutionRequest{
		TenantID: fixture.tenantID, DeliveryID: deliveries[0].ID, ActorUserID: fixture.admin.ID,
		NextStatus: "delivered", Reason: "provider receipt verified", VerificationReference: "receipt://multipart-part-2",
		Now: now.Add(time.Minute),
	})
	if err != nil {
		t.Fatalf("manual resolution for unknown part: %v", err)
	}
	if resolved.Status != "pending" || history == nil || history.Outcome != "manual-delivered" || history.PartIndex != 2 {
		t.Fatalf("manual delivered must resume pending later parts: delivery=%+v history=%+v", resolved, history)
	}
	resume := NewSupplyChainOutboxDispatcher(fixture.dispatcherConfig(sender, &supplyChainWorkerVisibilityStub{}, now.Add(2*time.Minute)))
	resumed, err := resume.RunOnce(fixture.context(), fixture.tenantID)
	if err != nil || resumed.Sent != 1 || len(sender.requests) != len(parts) {
		t.Fatalf("manual resolution must allow remaining parts: report=%+v err=%v requests=%d parts=%d", resumed, err, len(sender.requests), len(parts))
	}
	for _, request := range sender.requests[2:] {
		if request.PartIndex <= 2 || request.PartCount != uint(len(parts)) {
			t.Fatalf("only remaining pending parts must send after manual reconciliation: %+v", request)
		}
	}
	if err := fixture.db.WithContext(fixture.ctx).Where("tenant_id = ? AND id = ?", fixture.tenantID, deliveries[0].ID).First(&deliveries[0]).Error; err != nil {
		t.Fatal(err)
	}
	if deliveries[0].Status != "sent" {
		t.Fatalf("parent must aggregate sent after remaining part, got %q", deliveries[0].Status)
	}
}

func TestSupplyChainOutboxDispatcherFullLeadConcurrentWorkersSendEachPartOnce(t *testing.T) {
	fixture, deliveries := prepareSupplyChainFullLeadOutbox(t, strings.Repeat("并发分页内容", 120))
	sender := &supplyChainConcurrentSender{}
	now := fixture.now.Add(time.Minute)
	config := fixture.dispatcherConfig(sender, &supplyChainWorkerVisibilityStub{}, now)
	dispatcherA := NewSupplyChainOutboxDispatcher(config)
	dispatcherB := NewSupplyChainOutboxDispatcher(config)
	reports := make([]SupplyChainOutboxDispatchReport, 2)
	errs := make([]error, 2)
	done := make(chan struct{}, 2)
	for index, dispatcher := range []*SupplyChainOutboxDispatcher{dispatcherA, dispatcherB} {
		go func(slot int, current *SupplyChainOutboxDispatcher) {
			reports[slot], errs[slot] = current.RunOnce(fixture.context(), fixture.tenantID)
			done <- struct{}{}
		}(index, dispatcher)
	}
	<-done
	<-done
	for index, runErr := range errs {
		if runErr != nil {
			t.Fatalf("concurrent dispatcher %d failed: %v", index, runErr)
		}
	}
	var parts []model.SupplyChainOutboxDeliveryPart
	if err := fixture.db.WithContext(fixture.ctx).Where("tenant_id = ? AND delivery_id = ?", fixture.tenantID, deliveries[0].ID).
		Order("part_index ASC").Find(&parts).Error; err != nil {
		t.Fatal(err)
	}
	if len(parts) < 2 {
		t.Fatalf("expected multipart delivery, got %d parts", len(parts))
	}
	if len(sender.requests) != len(parts) {
		t.Fatalf("concurrent workers must send each part once: requests=%d parts=%d reports=%+v", len(sender.requests), len(parts), reports)
	}
	seen := make(map[uint]bool)
	for _, request := range sender.requests {
		if seen[request.PartIndex] {
			t.Fatalf("part %d sent more than once", request.PartIndex)
		}
		seen[request.PartIndex] = true
	}
	for _, part := range parts {
		if part.Status != "sent" || part.AttemptCount != 1 || part.ClaimToken != "" || part.LeaseUntil != nil {
			t.Fatalf("concurrently sent part invalid: %+v", part)
		}
	}
}
