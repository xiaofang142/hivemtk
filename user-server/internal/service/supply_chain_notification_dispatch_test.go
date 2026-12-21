package service

import (
	"reflect"
	"strings"
	"testing"
)

const supplyChainNotificationDispatchSafeBody = "请登录 {{ detail_url }} 查看并处理。"

func supplyChainNotificationDispatchTemplateForTest(
	channel SupplyChainNotificationTemplateChannel,
	version uint32,
	body string,
) SupplyChainNotificationTemplate {
	return SupplyChainNotificationTemplate{
		TenantID: 71,
		Channel:  channel,
		Version:  version,
		Title:    "有一条新的供需线索待处理",
		Body:     body,
		Variables: []SupplyChainNotificationVariableSchema{
			{
				Name:        SupplyChainNotificationDispatchVariableDetailURL,
				Type:        SupplyChainNotificationVariableTypeLink,
				Required:    true,
				Sensitivity: SupplyChainNotificationSensitivityInternal,
				MinLength:   1,
				MaxLength:   256,
			},
		},
	}
}

func supplyChainNotificationDispatchPublishForTest(
	t *testing.T,
	registry *SupplyChainNotificationTemplateRegistry,
	channel SupplyChainNotificationTemplateChannel,
	version uint32,
	body string,
) {
	t.Helper()
	if err := registry.CreateVersion(supplyChainNotificationDispatchTemplateForTest(channel, version, body)); err != nil {
		t.Fatalf("创建通知模板应成功，实际错误 %v", err)
	}
	if err := registry.PublishVersion(71, channel, version); err != nil {
		t.Fatalf("发布通知模板应成功，实际错误 %v", err)
	}
}

func supplyChainNotificationDispatchAuthorizedRecipientForTest(
	projection SupplyChainNotificationProjectionInput,
	recipientID string,
	channel SupplyChainNotificationTemplateChannel,
) SupplyChainNotificationDispatchRecipient {
	return SupplyChainNotificationDispatchRecipient{
		Proof: SupplyChainNotificationRecipientProof{
			TenantID:    projection.Baseline.TenantID,
			RecipientID: recipientID,
			GroupMemberships: []SupplyChainNotificationGroupMembershipProof{
				{GroupID: projection.Baseline.BuyerGroupID, Version: projection.Baseline.BuyerGroupVersion, Current: true},
				{GroupID: projection.Baseline.SellerGroupID, Version: projection.Baseline.SellerGroupVersion, Current: true},
			},
			Buyer:  supplyChainNotificationVisibilityProof(projection.Buyer, []bool{true, true}),
			Seller: supplyChainNotificationVisibilityProof(projection.Seller, []bool{true}),
		},
		ChannelIdentities: []SupplyChainNotificationDispatchRecipientChannelIdentity{
			{
				Channel:         channel,
				ChannelIdentity: "personnel-feishu-" + recipientID,
				IdentityVersion: 2,
				Current:         true,
			},
		},
	}
}

func supplyChainNotificationDispatchFixtureForTest(t *testing.T) SupplyChainNotificationDispatchInput {
	t.Helper()
	registry := NewSupplyChainNotificationTemplateRegistry()
	supplyChainNotificationDispatchPublishForTest(
		t,
		registry,
		SupplyChainNotificationChannelFeishu,
		1,
		supplyChainNotificationDispatchSafeBody,
	)
	projection := supplyChainNotificationProjectionFixture()
	return SupplyChainNotificationDispatchInput{
		NotificationID: "notification-1",
		Baseline:       projection.Baseline,
		Buyer:          projection.Buyer,
		Seller:         projection.Seller,
		Recipients: []SupplyChainNotificationDispatchRecipient{
			supplyChainNotificationDispatchAuthorizedRecipientForTest(
				projection,
				"employee-both",
				SupplyChainNotificationChannelFeishu,
			),
		},
		Channels: []SupplyChainNotificationDispatchChannel{
			{
				Channel:         SupplyChainNotificationChannelFeishu,
				TemplateVersion: 1,
				DetailLink:      "/supply-chain/leads/notification-1",
			},
		},
		Templates: registry,
	}
}

func TestSupplyChainNotificationDispatchPlansPendingOutboxForFullyAuthorizedRecipient(t *testing.T) {
	input := supplyChainNotificationDispatchFixtureForTest(t)

	result := PlanSupplyChainNotificationDispatch(input)
	if len(result.Rejections) != 0 {
		t.Fatalf("完整授权收件人不应产生拒绝，实际为 %#v", result.Rejections)
	}
	if len(result.Recipients) != 1 || result.Recipients[0].AuthorizationRejected ||
		result.Recipients[0].ViewKind != SupplyChainNotificationFullView {
		t.Fatalf("双方当前组且双方对象来源权限有效时应生成完整视图，实际为 %#v", result.Recipients)
	}
	view := result.Recipients[0].View
	if view == nil || view.Buyer == nil || view.Seller == nil ||
		view.Buyer.CustomerName != "买方甲" || view.Seller.CustomerName != "卖方乙" ||
		view.Buyer.Sources[0].Excerpt != "买方原话" || view.Seller.Sources[0].Excerpt != "卖方原话" {
		t.Fatalf("完整视图应携带双方经授权摘要与来源引用，实际为 %#v", view)
	}
	if len(result.Outbox) != 1 {
		t.Fatalf("每个通过核验的收件人渠道应生成一条待发 outbox，实际为 %#v", result.Outbox)
	}
	record := result.Outbox[0]
	expectedKey := SupplyChainNotificationIdempotencyKey(
		input.Baseline.TenantID,
		input.Baseline.EventID,
		"employee-both",
		SupplyChainNotificationChannelFeishu,
	)
	if record.TenantID != 71 || record.NotificationID != "notification-1" || record.EventID != "event-1" ||
		record.RecipientID != "employee-both" || record.Channel != SupplyChainNotificationChannelFeishu ||
		record.ChannelIdentity != "personnel-feishu-employee-both" || record.TemplateVersion != 1 ||
		record.ViewKind != SupplyChainNotificationFullView || record.IdempotencyKey != expectedKey ||
		record.Status != SupplyChainNotificationOutboxStatusPending {
		t.Fatalf("outbox 记录应绑定租户、事件、收件人、渠道、模板版本与确定性幂等键，实际为 %#v", record)
	}
	if record.Notification.TemplateVersion != 1 || record.Notification.Channel != SupplyChainNotificationChannelFeishu ||
		record.Notification.NotificationID != "notification-1" || record.Notification.EventID != "event-1" ||
		record.Notification.Title != "有一条新的供需线索待处理" ||
		!strings.Contains(record.Notification.Body, "/supply-chain/leads/notification-1") {
		t.Fatalf("待发通知应使用冻结模板快照渲染并带鉴权详情链接，实际为 %#v", record.Notification)
	}
	channelResult := result.Recipients[0].Channels[0]
	if channelResult.Status != SupplyChainNotificationDispatchStatusPlanned ||
		channelResult.Reason != "" || channelResult.Outbox == nil ||
		!reflect.DeepEqual(*channelResult.Outbox, record) {
		t.Fatalf("渠道计划结果应引用同一待发 outbox 且无拒绝原因，实际为 %#v", channelResult)
	}

	repeated := PlanSupplyChainNotificationDispatch(input)
	if !reflect.DeepEqual(result, repeated) {
		t.Fatalf("相同输入重复编排应产生一致结果，首次 %#v 再次 %#v", result, repeated)
	}
}

func TestSupplyChainNotificationIdempotencyKeyBindsTenantEventRecipientAndChannel(t *testing.T) {
	base := SupplyChainNotificationIdempotencyKey(71, "event-1", "employee-a", SupplyChainNotificationChannelFeishu)
	if base == "" || base != SupplyChainNotificationIdempotencyKey(71, "event-1", "employee-a", SupplyChainNotificationChannelFeishu) {
		t.Fatalf("相同租户事件收件人渠道的幂等键应稳定，实际 %q", base)
	}
	variants := []string{
		SupplyChainNotificationIdempotencyKey(72, "event-1", "employee-a", SupplyChainNotificationChannelFeishu),
		SupplyChainNotificationIdempotencyKey(71, "event-2", "employee-a", SupplyChainNotificationChannelFeishu),
		SupplyChainNotificationIdempotencyKey(71, "event-1", "employee-b", SupplyChainNotificationChannelFeishu),
		SupplyChainNotificationIdempotencyKey(71, "event-1", "employee-a", SupplyChainNotificationChannelWeCom),
	}
	for _, variant := range variants {
		if variant == base {
			t.Fatalf("不同租户、事件、收件人或渠道必须得到不同幂等键，实际均得到 %q", variant)
		}
	}
}

func TestSupplyChainNotificationDispatchDoesNotTreatGroupMembershipAsSourceAccess(t *testing.T) {
	input := supplyChainNotificationDispatchFixtureForTest(t)
	recipient := input.Recipients[0]
	recipient.Proof.Seller = supplyChainNotificationVisibilityProof(input.Seller, []bool{false})
	input.Recipients = []SupplyChainNotificationDispatchRecipient{
		recipient,
		supplyChainNotificationDispatchAuthorizedRecipientForTest(
			SupplyChainNotificationProjectionInput{
				Baseline: input.Baseline,
				Buyer:    input.Buyer,
				Seller:   input.Seller,
			},
			"employee-one-group",
			SupplyChainNotificationChannelFeishu,
		),
	}
	input.Recipients[1].Proof.GroupMemberships = []SupplyChainNotificationGroupMembershipProof{
		{GroupID: input.Baseline.BuyerGroupID, Version: input.Baseline.BuyerGroupVersion, Current: true},
	}

	result := PlanSupplyChainNotificationDispatch(input)
	if len(result.Rejections) != 0 {
		t.Fatalf("组身份存在但来源失权应降级安全待办而非授权拒绝，实际为 %#v", result.Rejections)
	}
	if len(result.Recipients) != 2 || len(result.Outbox) != 2 {
		t.Fatalf("两个当前组成员都应得到安全待办派发，实际收件人 %#v outbox %#v", result.Recipients, result.Outbox)
	}
	for _, recipientResult := range result.Recipients {
		if recipientResult.AuthorizationRejected || recipientResult.ViewKind != SupplyChainNotificationSafeTaskView ||
			recipientResult.View == nil || recipientResult.View.Buyer != nil || recipientResult.View.Seller != nil ||
			recipientResult.View.MatchExists != nil || recipientResult.View.MatchCount != nil {
			t.Fatalf("组成员身份不得替代逐对象来源 ACL，单侧不可读应仅得泛化安全待办，实际为 %#v", recipientResult)
		}
	}
	for _, record := range result.Outbox {
		if record.ViewKind != SupplyChainNotificationSafeTaskView {
			t.Fatalf("安全待办 outbox 不得标记为完整视图，实际为 %#v", record)
		}
		text := record.Notification.Title + record.Notification.Body
		for _, hidden := range []string{
			"买方甲", "卖方乙", "买方原话", "卖方原话", "预算8000", "报价7000",
			"投流服务", "customer-buyer", "customer-seller", "item-buyer", "item-seller",
		} {
			if strings.Contains(text, hidden) {
				t.Fatalf("安全待办正文不得泄露任一侧身份、规格、价格或原话 %q，实际为 %#v", hidden, record.Notification)
			}
		}
	}
}

func TestSupplyChainNotificationDispatchFailsClosedWhenRecipientAuthorizationInvalid(t *testing.T) {
	tests := []struct {
		name     string
		mutate   func(input *SupplyChainNotificationDispatchInput)
		expected SupplyChainNotificationDispatchRejectionReason
	}{
		{
			name: "recipient tenant mismatch",
			mutate: func(input *SupplyChainNotificationDispatchInput) {
				input.Recipients[0].Proof.TenantID = 72
			},
			expected: SupplyChainNotificationDispatchReasonTenantMismatch,
		},
		{
			name: "buyer proof tenant mismatch",
			mutate: func(input *SupplyChainNotificationDispatchInput) {
				input.Recipients[0].Proof.Buyer.TenantID = 72
			},
			expected: SupplyChainNotificationDispatchReasonTenantMismatch,
		},
		{
			name: "group version changed",
			mutate: func(input *SupplyChainNotificationDispatchInput) {
				input.Recipients[0].Proof.GroupMemberships[0].Version = input.Baseline.BuyerGroupVersion + 1
			},
			expected: SupplyChainNotificationDispatchReasonGroupVersionChanged,
		},
		{
			name: "group membership no longer current",
			mutate: func(input *SupplyChainNotificationDispatchInput) {
				input.Recipients[0].Proof.GroupMemberships[0].Current = false
			},
			expected: SupplyChainNotificationDispatchReasonGroupMembershipNotCurrent,
		},
		{
			name: "no current membership proof",
			mutate: func(input *SupplyChainNotificationDispatchInput) {
				input.Recipients[0].Proof.GroupMemberships = nil
			},
			expected: SupplyChainNotificationDispatchReasonGroupMembershipUnproven,
		},
		{
			name: "visibility proof not proven",
			mutate: func(input *SupplyChainNotificationDispatchInput) {
				input.Recipients[0].Proof.Seller.Proven = false
			},
			expected: SupplyChainNotificationDispatchReasonVisibilityProofUnproven,
		},
		{
			name: "source proof shape mismatch",
			mutate: func(input *SupplyChainNotificationDispatchInput) {
				input.Recipients[0].Proof.Seller.Sources = append(
					input.Recipients[0].Proof.Seller.Sources,
					SupplyChainNotificationSourceVisibilityProof{
						SessionID: "session-extra",
						MessageID: "message-extra",
						Visible:   true,
					},
				)
			},
			expected: SupplyChainNotificationDispatchReasonAuthorizationUnproven,
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			input := supplyChainNotificationDispatchFixtureForTest(t)
			test.mutate(&input)

			result := PlanSupplyChainNotificationDispatch(input)
			if len(result.Outbox) != 0 {
				t.Fatalf("权限核验失败时必须禁止派发且不生成 outbox，实际为 %#v", result.Outbox)
			}
			if len(result.Recipients) != 1 || !result.Recipients[0].AuthorizationRejected ||
				result.Recipients[0].RejectionReason != test.expected ||
				result.Recipients[0].View != nil || len(result.Recipients[0].Channels) != 0 {
				t.Fatalf("拒绝结果应带结构化原因且不返回视图或渠道计划，实际为 %#v", result.Recipients)
			}
			if len(result.Rejections) != 1 || result.Rejections[0].Reason != test.expected ||
				result.Rejections[0].RecipientID != "employee-both" {
				t.Fatalf("顶层拒绝明细应记录收件人与原因，实际为 %#v", result.Rejections)
			}
		})
	}
}

func TestSupplyChainNotificationDispatchRejectsOnlyInvalidFrozenRecipient(t *testing.T) {
	input := supplyChainNotificationDispatchFixtureForTest(t)
	invalid := supplyChainNotificationDispatchAuthorizedRecipientForTest(
		SupplyChainNotificationProjectionInput{Baseline: input.Baseline, Buyer: input.Buyer, Seller: input.Seller},
		"employee-stale",
		SupplyChainNotificationChannelFeishu,
	)
	invalid.Proof.GroupMemberships[1].Version = input.Baseline.SellerGroupVersion + 1
	valid := supplyChainNotificationDispatchAuthorizedRecipientForTest(
		SupplyChainNotificationProjectionInput{Baseline: input.Baseline, Buyer: input.Buyer, Seller: input.Seller},
		"employee-valid",
		SupplyChainNotificationChannelFeishu,
	)
	input.Recipients = []SupplyChainNotificationDispatchRecipient{invalid, valid}

	result := PlanSupplyChainNotificationDispatch(input)
	if len(result.Outbox) != 1 || result.Outbox[0].RecipientID != "employee-valid" {
		t.Fatalf("失效的冻结收件人应单独禁止派发且不影响其余有效收件人，实际为 %#v", result.Outbox)
	}
	if len(result.Recipients) != 2 || !result.Recipients[0].AuthorizationRejected ||
		result.Recipients[0].RejectionReason != SupplyChainNotificationDispatchReasonGroupVersionChanged ||
		result.Recipients[1].AuthorizationRejected || len(result.Recipients[1].Channels) != 1 {
		t.Fatalf("应分别记录失效与有效收件人的核验结果，实际为 %#v", result.Recipients)
	}
	if len(result.Rejections) != 1 || result.Rejections[0].RecipientID != "employee-stale" ||
		result.Rejections[0].Reason != SupplyChainNotificationDispatchReasonGroupVersionChanged {
		t.Fatalf("应仅记录失效收件人的拒绝原因，实际为 %#v", result.Rejections)
	}
}

func TestSupplyChainNotificationDispatchFailsClosedWhenTemplateUnavailable(t *testing.T) {
	tests := []struct {
		name     string
		mutate   func(t *testing.T, input *SupplyChainNotificationDispatchInput)
		expected SupplyChainNotificationDispatchRejectionReason
	}{
		{
			name: "unpublished template version",
			mutate: func(t *testing.T, input *SupplyChainNotificationDispatchInput) {
				t.Helper()
				if err := input.Templates.CreateVersion(supplyChainNotificationDispatchTemplateForTest(
					SupplyChainNotificationChannelFeishu,
					2,
					supplyChainNotificationDispatchSafeBody,
				)); err != nil {
					t.Fatalf("创建未发布模板应成功，实际错误 %v", err)
				}
				input.Channels[0].TemplateVersion = 2
			},
			expected: SupplyChainNotificationDispatchReasonTemplateUnavailable,
		},
		{
			name: "unknown template version",
			mutate: func(t *testing.T, input *SupplyChainNotificationDispatchInput) {
				input.Channels[0].TemplateVersion = 9
			},
			expected: SupplyChainNotificationDispatchReasonTemplateUnavailable,
		},
		{
			name: "disabled template channel",
			mutate: func(t *testing.T, input *SupplyChainNotificationDispatchInput) {
				t.Helper()
				if err := input.Templates.DisableChannel(71, SupplyChainNotificationChannelFeishu); err != nil {
					t.Fatalf("停用模板渠道应成功，实际错误 %v", err)
				}
			},
			expected: SupplyChainNotificationDispatchReasonTemplateDisabled,
		},
		{
			name: "missing required template variable",
			mutate: func(t *testing.T, input *SupplyChainNotificationDispatchInput) {
				t.Helper()
				template := supplyChainNotificationDispatchTemplateForTest(
					SupplyChainNotificationChannelFeishu,
					2,
					"请登录 {{ detail_url }} 查看 {{ account_name }} 的线索。",
				)
				template.Variables = append(template.Variables, SupplyChainNotificationVariableSchema{
					Name:        "account_name",
					Type:        SupplyChainNotificationVariableTypeString,
					Required:    true,
					Sensitivity: SupplyChainNotificationSensitivityInternal,
					MinLength:   1,
					MaxLength:   32,
				})
				if err := input.Templates.CreateVersion(template); err != nil {
					t.Fatalf("创建缺变量模板应成功，实际错误 %v", err)
				}
				if err := input.Templates.PublishVersion(71, SupplyChainNotificationChannelFeishu, 2); err != nil {
					t.Fatalf("发布缺变量模板应成功，实际错误 %v", err)
				}
				input.Channels[0].TemplateVersion = 2
			},
			expected: SupplyChainNotificationDispatchReasonTemplateRenderFailed,
		},
		{
			name: "invalid detail link",
			mutate: func(t *testing.T, input *SupplyChainNotificationDispatchInput) {
				input.Channels[0].DetailLink = "javascript:alert(1)"
			},
			expected: SupplyChainNotificationDispatchReasonTemplateRenderFailed,
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			input := supplyChainNotificationDispatchFixtureForTest(t)
			test.mutate(t, &input)

			result := PlanSupplyChainNotificationDispatch(input)
			if len(result.Outbox) != 0 {
				t.Fatalf("模板不可用必须禁止派发且不得生成部分 outbox，实际为 %#v", result.Outbox)
			}
			if len(result.Recipients) != 1 || result.Recipients[0].AuthorizationRejected ||
				result.Recipients[0].ViewKind != SupplyChainNotificationFullView ||
				len(result.Recipients[0].Channels) != 1 {
				t.Fatalf("模板拒绝应保留收件人核验结果但渠道失败关闭，实际为 %#v", result.Recipients)
			}
			channelResult := result.Recipients[0].Channels[0]
			if channelResult.Status != SupplyChainNotificationDispatchStatusRejected ||
				channelResult.Reason != test.expected || channelResult.Outbox != nil {
				t.Fatalf("渠道应返回结构化模板拒绝原因且无 outbox，实际为 %#v", channelResult)
			}
			if len(result.Rejections) != 1 || result.Rejections[0].Reason != test.expected ||
				result.Rejections[0].Channel != SupplyChainNotificationChannelFeishu {
				t.Fatalf("顶层拒绝明细应记录渠道与模板拒绝原因，实际为 %#v", result.Rejections)
			}
		})
	}
}

func TestSupplyChainNotificationDispatchStopsSentDeliveredAndUnknownDeliveries(t *testing.T) {
	tests := []struct {
		name           string
		state          SupplyChainDeliveryState
		expectedState  SupplyChainNotificationDispatchStatus
		expectedReason SupplyChainNotificationDispatchRejectionReason
		expectOutbox   bool
	}{
		{
			name:           "already sent",
			state:          SupplyChainDeliverySent,
			expectedState:  SupplyChainNotificationDispatchStatusSkipped,
			expectedReason: SupplyChainNotificationDispatchReasonDeliveryAlreadySent,
		},
		{
			name:           "already delivered",
			state:          SupplyChainDeliveryDelivered,
			expectedState:  SupplyChainNotificationDispatchStatusSkipped,
			expectedReason: SupplyChainNotificationDispatchReasonDeliveryAlreadyDelivered,
		},
		{
			name:           "failed terminal",
			state:          SupplyChainDeliveryFailed,
			expectedState:  SupplyChainNotificationDispatchStatusSkipped,
			expectedReason: SupplyChainNotificationDispatchReasonDeliveryFailedTerminal,
		},
		{
			name:           "unknown requires manual reconciliation",
			state:          SupplyChainDeliveryUnknown,
			expectedState:  SupplyChainNotificationDispatchStatusManualReconciliation,
			expectedReason: SupplyChainNotificationDispatchReasonDeliveryOutcomeUnknown,
		},
		{
			name:          "pending may be queued",
			state:         SupplyChainDeliveryPending,
			expectedState: SupplyChainNotificationDispatchStatusPlanned,
			expectOutbox:  true,
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			input := supplyChainNotificationDispatchFixtureForTest(t)
			key := SupplyChainNotificationIdempotencyKey(
				input.Baseline.TenantID,
				input.Baseline.EventID,
				input.Recipients[0].Proof.RecipientID,
				input.Channels[0].Channel,
			)
			input.ExistingDeliveries = []SupplyChainNotificationDispatchExistingDelivery{
				{
					TenantID:       input.Baseline.TenantID,
					RecipientID:    input.Recipients[0].Proof.RecipientID,
					Channel:        input.Channels[0].Channel,
					IdempotencyKey: key,
					Delivery: SupplyChainDeliveryRecord{
						State:          test.state,
						Attempts:       1,
						LastAttemptKey: "attempt-1",
					},
				},
			}

			result := PlanSupplyChainNotificationDispatch(input)
			if test.expectOutbox {
				if len(result.Outbox) != 1 || result.Outbox[0].IdempotencyKey != key {
					t.Fatalf("待发状态应允许生成同幂等键 pending outbox，实际为 %#v", result.Outbox)
				}
			} else if len(result.Outbox) != 0 {
				t.Fatalf("终态或未知状态不得生成新 outbox，实际为 %#v", result.Outbox)
			}
			channelResult := result.Recipients[0].Channels[0]
			if channelResult.Status != test.expectedState || channelResult.Reason != test.expectedReason ||
				channelResult.DeliveryState != test.state ||
				(test.expectOutbox && channelResult.Outbox == nil) ||
				(!test.expectOutbox && channelResult.Outbox != nil) {
				t.Fatalf("投递状态应决定是否生成 attempt 与结构化原因，实际为 %#v", channelResult)
			}
			if test.state == SupplyChainDeliveryUnknown {
				if len(result.Rejections) != 1 ||
					result.Rejections[0].Reason != SupplyChainNotificationDispatchReasonDeliveryOutcomeUnknown {
					t.Fatalf("未知结果应记录人工核对拒绝原因，实际为 %#v", result.Rejections)
				}
				repeated := PlanSupplyChainNotificationDispatch(input)
				if len(repeated.Outbox) != 0 || repeated.Recipients[0].Channels[0].Status !=
					SupplyChainNotificationDispatchStatusManualReconciliation {
					t.Fatalf("未知状态不得自动重放且每次都应保持人工核对，实际为 %#v", repeated)
				}
			}
		})
	}
}

func TestSupplyChainNotificationDispatchRejectsInvalidDeliveryStateAndMetadata(t *testing.T) {
	tests := []struct {
		name     string
		mutate   func(input *SupplyChainNotificationDispatchInput, key string)
		expected SupplyChainNotificationDispatchRejectionReason
	}{
		{
			name: "invalid delivery state",
			mutate: func(input *SupplyChainNotificationDispatchInput, key string) {
				input.ExistingDeliveries = []SupplyChainNotificationDispatchExistingDelivery{{
					TenantID:       input.Baseline.TenantID,
					RecipientID:    input.Recipients[0].Proof.RecipientID,
					Channel:        SupplyChainNotificationChannelFeishu,
					IdempotencyKey: key,
					Delivery:       SupplyChainDeliveryRecord{State: "queued"},
				}}
			},
			expected: SupplyChainNotificationDispatchReasonDeliveryStateInvalid,
		},
		{
			name: "delivery record metadata mismatch",
			mutate: func(input *SupplyChainNotificationDispatchInput, key string) {
				input.ExistingDeliveries = []SupplyChainNotificationDispatchExistingDelivery{{
					TenantID:       input.Baseline.TenantID,
					RecipientID:    "employee-other",
					Channel:        SupplyChainNotificationChannelFeishu,
					IdempotencyKey: key,
					Delivery:       SupplyChainDeliveryRecord{State: SupplyChainDeliverySent, Attempts: 1},
				}}
			},
			expected: SupplyChainNotificationDispatchReasonDeliveryRecordMismatch,
		},
		{
			name: "duplicate delivery records",
			mutate: func(input *SupplyChainNotificationDispatchInput, key string) {
				record := SupplyChainNotificationDispatchExistingDelivery{
					TenantID:       input.Baseline.TenantID,
					RecipientID:    input.Recipients[0].Proof.RecipientID,
					Channel:        SupplyChainNotificationChannelFeishu,
					IdempotencyKey: key,
					Delivery:       SupplyChainDeliveryRecord{State: SupplyChainDeliverySent, Attempts: 1},
				}
				input.ExistingDeliveries = []SupplyChainNotificationDispatchExistingDelivery{record, record}
			},
			expected: SupplyChainNotificationDispatchReasonDeliveryRecordAmbiguous,
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			input := supplyChainNotificationDispatchFixtureForTest(t)
			key := SupplyChainNotificationIdempotencyKey(
				input.Baseline.TenantID,
				input.Baseline.EventID,
				input.Recipients[0].Proof.RecipientID,
				input.Channels[0].Channel,
			)
			test.mutate(&input, key)

			result := PlanSupplyChainNotificationDispatch(input)
			if len(result.Outbox) != 0 {
				t.Fatalf("异常投递记录必须禁止派发，实际为 %#v", result.Outbox)
			}
			channelResult := result.Recipients[0].Channels[0]
			if channelResult.Status != SupplyChainNotificationDispatchStatusRejected ||
				channelResult.Reason != test.expected || len(result.Rejections) != 1 ||
				result.Rejections[0].Reason != test.expected {
				t.Fatalf("异常投递记录应返回结构化拒绝原因，实际渠道 %#v 顶层 %#v", channelResult, result.Rejections)
			}
		})
	}
}

func TestSupplyChainNotificationDispatchRequiresCurrentChannelIdentity(t *testing.T) {
	tests := []struct {
		name     string
		mutate   func(input *SupplyChainNotificationDispatchInput)
		expected SupplyChainNotificationDispatchRejectionReason
	}{
		{
			name: "missing channel identity",
			mutate: func(input *SupplyChainNotificationDispatchInput) {
				input.Recipients[0].ChannelIdentities = nil
			},
			expected: SupplyChainNotificationDispatchReasonChannelIdentityMissing,
		},
		{
			name: "empty identity value",
			mutate: func(input *SupplyChainNotificationDispatchInput) {
				input.Recipients[0].ChannelIdentities[0].ChannelIdentity = "   "
			},
			expected: SupplyChainNotificationDispatchReasonChannelIdentityMissing,
		},
		{
			name: "identity not current",
			mutate: func(input *SupplyChainNotificationDispatchInput) {
				input.Recipients[0].ChannelIdentities[0].Current = false
			},
			expected: SupplyChainNotificationDispatchReasonChannelIdentityNotCurrent,
		},
		{
			name: "duplicate identity for channel",
			mutate: func(input *SupplyChainNotificationDispatchInput) {
				input.Recipients[0].ChannelIdentities = append(
					input.Recipients[0].ChannelIdentities,
					input.Recipients[0].ChannelIdentities[0],
				)
			},
			expected: SupplyChainNotificationDispatchReasonChannelIdentityDuplicate,
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			input := supplyChainNotificationDispatchFixtureForTest(t)
			test.mutate(&input)

			result := PlanSupplyChainNotificationDispatch(input)
			if len(result.Outbox) != 0 {
				t.Fatalf("缺少有效渠道身份不得生成 outbox，实际为 %#v", result.Outbox)
			}
			channelResult := result.Recipients[0].Channels[0]
			if channelResult.Status != SupplyChainNotificationDispatchStatusRejected ||
				channelResult.Reason != test.expected || len(result.Rejections) != 1 ||
				result.Rejections[0].Reason != test.expected {
				t.Fatalf("渠道身份核验失败应返回结构化原因，实际渠道 %#v 顶层 %#v", channelResult, result.Rejections)
			}
		})
	}
}

func TestSupplyChainNotificationDispatchUsesSharedRuntimeFieldValues(t *testing.T) {
	input := supplyChainNotificationDispatchFixtureForTest(t)
	result := PlanSupplyChainNotificationDispatch(input)
	if len(result.Outbox) != 1 {
		t.Fatalf("expected one planned outbox, got %#v", result.Outbox)
	}
	snapshot, err := input.Templates.SnapshotVersion(71, SupplyChainNotificationChannelFeishu, 1)
	if err != nil {
		t.Fatal(err)
	}
	fields := supplyChainNotificationRuntimeFieldValues(input.Channels[0].DetailLink, "", "", snapshot.Variables)
	expected, err := RenderSupplyChainNotificationTemplate(snapshot, SupplyChainNotificationSafeViewModel{
		TenantID: 71, NotificationID: "notification-1", EventID: "event-1", Fields: fields,
	})
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(result.Outbox[0].Notification, expected) {
		t.Fatalf("dispatch planner must share runtime field builder: got %#v want %#v", result.Outbox[0].Notification, expected)
	}
}

func TestSupplyChainNotificationDispatchPlansEachRecipientChannelIdempotently(t *testing.T) {
	input := supplyChainNotificationDispatchFixtureForTest(t)
	supplyChainNotificationDispatchPublishForTest(
		t,
		input.Templates,
		SupplyChainNotificationChannelWeCom,
		1,
		"有一条待办请登录 {{ detail_url }} 处理。",
	)
	input.Channels = append(input.Channels, SupplyChainNotificationDispatchChannel{
		Channel:         SupplyChainNotificationChannelWeCom,
		TemplateVersion: 1,
		DetailLink:      "/supply-chain/leads/notification-1",
	})
	input.Recipients[0].ChannelIdentities = append(
		input.Recipients[0].ChannelIdentities,
		SupplyChainNotificationDispatchRecipientChannelIdentity{
			Channel:         SupplyChainNotificationChannelWeCom,
			ChannelIdentity: "personnel-wecom-employee-both",
			IdentityVersion: 4,
			Current:         true,
		},
	)

	result := PlanSupplyChainNotificationDispatch(input)
	if len(result.Rejections) != 0 || len(result.Outbox) != 2 {
		t.Fatalf("同一收件人的两个渠道应分别生成待发记录，实际拒绝 %#v outbox %#v", result.Rejections, result.Outbox)
	}
	feishuKey := SupplyChainNotificationIdempotencyKey(71, "event-1", "employee-both", SupplyChainNotificationChannelFeishu)
	wecomKey := SupplyChainNotificationIdempotencyKey(71, "event-1", "employee-both", SupplyChainNotificationChannelWeCom)
	if result.Outbox[0].Channel != SupplyChainNotificationChannelFeishu ||
		result.Outbox[0].ChannelIdentity != "personnel-feishu-employee-both" ||
		result.Outbox[0].IdempotencyKey != feishuKey ||
		!strings.Contains(result.Outbox[0].Notification.Body, "查看并处理") ||
		result.Outbox[1].Channel != SupplyChainNotificationChannelWeCom ||
		result.Outbox[1].ChannelIdentity != "personnel-wecom-employee-both" ||
		result.Outbox[1].IdempotencyKey != wecomKey ||
		!strings.Contains(result.Outbox[1].Notification.Body, "有一条待办") {
		t.Fatalf("outbox 应按收件人渠道与幂等键分别渲染，实际为 %#v", result.Outbox)
	}
	if feishuKey == wecomKey || len(result.Recipients[0].Channels) != 2 {
		t.Fatalf("不同渠道幂等键与渠道计划结果应独立，实际为 %#v", result.Recipients[0].Channels)
	}
	for _, record := range result.Outbox {
		if record.Status != SupplyChainNotificationOutboxStatusPending {
			t.Fatalf("编排只生成 pending 记录，不执行网络发送，实际为 %#v", record)
		}
	}
}

func TestSupplyChainNotificationDispatchRejectsInvalidFrozenRecipientSetAndConfiguration(t *testing.T) {
	tests := []struct {
		name     string
		mutate   func(input *SupplyChainNotificationDispatchInput)
		expected SupplyChainNotificationDispatchRejectionReason
	}{
		{
			name: "empty recipient set",
			mutate: func(input *SupplyChainNotificationDispatchInput) {
				input.Recipients = nil
			},
			expected: SupplyChainNotificationDispatchReasonEmptyRecipientSet,
		},
		{
			name: "duplicate recipient identity",
			mutate: func(input *SupplyChainNotificationDispatchInput) {
				input.Recipients = append(input.Recipients, input.Recipients[0])
			},
			expected: SupplyChainNotificationDispatchReasonDuplicateRecipient,
		},
		{
			name: "missing channel configuration",
			mutate: func(input *SupplyChainNotificationDispatchInput) {
				input.Channels = nil
			},
			expected: SupplyChainNotificationDispatchReasonChannelConfigurationMissing,
		},
		{
			name: "duplicate channel configuration",
			mutate: func(input *SupplyChainNotificationDispatchInput) {
				input.Channels = append(input.Channels, input.Channels[0])
			},
			expected: SupplyChainNotificationDispatchReasonDuplicateChannelConfiguration,
		},
		{
			name: "missing template registry",
			mutate: func(input *SupplyChainNotificationDispatchInput) {
				input.Templates = nil
			},
			expected: SupplyChainNotificationDispatchReasonInvalidRequest,
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			input := supplyChainNotificationDispatchFixtureForTest(t)
			test.mutate(&input)

			result := PlanSupplyChainNotificationDispatch(input)
			if len(result.Outbox) != 0 {
				t.Fatalf("配置无效必须禁止派发，实际为 %#v", result.Outbox)
			}
			found := false
			for _, rejection := range result.Rejections {
				if rejection.Reason == test.expected {
					found = true
				}
			}
			if !found {
				t.Fatalf("顶层拒绝明细应包含原因 %q，实际为 %#v", test.expected, result.Rejections)
			}
		})
	}
}
