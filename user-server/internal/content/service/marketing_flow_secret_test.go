package service

// marketing_flow_secret_test.go F-S049-22-new：为 F-S049-02 的 SMTP 凭据策略
// 补真实覆盖。此前全仓没有一处测试引用 smtp_pass_enc / has_smtp_password，
// 把 applyFlowSecretPolicy / maskMarketingFlowSecrets / flowSnapshotData 整体
// 回退成直通实现，本包的 email 测试仍然全绿。
//
// 本文件钉住四类生产事实：
//  1. 写入（CreateFlow/UpdateFlow）落库前把 smtp_pass 明文加密成 smtp_pass_enc，
//     明文不进入 marketing_flows.flow_data；
//  2. 列表/详情响应只回 has_smtp_password，既不含明文也不含密文；
//  3. 执行快照剔除历史明文、保留密文；加密不可用时宁可不带密码（fail-closed）；
//  4. 发送时解密 smtp_pass_enc；密文损坏或密钥不可用都拒绝发送。
//
// 密钥不可用路径为什么用子进程：crypto.Encrypt 的密钥来自进程级 sync.Once，
// 同进程内第一次调用后无法换密钥。若用 t.Setenv 清空密钥，测试结果会被
// 「之前是否已有用例初始化过 crypto」左右；子进程保证是一张白纸，且走的仍是
// 生产函数本身，而不是另写一份逻辑。

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	"hivemtk-user/internal/content/model"
	"hivemtk-user/internal/pkg/crypto"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/utils"
)

const (
	// 固定测试密钥：所有需要「加密可用」的用例共用，避免 sync.Once 把
	// 不同用例设置的不同密钥锁死成先到先得。
	flowSecretTestEncryptionKey = "test-field-encryption-key-0123456789abcdef"
	// 子进程标记：父进程据此把同一个测试函数改写成「无密钥场景」。
	flowSecretNoKeyHelperEnv = "HIVEMTK_FLOW_SECRET_NO_KEY_HELPER"
)

func setFlowSecretTestKey(t *testing.T) {
	t.Helper()
	t.Setenv("FIELD_ENCRYPTION_KEY", flowSecretTestEncryptionKey)
}

func mustFlowSecretEncrypt(t *testing.T, plaintext string) string {
	t.Helper()
	encrypted, err := crypto.Encrypt(plaintext)
	if err != nil {
		t.Fatalf("测试前置加密失败（FIELD_ENCRYPTION_KEY）：%v", err)
	}
	if encrypted == "" {
		t.Fatal("测试前置加密返回空密文")
	}
	return encrypted
}

func mustFlowSecretDecrypt(t *testing.T, ciphertext string) string {
	t.Helper()
	plaintext, err := crypto.Decrypt(ciphertext)
	if err != nil {
		t.Fatalf("解密失败：%v", err)
	}
	return plaintext
}

func mustFlowDefinitionJSON(t *testing.T, def *model.FlowDefinition) string {
	t.Helper()
	raw, err := json.Marshal(def)
	if err != nil {
		t.Fatalf("流程定义序列化失败：%v", err)
	}
	return string(raw)
}

func parseFlowDefinition(t *testing.T, raw string) *model.FlowDefinition {
	t.Helper()
	var def model.FlowDefinition
	if err := json.Unmarshal([]byte(raw), &def); err != nil {
		t.Fatalf("流程定义反序列化失败：%v（原文 %q）", err, raw)
	}
	return &def
}

func flowNodeConfig(t *testing.T, def *model.FlowDefinition, nodeID string) map[string]any {
	t.Helper()
	for i := range def.Nodes {
		if def.Nodes[i].ID == nodeID {
			if def.Nodes[i].Config == nil {
				t.Fatalf("节点 %q 没有 config", nodeID)
			}
			return def.Nodes[i].Config
		}
	}
	t.Fatalf("节点 %q 不存在", nodeID)
	return nil
}

// emailFlowDefinition 返回一个合法的最小图：trigger → send_email 动作。
// config 里的 smtp_pass 是明文，正是生产写入请求的形态。
func emailFlowDefinition(secret string) *model.FlowDefinition {
	return &model.FlowDefinition{Nodes: []model.FlowNode{
		{ID: "start", Type: "trigger", NextNodes: []string{"send"}},
		{ID: "send", Type: "action", Config: map[string]any{
			"action_type": "send_email",
			"smtp_host":   "smtp.example.com",
			"smtp_port":   465,
			"smtp_user":   "mailer@example.com",
			"smtp_pass":   secret,
			"to":          "buyer@example.com",
			"subject":     "hello",
			"body":        "hi",
		}},
	}}
}

// maskedEmailFlowDefinition 模拟 GET 脱敏响应被整份回传的形态：没有
// smtp_pass / smtp_pass_enc，只有 has_smtp_password 标记。
func maskedEmailFlowDefinition(subject string) *model.FlowDefinition {
	return &model.FlowDefinition{Nodes: []model.FlowNode{
		{ID: "start", Type: "trigger", NextNodes: []string{"send"}},
		{ID: "send", Type: "action", Config: map[string]any{
			"action_type":            "send_email",
			hasSMTPPasswordConfigKey: true,
			"smtp_host":              "smtp.example.com",
			"smtp_user":              "mailer@example.com",
			"to":                     "buyer@example.com",
			"subject":                subject,
			"body":                   "hi",
		}},
	}}
}

// assertNoSecretKeys 检查节点 config 既没有明文键也没有密文键。
func assertNoSecretKeys(t *testing.T, cfg map[string]any, context string) {
	t.Helper()
	if _, ok := cfg[smtpPassConfigKey]; ok {
		t.Errorf("%s：config 仍含 %s 明文键", context, smtpPassConfigKey)
	}
	if _, ok := cfg[smtpPassEncConfigKey]; ok {
		t.Errorf("%s：config 仍含 %s 密文键", context, smtpPassEncConfigKey)
	}
}

func assertHasPasswordMarker(t *testing.T, cfg map[string]any, want bool, context string) {
	t.Helper()
	// 标记缺席等价于 false；只有值为 true 才代表「保存了凭据」。
	got, _ := cfg[hasSMTPPasswordConfigKey].(bool)
	if got != want {
		t.Errorf("%s：%s 应为 %v，实际 %v", context, hasSMTPPasswordConfigKey, want, got)
	}
}

func assertStoredCiphertext(t *testing.T, cfg map[string]any, wantPlaintext, context string) {
	t.Helper()
	if _, ok := cfg[smtpPassConfigKey]; ok {
		t.Errorf("%s：落库 config 不得含 %s 明文键", context, smtpPassConfigKey)
	}
	encrypted, ok := cfg[smtpPassEncConfigKey].(string)
	if !ok || encrypted == "" {
		t.Fatalf("%s：落库 config 缺少 %s 密文", context, smtpPassEncConfigKey)
	}
	if strings.Contains(encrypted, wantPlaintext) {
		t.Errorf("%s：密文里出现明文片段", context)
	}
	if got := mustFlowSecretDecrypt(t, encrypted); got != wantPlaintext {
		t.Errorf("%s：解密结果不符，want %q got %q", context, wantPlaintext, got)
	}
}

func runFlowSecretNoKeyChild(t *testing.T, testName string) {
	t.Helper()
	cmd := exec.Command(os.Args[0], "-test.run=^"+testName+"$", "-test.count=1")
	// 追加在 os.Environ() 之后：同名键以最后一份为准，子进程拿到空密钥。
	cmd.Env = append(os.Environ(),
		flowSecretNoKeyHelperEnv+"=1",
		"FIELD_ENCRYPTION_KEY=",
	)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("无密钥子进程未通过（fail-closed 未生效或测试失败）：%v\n%s", err, out)
	}
}

// ---------------------------------------------------------------------------
// 落库策略：CreateFlow / applyFlowSecretPolicy
// ---------------------------------------------------------------------------

func TestFlowSecretPolicy_CreateEncryptsPlaintext(t *testing.T) {
	setFlowSecretTestKey(t)

	def := emailFlowDefinition("create-plaintext-secret")
	if err := applyFlowSecretPolicy(def, ""); err != nil {
		t.Fatalf("applyFlowSecretPolicy 失败：%v", err)
	}

	cfg := flowNodeConfig(t, def, "send")
	assertStoredCiphertext(t, cfg, "create-plaintext-secret", "创建流程")
	assertHasPasswordMarker(t, cfg, true, "创建流程")
	if got := cfg["to"]; got != "buyer@example.com" {
		t.Errorf("非敏感配置被破坏：to=%v", got)
	}
	if strings.Contains(mustFlowDefinitionJSON(t, def), "create-plaintext-secret") {
		t.Error("序列化后的 flow_data 仍含明文密码")
	}
}

func TestFlowSecretPolicy_CreateDoesNotTrustClientMarker(t *testing.T) {
	setFlowSecretTestKey(t)

	t.Run("marker without credential is dropped", func(t *testing.T) {
		def := maskedEmailFlowDefinition("s")
		if err := applyFlowSecretPolicy(def, ""); err != nil {
			t.Fatalf("applyFlowSecretPolicy 失败：%v", err)
		}
		cfg := flowNodeConfig(t, def, "send")
		assertNoSecretKeys(t, cfg, "客户端伪造标记")
		assertHasPasswordMarker(t, cfg, false, "客户端伪造标记")
	})

	t.Run("empty smtp_pass clears client supplied ciphertext", func(t *testing.T) {
		def := emailFlowDefinition("")
		cfg := flowNodeConfig(t, def, "send")
		cfg[smtpPassEncConfigKey] = "client-supplied-ciphertext"
		cfg[hasSMTPPasswordConfigKey] = true
		if err := applyFlowSecretPolicy(def, ""); err != nil {
			t.Fatalf("applyFlowSecretPolicy 失败：%v", err)
		}
		cfg = flowNodeConfig(t, def, "send")
		assertNoSecretKeys(t, cfg, "显式清空密码")
		assertHasPasswordMarker(t, cfg, false, "显式清空密码")
	})
}

func TestFlowSecretPolicy_UpdateRestoresMaskedCiphertext(t *testing.T) {
	setFlowSecretTestKey(t)

	oldEncrypted := mustFlowSecretEncrypt(t, "kept-secret")
	oldDef := emailFlowDefinition("")
	oldCfg := flowNodeConfig(t, oldDef, "send")
	delete(oldCfg, smtpPassConfigKey)
	oldCfg[smtpPassEncConfigKey] = oldEncrypted
	oldCfg[hasSMTPPasswordConfigKey] = true
	oldData := mustFlowDefinitionJSON(t, oldDef)

	// GET 脱敏响应被整份回传：没有密码字段，只带标记。
	newDef := maskedEmailFlowDefinition("renamed")
	if err := applyFlowSecretPolicy(newDef, oldData); err != nil {
		t.Fatalf("applyFlowSecretPolicy 失败：%v", err)
	}

	cfg := flowNodeConfig(t, newDef, "send")
	encrypted, _ := cfg[smtpPassEncConfigKey].(string)
	if encrypted != oldEncrypted {
		t.Errorf("整份回传不应改变已存密文：want %q got %q", oldEncrypted, encrypted)
	}
	if got := mustFlowSecretDecrypt(t, encrypted); got != "kept-secret" {
		t.Errorf("凭据被静默改写：解密得到 %q", got)
	}
	assertHasPasswordMarker(t, cfg, true, "脱敏回传")
	if got := cfg["subject"]; got != "renamed" {
		t.Errorf("普通字段更新丢失：subject=%v", got)
	}
}

func TestFlowSecretPolicy_UpdateMigratesLegacyPlaintext(t *testing.T) {
	setFlowSecretTestKey(t)

	legacyData := mustFlowDefinitionJSON(t, emailFlowDefinition("legacy-update-secret"))
	newDef := maskedEmailFlowDefinition("migrated")
	if err := applyFlowSecretPolicy(newDef, legacyData); err != nil {
		t.Fatalf("applyFlowSecretPolicy 失败：%v", err)
	}

	cfg := flowNodeConfig(t, newDef, "send")
	assertStoredCiphertext(t, cfg, "legacy-update-secret", "存量明文迁移")
	assertHasPasswordMarker(t, cfg, true, "存量明文迁移")
	if strings.Contains(mustFlowDefinitionJSON(t, newDef), "legacy-update-secret") {
		t.Error("迁移后的新定义仍含旧明文")
	}
}

func TestFlowSecretPolicy_UpdateClearsPassword(t *testing.T) {
	setFlowSecretTestKey(t)

	oldEncrypted := mustFlowSecretEncrypt(t, "to-be-cleared")
	oldDef := emailFlowDefinition("")
	oldCfg := flowNodeConfig(t, oldDef, "send")
	delete(oldCfg, smtpPassConfigKey)
	oldCfg[smtpPassEncConfigKey] = oldEncrypted
	oldCfg[hasSMTPPasswordConfigKey] = true
	oldData := mustFlowDefinitionJSON(t, oldDef)

	for _, explicit := range []string{"", "   "} {
		def := maskedEmailFlowDefinition("clear")
		cfg := flowNodeConfig(t, def, "send")
		cfg[smtpPassConfigKey] = explicit
		if err := applyFlowSecretPolicy(def, oldData); err != nil {
			t.Fatalf("显式清空密码失败（%q）：%v", explicit, err)
		}
		cfg = flowNodeConfig(t, def, "send")
		assertNoSecretKeys(t, cfg, "显式清空密码")
		assertHasPasswordMarker(t, cfg, false, "显式清空密码")
	}
}

// 无密钥时 CreateFlow 必须在落库前拒绝，绝不降级明文；存量明文迁移同理。
// 用子进程隔离 crypto 的进程级 sync.Once（见文件头说明）。
func TestFlowSecretPolicy_FailClosedWithoutEncryptionKey(t *testing.T) {
	if os.Getenv(flowSecretNoKeyHelperEnv) == "1" {
		if got := os.Getenv("FIELD_ENCRYPTION_KEY"); got != "" {
			t.Fatalf("子进程必须无 FIELD_ENCRYPTION_KEY，实际长度 %d", len(got))
		}

		// 先直接钉策略函数：若策略被回退成 no-op，这一条先干净地红，
		// 不会因为后面 CreateFlow 走到 nil repo 而变成 panic 噪声。
		direct := emailFlowDefinition("must-not-be-stored")
		if err := applyFlowSecretPolicy(direct, ""); err == nil {
			t.Fatal("加密不可用时 applyFlowSecretPolicy 必须拒绝明文")
		} else if !errors.Is(err, utils.ErrInvalidInput) || !strings.Contains(err.Error(), "FIELD_ENCRYPTION_KEY") {
			t.Errorf("拒绝保存应归类为 ErrInvalidInput 且可诊断到密钥，实际 %v", err)
		}

		svc := &MarketingFlowService{}
		_, err := svc.CreateFlow(context.Background(), 17, &CreateFlowRequest{
			Name:          "no-key",
			TriggerType:   model.TriggerTypeUserFollow,
			TriggerConfig: map[string]any{"event": "user_follow"},
			FlowData:      emailFlowDefinition("must-not-be-stored"),
		})
		if err == nil {
			t.Fatal("加密不可用时 CreateFlow 必须拒绝保存")
		}
		if !errors.Is(err, utils.ErrInvalidInput) {
			t.Errorf("拒绝保存应归类为 ErrInvalidInput，实际 %v", err)
		}
		if !strings.Contains(err.Error(), "FIELD_ENCRYPTION_KEY") {
			t.Errorf("错误应可诊断到密钥配置，实际 %q", err)
		}

		legacyData := mustFlowDefinitionJSON(t, emailFlowDefinition("legacy-no-key"))
		masked := maskedEmailFlowDefinition("s")
		if err := applyFlowSecretPolicy(masked, legacyData); err == nil {
			t.Fatal("存量明文迁移在加密不可用时必须拒绝保存")
		} else if !errors.Is(err, utils.ErrInvalidInput) || !strings.Contains(err.Error(), "FIELD_ENCRYPTION_KEY") {
			t.Errorf("存量迁移失败应可诊断且归类为 ErrInvalidInput，实际 %v", err)
		}
		return
	}

	runFlowSecretNoKeyChild(t, "TestFlowSecretPolicy_FailClosedWithoutEncryptionKey")
}

// ---------------------------------------------------------------------------
// 列表/详情脱敏
// ---------------------------------------------------------------------------

func TestMaskMarketingFlowSecrets_RemovesPlaintextAndCiphertext(t *testing.T) {
	setFlowSecretTestKey(t)

	encrypted := mustFlowSecretEncrypt(t, "enc-node-secret")
	def := &model.FlowDefinition{Nodes: []model.FlowNode{
		{ID: "plain", Type: "action", Config: map[string]any{
			"action_type": "send_email", smtpPassConfigKey: "plain-node-secret", "to": "a@b.com",
		}},
		{ID: "enc", Type: "action", Config: map[string]any{
			"action_type": "send_email", smtpPassEncConfigKey: encrypted, "to": "c@d.com",
		}},
		{ID: "none", Type: "action", Config: map[string]any{
			"action_type": "send_sms", "content": "hi",
		}},
	}}
	flow := &model.MarketingFlow{FlowData: mustFlowDefinitionJSON(t, def)}
	masked := maskMarketingFlowSecrets(flow)
	if masked == nil {
		t.Fatal("脱敏结果不应为 nil")
	}

	maskedDef := parseFlowDefinition(t, masked.FlowData)
	plainCfg := flowNodeConfig(t, maskedDef, "plain")
	assertNoSecretKeys(t, plainCfg, "明文节点脱敏")
	assertHasPasswordMarker(t, plainCfg, true, "明文节点脱敏")
	if got := plainCfg["to"]; got != "a@b.com" {
		t.Errorf("明文节点普通字段被破坏：to=%v", got)
	}

	encCfg := flowNodeConfig(t, maskedDef, "enc")
	assertNoSecretKeys(t, encCfg, "密文节点脱敏")
	assertHasPasswordMarker(t, encCfg, true, "密文节点脱敏")

	noneCfg := flowNodeConfig(t, maskedDef, "none")
	assertNoSecretKeys(t, noneCfg, "无密码节点")
	assertHasPasswordMarker(t, noneCfg, false, "无密码节点")

	if strings.Contains(masked.FlowData, "plain-node-secret") {
		t.Error("脱敏响应仍含明文密码")
	}
	if strings.Contains(masked.FlowData, encrypted) {
		t.Error("脱敏响应仍含密文")
	}
	if !strings.Contains(flow.FlowData, "plain-node-secret") {
		t.Error("脱敏不应原地修改原始 flow.FlowData")
	}
}

func TestMaskMarketingFlowSecrets_InvalidJSONUnchanged(t *testing.T) {
	flow := &model.MarketingFlow{FlowData: "{not-json"}
	masked := maskMarketingFlowSecrets(flow)
	if masked != flow {
		t.Error("无法解析的 flow_data 应原样返回")
	}
	if masked.FlowData != "{not-json" {
		t.Errorf("无法解析的 flow_data 被改写：%q", masked.FlowData)
	}
}

// ---------------------------------------------------------------------------
// 执行快照：剔除历史明文、保留密文；无密钥时宁可不带密码
// ---------------------------------------------------------------------------

func TestFlowSecretSnapshotData_ScrubsLegacyPlaintext(t *testing.T) {
	setFlowSecretTestKey(t)

	t.Run("plaintext-only legacy row is upgraded in snapshot", func(t *testing.T) {
		legacy := mustFlowDefinitionJSON(t, emailFlowDefinition("snapshot-legacy-secret"))
		snapshot := flowSnapshotData(legacy)
		if strings.Contains(snapshot, "snapshot-legacy-secret") {
			t.Fatal("执行快照仍含明文密码")
		}
		cfg := flowNodeConfig(t, parseFlowDefinition(t, snapshot), "send")
		assertStoredCiphertext(t, cfg, "snapshot-legacy-secret", "历史明文快照")
	})

	t.Run("existing ciphertext wins over plaintext", func(t *testing.T) {
		existing := mustFlowSecretEncrypt(t, "authoritative-secret")
		def := emailFlowDefinition("stale-plaintext")
		cfg := flowNodeConfig(t, def, "send")
		cfg[smtpPassEncConfigKey] = existing
		snapshot := flowSnapshotData(mustFlowDefinitionJSON(t, def))
		if strings.Contains(snapshot, "stale-plaintext") {
			t.Fatal("执行快照仍含明文密码")
		}
		cfg = flowNodeConfig(t, parseFlowDefinition(t, snapshot), "send")
		if got, _ := cfg[smtpPassEncConfigKey].(string); got != existing {
			t.Errorf("快照不应覆盖已有密文：want %q got %q", existing, got)
		}
	})

	t.Run("ciphertext-only flow is left byte-for-byte unchanged", func(t *testing.T) {
		def := emailFlowDefinition("")
		cfg := flowNodeConfig(t, def, "send")
		delete(cfg, smtpPassConfigKey)
		cfg[smtpPassEncConfigKey] = mustFlowSecretEncrypt(t, "unchanged")
		raw := mustFlowDefinitionJSON(t, def)
		if got := flowSnapshotData(raw); got != raw {
			t.Error("没有明文时快照不得重写 flow_data")
		}
	})
}

func TestFlowSecretSnapshotData_DropsPlaintextWithoutKey(t *testing.T) {
	if os.Getenv(flowSecretNoKeyHelperEnv) == "1" {
		if got := os.Getenv("FIELD_ENCRYPTION_KEY"); got != "" {
			t.Fatalf("子进程必须无 FIELD_ENCRYPTION_KEY，实际长度 %d", len(got))
		}
		legacy := mustFlowDefinitionJSON(t, emailFlowDefinition("snapshot-must-not-leak"))
		snapshot := flowSnapshotData(legacy)
		if strings.Contains(snapshot, "snapshot-must-not-leak") {
			t.Fatal("加密不可用时执行快照仍含明文密码")
		}
		cfg := flowNodeConfig(t, parseFlowDefinition(t, snapshot), "send")
		assertNoSecretKeys(t, cfg, "无密钥执行快照")
		// 宁可无密码让发送 fail-closed，也不能把明文写进 flow_executions。
		if _, ok := cfg[smtpPassEncConfigKey]; ok {
			t.Error("加密不可用时不应伪造密文")
		}
		return
	}

	runFlowSecretNoKeyChild(t, "TestFlowSecretSnapshotData_DropsPlaintextWithoutKey")
}

// ---------------------------------------------------------------------------
// 发送：解密 smtp_pass_enc，损坏即 fail-closed
// ---------------------------------------------------------------------------

func TestMarketingFlowEmailConfig_DecryptsStoredCiphertext(t *testing.T) {
	setFlowSecretTestKey(t)

	encrypted := mustFlowSecretEncrypt(t, "send-secret")
	cfg, err := buildMarketingFlowEmailConfig(map[string]any{
		"smtp_host":          "smtp.example.com",
		"smtp_user":          "mailer@example.com",
		smtpPassEncConfigKey: encrypted,
		"to":                 "buyer@example.com",
		"subject":            "s",
		"body":               "hi",
	})
	if err != nil {
		t.Fatalf("加密凭据应可解析：%v", err)
	}
	if cfg.Pass != "send-secret" {
		t.Errorf("发送配置未解密密码：want %q got %q", "send-secret", cfg.Pass)
	}
	if cfg.Host != "smtp.example.com" || cfg.User != "mailer@example.com" {
		t.Errorf("传输字段解析不符：%+v", cfg)
	}
}

func TestMarketingFlowEmailConfig_LegacyPlaintextStillWorks(t *testing.T) {
	setFlowSecretTestKey(t)
	cfg, err := buildMarketingFlowEmailConfig(map[string]any{
		"smtp_host":       "smtp.example.com",
		"smtp_user":       "mailer@example.com",
		smtpPassConfigKey: "legacy-plaintext",
		"to":              "buyer@example.com",
		"body":            "hi",
	})
	if err != nil {
		t.Fatalf("存量明文行发送侧兼容被破坏：%v", err)
	}
	if cfg.Pass != "legacy-plaintext" {
		t.Errorf("存量明文密码未透传：got %q", cfg.Pass)
	}
}

func TestMarketingFlowEmailConfig_RejectsUndecryptableCiphertext(t *testing.T) {
	setFlowSecretTestKey(t)
	if _, err := buildMarketingFlowEmailConfig(map[string]any{
		"smtp_host":          "smtp.example.com",
		"smtp_user":          "mailer@example.com",
		smtpPassEncConfigKey: "not-a-valid-ciphertext",
		"to":                 "buyer@example.com",
		"body":               "hi",
	}); err == nil {
		t.Fatal("密文损坏时必须拒绝发送")
	} else if !strings.Contains(err.Error(), "解密失败") {
		t.Errorf("错误应指向解密失败，实际 %q", err)
	}
}

func TestMarketingFlowSendEmail_PassesDecryptedPasswordToSender(t *testing.T) {
	setFlowSecretTestKey(t)
	svc := &MarketingFlowService{}

	var got MarketingFlowEmailConfig
	calls := 0
	old := emailSenderFunc
	SetEmailSender(func(_ context.Context, cfg MarketingFlowEmailConfig) error {
		calls++
		got = cfg
		return nil
	})
	t.Cleanup(func() { SetEmailSender(old) })

	encrypted := mustFlowSecretEncrypt(t, "sender-secret")
	resp, err := svc.sendActionSendEmail(context.Background(), map[string]any{
		"smtp_host":          "smtp.example.com",
		"smtp_user":          "mailer@example.com",
		smtpPassEncConfigKey: encrypted,
		"to":                 "buyer@example.com",
		"body":               "hi",
	}, "17", map[string]any{})
	if err != nil {
		t.Fatalf("加密凭据发送应成功：%v", err)
	}
	if calls != 1 {
		t.Fatalf("注册发送器应被调用一次，实际 %d", calls)
	}
	if got.Pass != "sender-secret" {
		t.Errorf("发送器未收到解密后的密码：got %q", got.Pass)
	}
	if resp["sent"] != true {
		t.Errorf("成功响应口径变化：%v", resp)
	}
}

func TestMarketingFlowSendEmail_UndecryptableCiphertextFailsClosed(t *testing.T) {
	setFlowSecretTestKey(t)
	svc := &MarketingFlowService{}

	calls := 0
	old := emailSenderFunc
	SetEmailSender(func(_ context.Context, _ MarketingFlowEmailConfig) error {
		calls++
		return nil
	})
	t.Cleanup(func() { SetEmailSender(old) })

	_, err := svc.sendActionSendEmail(context.Background(), map[string]any{
		"smtp_host":          "smtp.example.com",
		"smtp_user":          "mailer@example.com",
		smtpPassEncConfigKey: "broken-ciphertext",
		"to":                 "buyer@example.com",
		"body":               "hi",
	}, "17", map[string]any{})
	if err == nil {
		t.Fatal("密文损坏时发送动作必须失败")
	}
	if calls != 0 {
		t.Errorf("解密失败不得调用发送器，实际调用 %d 次", calls)
	}
	if !strings.Contains(err.Error(), "解密失败") {
		t.Errorf("错误应指向解密失败，实际 %q", err)
	}
}

// ---------------------------------------------------------------------------
// 服务入口 + 真实库：创建/列表/详情/更新/触发快照
// 这些用例需要 PostgreSQL 测试库（testutil.NewTestDB）；本地无实例时按既有
// 约定跳过，CI 中执行。
// ---------------------------------------------------------------------------

func TestMarketingFlowSecret_CreateFlowPersistsCiphertextOnly(t *testing.T) {
	setFlowSecretTestKey(t)
	database := setupMarketingFlowServiceTestDB(t)
	svc := NewMarketingFlowService(newMarketingFlowDeps(database))
	ctx := tenant.WithTenantID(context.Background(), 9301)

	const secret = "create-persisted-secret"
	created, err := svc.CreateFlow(ctx, 17, &CreateFlowRequest{
		Name:          "secret-create",
		TriggerType:   model.TriggerTypeUserFollow,
		TriggerConfig: map[string]any{"event": "user_follow"},
		FlowData:      emailFlowDefinition(secret),
	})
	if err != nil {
		t.Fatalf("CreateFlow 失败：%v", err)
	}

	// 响应已脱敏。
	assertNoSecretKeys(t, flowNodeConfig(t, parseFlowDefinition(t, created.FlowData), "send"), "创建响应")
	assertHasPasswordMarker(t, flowNodeConfig(t, parseFlowDefinition(t, created.FlowData), "send"), true, "创建响应")

	var stored model.MarketingFlow
	if err := database.WithContext(ctx).First(&stored, created.ID).Error; err != nil {
		t.Fatalf("读取落库流程失败：%v", err)
	}
	if strings.Contains(stored.FlowData, secret) {
		t.Fatal("marketing_flows.flow_data 落库了明文密码")
	}
	cfg := flowNodeConfig(t, parseFlowDefinition(t, stored.FlowData), "send")
	assertStoredCiphertext(t, cfg, secret, "创建落库")
	assertHasPasswordMarker(t, cfg, true, "创建落库")
}

func TestMarketingFlowSecret_ListAndDetailMaskSecrets(t *testing.T) {
	setFlowSecretTestKey(t)
	database := setupMarketingFlowServiceTestDB(t)
	svc := NewMarketingFlowService(newMarketingFlowDeps(database))
	ctx := tenant.WithTenantID(context.Background(), 9302)

	const secret = "list-detail-secret"
	secretFlow, err := svc.CreateFlow(ctx, 17, &CreateFlowRequest{
		Name: "with-secret", TriggerType: model.TriggerTypeUserFollow,
		FlowData: emailFlowDefinition(secret),
	})
	if err != nil {
		t.Fatalf("创建带凭据流程失败：%v", err)
	}
	plainFlow, err := svc.CreateFlow(ctx, 17, &CreateFlowRequest{
		Name: "without-secret", TriggerType: model.TriggerTypeUserFollow,
		FlowData: &model.FlowDefinition{Nodes: []model.FlowNode{{ID: "start", Type: "trigger", Config: map[string]any{"event": "user_follow"}}}},
	})
	if err != nil {
		t.Fatalf("创建无凭据流程失败：%v", err)
	}

	detail, err := svc.GetFlowByID(ctx, secretFlow.ID)
	if err != nil {
		t.Fatalf("GetFlowByID 失败：%v", err)
	}
	if strings.Contains(detail.FlowData, secret) || strings.Contains(detail.FlowData, smtpPassEncConfigKey) {
		t.Fatal("详情响应泄露了凭据")
	}
	detailCfg := flowNodeConfig(t, parseFlowDefinition(t, detail.FlowData), "send")
	assertNoSecretKeys(t, detailCfg, "详情响应")
	assertHasPasswordMarker(t, detailCfg, true, "详情响应")

	list, total, err := svc.GetFlowList(ctx, 1, 10)
	if err != nil {
		t.Fatalf("GetFlowList 失败：%v", err)
	}
	if total < 2 || len(list) < 2 {
		t.Fatalf("列表应包含至少两条流程，total=%d len=%d", total, len(list))
	}
	seen := map[uint]bool{}
	for _, flow := range list {
		seen[flow.ID] = true
		if strings.Contains(flow.FlowData, secret) || strings.Contains(flow.FlowData, smtpPassEncConfigKey) {
			t.Errorf("列表响应泄露了凭据（flow=%d）", flow.ID)
		}
		switch flow.ID {
		case secretFlow.ID:
			cfg := flowNodeConfig(t, parseFlowDefinition(t, flow.FlowData), "send")
			assertNoSecretKeys(t, cfg, "列表响应")
			assertHasPasswordMarker(t, cfg, true, "列表响应")
		case plainFlow.ID:
			cfg := flowNodeConfig(t, parseFlowDefinition(t, flow.FlowData), "start")
			assertNoSecretKeys(t, cfg, "无凭据流程列表响应")
			assertHasPasswordMarker(t, cfg, false, "无凭据流程列表响应")
		}
	}
	if !seen[secretFlow.ID] || !seen[plainFlow.ID] {
		t.Errorf("列表缺少流程：seen=%v", seen)
	}
}

func TestMarketingFlowSecret_UpdateMaskedRoundTripPreservesCredential(t *testing.T) {
	setFlowSecretTestKey(t)
	database := setupMarketingFlowServiceTestDB(t)
	svc := NewMarketingFlowService(newMarketingFlowDeps(database))
	ctx := tenant.WithTenantID(context.Background(), 9303)

	const secret = "roundtrip-secret"
	created, err := svc.CreateFlow(ctx, 17, &CreateFlowRequest{
		Name: "roundtrip", TriggerType: model.TriggerTypeUserFollow,
		FlowData: emailFlowDefinition(secret),
	})
	if err != nil {
		t.Fatalf("CreateFlow 失败：%v", err)
	}

	masked, err := svc.GetFlowByID(ctx, created.ID)
	if err != nil {
		t.Fatalf("GetFlowByID 失败：%v", err)
	}
	def := parseFlowDefinition(t, masked.FlowData)
	flowNodeConfig(t, def, "send")["subject"] = "updated-subject"

	updated, err := svc.UpdateFlow(ctx, created.ID, 17, false, &UpdateFlowRequest{FlowData: def})
	if err != nil {
		t.Fatalf("UpdateFlow（脱敏回传）失败：%v", err)
	}
	assertNoSecretKeys(t, flowNodeConfig(t, parseFlowDefinition(t, updated.FlowData), "send"), "更新响应")

	var stored model.MarketingFlow
	if err := database.WithContext(ctx).First(&stored, created.ID).Error; err != nil {
		t.Fatalf("读取更新后流程失败：%v", err)
	}
	cfg := flowNodeConfig(t, parseFlowDefinition(t, stored.FlowData), "send")
	assertStoredCiphertext(t, cfg, secret, "脱敏回传更新")
	assertHasPasswordMarker(t, cfg, true, "脱敏回传更新")
	if got := cfg["subject"]; got != "updated-subject" {
		t.Errorf("普通字段未更新：subject=%v", got)
	}
	if strings.Contains(stored.FlowData, secret) {
		t.Fatal("更新后 flow_data 落库了明文密码")
	}
}

func TestMarketingFlowSecret_UpdateMigratesLegacyPlaintextRow(t *testing.T) {
	setFlowSecretTestKey(t)
	database := setupMarketingFlowServiceTestDB(t)
	svc := NewMarketingFlowService(newMarketingFlowDeps(database))
	ctx := tenant.WithTenantID(context.Background(), 9304)

	const secret = "legacy-row-secret"
	legacy := &model.MarketingFlow{
		Name:          "legacy-row",
		Status:        model.FlowStatusDraft,
		TriggerType:   model.TriggerTypeUserFollow,
		TriggerConfig: `{"event":"user_follow"}`,
		FlowData:      mustFlowDefinitionJSON(t, emailFlowDefinition(secret)),
		Version:       1,
		CreatedBy:     17,
	}
	if err := svc.flowRepo.Create(ctx, legacy); err != nil {
		t.Fatalf("预置存量明文行失败：%v", err)
	}

	raw, err := svc.flowRepo.GetByID(ctx, legacy.ID)
	if err != nil {
		t.Fatalf("读取存量行失败：%v", err)
	}
	if !strings.Contains(raw.FlowData, secret) {
		t.Fatal("前置条件不成立：fixture 不是真正的存量明文行")
	}

	masked, err := svc.GetFlowByID(ctx, legacy.ID)
	if err != nil {
		t.Fatalf("GetFlowByID 失败：%v", err)
	}
	if strings.Contains(masked.FlowData, secret) {
		t.Fatal("存量明文行的详情响应泄露了密码")
	}
	maskedCfg := flowNodeConfig(t, parseFlowDefinition(t, masked.FlowData), "send")
	assertNoSecretKeys(t, maskedCfg, "存量行详情")
	assertHasPasswordMarker(t, maskedCfg, true, "存量行详情")

	def := parseFlowDefinition(t, masked.FlowData)
	flowNodeConfig(t, def, "send")["subject"] = "migrated-subject"
	if _, err := svc.UpdateFlow(ctx, legacy.ID, 17, false, &UpdateFlowRequest{FlowData: def}); err != nil {
		t.Fatalf("UpdateFlow（迁移存量明文）失败：%v", err)
	}

	raw, err = svc.flowRepo.GetByID(ctx, legacy.ID)
	if err != nil {
		t.Fatalf("读取迁移后流程失败：%v", err)
	}
	cfg := flowNodeConfig(t, parseFlowDefinition(t, raw.FlowData), "send")
	assertStoredCiphertext(t, cfg, secret, "存量行更新迁移")
	assertHasPasswordMarker(t, cfg, true, "存量行更新迁移")
	if strings.Contains(raw.FlowData, secret) {
		t.Fatal("更新后 flow_data 仍含旧明文密码")
	}
	if got := cfg["subject"]; got != "migrated-subject" {
		t.Errorf("迁移更新未应用普通字段：subject=%v", got)
	}
}

func TestMarketingFlowSecret_TriggerSnapshotScrubsPlaintext(t *testing.T) {
	setFlowSecretTestKey(t)
	previousMode := tenant.CurrentMode()
	tenant.SetMode(tenant.ModeOn)
	t.Cleanup(func() { tenant.SetMode(previousMode) })
	database := setupMarketingFlowServiceTestDB(t)
	svc := NewMarketingFlowService(newMarketingFlowDeps(database))
	ctx := tenant.WithTenantID(context.Background(), 9305)

	const secret = "trigger-snapshot-secret"
	created, err := svc.CreateFlow(ctx, 17, &CreateFlowRequest{
		Name: "trigger-snapshot", TriggerType: model.TriggerTypeUserFollow,
		FlowData: emailFlowDefinition(secret),
	})
	if err != nil {
		t.Fatalf("CreateFlow 失败：%v", err)
	}
	if err := svc.ActivateFlow(ctx, created.ID, 17, true); err != nil {
		t.Fatalf("ActivateFlow 失败：%v", err)
	}
	active, err := svc.flowRepo.GetByID(ctx, created.ID)
	if err != nil {
		t.Fatalf("读取激活流程失败：%v", err)
	}

	oldSender := emailSenderFunc
	SetEmailSender(func(_ context.Context, _ MarketingFlowEmailConfig) error { return nil })
	t.Cleanup(func() { SetEmailSender(oldSender) })

	execution, err := svc.TriggerFlow(ctx, active, "order-created-9305", "buyer-9305", map[string]any{"order_id": "1"})
	if err != nil {
		t.Fatalf("TriggerFlow 失败：%v", err)
	}
	if execution == nil || execution.ID == 0 {
		t.Fatal("TriggerFlow 未返回执行记录")
	}

	assertSnapshotHasNoPlaintext := func(label, snapshot string) {
		t.Helper()
		if strings.Contains(snapshot, secret) {
			t.Fatalf("%s：GraphSnapshot 含明文密码", label)
		}
		cfg := flowNodeConfig(t, parseFlowDefinition(t, snapshot), "send")
		if _, hasPlaintext := cfg[smtpPassConfigKey]; hasPlaintext {
			t.Fatalf("%s：GraphSnapshot 保留了明文密码键", label)
		}
		encrypted, ok := cfg[smtpPassEncConfigKey].(string)
		if !ok || encrypted == "" {
			t.Fatalf("%s：GraphSnapshot 缺少可用的 smtp_pass_enc", label)
		}
		if got := mustFlowSecretDecrypt(t, encrypted); got != secret {
			t.Errorf("%s：GraphSnapshot 密文解密不符", label)
		}
	}
	assertSnapshotHasNoPlaintext("TriggerFlow 返回值", execution.GraphSnapshot)

	// 等 durable worker 收口，避免测试清理与后台写库互相踩踏。
	deadline := time.Now().Add(5 * time.Second)
	var storedExecution model.FlowExecution
	for {
		err := database.WithContext(ctx).First(&storedExecution, execution.ID).Error
		if err == nil && (storedExecution.Status == "completed" || storedExecution.Status == "failed") {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("等待 durable 执行收口超时：status=%s err=%v", storedExecution.Status, err)
		}
		time.Sleep(20 * time.Millisecond)
	}
	if storedExecution.Status != "completed" {
		t.Fatalf("durable 执行应完成，实际 %s（%s）", storedExecution.Status, storedExecution.ErrorMessage)
	}
	assertSnapshotHasNoPlaintext("flow_executions.graph_snapshot", storedExecution.GraphSnapshot)
}
