package channelgw

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"hivemtk-user/internal/capregistry"
	"hivemtk-user/internal/channelcaps"
	"hivemtk-user/internal/service"
)

// CS-07 渠道支持等级公开收口（2026-11-07）：注册表事实与扩展侧/前端提示面逐项对照，
// 防止「注册即全支持」的过度宣传。三道闸：
//
//  1. Experimental 双侧同步：Go 注册表 ChannelSpec.Experimental ⇔ 扩展
//     EXPERIMENTAL_CHANNELS（hivemtk-bridge/src/core/constants.js，B8 注释承诺的
//     「同步维护」从此有测试钉住，单向漂移即红）。
//  2. 缺 adapter 夹具：Default 里每个注册渠道（personal_wx 除外——桌面伴生是外部
//     工程，扩展内刻意无适配器）必须有扩展适配器文件 hivemtk-bridge/src/channels/<name>.js；
//     谁在 Default 注册了新渠道却没带适配器，测试先红，禁止先宣称全支持。
//  3. 合成注册降级语义：运行时 Register 进来的渠道若标 Experimental，必须以
//     IsExperimental 如实暴露；未注册名不得命中；不得污染 Default。

// appRepoRoot 从测试工作目录回到用户端产品仓根（internal/channelgw → internal → user-server → 仓根）。
func appRepoRoot(t *testing.T) string {
	t.Helper()
	dir, err := filepath.Abs(".")
	if err != nil {
		t.Fatalf("取工作目录失败: %v", err)
	}
	for i := 0; i < 3; i++ {
		dir = filepath.Dir(dir)
	}
	return dir
}

// bridgeRepoRoot 定位独立 HiveBridge 仓库，优先读取 BRIDGE_REPO_DIR，缺省取同级目录。
func bridgeRepoRoot(t *testing.T) string {
	t.Helper()
	dir := appRepoRoot(t)
	bridgeRoot := os.Getenv("BRIDGE_REPO_DIR")
	if bridgeRoot == "" {
		bridgeRoot = filepath.Join(dir, "..", "hivemtk-bridge")
	}
	bridgeRoot, err := filepath.Abs(bridgeRoot)
	if err != nil {
		t.Fatalf("解析 Bridge 仓库路径失败: %v", err)
	}
	if _, err := os.Stat(filepath.Join(bridgeRoot, "src", "core", "constants.js")); err != nil {
		t.Skipf("Bridge 仓库不可用（%s），跳过扩展契约对照：%v", bridgeRoot, err)
	}
	return bridgeRoot
}

// TestExperimentalFlagsParityWithBridgeExtension 闸 1：Go 与扩展的实验集合必须一致。
// 口径：personal_wx 的适配器在外部伴生工程（扩展 content script 不会为它启动），
// 不参与扩展侧实验告警，属于 Go 单侧 Experimental 的合法例外；其余两侧必须逐词相等。
func TestExperimentalFlagsParityWithBridgeExtension(t *testing.T) {
	root := bridgeRepoRoot(t)
	raw, err := os.ReadFile(filepath.Join(root, "src", "core", "constants.js"))
	if err != nil {
		t.Fatalf("读取扩展常量失败: %v", err)
	}
	re := regexp.MustCompile(`EXPERIMENTAL_CHANNELS\s*=\s*Object\.freeze\(\{([^}]*)\}`)
	m := re.FindSubmatch(raw)
	if m == nil {
		t.Fatal("constants.js 中未找到 EXPERIMENTAL_CHANNELS 声明（结构变更请同步本测试）")
	}
	bridgeExperimental := map[string]bool{}
	for _, pair := range strings.Split(string(m[1]), ",") {
		pair = strings.TrimSpace(pair)
		if pair == "" {
			continue
		}
		kv := strings.SplitN(pair, ":", 2)
		if len(kv) != 2 {
			t.Fatalf("EXPERIMENTAL_CHANNELS 出现非键值片段 %q", pair)
		}
		key := strings.TrimSpace(kv[0])
		val := strings.TrimSpace(kv[1])
		if val != "true" {
			continue
		}
		bridgeExperimental[key] = true
	}

	// 扩展不覆盖的 Go 单侧实验渠道：仅允许桌面伴生外部件。
	goSingleSidedExperimental := map[string]bool{"personal_wx": true, "qq": true}

	goExperimental := map[string]bool{}
	for _, name := range Default.Names() {
		if Default.IsExperimental(name) {
			goExperimental[name] = true
		}
	}

	for name := range goExperimental {
		if goSingleSidedExperimental[name] {
			if bridgeExperimental[name] {
				t.Errorf("渠道 %s 适配器在外部伴生工程，扩展 EXPERIMENTAL_CHANNELS 不应包含它（扩展不会为它启动 content script）", name)
			}
			continue
		}
		if !bridgeExperimental[name] {
			t.Errorf("渠道 %s 在 Go 注册表标 Experimental，但扩展 EXPERIMENTAL_CHANNELS 未同步（扩展侧会缺失实验告警）", name)
		}
	}
	for name := range bridgeExperimental {
		if !goExperimental[name] {
			t.Errorf("渠道 %s 在扩展标实验，但 Go 注册表未标 Experimental（服务端会按生产口径宣传）", name)
		}
	}
	if len(bridgeExperimental) == 0 {
		t.Fatal("扩展实验集合为空，解析逻辑或常量被误改")
	}
}

// TestDefaultRegisteredChannelsHaveBridgeAdapter 闸 2：注册 ≠ 全支持——缺适配器先红。
func TestDefaultRegisteredChannelsHaveBridgeAdapter(t *testing.T) {
	root := bridgeRepoRoot(t)
	// personal_wx 是唯一例外：服务端协议先行注册，适配器是外部桌面伴生（CH-11①），
	// 扩展 src/channels/ 里刻意没有 personal_wx.js——出现即说明有人把伴生塞进了扩展。
	// 由外部伴生工程承载、不在浏览器扩展内实现的渠道：
	// personal_wx 走 Windows 桌面伴生，qq 走 SageX(安卓)/桌面伴生，两者都没有、也不应有 qq.js。
	companionExternal := map[string]bool{
		"personal_wx": true,
		"qq":          true,
	}
	// canonical 渠道名 → 扩展适配器文件名（历史命名差异显式登记，避免掩盖真缺口）。
	adapterFile := map[string]string{
		"xiaohongshu": "xhs",
	}
	for _, name := range Default.Names() {
		base := name
		if adapterFile[name] != "" {
			base = adapterFile[name]
		}
		adapterPath := filepath.Join(root, "src", "channels", base+".js")
		_, err := os.Stat(adapterPath)
		if companionExternal[name] {
			if err == nil {
				t.Errorf("渠道 %s 的适配器应在外部伴生工程，扩展 src/channels/ 出现 %s.js 属口径违规（个人微信与扩展桥接必须分格）", name, base)
			}
			continue
		}
		if err != nil {
			t.Errorf("渠道 %s 已在 Default 注册但缺扩展适配器 %s（注册项不等于全渠道支持，缺适配器不得宣传收发可用）", name, adapterPath)
		}
	}
}

// TestSyntheticRegistrationDegradedNotPromoted 闸 3：合成注册的实验语义不被宣传成生产。
func TestSyntheticRegistrationDegradedNotPromoted(t *testing.T) {
	r := NewRegistry()
	r.Register(ChannelSpec{
		Name:         "synthetic_demo",
		Transports:   []Transport{TransportHTTP},
		Label:        "合成渠道",
		Experimental: true,
	})
	if !r.IsChannel("synthetic_demo") {
		t.Fatal("合成渠道应已注册")
	}
	if !r.Supports("synthetic_demo", TransportHTTP) {
		t.Error("合成渠道应支持声明的传输")
	}
	if !r.IsExperimental("synthetic_demo") {
		t.Error("合成实验渠道必须经 IsExperimental 如实暴露，禁止静默转正")
	}
	if Default.IsChannel("synthetic_demo") {
		t.Error("合成注册不得污染 Default 全局注册表")
	}
	if Default.IsExperimental("synthetic_demo") {
		t.Error("未注册进 Default 的名称不应命中 IsExperimental")
	}

	// 未标实验的合成注册走「正式」口径：不命中 IsExperimental（防止读取方把一切
	// 注册项默认当实验，也防止把正式渠道误标）。
	r.Register(ChannelSpec{Name: "synthetic_prod", Transports: []Transport{TransportHTTP}, Label: "合成正式"})
	if r.IsExperimental("synthetic_prod") {
		t.Error("未标 Experimental 的注册项不应命中 IsExperimental")
	}
}

// TestBridgeOutboxParityWithWebhookOutbound 闸 4（B5 单一 sender 能力位，CH-37b刀3）：
// webhook_outbound AI 出站的可出站集合 ≡ registry 中 OutboundPath=bridge_outbox 的集合。
//
// 出站分支（service/webhook_outbound.go sendOutbound）已改为 registry 能力查询驱动
// （channelgw init 经 service.SetBridgeOutboxChannels 装配，分支里不再枚举渠道常量），
// 本闸双向钉住：
//   - 方向 1：registry 有能力但出站不认 = 红（装配断链/注册缺 OutboundPath 时即红）；
//   - 方向 2：出站认但 registry 无能力 = 红（注入被塞入 registry 之外的名字时即红）。
//
// 另附一道静态闸：sendOutbound 分支表不得再把桥接渠道常量写回 case 清单（防双清单回潮）。
func TestBridgeOutboxParityWithWebhookOutbound(t *testing.T) {
	// 批准决议口径：Default 十渠道全部登记 bridge_outbox（九桥接 + CH-16 拼多多首切片
	// 2026-11-09，Experimental）。集合变化属于注册表事件，必须显式改这里
	// （与 TestExperimentalFlagsParityWithBridgeExtension 钉扩展集合同一方式）。
	wantOutbox := map[string]bool{
		"douyin":        true,
		"xiaohongshu":   true,
		"kuaishou":      true,
		"xianyu":        true,
		"tiktok":        true,
		"jd":            true,
		"bilibili":      true,
		"weibo":         true,
		"personal_wx":   true,
		"qq":            true,
		"pdd":           true,
		"taobao":        true,
		"douyin_shop":   true,
		"kuaishou_shop": true,
		"shopee":        true,
		"walmart_us":    true,
	}

	gotOutbox := Default.OutboundChannels(OutboundPathBridgeOutbox)
	if len(gotOutbox) == 0 {
		t.Fatal("registry Default 中没有任何渠道登记 OutboundPath=bridge_outbox（能力位被整体拆除）")
	}
	gotSet := map[string]bool{}
	for _, n := range gotOutbox {
		gotSet[n] = true
		if !wantOutbox[n] {
			t.Errorf("渠道 %q 登记 OutboundPath=bridge_outbox 但不在批准集合里（新增渠道请同步本闸与批准决议）", n)
		}
	}
	for n := range wantOutbox {
		if !gotSet[n] {
			t.Errorf("渠道 %q 应登记 OutboundPath=bridge_outbox（十桥接渠道能力位缺失）", n)
		}
	}

	// 装配事实：channelgw init 把能力集合注入 service（AI 出站桥接分支据此判定）。
	recognized := service.BridgeOutboxChannels()
	if len(recognized) == 0 {
		t.Fatal("service.BridgeOutboxChannels 为空：registry init 的 SetBridgeOutboxChannels 装配断链，AI 桥接出站将全部被拒")
	}

	// 方向 1：registry 有能力但出站不认 = 红。
	for _, n := range gotOutbox {
		if !serviceCapableForParity(n) {
			t.Errorf("方向1红：渠道 %q 在 registry 登记 bridge_outbox，但 webhook_outbound 出站不认（装配断链或判定集缺项）", n)
		}
	}
	// 方向 2：出站认但 registry 无能力 = 红。
	for _, n := range recognized {
		if Default.OutboundPathOf(n) != OutboundPathBridgeOutbox {
			t.Errorf("方向2红：webhook_outbound 认渠道 %q 可出站，但 registry 未登记 bridge_outbox（出站判定集混入了注册表之外的名字）", n)
		}
	}

	// 静态闸：sendOutbound 分支表不得回退成硬编码桥接渠道清单（双清单回潮即红）。
	assertNoBridgeChannelCaseList(t)
}

// serviceCapableForParity 方向断言的出站侧读数（经 service 导出能力查询）。
func serviceCapableForParity(name string) bool {
	for _, n := range service.BridgeOutboxChannels() {
		if n == name {
			return true
		}
	}
	return false
}

// assertNoBridgeChannelCaseList 扫描 sendOutbound 所在文件：任何 `case` 子句里
// 不得出现桥接渠道常量——出站集合只能来自 registry 能力查询（bridgeOutboxCapable）。
func assertNoBridgeChannelCaseList(t *testing.T) {
	t.Helper()
	root := appRepoRoot(t)
	raw, err := os.ReadFile(filepath.Join(root, "user-server", "internal", "service", "webhook_outbound.go"))
	if err != nil {
		t.Fatalf("读取 webhook_outbound.go 失败: %v", err)
	}
	bridgeConsts := []string{
		"ChannelDouyin", "ChannelXiaohongshu", "ChannelTiktok", "ChannelXianyu", "ChannelKuaishou",
		"ChannelJD", "ChannelBilibili", "ChannelWeibo", "ChannelPersonalWX",
		"ChannelTaobao", "ChannelDouyinShop", "ChannelKuaishouShop", "ChannelShopee", "ChannelWalmartUS",
	}
	for i, line := range strings.Split(string(raw), "\n") {
		trimmed := strings.TrimSpace(line)
		if !strings.HasPrefix(trimmed, "case ") {
			continue
		}
		for _, c := range bridgeConsts {
			if strings.Contains(trimmed, c) {
				t.Errorf("webhook_outbound.go:%d 桥接渠道常量 %s 出现在 case 子句里（双清单回潮：出站集合必须由 registry 能力查询驱动）", i+1, c)
			}
		}
	}
	// 能力查询的住址（specs/024 B1 重构后迁移）：sendOutbound 本体不再含渠道分支，
	// 桥接能力位查询收敛在 outbound_registry.go 的 outboundSenderFor 回退里
	//（2026-11-17 B1 收口勘误：本闸此前仍要求 webhook_outbound.go 内出现
	// bridgeOutboxCapable(channel) 字面量，与注册表化后的代码位置脱节）。
	regRaw, err := os.ReadFile(filepath.Join(root, "user-server", "internal", "service", "outbound_registry.go"))
	if err != nil {
		t.Fatalf("读取 outbound_registry.go 失败: %v", err)
	}
	if !strings.Contains(string(regRaw), "bridgeOutboxCapable(") {
		t.Error("outbound_registry.go 未发现桥接分支的 registry 能力查询（bridgeOutboxCapable），能力位驱动被拆除")
	}
	for i, line := range strings.Split(string(raw), "\n") {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "//") || strings.HasPrefix(trimmed, "func bridgeOutboxCapable") {
			continue
		}
		if strings.Contains(trimmed, "bridgeOutboxCapable(") {
			t.Errorf("webhook_outbound.go:%d 不应再直接做桥接能力查询（B1 注册表化：查询收口在 outbound_registry.go）", i+1)
		}
	}
}

// TestEveryRegisteredChannelInChannelCapsAndCapregistry 闸 5（2026-11-19 二次审核新增，
// v3.92.0/v3.98.0 两次 ENUM 漂移与 channelcaps 缺口的防复发门）：
// Default 注册表的每个渠道必须三面齐全——
//
//	① channelcaps.Known（缺 = RenderForChannel 直接报「出站不支持该渠道」，AI 回复静默失败；
//	② capregistry 有 DMReceive 条目（缺 = 能力运行视图/矩阵文档看不到该渠道）；
//	③ channel_type_enum 含该值（缺 = channel_agent_bindings 落库被 PG 拒写，v3.92.0/v3.98.0
//	   两次补枚举均由此触发）。
//
// 三面任一缺口的症状都是「注册了但链路某一段静默断」，且既有门禁（入站词表/parity/race）
// 全部拦不住——本闸把注册表事实与三张面表锁死，新增渠道漏登记即红。
func TestEveryRegisteredChannelInChannelCapsAndCapregistry(t *testing.T) {
	capDM := map[string]bool{}
	for _, e := range capregistry.All() {
		if e.Cap == capregistry.CapDMReceive {
			capDM[e.Platform] = true
		}
	}
	for _, name := range Default.Names() {
		if !channelcaps.Known(name) {
			t.Errorf("渠道 %s 未在 channelcaps 登记 manifest——出站渲染会拒绝它的 AI 回复（出站不支持该渠道）", name)
		}
		if !capDM[name] {
			t.Errorf("渠道 %s 未在 capregistry 登记 DMReceive 条目——能力运行视图缺渠道", name)
		}
	}
	// ③ 枚举面（channel_type_enum 含每个注册渠道值）是 DB 事实，由 v3.92.0/v3.98.0
	// 迁移及其测试承载；本闸与迁移测试共同构成「注册表↔面表」全链锁。
}

// TestMineModeChannelsParity P0-c 闸 6（D1/D7/D10）：
// Default 中每个 MineMode != none 渠道必须四面齐全——
//
//	① channelcaps.Known（发掘产线渲染 manifest 存在）；
//	② 有 LeadAdapter 工厂（LeadAdapterForPlatform 不返回空/默认空 channel）；
//	③ service 侧发掘资格投影相等（SetLeadMiningChannels 装配未断链）；
//	④ Bridge 侧投影（MineModeBridge 集合）与 service.LeadMiningChannels 交集一致。
//
// 任一缺口 = 「注册了但发掘静默跳过」，既有网关（入站词表/出站 parity）拦不住。
func TestMineModeChannelsParity(t *testing.T) {
	bridgeMining := map[string]bool{}
	allMining := map[string]bool{}
	for _, name := range Default.Names() {
		mode := Default.MineModeOf(name)
		if mode == MineModeNone {
			continue
		}
		allMining[name] = true
		if mode == MineModeBridge {
			bridgeMining[name] = true
		}
		if !channelcaps.Known(name) {
			t.Errorf("MineMode=%s 渠道 %s 未在 channelcaps 登记——发掘产线渲染会拒绝它", mode, name)
		}
		adapter := service.LeadAdapterForPlatform(name)
		if adapter == nil || strings.TrimSpace(adapter.Channel()) == "" {
			t.Errorf("MineMode=%s 渠道 %s 无 LeadAdapter 工厂——发掘无法产出渠道专属线索", mode, name)
		}
	}

	if len(allMining) == 0 {
		t.Fatal("Default 中没有任何渠道登记 MineMode != none（发掘资格能力位被整体拆除）")
	}

	// ③ 投影相等：service 侧资格集合 ⊇ 注册表发掘渠道（含直连 webhook 渠道的额外投影）。
	projected := map[string]bool{}
	for _, n := range service.LeadMiningChannels() {
		projected[n] = true
	}
	for name := range allMining {
		if !projected[name] {
			t.Errorf("方向1红：渠道 %s MineMode=%s 已登记，但 service.LeadMiningChannels 未投影（装配断链）", name, Default.MineModeOf(name))
		}
	}

	// ④ Bridge 侧投影：每个 bridge 渠道必须进入 service 投影；非 bridge 的注册渠道
	// 若被误投影成 bridge 出站集合则视为双清单回潮。
	for name := range bridgeMining {
		if !projected[name] {
			t.Errorf("Bridge 渠道 %s 未投影到 service 发掘资格集合", name)
		}
		if Default.OutboundPathOf(name) != OutboundPathBridgeOutbox {
			t.Errorf("MineMode=bridge 渠道 %s 未登记 OutboundPath=bridge_outbox（入站/出站能力位漂移）", name)
		}
	}

	// Direct 直连渠道（飞书/企微/TG/WA/QQ 等）投影校验：
	for _, name := range DirectMineChannels {
		if !projected[name] {
			t.Errorf("直连渠道 %s 未投影到 service 发掘资格集合（P0-c 全渠道覆盖漏项）", name)
		}
	}
}
