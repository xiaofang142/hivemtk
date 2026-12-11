package service

import (
	"context"
	"fmt"
	"reflect"
	"sort"
	"strings"
	"testing"
	"time"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/testutil"
)

func TestSeedConfigParams(t *testing.T) {
	gdb := testutil.NewTestDBOrSkip(t, &model.ConfigParam{}, &model.ConfigParamAuditLog{})
	if gdb == nil {
		t.Skip("no DB")
	}
	if err := SeedConfigParams(context.Background()); err != nil {
		t.Fatalf("Seed failed: %v", err)
	}
	var count int64
	gdb.Model(&model.ConfigParam{}).Count(&count)
	// 与定义源联动，而非写死数字：原先写死 109，新增 2 条参数后即失配。
	// 这样仍能捕获"参数被意外漏 seed"，但不会再因正常新增而误报。
	want := int64(len(DefaultParamDefs()))
	if count != want {
		t.Fatalf("seed 后 config_params 行数 = %d，期望 %d（DefaultParamDefs 定义条数）", count, want)
	}

	// 注意：这里刻意用 GlobalConfigParam() 而非自己 new 一个 service。
	// 本用例因此同时钉住两条不变式：
	//   ① seed 后各类型化读取（Duration/Float/Int/Bool/String）能取到定义值；
	//   ② SeedConfigParams 会把全局单例**重绑**到本次 seed 的实例上。
	// ② 曾经被破坏：SetGlobal 原用 sync.Once，第二次 seed 的新实例被静默丢弃，
	// 全局仍指向首个实例，而其按 key 负缓存把"表空时读到的 0"永久固化 →
	// 本用例读到全零。详见 TASKS_AUDIT_2026-09-16.md · TEST-05。
	svc := GlobalConfigParam()
	ctx := context.Background()

	if v := svc.GetDuration(ctx, "bridge", "polling_max_timeout", 0); v != 500*time.Second {
		t.Errorf("bridge.polling_max_timeout = %v, want 500s", v)
	}
	if v := svc.GetFloat(ctx, "knowledge", "similarity_threshold", 0); v != 0.5 {
		t.Errorf("knowledge.similarity_threshold = %v, want 0.5", v)
	}
	if v := svc.GetInt(ctx, "pagination", "page_max_size", 0); v != 100 {
		t.Errorf("pagination.page_max_size = %d, want 100", v)
	}
	if v := svc.GetBool(ctx, "smart_cs", "enable_auto_reply", false); !v {
		t.Errorf("smart_cs.enable_auto_reply = false, want true")
	}
	if v := svc.GetString(ctx, "knowledge", "embedding_dimension", "0"); v != "1024" {
		t.Errorf("knowledge.embedding_dimension = %s, want 1024", v)
	}
	// 条数取自定义源，别写死（历史上这里写 59，后来参数增至 111 却没同步）
	t.Logf("✅ Seed %d params + typed reads all pass", want)
}

func TestConfigParamUpdateResetAudit(t *testing.T) {
	gdb := testutil.NewTestDBOrSkip(t, &model.ConfigParam{}, &model.ConfigParamAuditLog{})
	if gdb == nil {
		t.Skip("no DB")
	}
	if err := SeedConfigParams(context.Background()); err != nil {
		t.Fatalf("Seed: %v", err)
	}

	svc := NewConfigParamService()
	ctx := context.Background()

	// 样本参数从 bridge.polling_default_timeout 换成 bridge.online_grace_window：
	// 前者已于 2026-10-12 下架（服务端没有长轮询实现，见 seeds 的 DeprecatedReason），
	// 而写入已下架参数会被 ErrParamDeprecated 拒掉——那正是下架护栏在起作用，
	// 但它不该让这条「更新/重置/审计」的基线用例失去样本。默认值仍是 30s，
	// 所以下面两条断言的期望值一字未改。
	if err := svc.UpdateValue(ctx, "bridge", "online_grace_window", "60", 1); err != nil {
		t.Fatalf("Update: %v", err)
	}
	if v := svc.GetDuration(ctx, "bridge", "online_grace_window", 0); v != 60*time.Second {
		t.Errorf("after update = %v, want 60s", v)
	}

	if err := svc.ResetToDefault(ctx, "bridge", "online_grace_window", 1); err != nil {
		t.Fatalf("ResetToDefault: %v", err)
	}
	if v := svc.GetDuration(ctx, "bridge", "online_grace_window", 0); v != 30*time.Second {
		t.Errorf("after reset = %v, want 30s", v)
	}

	if err := svc.BulkResetGroup(ctx, "knowledge", 1); err != nil {
		t.Fatalf("BulkResetGroup: %v", err)
	}

	var logCount int64
	gdb.Model(&model.ConfigParamAuditLog{}).Count(&logCount)
	if logCount < 2 {
		t.Errorf("audit log count = %d, want >= 2", logCount)
	}

	t.Logf("✅ update/reset/bulk_reset/audit pass")
}

func TestFallbackNilDB(t *testing.T) {
	svc := &ConfigParamService{cache: make(map[string]paramEntry), loaded: make(map[string]bool)}
	ctx := context.Background()
	if v := svc.GetInt(ctx, "any", "missing", 42); v != 42 {
		t.Errorf("fallback int wrong")
	}
	if v := svc.GetFloat(ctx, "any", "missing", 3.14); v != 3.14 {
		t.Errorf("fallback float wrong")
	}
	if v := svc.GetBool(ctx, "any", "missing", true); !v {
		t.Errorf("fallback bool wrong")
	}
	if v := svc.GetString(ctx, "any", "missing", "hello"); v != "hello" {
		t.Errorf("fallback string wrong")
	}
	if v := svc.GetDuration(ctx, "any", "missing", 99*time.Second); v != 99*time.Second {
		t.Errorf("fallback duration wrong")
	}
	t.Logf("✅ nil DB fallback pass")
}

// defaultParamDefsWant 参数定义的条数锚点。
//
// 它不验行为，只钉一件事：新增或删除参数定义时必须有人看见。seed 用例比较的是
// 库内行数与定义条数，两边一起少仍会通过；因此这里保留一个需要手动修改的数值。
const defaultParamDefsWant = 296

func TestBridgeAIDebounce_UnconfiguredFallbackMatchesSeed(t *testing.T) {
	globalConfigParamMu.RLock()
	previous := globalConfigParam
	globalConfigParamMu.RUnlock()
	SetGlobalForTest(nil)
	t.Cleanup(func() { SetGlobalForTest(previous) })
	got := BridgeAIDebounceSeconds(context.Background())
	if got != BridgeAIDebounceDefault {
		t.Fatalf("未装配参数时必须保留安全合并默认值：实际=%d，期望=%d", got, BridgeAIDebounceDefault)
	}
	for _, definition := range DefaultParamDefs() {
		if definition.Group == "bridge" && definition.Key == BridgeAIDebounceParam {
			if definition.DefaultValue != fmt.Sprint(got) {
				t.Fatalf("种子与兜底必须同源：种子=%s，兜底=%d", definition.DefaultValue, got)
			}
			return
		}
	}
	t.Fatal("合并默认参数种子必须存在")
}

func TestDefaultParamDefsCount(t *testing.T) {
	defs := DefaultParamDefs()
	// 判据与提示语同源：上一版条件里是 111、失败消息里写 "want 110"、成功日志里写
	// "106 validated"，三处各自漂移 ⇒ 真红了也读不出当前到底几条。
	if len(defs) != defaultParamDefsWant {
		t.Fatalf("want %d defs, got %d", defaultParamDefsWant, len(defs))
	}
	for i, d := range defs {
		if d.Group == "" || d.Key == "" {
			t.Errorf("def[%d] bad: group=%q key=%q", i, d.Group, d.Key)
		}
		// 空默认值只对自由文本合法：int/float/bool/duration 的空默认读不出兜底值，
		// 而"重置为默认"会把这一格变成"未配置"——那是两种不同的动作。
		if d.DefaultValue == "" && d.ValueType != "string" {
			t.Errorf("def[%d] bad: %s.%s 默认值为空而 value_type=%q（非自由文本必须有可解析的默认值）",
				i, d.Group, d.Key, d.ValueType)
		}
	}
	t.Logf("✅ %d default defs validated", defaultParamDefsWant)
}

// 空默认值的豁免面钉成一条具名清单，而不是"凡是 string 都放行"：
// 新增一格就得在这里解释一次，否则这道门对自由文本的放行会变成又一个"改了没人读"的入口。
//
// 2026-10-10：清单现在是**空的**。曾经里面挂着 lead.industry_profile（"一段行业自由描述，
// 空 = 未填行业画像"），但 PR#40 顺手给它填了一个默认值（"通用零售/服务咨询：…"），
// 于是这条豁免变成了谎话——而本用例另一半断言"豁免清单里的每一条现在必须真的还是空默认"
// 当场就红了。这正是 ratchet 该干的事：豁免面只允许被**主动撤掉**，不允许悄悄失效。
//
// 保留这份清单而不是删掉整个用例：上面那个 for 还在负责"出现新的空默认就报警"，
// 删掉这道门等于把"空默认"这件事重新变成没人看管的入口。
//
// 2026-10-20（R5-3）：清单重新有一条 —— `urls.public_base_url`。它与被撤掉的
// lead.industry_profile 方向相反：那条是"豁免写着空才是对的，结果有人给它填了值"，
// 这条是"填值才是例外"。公网基址的正确来源本来就是部署侧
// （env PUBLIC_BASE_URL / config.yaml external.public_base_url），参数中心这一格
// 只在"这个租户要用自己的回调域"时才有值；给它任何默认域名都会让参数行反过来
// 压过部署配置，所以空是设计意图，不是漏填。
//
// 2026-10-22：再加一条 `platform.api_host`。理由同上但方向更硬 ——
// 它是**平台级**参数（这台部署连哪个平台是部署级事实，租户写一律拒绝），
// 空值的含义是"没有平台可连"，与 PLATFORM_ENABLED 关态一致；回落一个具体
// 域名只会让请求打向黑洞、把日志刷成 Error，换不来任何功能。
func TestDefaultParamDefsEmptyDefaultRatchet(t *testing.T) {
	allowedEmptyDefault := map[string]bool{
		"urls.public_base_url": true,
		"platform.api_host":    true,
		// —— SaaS 配置面改造（2026-11-17）env 迁移批次：空默认=未配置语义
		//（读侧各自回落代码兜底/env，见各读取点注释），空才是对的。
		"urls.frontend_url":                          true,
		"channelbot.whatsapp_fallback_template":      true,
		"channelbot.whatsapp_fallback_template_lang": true,
		"channelbot.qq_api_base_url":                 true,
		"misc.upload_virus_scan_url":                 true,
		"etl.parser_sidecar_url":                     true,
		"etl.image_describe_url":                     true,
		"alerting.email_recipients":                  true,
		"alerting.webhook_url":                       true,
	}
	seen := map[string]bool{}
	for _, d := range DefaultParamDefs() {
		if d.DefaultValue != "" {
			continue
		}
		name := d.Group + "." + d.Key
		seen[name] = true
		if !allowedEmptyDefault[name] {
			t.Errorf("%s 的默认值为空但不在豁免清单里：要么给一个真有意义的默认值，要么在这里写明为什么空才是对的", name)
		}
	}
	for name := range allowedEmptyDefault {
		if !seen[name] {
			t.Errorf("豁免清单里的 %s 已经不再有空默认值：这条豁免该撤掉了", name)
		}
	}
}

// 参数唯一性的口径是 **(param_group, key) 复合**，不是单列 key。
//
// 历史坑：model 上那条名字看起来像复合唯一的索引 idx_group_key，在存量库里实际是
// `UNIQUE (key)` 单列。两个 group 用同名 key 时，SeedConfigParams 的第二条 Create
// 撞唯一索引，而它只 logger.Warnf 后 continue —— 表现是"这条参数在控制台上永远
// 不存在"，读侧一路走代码里的 fallback，运维改不动、也没人报警。
//
// 现已闭环：migration v3.47.0 把 idx_group_key 从 `UNIQUE (key)` 重建为
// `UNIQUE (param_group, key)`，模型标签（Group priority:1 / Key priority:2）与之一致，
// 种子插入失败也不再静默（SeedConfigParams 汇总成 error 返回）。跨 group 同名 key
// 现在是**合法**的两条参数行，`bridge.max_tokens` 与 `misc.max_tokens` 互不冲突。
//
// 所以本守卫改成盯复合唯一本身：组内重名才是真的坏数据，
// 因为 GetByGroupKey / UpdateValue 都按 (group,key) 定位，重名会让更新打到错误的那一行。
func TestDefaultParamDefsGroupKeyUnique(t *testing.T) {
	seen := make(map[string]string, len(DefaultParamDefs()))
	var dupes []string
	for _, d := range DefaultParamDefs() {
		ident := d.Group + "/" + d.Key
		if prev, ok := seen[ident]; ok {
			dupes = append(dupes, fmt.Sprintf("%s（与 %s 冲突，读取侧按 (group,key) 定位会打到错误行）", ident, prev))
		}
		seen[ident] = ident
	}
	if len(dupes) > 0 {
		sort.Strings(dupes)
		t.Errorf("参数 (param_group, key) 组内重名：%s", strings.Join(dupes, "; "))
	}
}

// 审计行必须带上 group。只记 key 的审计在复合唯一下是歧义的：
// 看到 `max_tokens` 被改成 800，无法判断改的是哪一组的那个参数。
func TestConfigParamAuditLogCarriesGroup(t *testing.T) {
	fields := reflect.TypeOf(model.ConfigParamAuditLog{})
	got, ok := fields.FieldByName("ParamGroup")
	if !ok {
		t.Fatal("ConfigParamAuditLog 缺 ParamGroup 字段：复合唯一下审计只记 key 无法区分是哪一组的参数")
	}
	if col := got.Tag.Get("gorm"); !strings.Contains(col, "column:param_group") {
		t.Errorf("ParamGroup 的 gorm 标签应显式指定 column:param_group，实际 %q", col)
	}
}
