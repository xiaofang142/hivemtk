package service

// marketing_flow_secret.go F-S049-02：营销流程凭据的落库/响应策略。
//
// 背景：动作节点的 config 属于 FlowData，会原样落 marketing_flows.flow_data、
// 复制进 flow_executions.graph_snapshot，并由 GET /marketing-flows 返回给任意
// 已登录用户。改造前 smtp_pass 明文存在这三处，等同把共享企业邮箱密码交给
// 所有租户成员。
//
// 现行约定：
//   - 明文 smtp_pass 只在写入请求里出现一次；落库前用 crypto.Encrypt
//     （FIELD_ENCRYPTION_KEY，与 email_smtp 密码同一套字段加密）转成
//     smtp_pass_enc，config 中不再保留 smtp_pass；
//   - 加密不可用（无密钥/密钥非法）时拒绝保存，绝不降级明文；
//   - 列表/详情响应删除 smtp_pass 与 smtp_pass_enc，只回 has_smtp_password
//     布尔标记；
//   - 执行快照保留密文（durable 执行要据此发信），但剔除历史明文；
//   - 发送时由 buildMarketingFlowEmailConfig 解密，存量明文行在下次
//     更新/触发时迁移为密文。

import (
	"encoding/json"
	"fmt"
	"strings"

	"hivemtk-user/internal/content/model"
	"hivemtk-user/internal/pkg/crypto"
	"hivemtk-user/internal/pkg/utils"
	"hivemtk-user/internal/pkg/utils/logger"
)

const (
	smtpPassConfigKey        = "smtp_pass"
	smtpPassEncConfigKey     = "smtp_pass_enc"
	hasSMTPPasswordConfigKey = "has_smtp_password"
)

// applyFlowSecretPolicy 在保存前落实 SMTP 密码策略。
//
// oldData 是库里的旧定义（更新时传入）：GET 响应已把 smtp_pass_enc 抹掉，
// 客户端整份回传 flow_data 时没有密码字段，不能因此把已存凭据静默清空——
// 按节点 ID 从旧定义补回密文（或把旧明文升级成密文）。显式传空 smtp_pass
// 表示清空凭据。
func applyFlowSecretPolicy(def *model.FlowDefinition, oldData string) error {
	if def == nil {
		return nil
	}
	oldByID := flowSecretConfigsByNode(oldData)
	for i := range def.Nodes {
		node := &def.Nodes[i]
		config := node.Config
		if config == nil {
			continue
		}

		rawPass, passSet := config[smtpPassConfigKey]
		delete(config, smtpPassConfigKey)
		if passSet {
			pass, _ := rawPass.(string)
			if strings.TrimSpace(pass) == "" {
				delete(config, smtpPassEncConfigKey)
			} else {
				enc, err := crypto.Encrypt(pass)
				if err != nil {
					return fmt.Errorf("%w: SMTP 密码加密失败（FIELD_ENCRYPTION_KEY 未配置或无效），已拒绝明文落库", utils.ErrInvalidInput)
				}
				config[smtpPassEncConfigKey] = enc
			}
		} else if enc, _ := config[smtpPassEncConfigKey].(string); enc == "" {
			if old, ok := oldByID[node.ID]; ok {
				if enc, ok := old[smtpPassEncConfigKey].(string); ok && enc != "" {
					config[smtpPassEncConfigKey] = enc
				} else if legacy, ok := old[smtpPassConfigKey].(string); ok && legacy != "" {
					enc, err := crypto.Encrypt(legacy)
					if err != nil {
						return fmt.Errorf("%w: 存量 SMTP 密码迁移加密失败（FIELD_ENCRYPTION_KEY 未配置或无效），已拒绝保存", utils.ErrInvalidInput)
					}
					config[smtpPassEncConfigKey] = enc
				}
			}
		}

		// has_smtp_password 只是响应标记，落库值按实际密文重算，不信任客户端传入。
		if enc, ok := config[smtpPassEncConfigKey].(string); ok && enc != "" {
			config[hasSMTPPasswordConfigKey] = true
		} else {
			delete(config, smtpPassEncConfigKey)
			delete(config, hasSMTPPasswordConfigKey)
		}
	}
	return nil
}

// maskMarketingFlowSecrets 返回脱敏副本：flow_data 中删除 smtp_pass /
// smtp_pass_enc，仅保留 has_smtp_password，避免密码或密文出现在列表/详情响应。
// 无法解析的 flow_data 原样返回（没有节点配置可抹）。
func maskMarketingFlowSecrets(flow *model.MarketingFlow) *model.MarketingFlow {
	if flow == nil {
		return nil
	}
	var def model.FlowDefinition
	if err := json.Unmarshal([]byte(flow.FlowData), &def); err != nil {
		return flow
	}
	changed := false
	for i := range def.Nodes {
		config := def.Nodes[i].Config
		if config == nil {
			continue
		}
		_, hasPlainSecret := config[smtpPassConfigKey]
		if enc, _ := config[smtpPassEncConfigKey].(string); enc != "" {
			hasPlainSecret = true
		}
		if !hasPlainSecret {
			continue
		}
		delete(config, smtpPassConfigKey)
		delete(config, smtpPassEncConfigKey)
		config[hasSMTPPasswordConfigKey] = true
		changed = true
	}
	if !changed {
		return flow
	}
	encoded, err := json.Marshal(def)
	if err != nil {
		return flow
	}
	masked := *flow
	masked.FlowData = string(encoded)
	return &masked
}

// flowSnapshotData 生成执行快照用的流程定义：保留加密凭据（durable 执行
// 需要解密后发信），剔除历史明文 smtp_pass；加密不可用时宁可不带密码
// （发送会 fail-closed），也绝不把明文写进 flow_executions.graph_snapshot。
func flowSnapshotData(flowData string) string {
	var def model.FlowDefinition
	if err := json.Unmarshal([]byte(flowData), &def); err != nil {
		return flowData
	}
	changed := false
	for i := range def.Nodes {
		config := def.Nodes[i].Config
		if config == nil {
			continue
		}
		rawPass, ok := config[smtpPassConfigKey]
		if !ok {
			continue
		}
		delete(config, smtpPassConfigKey)
		changed = true
		if enc, ok := config[smtpPassEncConfigKey].(string); ok && enc != "" {
			continue
		}
		pass, _ := rawPass.(string)
		if pass == "" {
			continue
		}
		enc, err := crypto.Encrypt(pass)
		if err != nil {
			logger.Warnf("[MarketingFlow] 执行快照中的 SMTP 明文密码无法加密，已从快照剔除（发送将 fail-closed）：%v", err)
			continue
		}
		config[smtpPassEncConfigKey] = enc
	}
	if !changed {
		return flowData
	}
	encoded, err := json.Marshal(def)
	if err != nil {
		return flowData
	}
	return string(encoded)
}

func flowSecretConfigsByNode(flowData string) map[string]map[string]any {
	if flowData == "" {
		return nil
	}
	var def model.FlowDefinition
	if err := json.Unmarshal([]byte(flowData), &def); err != nil {
		return nil
	}
	byID := make(map[string]map[string]any, len(def.Nodes))
	for _, node := range def.Nodes {
		if node.ID != "" && node.Config != nil {
			byID[node.ID] = node.Config
		}
	}
	return byID
}
