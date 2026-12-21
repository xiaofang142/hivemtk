package service

import (
	"encoding/json"
	"errors"
	"reflect"
	"strings"
	"testing"
)

func supplyChainNotificationTemplateFixture(version uint32) SupplyChainNotificationTemplate {
	return SupplyChainNotificationTemplate{
		TenantID: 71,
		Channel:  SupplyChainNotificationChannelFeishu,
		Version:  version,
		Title:    "有一条新的供需线索待处理 V{{ version_tag }}",
		Body:     "有一条新的供需线索待处理，账号 {{ account_name }}，请登录 {{ detail_url }} 处理。",
		Variables: []SupplyChainNotificationVariableSchema{
			{Name: "version_tag", Type: SupplyChainNotificationVariableTypeString, Required: true, Sensitivity: SupplyChainNotificationSensitivityPublic, MinLength: 1, MaxLength: 8},
			{Name: "account_name", Type: SupplyChainNotificationVariableTypeString, Required: true, Sensitivity: SupplyChainNotificationSensitivityInternal, MinLength: 1, MaxLength: 32},
			{Name: "detail_url", Type: SupplyChainNotificationVariableTypeLink, Required: true, Sensitivity: SupplyChainNotificationSensitivityInternal, MinLength: 1, MaxLength: 256},
		},
	}
}

func supplyChainNotificationTemplateViewModel(versionTag string) SupplyChainNotificationSafeViewModel {
	return SupplyChainNotificationSafeViewModel{
		TenantID:       71,
		NotificationID: "notice-1",
		EventID:        "event-1",
		Fields: []SupplyChainNotificationFieldValue{
			{Name: "version_tag", Value: versionTag, Sensitivity: SupplyChainNotificationSensitivityPublic, Authorized: true},
			{Name: "account_name", Value: "账号甲", Sensitivity: SupplyChainNotificationSensitivityInternal, Authorized: true},
			{Name: "detail_url", Value: "/supply-chain/leads/lead-1", Sensitivity: SupplyChainNotificationSensitivityInternal, Authorized: true},
		},
	}
}

func TestSupplyChainNotificationTemplateRegistryPublishFreezeAndRollback(t *testing.T) {
	registry := NewSupplyChainNotificationTemplateRegistry()
	if err := registry.CreateVersion(supplyChainNotificationTemplateFixture(1)); err != nil {
		t.Fatalf("创建 V1 模板应成功，得到 %v", err)
	}
	v2 := supplyChainNotificationTemplateFixture(2)
	v2.Title = "有一条新的供需线索待处理 V2-{{ version_tag }}"
	if err := registry.CreateVersion(v2); err != nil {
		t.Fatalf("创建 V2 模板应成功，得到 %v", err)
	}
	if err := registry.PublishVersion(71, SupplyChainNotificationChannelFeishu, 1); err != nil {
		t.Fatalf("发布 V1 应成功，得到 %v", err)
	}
	v1Snapshot, err := registry.SnapshotActive(71, SupplyChainNotificationChannelFeishu)
	if err != nil {
		t.Fatalf("应冻结当前 V1 快照，得到 %v", err)
	}
	if v1Snapshot.Version != 1 {
		t.Fatalf("冻结快照应引用 V1，得到 %d", v1Snapshot.Version)
	}
	if err := registry.PublishVersion(71, SupplyChainNotificationChannelFeishu, 2); err != nil {
		t.Fatalf("发布 V2 应成功，得到 %v", err)
	}
	v2Snapshot, err := registry.SnapshotActive(71, SupplyChainNotificationChannelFeishu)
	if err != nil {
		t.Fatalf("应冻结当前 V2 快照，得到 %v", err)
	}
	if v2Snapshot.Version != 2 {
		t.Fatalf("冻结快照应引用 V2，得到 %d", v2Snapshot.Version)
	}
	if err := registry.RollbackVersion(71, SupplyChainNotificationChannelFeishu, 1); err != nil {
		t.Fatalf("回滚到 V1 应成功，得到 %v", err)
	}
	rolledBackSnapshot, err := registry.SnapshotActive(71, SupplyChainNotificationChannelFeishu)
	if err != nil || rolledBackSnapshot.Version != 1 {
		t.Fatalf("回滚后新快照应使用 V1，得到 %d 错误 %v", rolledBackSnapshot.Version, err)
	}
	oldRendered, err := registry.RenderNotification(v1Snapshot, supplyChainNotificationTemplateViewModel("一"))
	if err != nil {
		t.Fatalf("旧通知按 V1 快照渲染不应受回滚影响，得到 %v", err)
	}
	if oldRendered.TemplateVersion != 1 || !strings.Contains(oldRendered.Title, "V一") || !strings.Contains(oldRendered.Body, "账号甲") {
		t.Fatalf("旧通知应保持 V1 渲染结果，得到 %#v", oldRendered)
	}
	newRendered, err := registry.RenderNotification(v2Snapshot, supplyChainNotificationTemplateViewModel("二"))
	if err != nil {
		t.Fatalf("V2 已建通知应保持 V2 渲染结果，得到 %v", err)
	}
	if newRendered.TemplateVersion != 2 || !strings.Contains(newRendered.Title, "V2-二") {
		t.Fatalf("V2 通知应保持 V2 渲染结果，得到 %#v", newRendered)
	}
	records := registry.ReleaseRecords()
	if len(records) != 3 {
		t.Fatalf("应记录发布、发布、回滚共 3 条审计，得到 %#v", records)
	}
	wantActions := []SupplyChainNotificationTemplateReleaseAction{
		SupplyChainNotificationTemplateReleasePublish,
		SupplyChainNotificationTemplateReleasePublish,
		SupplyChainNotificationTemplateReleaseRollback,
	}
	if records[0].Action != wantActions[0] || records[1].Action != wantActions[1] || records[2].Action != wantActions[2] ||
		records[1].FromVersion != 1 || records[1].ToVersion != 2 || records[2].FromVersion != 2 || records[2].ToVersion != 1 {
		t.Fatalf("发布回滚审计应保留前后版本，得到 %#v", records)
	}
	records[0].ToVersion = 99
	if registry.ReleaseRecords()[0].ToVersion != 1 {
		t.Fatalf("审计记录返回副本不得被外部修改")
	}
	if err := registry.RollbackVersion(71, SupplyChainNotificationChannelFeishu, 3); !errors.Is(err, ErrSupplyChainNotificationTemplateUnknownVersion) {
		t.Fatalf("回滚到不存在版本应失败关闭，得到 %v", err)
	}
	if err := registry.PublishVersion(71, SupplyChainNotificationChannelFeishu, 9); !errors.Is(err, ErrSupplyChainNotificationTemplateUnknownVersion) {
		t.Fatalf("发布不存在版本应失败关闭，得到 %v", err)
	}
}

func TestSupplyChainNotificationTemplateSchemaValidationAndChannels(t *testing.T) {
	registry := NewSupplyChainNotificationTemplateRegistry()
	if err := registry.CreateVersion(supplyChainNotificationTemplateFixture(1)); err != nil {
		t.Fatalf("合法模板创建应成功，得到 %v", err)
	}
	if err := registry.CreateVersion(supplyChainNotificationTemplateFixture(1)); !errors.Is(err, ErrSupplyChainNotificationTemplateDuplicateVersion) {
		t.Fatalf("重复版本应拒绝，得到 %v", err)
	}
	unknownChannel := supplyChainNotificationTemplateFixture(2)
	unknownChannel.Channel = "sms"
	if err := registry.CreateVersion(unknownChannel); !errors.Is(err, ErrSupplyChainNotificationTemplateUnknownChannel) {
		t.Fatalf("未知渠道应失败关闭，得到 %v", err)
	}
	invalidSchema := supplyChainNotificationTemplateFixture(3)
	invalidSchema.Variables[0].Type = "object"
	if err := registry.CreateVersion(invalidSchema); !errors.Is(err, ErrSupplyChainNotificationTemplateInvalidSchema) {
		t.Fatalf("未知变量类型应拒绝，得到 %v", err)
	}
	invalidLength := supplyChainNotificationTemplateFixture(4)
	invalidLength.Variables[0].MinLength = 9
	invalidLength.Variables[0].MaxLength = 8
	if err := registry.CreateVersion(invalidLength); !errors.Is(err, ErrSupplyChainNotificationTemplateInvalidSchema) {
		t.Fatalf("长度区间非法应拒绝，得到 %v", err)
	}
	undeclared := supplyChainNotificationTemplateFixture(5)
	undeclared.Body += "{{ hidden_customer }}"
	if err := registry.CreateVersion(undeclared); !errors.Is(err, ErrSupplyChainNotificationTemplateInvalidSchema) {
		t.Fatalf("未声明占位符应拒绝，得到 %v", err)
	}
	invalidSensitivity := supplyChainNotificationTemplateFixture(6)
	invalidSensitivity.Variables[0].Sensitivity = "top"
	if err := registry.CreateVersion(invalidSensitivity); !errors.Is(err, ErrSupplyChainNotificationTemplateInvalidSchema) {
		t.Fatalf("未知敏感等级应拒绝，得到 %v", err)
	}
	externalSensitive := supplyChainNotificationTemplateFixture(7)
	externalSensitive.Variables[1].Sensitivity = SupplyChainNotificationSensitivitySensitive
	if err := registry.CreateVersion(externalSensitive); !errors.Is(err, ErrSupplyChainNotificationTemplateSensitiveVariableForbidden) {
		t.Fatalf("外部渠道模板不得引用敏感变量，得到 %v", err)
	}
	inAppSensitive := supplyChainNotificationTemplateFixture(8)
	inAppSensitive.Channel = SupplyChainNotificationChannelInApp
	inAppSensitive.Variables[1].Sensitivity = SupplyChainNotificationSensitivitySensitive
	if err := registry.CreateVersion(inAppSensitive); err != nil {
		t.Fatalf("站内渠道模板允许敏感变量，得到 %v", err)
	}
	malformed := supplyChainNotificationTemplateFixture(9)
	malformed.Body += " {{ broken"
	if err := registry.CreateVersion(malformed); !errors.Is(err, ErrSupplyChainNotificationTemplateInvalidSchema) {
		t.Fatalf("残缺占位符应拒绝，得到 %v", err)
	}
	tokenField := supplyChainNotificationTemplateFixture(10)
	tokenField.Body = "访问 {{ access_token }}"
	tokenField.Variables[1].Name = "access_token"
	tokenField.Title = "通知"
	if err := registry.CreateVersion(tokenField); !errors.Is(err, ErrSupplyChainNotificationTemplateInvalidSchema) {
		t.Fatalf("模板变量不得声明令牌字段，得到 %v", err)
	}
}

func TestSupplyChainNotificationTemplateRenderFailClosed(t *testing.T) {
	registry := NewSupplyChainNotificationTemplateRegistry()
	if err := registry.CreateVersion(supplyChainNotificationTemplateFixture(1)); err != nil {
		t.Fatalf("创建模板失败 %v", err)
	}
	if err := registry.PublishVersion(71, SupplyChainNotificationChannelFeishu, 1); err != nil {
		t.Fatalf("发布模板失败 %v", err)
	}
	missingViewModel := supplyChainNotificationTemplateViewModel("一")
	missingViewModel.Fields = missingViewModel.Fields[:1]
	rendered, err := registry.PreviewVersion(71, SupplyChainNotificationChannelFeishu, 1, missingViewModel)
	if !errors.Is(err, ErrSupplyChainNotificationVariableMissing) {
		t.Fatalf("缺少必填变量应失败关闭，得到 %v", err)
	}
	assertSupplyChainNotificationRenderEmpty(t, "缺少变量", rendered)
	if !strings.Contains(err.Error(), "version=1") || strings.Contains(err.Error(), "账号甲") {
		t.Fatalf("错误应记录模板版本且不泄露部分正文，得到 %v", err)
	}
	unauthorized := supplyChainNotificationTemplateViewModel("一")
	unauthorized.Fields[1].Authorized = false
	rendered, err = registry.PreviewVersion(71, SupplyChainNotificationChannelFeishu, 1, unauthorized)
	if !errors.Is(err, ErrSupplyChainNotificationVariableUnauthorized) {
		t.Fatalf("未授权字段应失败关闭，得到 %v", err)
	}
	assertSupplyChainNotificationRenderEmpty(t, "未授权字段", rendered)
	unauthorizedExtra := supplyChainNotificationTemplateViewModel("一")
	unauthorizedExtra.Fields = append(unauthorizedExtra.Fields, SupplyChainNotificationFieldValue{Name: "buyer_price", Value: "999", Sensitivity: SupplyChainNotificationSensitivitySensitive, Authorized: false})
	rendered, err = registry.PreviewVersion(71, SupplyChainNotificationChannelFeishu, 1, unauthorizedExtra)
	if !errors.Is(err, ErrSupplyChainNotificationVariableUnauthorized) {
		t.Fatalf("视图模型含未授权字段应整体拒绝，得到 %v", err)
	}
	assertSupplyChainNotificationRenderEmpty(t, "视图模型含未授权字段", rendered)
	wrongTenant := supplyChainNotificationTemplateViewModel("一")
	wrongTenant.TenantID = 72
	rendered, err = registry.PreviewVersion(71, SupplyChainNotificationChannelFeishu, 1, wrongTenant)
	if !errors.Is(err, ErrSupplyChainNotificationViewModelInvalid) {
		t.Fatalf("跨租户视图模型应拒绝，得到 %v", err)
	}
	assertSupplyChainNotificationRenderEmpty(t, "跨租户", rendered)
	wrongSensitivity := supplyChainNotificationTemplateViewModel("一")
	wrongSensitivity.Fields[1].Sensitivity = SupplyChainNotificationSensitivityPublic
	rendered, err = registry.PreviewVersion(71, SupplyChainNotificationChannelFeishu, 1, wrongSensitivity)
	if !errors.Is(err, ErrSupplyChainNotificationVariableUnauthorized) {
		t.Fatalf("变量敏感等级不匹配应拒绝，得到 %v", err)
	}
	assertSupplyChainNotificationRenderEmpty(t, "敏感等级不匹配", rendered)
	invalidIntegerSchema := SupplyChainNotificationTemplate{
		TenantID: 71,
		Channel:  SupplyChainNotificationChannelWeCom,
		Version:  1,
		Title:    "线索数量 {{ lead_count }}",
		Body:     "待处理 {{ lead_count }} 条，请登录 {{ detail_url }}",
		Variables: []SupplyChainNotificationVariableSchema{
			{Name: "lead_count", Type: SupplyChainNotificationVariableTypeInteger, Required: true, Sensitivity: SupplyChainNotificationSensitivityPublic, MinLength: 1, MaxLength: 4},
			{Name: "detail_url", Type: SupplyChainNotificationVariableTypeLink, Required: true, Sensitivity: SupplyChainNotificationSensitivityInternal, MinLength: 1, MaxLength: 256},
		},
	}
	if err := registry.CreateVersion(invalidIntegerSchema); err != nil {
		t.Fatalf("创建整数模板失败 %v", err)
	}
	if err := registry.PublishVersion(71, SupplyChainNotificationChannelWeCom, 1); err != nil {
		t.Fatalf("发布整数模板失败 %v", err)
	}
	integerViewModel := SupplyChainNotificationSafeViewModel{
		TenantID:       71,
		NotificationID: "notice-2",
		EventID:        "event-2",
		Fields: []SupplyChainNotificationFieldValue{
			{Name: "lead_count", Value: "十二", Sensitivity: SupplyChainNotificationSensitivityPublic, Authorized: true},
			{Name: "detail_url", Value: "/supply-chain/leads/lead-2", Sensitivity: SupplyChainNotificationSensitivityInternal, Authorized: true},
		},
	}
	rendered, err = registry.PreviewVersion(71, SupplyChainNotificationChannelWeCom, 1, integerViewModel)
	if !errors.Is(err, ErrSupplyChainNotificationVariableTypeMismatch) {
		t.Fatalf("整数类型不匹配应失败关闭，得到 %v", err)
	}
	assertSupplyChainNotificationRenderEmpty(t, "整数类型不匹配", rendered)
	integerViewModel.Fields[0].Value = "12345"
	rendered, err = registry.PreviewVersion(71, SupplyChainNotificationChannelWeCom, 1, integerViewModel)
	if !errors.Is(err, ErrSupplyChainNotificationVariableTooLong) {
		t.Fatalf("变量超长应失败关闭，得到 %v", err)
	}
	assertSupplyChainNotificationRenderEmpty(t, "变量超长", rendered)
}

func TestSupplyChainNotificationTemplateLinkLengthTokenAndDisabled(t *testing.T) {
	registry := NewSupplyChainNotificationTemplateRegistry()
	if err := registry.CreateVersion(supplyChainNotificationTemplateFixture(1)); err != nil {
		t.Fatalf("创建模板失败 %v", err)
	}
	if err := registry.PublishVersion(71, SupplyChainNotificationChannelFeishu, 1); err != nil {
		t.Fatalf("发布模板失败 %v", err)
	}
	for _, link := range []string{
		"javascript:alert(1)",
		"http://example.com/notice",
		"//evil.example.com/notice",
		"https://example.com/notice?access_token=abc",
		"/supply-chain/leads?token=abc",
		"/supply-chain/../admin",
		"",
	} {
		viewModel := supplyChainNotificationTemplateViewModel("一")
		viewModel.Fields[2].Value = link
		rendered, err := registry.PreviewVersion(71, SupplyChainNotificationChannelFeishu, 1, viewModel)
		if err == nil {
			t.Fatalf("不合规链接 %q 应失败关闭", link)
		}
		if !errors.Is(err, ErrSupplyChainNotificationLinkInvalid) && !errors.Is(err, ErrSupplyChainNotificationVariableMissing) {
			t.Fatalf("不合规链接 %q 应返回链接或缺失错误，得到 %v", link, err)
		}
		assertSupplyChainNotificationRenderEmpty(t, "不合规链接", rendered)
	}
	tokenViewModel := supplyChainNotificationTemplateViewModel("一")
	tokenViewModel.Fields[1].Value = "Bearer secret-value"
	rendered, err := registry.PreviewVersion(71, SupplyChainNotificationChannelFeishu, 1, tokenViewModel)
	if !errors.Is(err, ErrSupplyChainNotificationTokenForbidden) {
		t.Fatalf("渲染含 bearer 令牌应失败关闭，得到 %v", err)
	}
	assertSupplyChainNotificationRenderEmpty(t, "令牌", rendered)
	if strings.Contains(err.Error(), "secret-value") {
		t.Fatalf("错误不得泄露敏感值，得到 %v", err)
	}
	httpsViewModel := supplyChainNotificationTemplateViewModel("一")
	httpsViewModel.Fields[2].Value = "https://work.example.com/supply-chain/leads/lead-1"
	if _, err := registry.PreviewVersion(71, SupplyChainNotificationChannelFeishu, 1, httpsViewModel); err != nil {
		t.Fatalf("合法 https 链接应可渲染，得到 %v", err)
	}
	longTemplate := supplyChainNotificationTemplateFixture(2)
	longTemplate.Body = "有一条新的供需线索待处理 {{ account_name }} " + strings.Repeat("长", 1001) + " {{ detail_url }}"
	longTemplate.Variables = []SupplyChainNotificationVariableSchema{
		{Name: "version_tag", Type: SupplyChainNotificationVariableTypeString, Required: false, Sensitivity: SupplyChainNotificationSensitivityPublic, MinLength: 1, MaxLength: 8},
		{Name: "account_name", Type: SupplyChainNotificationVariableTypeString, Required: true, Sensitivity: SupplyChainNotificationSensitivityInternal, MinLength: 1, MaxLength: 32},
		{Name: "detail_url", Type: SupplyChainNotificationVariableTypeLink, Required: true, Sensitivity: SupplyChainNotificationSensitivityInternal, MinLength: 1, MaxLength: 256},
	}
	if err := registry.CreateVersion(longTemplate); err != nil {
		t.Fatalf("创建超长模板应成功，长度在渲染期校验，得到 %v", err)
	}
	if err := registry.PublishVersion(71, SupplyChainNotificationChannelFeishu, 2); err != nil {
		t.Fatalf("发布超长模板应成功，得到 %v", err)
	}
	rendered, err = registry.PreviewVersion(71, SupplyChainNotificationChannelFeishu, 2, supplyChainNotificationTemplateViewModel("一"))
	if !errors.Is(err, ErrSupplyChainNotificationBodyTooLong) {
		t.Fatalf("渠道超长应失败关闭，得到 %v", err)
	}
	assertSupplyChainNotificationRenderEmpty(t, "渠道超长", rendered)
	if !strings.Contains(err.Error(), "version=2") {
		t.Fatalf("超长错误应记录模板版本，得到 %v", err)
	}
	if err := registry.DisableChannel(71, SupplyChainNotificationChannelFeishu); err != nil {
		t.Fatalf("停用渠道模板应成功，得到 %v", err)
	}
	rendered, err = registry.PreviewVersion(71, SupplyChainNotificationChannelFeishu, 1, supplyChainNotificationTemplateViewModel("一"))
	if !errors.Is(err, ErrSupplyChainNotificationTemplateDisabled) {
		t.Fatalf("模板停用后应阻止渲染，得到 %v", err)
	}
	assertSupplyChainNotificationRenderEmpty(t, "模板停用", rendered)
	if _, err := registry.SnapshotActive(71, SupplyChainNotificationChannelFeishu); !errors.Is(err, ErrSupplyChainNotificationTemplateDisabled) {
		t.Fatalf("模板停用后不得冻结新通知，得到 %v", err)
	}
	frozen, err := registry.SnapshotVersion(71, SupplyChainNotificationChannelFeishu, 1)
	if err != nil {
		t.Fatalf("创建前冻结的 V1 快照应存在，得到 %v", err)
	}
	rendered, err = registry.RenderNotification(frozen, supplyChainNotificationTemplateViewModel("一"))
	if !errors.Is(err, ErrSupplyChainNotificationTemplateDisabled) {
		t.Fatalf("模板停用后已建通知也不得继续派发敏感正文，得到 %v", err)
	}
	assertSupplyChainNotificationRenderEmpty(t, "停用后旧通知", rendered)
	unknownPreview, err := registry.PreviewVersion(71, "sms", 1, supplyChainNotificationTemplateViewModel("一"))
	if !errors.Is(err, ErrSupplyChainNotificationTemplateUnknownChannel) {
		t.Fatalf("未知渠道预览应失败关闭，得到 %v", err)
	}
	assertSupplyChainNotificationRenderEmpty(t, "未知渠道", unknownPreview)
	if err := registry.PublishVersion(71, SupplyChainNotificationChannelTelegram, 1); !errors.Is(err, ErrSupplyChainNotificationTemplateUnknownVersion) {
		t.Fatalf("未知渠道发布应失败关闭，得到 %v", err)
	}
}

func TestSupplyChainNotificationTemplateSafeViewDoesNotLeakSideFields(t *testing.T) {
	registry := NewSupplyChainNotificationTemplateRegistry()
	template := SupplyChainNotificationTemplate{
		TenantID: 71,
		Channel:  SupplyChainNotificationChannelInApp,
		Version:  1,
		Title:    "有一条新的供需线索待处理",
		Body:     "账号 {{ account_name }} 有新的待办，请登录 {{ detail_url }} 处理。",
		Variables: []SupplyChainNotificationVariableSchema{
			{Name: "account_name", Type: SupplyChainNotificationVariableTypeString, Required: true, Sensitivity: SupplyChainNotificationSensitivityInternal, MinLength: 1, MaxLength: 32},
			{Name: "detail_url", Type: SupplyChainNotificationVariableTypeLink, Required: true, Sensitivity: SupplyChainNotificationSensitivityInternal, MinLength: 1, MaxLength: 256},
		},
	}
	if err := registry.CreateVersion(template); err != nil {
		t.Fatalf("创建安全模板失败 %v", err)
	}
	if err := registry.PublishVersion(71, SupplyChainNotificationChannelInApp, 1); err != nil {
		t.Fatalf("发布安全模板失败 %v", err)
	}
	viewModel := SupplyChainNotificationSafeViewModel{
		TenantID:       71,
		NotificationID: "notice-3",
		EventID:        "event-3",
		Fields: []SupplyChainNotificationFieldValue{
			{Name: "account_name", Value: "账号甲", Sensitivity: SupplyChainNotificationSensitivityInternal, Authorized: true},
			{Name: "detail_url", Value: "/supply-chain/leads/lead-3", Sensitivity: SupplyChainNotificationSensitivityInternal, Authorized: true},
		},
	}
	rendered, err := registry.PreviewVersion(71, SupplyChainNotificationChannelInApp, 1, viewModel)
	if err != nil {
		t.Fatalf("安全视图模型应可渲染，得到 %v", err)
	}
	for _, forbidden := range []string{"对侧客户名", "细分品类", "规格", "价格", "配对数量"} {
		if strings.Contains(rendered.Title+rendered.Body, forbidden) {
			t.Fatalf("短通知不得包含未授权对侧字段 %q，得到 %#v", forbidden, rendered)
		}
	}
	if rendered.TemplateVersion != 1 || rendered.NotificationID != "notice-3" || rendered.EventID != "event-3" {
		t.Fatalf("渲染结果应保留模板版本与非授权追踪ID，得到 %#v", rendered)
	}
	first, err := RenderSupplyChainNotificationTemplate(mustSupplyChainNotificationSnapshot(t, registry, 71, SupplyChainNotificationChannelInApp), viewModel)
	if err != nil {
		t.Fatalf("纯函数渲染应成功，得到 %v", err)
	}
	second, err := RenderSupplyChainNotificationTemplate(mustSupplyChainNotificationSnapshot(t, registry, 71, SupplyChainNotificationChannelInApp), viewModel)
	if err != nil {
		t.Fatalf("重试渲染应成功，得到 %v", err)
	}
	if !reflect.DeepEqual(first, second) {
		t.Fatalf("相同快照与视图模型重试渲染应一致，得到 %#v 与 %#v", first, second)
	}
	frozen := mustSupplyChainNotificationSnapshot(t, registry, 71, SupplyChainNotificationChannelInApp)
	frozen.Body = "被篡改"
	rendered, err = RenderSupplyChainNotificationTemplate(frozen, viewModel)
	if !errors.Is(err, ErrSupplyChainNotificationTemplateInvalidSnapshot) {
		t.Fatalf("被篡改快照无法通过占位符或校验时应失败关闭，得到 %#v %v", rendered, err)
	}
}

func mustSupplyChainNotificationSnapshot(t *testing.T, registry *SupplyChainNotificationTemplateRegistry, tenantID uint, channel SupplyChainNotificationTemplateChannel) SupplyChainNotificationTemplateSnapshot {
	t.Helper()
	snapshot, err := registry.SnapshotActive(tenantID, channel)
	if err != nil {
		t.Fatalf("获取快照失败 %v", err)
	}
	return snapshot
}

func assertSupplyChainNotificationRenderEmpty(t *testing.T, label string, rendered SupplyChainNotificationRenderedNotification) {
	t.Helper()
	if !reflect.DeepEqual(rendered, SupplyChainNotificationRenderedNotification{}) {
		t.Fatalf("%s 失败关闭时不得输出部分文本，得到 %#v", label, rendered)
	}
}

func TestSupplyChainNotificationTemplate_TextVariableTypeRendersAsString(t *testing.T) {
	registry := NewSupplyChainNotificationTemplateRegistry()
	template := SupplyChainNotificationTemplate{
		TenantID: 17, Channel: SupplyChainNotificationChannelWeCom, Version: 1,
		Title: "供应链撮合线索待处理",
		Body:  "| 类型 | 明细 |\n| --- | --- |\n| 需求方（买方） | {{ buyer_summary }} |\n| 服务方（卖方） | {{ seller_summary }} |\n详情：{{ detail_url }}",
		Variables: []SupplyChainNotificationVariableSchema{
			{Name: "buyer_summary", Type: SupplyChainNotificationVariableTypeText, Required: true, Sensitivity: SupplyChainNotificationSensitivityInternal, MinLength: 1, MaxLength: 1000},
			{Name: "seller_summary", Type: SupplyChainNotificationVariableTypeText, Required: true, Sensitivity: SupplyChainNotificationSensitivityInternal, MinLength: 1, MaxLength: 1000},
			{Name: "detail_url", Type: SupplyChainNotificationVariableTypeLink, Required: true, Sensitivity: SupplyChainNotificationSensitivityInternal, MinLength: 1, MaxLength: 512},
		},
	}
	if err := registry.CreateVersion(template); err != nil {
		t.Fatalf("text variable type must be accepted: %v", err)
	}
	if err := registry.PublishVersion(17, SupplyChainNotificationChannelWeCom, 1); err != nil {
		t.Fatal(err)
	}
	snapshot, err := registry.SnapshotVersion(17, SupplyChainNotificationChannelWeCom, 1)
	if err != nil {
		t.Fatal(err)
	}
	rendered, err := RenderSupplyChainNotificationTemplate(snapshot, SupplyChainNotificationSafeViewModel{
		TenantID: 17, NotificationID: "notification-1", EventID: "event-1",
		Fields: []SupplyChainNotificationFieldValue{
			{Name: "buyer_summary", Value: "买方摘要", Sensitivity: SupplyChainNotificationSensitivityInternal, Authorized: true},
			{Name: "seller_summary", Value: "卖方摘要", Sensitivity: SupplyChainNotificationSensitivityInternal, Authorized: true},
			{Name: "detail_url", Value: "/supply-chain/notifications/notification-1/recipients/1", Sensitivity: SupplyChainNotificationSensitivityInternal, Authorized: true},
		},
	})
	if err != nil {
		t.Fatalf("text variables must render: %v", err)
	}
	if !strings.Contains(rendered.Body, "买方摘要") || !strings.Contains(rendered.Body, "卖方摘要") {
		t.Fatalf("unexpected rendered body: %s", rendered.Body)
	}
}

func TestSupplyChainNotificationTemplateVariableSchemaJSONContract(t *testing.T) {
	schema := SupplyChainNotificationVariableSchema{
		Name: "buyer_summary", Type: SupplyChainNotificationVariableTypeText, Required: true,
		Sensitivity: SupplyChainNotificationSensitivityInternal, MinLength: 3, MaxLength: 500,
	}
	raw, err := json.Marshal(schema)
	if err != nil {
		t.Fatal(err)
	}
	var keys map[string]any
	if err := json.Unmarshal(raw, &keys); err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"name", "type", "required", "sensitivity", "min_length", "max_length"} {
		if _, exists := keys[key]; !exists {
			t.Fatalf("marshaled schema missing snake_case key %q: %s", key, raw)
		}
	}
	for _, key := range []string{"Name", "Type", "Required", "Sensitivity", "MinLength", "MaxLength"} {
		if _, exists := keys[key]; exists {
			t.Fatalf("marshaled schema must not contain PascalCase key %q: %s", key, raw)
		}
	}
	var fromSnake SupplyChainNotificationVariableSchema
	if err := json.Unmarshal([]byte(`{"name":"detail_url","type":"link","required":true,"sensitivity":"internal","min_length":4,"max_length":256}`), &fromSnake); err != nil {
		t.Fatal(err)
	}
	if fromSnake != (SupplyChainNotificationVariableSchema{Name: "detail_url", Type: SupplyChainNotificationVariableTypeLink, Required: true, Sensitivity: SupplyChainNotificationSensitivityInternal, MinLength: 4, MaxLength: 256}) {
		t.Fatalf("snake_case schema decoded incorrectly: %+v", fromSnake)
	}
	var fromPascal SupplyChainNotificationVariableSchema
	if err := json.Unmarshal([]byte(`{"Name":"seller_summary","Type":"text","Required":true,"Sensitivity":"internal","MinLength":2,"MaxLength":700}`), &fromPascal); err != nil {
		t.Fatal(err)
	}
	if fromPascal != (SupplyChainNotificationVariableSchema{Name: "seller_summary", Type: SupplyChainNotificationVariableTypeText, Required: true, Sensitivity: SupplyChainNotificationSensitivityInternal, MinLength: 2, MaxLength: 700}) {
		t.Fatalf("PascalCase schema decoded incorrectly: %+v", fromPascal)
	}
	var mixed SupplyChainNotificationVariableSchema
	if err := json.Unmarshal([]byte(`{"Name":"legacy_name","name":"snake_name","MinLength":1,"min_length":9,"MaxLength":99,"max_length":99}`), &mixed); err != nil {
		t.Fatal(err)
	}
	if mixed.Name != "snake_name" || mixed.MinLength != 9 || mixed.MaxLength != 99 {
		t.Fatalf("snake_case keys must take precedence over PascalCase keys: %+v", mixed)
	}
	fieldRaw, err := json.Marshal(SupplyChainNotificationFieldValue{Name: "detail_url", Value: "/x", Sensitivity: SupplyChainNotificationSensitivityInternal, Authorized: true})
	if err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"name", "value", "sensitivity", "authorized"} {
		if !strings.Contains(string(fieldRaw), `"`+key+`"`) {
			t.Fatalf("field value JSON missing %q tag: %s", key, fieldRaw)
		}
	}
	viewRaw, err := json.Marshal(SupplyChainNotificationSafeViewModel{
		TenantID: 17, NotificationID: "n-1", EventID: "e-1",
		Fields: []SupplyChainNotificationFieldValue{{Name: "detail_url", Value: "/x", Sensitivity: SupplyChainNotificationSensitivityInternal, Authorized: true}},
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"tenant_id", "notification_id", "event_id", "fields"} {
		if !strings.Contains(string(viewRaw), `"`+key+`"`) {
			t.Fatalf("view model JSON missing %q tag: %s", key, viewRaw)
		}
	}
	renderedRaw, err := json.Marshal(SupplyChainNotificationRenderedNotification{
		TenantID: 17, Channel: SupplyChainNotificationChannelWeCom, TemplateVersion: 2,
		NotificationID: "n-1", EventID: "e-1", Title: "标题", Body: "正文",
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"tenant_id", "channel", "template_version", "notification_id", "event_id", "title", "body"} {
		if !strings.Contains(string(renderedRaw), `"`+key+`"`) {
			t.Fatalf("rendered notification JSON missing %q tag: %s", key, renderedRaw)
		}
	}
	if strings.Contains(string(renderedRaw), `"TemplateVersion"`) {
		t.Fatalf("rendered notification must not expose PascalCase tags: %s", renderedRaw)
	}
}

func TestSupplyChainNotificationTemplateProductionPascalCaseSchemaFixtureRenders(t *testing.T) {
	productionSchema := `[{"Name":"buyer_summary","Type":"text","Required":true,"Sensitivity":"internal","MinLength":1,"MaxLength":1000},{"Name":"seller_summary","Type":"text","Required":true,"Sensitivity":"internal","MinLength":1,"MaxLength":1000},{"Name":"detail_url","Type":"link","Required":true,"Sensitivity":"internal","MinLength":1,"MaxLength":512}]`
	for version := uint32(1); version <= 3; version++ {
		var variables []SupplyChainNotificationVariableSchema
		if err := json.Unmarshal([]byte(productionSchema), &variables); err != nil {
			t.Fatalf("version %d production schema must decode: %v", version, err)
		}
		if len(variables) != 3 || variables[0].Name != "buyer_summary" || variables[0].Type != SupplyChainNotificationVariableTypeText ||
			variables[0].MinLength != 1 || variables[0].MaxLength != 1000 || variables[2].Name != "detail_url" || variables[2].MaxLength != 512 {
			t.Fatalf("version %d production schema decoded incorrectly: %+v", version, variables)
		}
		registry := NewSupplyChainNotificationTemplateRegistry()
		template := SupplyChainNotificationTemplate{
			TenantID: 17, Channel: SupplyChainNotificationChannelWeCom, Version: version,
			Title:     "供应链撮合线索待处理",
			Body:      "需求 {{ buyer_summary }}，供给 {{ seller_summary }}，详情 {{ detail_url }}",
			Variables: variables,
		}
		if err := registry.CreateVersion(template); err != nil {
			t.Fatalf("version %d production template create: %v", version, err)
		}
		if err := registry.PublishVersion(17, SupplyChainNotificationChannelWeCom, version); err != nil {
			t.Fatalf("version %d production template publish: %v", version, err)
		}
		snapshot, err := registry.SnapshotActive(17, SupplyChainNotificationChannelWeCom)
		if err != nil {
			t.Fatal(err)
		}
		fields := supplyChainNotificationRuntimeFieldValues("/supply-chain/notifications/evt/recipients/1", "买方摘要", "卖方摘要", snapshot.Variables)
		rendered, err := RenderSupplyChainNotificationTemplate(snapshot, SupplyChainNotificationSafeViewModel{
			TenantID: 17, NotificationID: "notice-1", EventID: "event-1", Fields: fields,
		})
		if err != nil {
			t.Fatalf("version %d production template must render: %v", version, err)
		}
		if !strings.Contains(rendered.Body, "买方摘要") || !strings.Contains(rendered.Body, "卖方摘要") || !strings.Contains(rendered.Body, "/supply-chain/notifications/evt/recipients/1") {
			t.Fatalf("version %d production template rendered unexpected body: %s", version, rendered.Body)
		}
	}
}

func TestSupplyChainNotificationTemplateRuntimeValidationWhitelistTypesAndPolicy(t *testing.T) {
	validVariables := func() []SupplyChainNotificationVariableSchema {
		return []SupplyChainNotificationVariableSchema{
			{Name: "buyer_summary", Type: SupplyChainNotificationVariableTypeText, Required: true, Sensitivity: SupplyChainNotificationSensitivityInternal, MinLength: 1, MaxLength: 1000},
			{Name: "seller_summary", Type: SupplyChainNotificationVariableTypeString, Required: true, Sensitivity: SupplyChainNotificationSensitivityInternal, MinLength: 1, MaxLength: 1000},
			{Name: "detail_url", Type: SupplyChainNotificationVariableTypeLink, Required: true, Sensitivity: SupplyChainNotificationSensitivityInternal, MinLength: 1, MaxLength: 512},
		}
	}
	templateFor := func(channel SupplyChainNotificationTemplateChannel, body string, variables []SupplyChainNotificationVariableSchema) SupplyChainNotificationTemplate {
		return SupplyChainNotificationTemplate{
			TenantID: 17, Channel: channel, Version: 1, Title: "供应链线索", Body: body, Variables: variables,
		}
	}
	for _, channel := range []SupplyChainNotificationTemplateChannel{
		SupplyChainNotificationChannelInApp,
		SupplyChainNotificationChannelFeishu,
		SupplyChainNotificationChannelWeCom,
		SupplyChainNotificationChannelTelegram,
	} {
		if err := validateSupplyChainNotificationRuntimeTemplate(templateFor(channel, "需求 {{ buyer_summary }} 供给 {{ seller_summary }} 详情 {{ detail_url }}", validVariables()), "safe_task"); err != nil {
			t.Fatalf("channel %s must accept whitelisted text/string/link schema: %v", channel, err)
		}
	}
	rejectCases := []struct {
		name     string
		template SupplyChainNotificationTemplate
		policy   string
	}{
		{
			name: "unknown variable name",
			template: templateFor(SupplyChainNotificationChannelWeCom, "账号 {{ account_name }} 详情 {{ detail_url }}", []SupplyChainNotificationVariableSchema{
				{Name: "account_name", Type: SupplyChainNotificationVariableTypeString, Required: true, Sensitivity: SupplyChainNotificationSensitivityInternal, MinLength: 1, MaxLength: 32},
				{Name: "detail_url", Type: SupplyChainNotificationVariableTypeLink, Required: true, Sensitivity: SupplyChainNotificationSensitivityInternal, MinLength: 1, MaxLength: 256},
			}),
			policy: "safe_task",
		},
		{
			name: "detail url wrong type",
			template: templateFor(SupplyChainNotificationChannelWeCom, "详情 {{ detail_url }}", []SupplyChainNotificationVariableSchema{
				{Name: "detail_url", Type: SupplyChainNotificationVariableTypeString, Required: true, Sensitivity: SupplyChainNotificationSensitivityInternal, MinLength: 1, MaxLength: 256},
			}),
			policy: "safe_task",
		},
		{
			name: "buyer summary wrong type",
			template: templateFor(SupplyChainNotificationChannelWeCom, "需求 {{ buyer_summary }}", []SupplyChainNotificationVariableSchema{
				{Name: "buyer_summary", Type: SupplyChainNotificationVariableTypeLink, Required: true, Sensitivity: SupplyChainNotificationSensitivityInternal, MinLength: 1, MaxLength: 256},
			}),
			policy: "safe_task",
		},
		{
			name: "seller summary integer type",
			template: templateFor(SupplyChainNotificationChannelWeCom, "供给 {{ seller_summary }}", []SupplyChainNotificationVariableSchema{
				{Name: "seller_summary", Type: SupplyChainNotificationVariableTypeInteger, Required: true, Sensitivity: SupplyChainNotificationSensitivityInternal, MinLength: 1, MaxLength: 256},
			}),
			policy: "safe_task",
		},
		{
			name:     "unsafe sensitivity policy",
			template: templateFor(SupplyChainNotificationChannelWeCom, "需求 {{ buyer_summary }} 供给 {{ seller_summary }} 详情 {{ detail_url }}", validVariables()),
			policy:   "internal",
		},
		{
			name:     "empty sensitivity policy",
			template: templateFor(SupplyChainNotificationChannelWeCom, "需求 {{ buyer_summary }} 供给 {{ seller_summary }} 详情 {{ detail_url }}", validVariables()),
			policy:   "",
		},
	}
	for _, test := range rejectCases {
		t.Run(test.name, func(t *testing.T) {
			err := validateSupplyChainNotificationRuntimeTemplate(test.template, test.policy)
			if !errors.Is(err, ErrSupplyChainNotificationTemplateInvalidSchema) {
				t.Fatalf("expected invalid schema rejection, got %v", err)
			}
		})
	}
	oversizedBody := templateFor(SupplyChainNotificationChannelFeishu, strings.Repeat("长", 1001)+"{{ detail_url }}", []SupplyChainNotificationVariableSchema{
		{Name: "detail_url", Type: SupplyChainNotificationVariableTypeLink, Required: true, Sensitivity: SupplyChainNotificationSensitivityInternal, MinLength: 1, MaxLength: 256},
	})
	if err := validateSupplyChainNotificationRuntimeTemplate(oversizedBody, "safe_task"); !errors.Is(err, ErrSupplyChainNotificationBodyTooLong) {
		t.Fatalf("dry-run render must reject oversized channel body, got %v", err)
	}
}

func TestSupplyChainNotificationTemplateRuntimeFieldValuesSharedBuilder(t *testing.T) {
	variables := []SupplyChainNotificationVariableSchema{
		{Name: "buyer_summary", Type: SupplyChainNotificationVariableTypeText, Required: true, Sensitivity: SupplyChainNotificationSensitivityInternal, MinLength: 1, MaxLength: 1000},
		{Name: "detail_url", Type: SupplyChainNotificationVariableTypeLink, Required: true, Sensitivity: SupplyChainNotificationSensitivityInternal, MinLength: 1, MaxLength: 512},
		{Name: "seller_summary", Type: SupplyChainNotificationVariableTypeString, Required: true, Sensitivity: SupplyChainNotificationSensitivityInternal, MinLength: 1, MaxLength: 1000},
		{Name: "account_name", Type: SupplyChainNotificationVariableTypeString, Required: true, Sensitivity: SupplyChainNotificationSensitivityInternal, MinLength: 1, MaxLength: 32},
	}
	fields := supplyChainNotificationRuntimeFieldValues("/supply-chain/notifications/e/r/1", "买方摘要", "卖方摘要", variables)
	want := []SupplyChainNotificationFieldValue{
		{Name: "buyer_summary", Value: "买方摘要", Sensitivity: SupplyChainNotificationSensitivityInternal, Authorized: true},
		{Name: "detail_url", Value: "/supply-chain/notifications/e/r/1", Sensitivity: SupplyChainNotificationSensitivityInternal, Authorized: true},
		{Name: "seller_summary", Value: "卖方摘要", Sensitivity: SupplyChainNotificationSensitivityInternal, Authorized: true},
	}
	if !reflect.DeepEqual(fields, want) {
		t.Fatalf("shared runtime field construction mismatch: got %#v want %#v", fields, want)
	}
}
