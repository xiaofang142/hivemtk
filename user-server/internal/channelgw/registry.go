package channelgw

import (
	"sort"
	"sync"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/channelgroup"
	"hivemtk-user/internal/service"
)

// OutboundPath 出站路径能力位（B5 单一 sender 能力位，CH-37b刀3 批准决议）：
// 声明该渠道的 AI 出站走哪条下发路径。webhook_outbound 的桥接分支据此判定
// （能力查询驱动，分支里不再维护第二份渠道清单），人工/触达路径的白名单
// 同源自本注册表（bridge 包 SetBridgeChannels 装配）。
const (
	// OutboundPathBridgeOutbox 桥接出库队列：AI 回复落 message_hub(status=pending)，
	// 由浏览器扩展/桌面伴生经 GET /api/channelbus/outbox 领取投递。
	OutboundPathBridgeOutbox = "bridge_outbox"
	// OutboundPathNone 无服务端出站路径（只入站/暂不出站的渠道预留）。
	OutboundPathNone = "none"
	// direct_api（平台直连接口下发）将来预留，本刀不实现。
)

// MineMode 线索发掘能力位（P0-c，D1/D7/D10）：声明一个渠道的入站是否参与主引擎发掘。
//
//   - MineModeNone：不参与发掘（默认；未声明即无）。
//   - MineModeBridge：经 Bridge 扩展上报入站的渠道（douyin/xhs/tiktok/…）。
//   - MineModeDirect：渠道服务端 webhook 直连入站（feishu/wecom/tg/wa/…）。
//
// 唯一真值源是本注册表；init() 把 MineMode != none 的渠道投影给 service
// （SetLeadMiningChannels），取代原先散落的两处 leadMiningChannels map。
const (
	MineModeNone   = "none"
	MineModeBridge = "bridge"
	MineModeDirect = "direct"
)

// ChannelSpec 渠道注册表条目：声明一个渠道的身份与支持传输。
//
// 渠道统一收敛到本注册表；新增渠道仅需 Register 一处，传输校验自动生效。
type ChannelSpec struct {
	Name       string
	Transports []Transport
	Label      string
	// Experimental 能力降级声明（B8）：渠道已注册、链路可跑通，但选择器/字段未经
	// 真机校准，不保证生产级正确率。行为不变（不删不拦），仅显式记录成熟度，
	// 供诊断/展示层如实标注——替代「默认即生产可用」的过度声明。
	Experimental bool
	// OutboundPath 出站路径能力位（B5）：取值 OutboundPathBridgeOutbox /
	// OutboundPathNone。空串 = 未声明（语义同 none，但没有出站分支会认它）。
	// qq/feishu/dingtalk/weixin）不在本注册表，不受影响。
	OutboundPath string
	// MineMode 线索发掘能力位（P0-c）：none/bridge/direct。空串语义同 none。
	// 本注册表是发掘渠道准入的唯一真值源；init() 投影给 service。
	MineMode  string
	GroupCode string
}

type GroupSpec struct {
	Code         string
	Name         string
	Direction    string
	Transports   []Transport
	OutboundPath string
	MineMode     string
	Capabilities map[string]any
	Experimental bool
	Enabled      bool
}

// Registry 渠道注册表（并发安全，支持运行时追加注册）。
type Registry struct {
	mu     sync.RWMutex
	specs  map[string]ChannelSpec
	groups map[string]GroupSpec
}

// NewRegistry 创建空注册表。
func NewRegistry() *Registry {
	return &Registry{specs: make(map[string]ChannelSpec), groups: make(map[string]GroupSpec)}
}

// Register 注册渠道（同名覆盖）。
func (r *Registry) Register(spec ChannelSpec) {
	if spec.Name == "" {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	r.specs[spec.Name] = spec
}

// Spec 查询渠道条目。
func (r *Registry) Spec(name string) (ChannelSpec, bool) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	s, ok := r.specs[name]
	return s, ok
}

// IsChannel 判断是否为已注册渠道（取代散落的白名单判断）。
func (r *Registry) IsChannel(name string) bool {
	r.mu.RLock()
	defer r.mu.RUnlock()
	_, ok := r.specs[name]
	return ok
}

// IsExperimental 渠道是否登记为实验性（B8：kuaishou 选择器纯模式猜测、零真机校准）。
func (r *Registry) IsExperimental(name string) bool {
	r.mu.RLock()
	defer r.mu.RUnlock()
	s, ok := r.specs[name]
	return ok && s.Experimental
}

// OutboundPathOf 查询渠道的出站路径能力位（B5）。
// 未注册或未声明的渠道返回空串（与 OutboundPathNone 的差别：none 是显式声明
// 「无出站路径」，空串是「登记时没写这一位」）。
func (r *Registry) OutboundPathOf(name string) string {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return r.specs[name].OutboundPath
}

// OutboundChannels 返回登记了指定出站路径的渠道名（排序）。
// B5：OutboundPathBridgeOutbox 的返回值即 AI 桥接出站分支的能力集合
// （经 SetBridgeOutboxChannels 装配给 service，新增渠道只登记这里即自动获得出站路径）。
func (r *Registry) OutboundChannels(path string) []string {
	r.mu.RLock()
	defer r.mu.RUnlock()
	names := make([]string, 0, len(r.specs))
	for n, s := range r.specs {
		if s.OutboundPath == path {
			names = append(names, n)
		}
	}
	sort.Strings(names)
	return names
}

// MineModeOf 查询渠道的线索发掘能力位；未注册/未声明返回 MineModeNone。
func (r *Registry) MineModeOf(name string) string {
	r.mu.RLock()
	defer r.mu.RUnlock()
	mode := r.specs[name].MineMode
	if mode == "" {
		return MineModeNone
	}
	return mode
}

// DirectMineChannels 服务端 webhook 直连入站的发掘渠道（P0-c）。
// 这些渠道不经桥接扩展，因此不进 Default 注册表（不登记 transports/outbound/adapter），
// 但同样是「聚合消息有多少渠道，发掘就要有多少渠道」覆盖范围。
// 与注册表的 ChannelSpec.MineMode=direct 同一语义，统一由 LeadMiningChannels 投影。
var DirectMineChannels = []string{
	"wecom", "feishu", "telegram", "whatsapp", "qq", "wechat", "weixin",
	"personal_wx", "dingtalk", "sms", "email", "wecomcs", "wecom_listener", "onebot", "slack", "wecombot", "custom", "web_embed",
}

// LeadMiningChannels 返回参与线索发掘的渠道名（MineMode != none + 直连渠道，排序去重）。
// 该集合在 init() 一次性投影给 service，作为 channelEnabled 的默认资格源。
func (r *Registry) LeadMiningChannels() []string {
	r.mu.RLock()
	set := make(map[string]struct{}, len(r.specs)+len(DirectMineChannels))
	for n, s := range r.specs {
		if s.MineMode != "" && s.MineMode != MineModeNone {
			set[n] = struct{}{}
		}
	}
	r.mu.RUnlock()
	for _, n := range DirectMineChannels {
		set[n] = struct{}{}
	}
	names := make([]string, 0, len(set))
	for n := range set {
		names = append(names, n)
	}
	sort.Strings(names)
	return names
}

// Supports 判断渠道是否支持指定传输。
func (r *Registry) Supports(name string, t Transport) bool {
	r.mu.RLock()
	defer r.mu.RUnlock()
	s, ok := r.specs[name]
	if !ok {
		return false
	}
	for _, tr := range s.Transports {
		if tr == t {
			return true
		}
	}
	return false
}

// Names 返回已注册渠道名（排序，日志/诊断用）。
func (r *Registry) Names() []string {
	r.mu.RLock()
	defer r.mu.RUnlock()
	names := make([]string, 0, len(r.specs))
	for n := range r.specs {
		names = append(names, n)
	}
	sort.Strings(names)
	return names
}

func (r *Registry) RegisterGroup(spec GroupSpec) {
	if spec.Code == "" {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.groups == nil {
		r.groups = make(map[string]GroupSpec)
	}
	r.groups[spec.Code] = spec
}

func (r *Registry) GroupSpec(code string) (GroupSpec, bool) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	spec, ok := r.groups[code]
	return spec, ok
}

func (r *Registry) IsGroup(code string) bool {
	r.mu.RLock()
	defer r.mu.RUnlock()
	_, ok := r.groups[code]
	return ok
}

func (r *Registry) SupportsGroup(code string, transport Transport) bool {
	r.mu.RLock()
	defer r.mu.RUnlock()
	spec, ok := r.groups[code]
	if !ok {
		return false
	}
	for _, item := range spec.Transports {
		if item == transport {
			return true
		}
	}
	return false
}

func (r *Registry) OutboundGroups(path string) []string {
	r.mu.RLock()
	defer r.mu.RUnlock()
	codes := make([]string, 0, len(r.groups))
	for code, spec := range r.groups {
		if spec.OutboundPath == path {
			codes = append(codes, code)
		}
	}
	sort.Strings(codes)
	return codes
}

func (r *Registry) MineModeOfGroup(code string) string {
	r.mu.RLock()
	defer r.mu.RUnlock()
	mode := r.groups[code].MineMode
	if mode == "" {
		return MineModeNone
	}
	return mode
}

func (r *Registry) GroupNames() []string {
	r.mu.RLock()
	defer r.mu.RUnlock()
	names := make([]string, 0, len(r.groups))
	for code := range r.groups {
		names = append(names, code)
	}
	sort.Strings(names)
	return names
}

func (r *Registry) GroupCodeOf(channel string) string {
	r.mu.RLock()
	defer r.mu.RUnlock()
	normalized := NormalizeChannel(channel)
	if spec, ok := r.specs[normalized]; ok && spec.GroupCode != "" {
		return spec.GroupCode
	}
	if channelgroup.KnownGroupCode(normalized) {
		return normalized
	}
	if normalized == model.ChannelWeComListener {
		return channelgroup.CodeSageX
	}
	return ""
}

func (r *Registry) ChannelsInGroup(groupCode string) []string {
	r.mu.RLock()
	defer r.mu.RUnlock()
	names := make([]string, 0)
	for name, spec := range r.specs {
		if spec.GroupCode == groupCode {
			names = append(names, name)
		}
	}
	sort.Strings(names)
	return names
}

// Default 全局默认注册表：桥接渠道。
// 成熟度两级以 ChannelSpec.Experimental 为准（CS-07 支持等级口径）：
//   - 正式（未标实验）：douyin/xiaohongshu/xianyu/tiktok——2026-07~08 真机校准与风控实测记录在案；
//   - 实验性（Experimental: true）：kuaishou（B8 纯模式猜测零真机）与 jd/bilibili/weibo/personal_wx
//     （2026-11 六渠道统一接待，选择器未真机校准/伴生未交付）。
//
// 出站路径（B5 单一 sender 能力位）：九渠道一律 OutboundPath=bridge_outbox——AI 回复与
// 人工/触达消息都经桥接出库队列下发，SenderID ≡ accountID。webhook 直发渠道
// （wecom/telegram/whatsapp/qq/feishu/dingtalk/weixin）不在本注册表，不受影响。
//
// 实验集合与扩展侧 EXPERIMENTAL_CHANNELS（hivemtk-bridge/src/core/constants.js）同步维护，
// 由 registry_parity_test.go 双向钉住；注册但缺扩展适配器的渠道不得宣传为全支持。
// OutboundPath 能力集合与 webhook_outbound 桥接分支的恒等亦由 registry_parity_test.go
// 双向钉住（registry 有能力但出站不认 = 红；出站认但 registry 无能力 = 红）。
//
// 传输：bridge 扩展三通道（POST /api/channelbus/gateway、GET /api/channelbus/outbox、
// POST /api/channelbus/outbox/ack）。
var Default = NewRegistry()

func init() {
	for _, spec := range []ChannelSpec{
		{Name: model.ChannelDouyin, Transports: []Transport{TransportHTTP}, Label: "抖音", OutboundPath: OutboundPathBridgeOutbox, MineMode: MineModeBridge},
		{Name: model.ChannelXHS, Transports: []Transport{TransportHTTP}, Label: "小红书", OutboundPath: OutboundPathBridgeOutbox, MineMode: MineModeBridge},
		// B8：快手网页 IM 选择器是 2026-08 观察的 [class*=…] 模式猜测，无真机
		// 校准、无回归测试——标 experimental（能力如实降级，链路保留）。
		{Name: model.ChannelKuaishou, Transports: []Transport{TransportHTTP}, Label: "快手", Experimental: true, OutboundPath: OutboundPathBridgeOutbox, MineMode: MineModeBridge},
		{Name: model.ChannelXianyu, Transports: []Transport{TransportHTTP}, Label: "闲鱼", OutboundPath: OutboundPathBridgeOutbox, MineMode: MineModeBridge},
		{Name: model.ChannelTikTok, Transports: []Transport{TransportHTTP}, Label: "TikTok", OutboundPath: OutboundPathBridgeOutbox, MineMode: MineModeBridge},
		// 2026-11 六渠道统一接待新增：
		//   - jd/bilibili/weibo：网页私信选择器已有公开页面结构证据，但未真机校准；
		//   - personal_wx：服务端协议就绪，桌面伴生尚未交付（外部工程）。
		// 四者一律 Experimental，链路可跑但不宣称生产可用。
		{Name: model.ChannelJD, Transports: []Transport{TransportHTTP}, Label: "京东", Experimental: true, OutboundPath: OutboundPathBridgeOutbox, MineMode: MineModeBridge},
		{Name: model.ChannelBilibili, Transports: []Transport{TransportHTTP}, Label: "B站", Experimental: true, OutboundPath: OutboundPathBridgeOutbox, MineMode: MineModeBridge},
		{Name: model.ChannelWeibo, Transports: []Transport{TransportHTTP}, Label: "微博", Experimental: true, OutboundPath: OutboundPathBridgeOutbox, MineMode: MineModeBridge},
		{Name: model.ChannelPersonalWX, Transports: []Transport{TransportHTTP}, Label: "个人微信", Experimental: true, OutboundPath: OutboundPathBridgeOutbox, MineMode: MineModeBridge},
		{Name: model.ChannelQQ, Transports: []Transport{TransportHTTP}, Label: "QQ", Experimental: true, OutboundPath: OutboundPathBridgeOutbox, MineMode: MineModeBridge},
		// 入口 https://mms.pinduoduo.com/chat-merchant/index.html（A+V 实证，登录墙后）；
		// 选择器为 X 级历史源码实证（ChatGPT-On-CS v1.4.5 静态源：.msg-list/.onemsg/
		// 评估报告 §5.1 复读），本方真机未校准——一律 Experimental，能力如实降级。
		{Name: model.ChannelPDD, Transports: []Transport{TransportHTTP}, Label: "拼多多", Experimental: true, OutboundPath: OutboundPathBridgeOutbox, MineMode: MineModeBridge},
		// 桥侧 fail-closed 适配器（无真机校准选择器=拒启/拒发），一律 Experimental。
		// 入站只走浏览器桥 POST /api/channelbus/gateway，出站走 bridge_outbox 能力位。
		{Name: model.ChannelTaobao, Transports: []Transport{TransportHTTP}, Label: "淘宝/天猫(千牛)", Experimental: true, OutboundPath: OutboundPathBridgeOutbox, MineMode: MineModeBridge},
		{Name: model.ChannelDouyinShop, Transports: []Transport{TransportHTTP}, Label: "抖店飞鸽", Experimental: true, OutboundPath: OutboundPathBridgeOutbox, MineMode: MineModeBridge},
		{Name: model.ChannelKuaishouShop, Transports: []Transport{TransportHTTP}, Label: "快手小店(快语)", Experimental: true, OutboundPath: OutboundPathBridgeOutbox, MineMode: MineModeBridge},
		{Name: model.ChannelShopee, Transports: []Transport{TransportHTTP}, Label: "Shopee", Experimental: true, OutboundPath: OutboundPathBridgeOutbox, MineMode: MineModeBridge},
		{Name: model.ChannelWalmartUS, Transports: []Transport{TransportHTTP}, Label: "Walmart", Experimental: true, OutboundPath: OutboundPathBridgeOutbox, MineMode: MineModeBridge},
	} {
		spec.GroupCode = channelgroup.CodeSageX
		Default.Register(spec)
	}
	for _, seed := range channelgroup.InitialSeeds() {
		transports := make([]Transport, 0, len(seed.Transports))
		for _, transport := range seed.Transports {
			switch transport {
			case "http":
				transports = append(transports, TransportHTTP)
			case "websocket":
				transports = append(transports, TransportWebSocket)
			}
		}
		Default.RegisterGroup(GroupSpec{
			Code: seed.Code, Name: seed.Name, Direction: seed.Direction, Transports: transports,
			OutboundPath: seed.OutboundPath, MineMode: seed.MineMode, Capabilities: seed.Capabilities,
			Experimental: seed.Experimental, Enabled: seed.Enabled,
		})
	}

	// B5 运行时单源装配：AI 出站桥接分支（service/webhook_outbound.go sendOutbound）
	// 的可出站判定集合取自本注册表的能力位。新增渠道只登记 registry（带
	// OutboundPath=bridge_outbox）即自动获得出站路径，无需改任何第二处。
	// 与 bridge/channel.go 对人工/触达白名单的 SetBridgeChannels 同一装配模式；
	// 恒等由 TestBridgeOutboxParityWithWebhookOutbound 双向钉住。
	service.SetBridgeOutboxChannels(Default.OutboundChannels(OutboundPathBridgeOutbox))
	service.SetBridgeOutboxGroups(Default.OutboundGroups(OutboundPathBridgeOutbox))

	// P0-c 运行时单源装配：线索发掘渠道资格（MineMode != none + 直连渠道）在此
	// 一次性投影给 service，channelEnabled 默认全纳入这份集合，租户配置只表达显式关闭。
	service.SetLeadMiningChannels(Default.LeadMiningChannels())
}
