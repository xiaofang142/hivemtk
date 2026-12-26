package service

import (
	"context"
	"crypto/sha1"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/url"
	"strings"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/channelgroup"
	"hivemtk-user/internal/pkg/sourcechannel"
	"hivemtk-user/internal/pkg/utils/logger"
)

// 线索通知的可读文案。
//
// 硬约束（用户明确要求）：通知正文里**不能出现任何编码常量**——
// 不能出现 UUID、`personal_wx`、`lead_mining`、`/lead-mining` 这类内部标识，
// 所有字段都必须是运营看得懂的实际值：渠道叫什么、账号叫什么、客户叫什么、
// 命中了哪些词、线索讲了什么、点哪里看详情。
//
// 名称解析失败时降级为原始值而不是留空：宁可显示 `wxid_abc` 让人知道是谁，
// 也不要显示空白让人以为漏了。

// channelDisplayName 把渠道代码翻成中文名。
// 与前端渠道常量表同源（src/constants/channel*），新增渠道在此补一行即可。
var channelDisplayNames = map[string]string{
	"personal_wx":    "微信",
	"weixin":         "微信",
	"wx":             "微信",
	"wecom":          "企业微信自建应用",
	"wecom_listener": "企业微信",
	"wecomcs":        "企业微信客服",
	"qq":             "QQ",
	"douyin":         "抖音",
	"douyin_web":     "抖音",
	"xiaohongshu":    "小红书",
	"xhs":            "小红书",
	"kuaishou":       "快手",
	"xianyu":         "闲鱼",
	"telegram":       "Telegram",
	"tg":             "Telegram",
	"whatsapp":       "WhatsApp",
	"feishu":         "飞书",
	"lark":           "飞书",
	"dingtalk":       "钉钉",
	"email":          "邮件",
	"mail":           "邮件",
	"sms":            "短信",
	"tiktok":         "TikTok",
	"wechat":         "微信公众号",
	"web":            "网页客服",
	"web_embed":      "网页客服",
	"wecom_cs":       "企业微信",
}

func channelDisplayName(code string) string {
	normalized := strings.ToLower(strings.TrimSpace(code))
	if normalized == "" {
		return "未知渠道"
	}
	if name, ok := channelDisplayNames[normalized]; ok {
		return name
	}
	normalized = sourcechannel.Normalize(normalized)
	if name, ok := channelDisplayNames[normalized]; ok {
		return name
	}
	if groupCode := normalizeServiceGroupCode(normalized); groupCode != "" {
		for _, seed := range channelgroup.InitialSeeds() {
			if seed.Code == groupCode {
				return seed.Name
			}
		}
	}
	return code
}

// leadRoleDisplayName 把线索角色翻成中文。
func leadRoleDisplayName(role string) string {
	switch strings.ToLower(strings.TrimSpace(role)) {
	case "demand":
		return "需求线索"
	case "supply":
		return "供货线索"
	case "resource":
		return "资源线索"
	case "broker":
		return "中介线索"
	case "":
		return "待分类"
	}
	return role
}

// clueStatusDisplayName 把线索状态翻成中文。
func clueStatusDisplayName(status string) string {
	switch strings.ToLower(strings.TrimSpace(status)) {
	case "new":
		return "新线索"
	case "candidate":
		return "待审核"
	case "notified":
		return "已通知"
	case "following":
		return "跟进中"
	case "qualified":
		return "已验证"
	case "converted", "won":
		return "已转化"
	case "ignored":
		return "已忽略"
	case "invalid":
		return "无效"
	case "lost":
		return "已流失"
	case "":
		return "新线索"
	}
	return status
}

// leadNotifyNames 一次通知需要的全部人名/账号名。
type leadNotifyNames struct {
	Channel   string // 渠道中文名
	Account   string // 渠道账号名
	Customer  string // 客户名（群聊时为群名 + 发言人）
	Keywords  string // 命中关键词，顿号分隔
	Role      string // 线索角色中文名
	Status    string // 状态中文名
	Score     int64  // 意向分
	Summary   string // 线索摘要
	DetailURL string // 短链
}

// resolveLeadNotifyNames 解析通知所需的可读名称。
//
// 顺序：先用线索行里已有的值（归档时已落库），缺失再回查账号表。
// 回查失败不阻断通知——名称缺失只影响可读性，不影响线索本身。
func (s *LeadNotifyService) resolveLeadNotifyNames(ctx context.Context, tid uint, in ArchiveClueInput, clue *model.Clue) leadNotifyNames {
	names := leadNotifyNames{
		Channel:  channelDisplayName(in.SourceChannel),
		Customer: strings.TrimSpace(in.Name),
		Keywords: leadNotifyKeywords(in, clue),
		Role:     leadRoleDisplayName(""),
		Summary:  strings.TrimSpace(in.Summary),
	}
	// 线索行是权威：归档时已把渠道/客户/角色/意向分写进去，优先用它。
	if clue != nil {
		if v := strings.TrimSpace(clue.Name); v != "" {
			names.Customer = v
		}
		if v := strings.TrimSpace(clue.GroupName); v != "" && clue.IsGroup {
			names.Customer = v + "（群）" + names.Customer
		}
		if v := strings.TrimSpace(clue.SourceChannel); v != "" {
			names.Channel = channelDisplayName(v)
		}
		if v := strings.TrimSpace(clue.Summary); v != "" {
			names.Summary = v
		}
		names.Role = leadRoleDisplayName(clue.LeadRole)
		names.Score = clue.IntentScore
	}
	// 账号名：channel_accounts.name 是运营自己起的名字（如「HiveMtk-抖音」）。
	if s.accounts != nil {
		if id, err := parseLeadNotifySourceAccountID(in.SourceAccountID); err == nil && id > 0 {
			if acc, err := s.accounts.GetByID(ctx, tid, id); err == nil && acc != nil {
				if name := strings.TrimSpace(acc.Name); name != "" {
					names.Account = name
				}
				// 账号名拿到就够了；渠道名以线索行为准（账号表不含渠道代码）。
				_ = acc
			}
		}
	}
	if names.Account == "" {
		names.Account = strings.TrimSpace(in.SourceAccountID)
	}
	if names.Customer == "" {
		names.Customer = "未知客户"
	}
	if names.Keywords == "" {
		names.Keywords = "未记录命中词"
	}
	return names
}

// parseLeadNotifySourceAccountID 把来源账号标识解析为 channel_accounts 主键。
//
// 归属链路里 source_account_id 可能是内部 ID，也可能是渠道侧账号串；
// 只有能解析成数字才回查账号名，否则原样展示（不猜、不编）。
func parseLeadNotifySourceAccountID(raw string) (uint, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return 0, fmt.Errorf("empty")
	}
	var id uint
	if _, err := fmt.Sscanf(raw, "%d", &id); err != nil {
		return 0, err
	}
	return id, nil
}

// leadNotifyKeywords 取「命中了哪些词」。
//
// 优先级：线索行显式记录的命中词 → evidence_json 里 current 证据的 matched_keywords。
// 判定模型本来就会输出 matched_keywords，但此前只用于打标签、没有落库，
// 运营看不到「为什么算线索」，所以这里顺着证据再捞一次。
func leadNotifyKeywords(in ArchiveClueInput, clue *model.Clue) string {
	if len(in.MatchedKeywords) > 0 {
		return strings.Join(dedupeLeadNotifyWords(in.MatchedKeywords), "、")
	}
	// 线索行的 user_info 是归档时写入的权威副本（含判定命中的关键词）。
	if clue != nil && strings.TrimSpace(clue.UserInfo) != "" {
		var ui map[string]any
		if json.Unmarshal([]byte(clue.UserInfo), &ui) == nil {
			if words := leadNotifyKeywordList(ui["matched_keywords"]); len(words) > 0 {
				return strings.Join(dedupeLeadNotifyWords(words), "、")
			}
		}
	}
	raw := strings.TrimSpace(in.EvidenceJSON)
	if raw == "" {
		return ""
	}
	var evidence []map[string]any
	if err := json.Unmarshal([]byte(raw), &evidence); err != nil {
		return ""
	}
	// 优先取 current 覆盖层（本轮真实命中），没有就用全部证据的并集。
	pick := func(onlyCurrent bool) []string {
		var out []string
		for _, ev := range evidence {
			if onlyCurrent {
				if cov, _ := ev["coverage"].(string); strings.TrimSpace(cov) != "current" {
					continue
				}
			}
			switch v := ev["matched_keywords"].(type) {
			case []any:
				for _, item := range v {
					if s, ok := item.(string); ok {
						out = append(out, s)
					}
				}
			case []string:
				out = append(out, v...)
			}
		}
		return out
	}
	words := pick(true)
	if len(words) == 0 {
		words = pick(false)
	}
	return strings.Join(dedupeLeadNotifyWords(words), "、")
}

// leadNotifyKeywordList 把 jsonb 里的数组归一化成字符串切片。
func leadNotifyKeywordList(v any) []string {
	switch list := v.(type) {
	case []any:
		out := make([]string, 0, len(list))
		for _, item := range list {
			if s, ok := item.(string); ok {
				out = append(out, s)
			}
		}
		return out
	case []string:
		return list
	}
	return nil
}

func dedupeLeadNotifyWords(in []string) []string {
	seen := make(map[string]struct{}, len(in))
	out := make([]string, 0, len(in))
	for _, w := range in {
		w = strings.TrimSpace(w)
		if w == "" {
			continue
		}
		if _, dup := seen[w]; dup {
			continue
		}
		seen[w] = struct{}{}
		out = append(out, w)
	}
	return out
}

// buildLeadNotifyCard 生成外部通道（企微/飞书）的线索通知正文。
//
// 结构固定为六段，运营扫一眼就能判断要不要跟进：
//
//	渠道 / 账号 / 客户 → 命中关键词 → 线索摘要 → 角色与意向分 → 详情短链
//
// 不含任何 UUID、渠道代码、内部路径常量。
func buildLeadNotifyCard(n leadNotifyNames) (title, content string) {
	title = fmt.Sprintf("新线索｜%s·%s", n.Channel, n.Customer)
	if len([]rune(title)) > 60 {
		title = string([]rune(title)[:60])
	}
	var b strings.Builder
	fmt.Fprintf(&b, "渠道：%s\n", n.Channel)
	fmt.Fprintf(&b, "账号：%s\n", n.Account)
	fmt.Fprintf(&b, "客户：%s\n", n.Customer)
	fmt.Fprintf(&b, "线索类型：%s（意向分 %d）\n", n.Role, n.Score)
	if strings.TrimSpace(n.Status) != "" {
		fmt.Fprintf(&b, "当前状态：%s\n", n.Status)
	}
	fmt.Fprintf(&b, "命中关键词：%s\n", n.Keywords)
	fmt.Fprintf(&b, "线索摘要：%s\n", n.Summary)
	if strings.TrimSpace(n.DetailURL) != "" {
		fmt.Fprintf(&b, "查看详情：%s\n", n.DetailURL)
	}
	return title, strings.TrimSpace(b.String())
}

// buildLeadNotifyShortLink 为线索详情生成系统短链。
//
// 复用系统既有短链能力（short_links + /api/s/:code 跳转），不另造一套：
// 短链目标是前端线索列表页并带上 clue_id，点开即定位到这条线索。
// 目标必须是 https（短链服务铁律 #24），基址取 PUBLIC_BASE_URL。
//
// 失败时返回空串而不是半成品 URL：宁可这条通知没有链接，
// 也不要把一个打不开的地址发给客户负责人。
func (s *LeadNotifyService) buildLeadNotifyShortLink(ctx context.Context, clueID string) string {
	if s == nil || s.shortLinks == nil {
		return ""
	}
	clueID = strings.TrimSpace(clueID)
	if clueID == "" {
		return ""
	}
	base := frontendBaseURL(ctx)
	if base == "" {
		logger.Ctx(ctx).Warn().Msg("[lead-notify] FRONTEND_URL 未配置，线索通知不带详情链接")
		return ""
	}
	target := base + "/#/clue/list?clue_id=" + url.QueryEscape(clueID)
	code := leadNotifyShortCode(clueID)
	link, err := s.shortLinks.Ensure(ctx, target, code, "线索详情通知")
	if err != nil {
		logger.Ctx(ctx).Warn().Err(err).Str("clue_id", clueID).
			Msg("[lead-notify] 线索详情短链生成失败，本条通知不带链接")
		return ""
	}
	return base + "/api/s/" + link
}

// leadNotifyShortCode 由线索 ID 派生稳定短码。
//
// 同一线索重试/重复通知必须复用同一个短码：短链表里 short_code 唯一，
// 随机码会在每次重试时生成一条新短链，越积越多且统计口径全乱。
func leadNotifyShortCode(clueID string) string {
	sum := sha1.Sum([]byte("clue:" + strings.TrimSpace(clueID)))
	return "c" + hex.EncodeToString(sum[:])[:10]
}

// leadNotifyShortLinkStore 线索通知所需的短链能力（最小接口）。
//
// 只暴露「确保某短码指向某目标」这一件事：调用方不关心短链内部是新建还是复用，
// service 层也不持有 gorm 句柄（见 arch_gorm_guard_test.go）。
type leadNotifyShortLinkStore interface {
	Ensure(ctx context.Context, targetURL, shortCode, title string) (string, error)
}

// 编译期校验：卡片短链适配器必须满足本接口。
var _ leadNotifyShortLinkStore = (*leadNotifyShortLinkAdapter)(nil)

// buildLeadNotifyTitle 通知标题（两条线索通知路径共用）。
func buildLeadNotifyTitle(clue *model.Clue) string {
	if clue == nil {
		return "发现新线索"
	}
	title := fmt.Sprintf("新线索｜%s·%s", channelDisplayName(clue.SourceChannel), leadNotifyCustomerLabel(clue))
	if r := []rune(title); len(r) > 60 {
		title = string(r[:60])
	}
	return title
}
