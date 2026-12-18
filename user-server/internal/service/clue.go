package service

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"hivemtk-user/internal/dto"
	"hivemtk-user/internal/model"
	"hivemtk-user/internal/repository"
)

// ClueService 线索域业务服务。
//
// 依赖在装配点注入：repo 由 router/app 用显式连接构造，
// scoreSvc 可为 nil（未注入时导入后不补算评分）。
type ClueService struct {
	repo     repository.ClueRepository
	scoreSvc *ClueScoreService
}

func NewClueService(repo repository.ClueRepository, scoreSvc *ClueScoreService) *ClueService {
	return &ClueService{repo: repo, scoreSvc: scoreSvc}
}

// NewClueServiceWithDB 用给定连接构造线索服务（仓储在这一层构造）。
//
// 为什么要有它：线索仓储属于 repository 包，**controller 层不许 import repository**
// （depguard 的 controller-layer 清单）。以前控制器为了兜底「没注入线索服务」
// 就在自己身上 new 仓储 —— 那是五层架构的破口（Router→Controller→Repository 跳层）。
// 兜底逻辑挪到这一层之后，控制器只认「注入好的服务」，缺依赖就在装配点补。
func NewClueServiceDefault(scoreSvc *ClueScoreService) *ClueService {
	return NewClueService(repository.NewClueRepositoryDefault(), scoreSvc)
}

// RegisterClue 固定来源事件；营销许可必须同时有来源事件和证据引用。
func (s *ClueService) RegisterClue(ctx context.Context, clue model.Clue, sourceEvent, sourceEvidenceRef string, marketingConsent bool) (*model.Clue, error) {
	if marketingConsent && (sourceEvent == "" || sourceEvidenceRef == "") {
		return nil, errors.New("营销许可必须固定来源事件和许可证据引用")
	}
	if clue.SourceEvidence == "" {
		clue.SourceEvidence = sourceEvent
	}
	if marketingConsent {
		clue.SourceEvidence += "|marketing=" + sourceEvidenceRef
	} else if sourceEvidenceRef != "" {
		clue.SourceEvidence += "|service_only=" + sourceEvidenceRef
	}
	return s.Register(ctx, clue)
}

// Register 建线索。(type, account) 去重是业务判据，放在这里：
// 仓储只负责写入，不再在 SQL 层偷偷加一条查询。
//
// 空 account 不参与去重：空串会让同类型下所有「没有账号」的线索互相判重，
// 第一条之后全部被拒（邮件列表等链路本来就存在空账号的线索）。
func (s *ClueService) Register(ctx context.Context, clue model.Clue) (*model.Clue, error) {
	if strings.TrimSpace(clue.Account) != "" {
		exists, err := s.repo.ExistsByTypeAndAccount(ctx, clue.Type, clue.Account)
		if err != nil {
			return nil, err
		}
		if exists {
			return nil, errors.New("重复数据")
		}
	}
	if err := s.repo.Create(ctx, &clue); err != nil {
		return nil, err
	}
	return &clue, nil
}

// ListWithQuery 带筛选条件的分页查询：筛选在 DB 侧完成，total 与筛选同口径。
// 页面上的「线索类型/关键字/验证状态」必须走这里 —— 前端自己过滤只能过滤已加载的那一页。
func (s *ClueService) ListWithQuery(ctx context.Context, req dto.GetClueRequest) ([]*model.Clue, int64, error) {
	return s.repo.ListWithQuery(ctx, clueQueryFromDTO(req), req.Page, req.PageSize)
}

// ListWithQueryScoped 按员工可见渠道账号过滤线索列表。
// 受限员工无任何账号授权时返回空，不回退全量；管理员（AllAccounts）不追加账号条件。
func (s *ClueService) ListWithQueryScoped(ctx context.Context, req dto.GetClueRequest, userID uint) ([]*model.Clue, int64, error) {
	all, accounts, err := clueScopeAccounts(ctx, userID)
	if err != nil {
		return nil, 0, err
	}
	if !all && len(accounts) == 0 {
		return []*model.Clue{}, 0, nil
	}
	q := clueQueryFromDTO(req)
	if !all {
		q.SourceAccountIDs = accounts
	}
	return s.repo.ListWithQuery(ctx, q, req.Page, req.PageSize)
}

// ClueListRow 线索列表行：线索本身 + 关联展示所需的客户名与判定依据摘要。
//
// 「线索列表」要一眼回答四个问题：这条线索属于谁（客户）、从哪来（来源渠道/账号）、
// 凭什么判定（命中关键词/语义词/LLM 理由）、是哪类线索（类型/角色）。前两个从
// clues 表与 customers 表取，第三个从 evidence_json 还原，第四个是 clues 自带字段。
type ClueListRow struct {
	*model.Clue
	CustomerName    string
	EvidenceSummary string
	MatchedKeywords []string
}

// ListWithRelation 在线索列表基础上补齐客户名与判定依据摘要。
//
// 客户按 customer_id 优先、one_id 兜底解析（归档链路两者都会写）；解析不到就留空，
// 不影响列表本身。evidence_json 是判定时留存的证据数组，这里只提取人读摘要。
func (s *ClueService) ListWithRelation(ctx context.Context, req dto.GetClueRequest, userID uint) ([]*ClueListRow, int64, error) {
	clues, total, err := s.ListWithQueryScoped(ctx, req, userID)
	if err != nil {
		return nil, 0, err
	}
	if len(clues) == 0 {
		return []*ClueListRow{}, total, nil
	}
	customers := s.customersForClues(ctx, clues)
	rows := make([]*ClueListRow, 0, len(clues))
	for _, clue := range clues {
		row := &ClueListRow{
			Clue:            clue,
			EvidenceSummary: summarizeClueEvidence(clue.EvidenceJSON),
			MatchedKeywords: clueMatchedKeywordsFromUserInfo(clue.UserInfo, clue.EvidenceJSON),
		}
		if clue.CustomerID != "" {
			row.CustomerName = customers[clue.CustomerID]
		}
		if row.CustomerName == "" && clue.OneID != "" {
			row.CustomerName = customers["uid:"+clue.OneID]
		}
		rows = append(rows, row)
	}
	return rows, total, nil
}

// customersForClues 批量取这批线索关联的客户名，避免逐行查询。
//
// 返回的 map 有两个键空间：customer_id 直接命中，one_id 用 "uid:" 前缀区分，
// 因为两类标识完全可能字符串相同（UUID 与 unified_id 互不重叠，但避免歧义）。
func (s *ClueService) customersForClues(ctx context.Context, clues []*model.Clue) map[string]string {
	out := make(map[string]string, len(clues))
	repo := repository.NewCustomerRepository()
	if repo == nil {
		return out
	}
	for _, clue := range clues {
		if clue == nil {
			continue
		}
		if clue.CustomerID != "" {
			if _, ok := out[clue.CustomerID]; !ok {
				if customer, err := repo.GetByID(ctx, clue.CustomerID); err == nil && customer != nil {
					out[clue.CustomerID] = customer.Name
				} else {
					out[clue.CustomerID] = ""
				}
			}
		}
		if clue.OneID != "" {
			key := "uid:" + clue.OneID
			if _, ok := out[key]; !ok {
				if customer, err := repo.GetByUnifiedID(ctx, clue.OneID); err == nil && customer != nil {
					out[key] = customer.Name
				} else {
					out[key] = ""
				}
			}
		}
	}
	return out
}

// summarizeClueEvidence 从 evidence_json 提取人读的判定依据。
//
// 证据数组由检测链路写入（keyword/semantic/llm 三类，各自带 reason 与命中词），
// 这里按类型聚合，给出「关键词：a、b；语义：c；LLM：理由」的一行摘要。
func summarizeClueEvidence(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" || raw == "[]" {
		return ""
	}
	var items []struct {
		Type   string   `json:"type"`
		Reason string   `json:"reason"`
		Words  []string `json:"matched_words"`
		Score  float64  `json:"score"`
	}
	if err := json.Unmarshal([]byte(raw), &items); err != nil {
		return ""
	}
	parts := make([]string, 0, 3)
	var keywords, semantics []string
	var llmReason string
	for _, item := range items {
		switch strings.ToLower(item.Type) {
		case "keyword":
			keywords = append(keywords, item.Words...)
		case "semantic":
			semantics = append(semantics, item.Words...)
		case "llm":
			if llmReason == "" {
				llmReason = strings.TrimSpace(item.Reason)
			}
		}
		if len(item.Words) == 0 && item.Type != "llm" && strings.TrimSpace(item.Reason) != "" {
			keywords = append(keywords, strings.TrimSpace(item.Reason))
		}
	}
	if len(keywords) > 0 {
		parts = append(parts, "关键词："+strings.Join(uniqueTrimmed(keywords), "、"))
	}
	if len(semantics) > 0 {
		parts = append(parts, "语义："+strings.Join(uniqueTrimmed(semantics), "、"))
	}
	if llmReason != "" {
		parts = append(parts, "LLM："+llmReason)
	}
	return strings.Join(parts, "；")
}

// uniqueTrimmed 去空去重并保持原顺序。
func uniqueTrimmed(values []string) []string {
	out := make([]string, 0, len(values))
	seen := make(map[string]struct{}, len(values))
	for _, raw := range values {
		v := strings.TrimSpace(raw)
		if v == "" {
			continue
		}
		if _, ok := seen[v]; ok {
			continue
		}
		seen[v] = struct{}{}
		out = append(out, v)
	}
	return out
}

func clueQueryFromDTO(req dto.GetClueRequest) repository.ClueQuery {
	return repository.ClueQuery{
		Keyword:          req.Keyword,
		Type:             req.Type,
		IsVerify:         req.IsVerify,
		StartUnix:        req.Start,
		EndUnix:          req.End,
		LeadRole:         req.LeadRole,
		Status:           req.Status,
		SourceChannel:    req.SourceChannel,
		SourceAccountID:  req.SourceAccountID,
		IsGroup:          req.IsGroup,
		OwnerAccount:     req.OwnerAccount,
		ConversationType: req.ConversationType,
	}
}

// clueScopeAccounts 复用 CRM 统一数据权限解析（业务账号授权 + Phase2 账号授权）。
// 返回 all=true 表示管理员/全量，accounts 为可见渠道账号 ID。
func clueScopeAccounts(ctx context.Context, userID uint) (bool, []string, error) {
	scope, err := NewCustomerPermissionService().Resolve(ctx, userID)
	if err != nil {
		return false, nil, err
	}
	if scope.AllAccounts {
		return true, nil, nil
	}
	return false, append([]string(nil), scope.AccountIDs...), nil
}

func (s *ClueService) DeleteClue(ctx context.Context, id string) error {
	return s.repo.Delete(ctx, id)
}

func (s *ClueService) GetClueStatistics(ctx context.Context) ([]map[string]any, error) {
	return s.repo.GetClueStatistics(ctx)
}

// GetClueStatisticsScoped 按员工可见账号聚合类型统计；受限零授权返回空数组。
func (s *ClueService) GetClueStatisticsScoped(ctx context.Context, start, end int64, userID uint) ([]map[string]any, error) {
	all, accounts, err := clueScopeAccounts(ctx, userID)
	if err != nil {
		return nil, err
	}
	if !all && len(accounts) == 0 {
		return []map[string]any{}, nil
	}
	return s.repo.GetClueStatisticsFiltered(ctx, start, end, accounts)
}

// GetClueStatisticsWithRange 按时间窗返回线索统计。
// start/end 为 unix 秒，0 表示不设边界；start>end 属参数错误，由 Controller 映射为 400。
// 返回六维聚合 + truncated=false（服务端全量聚合，不再依赖前端列表截断）。
func (s *ClueService) GetClueStatisticsWithRangeScoped(ctx context.Context, start, end int64, userID uint) (map[string]any, error) {
	all, accounts, err := clueScopeAccounts(ctx, userID)
	if err != nil {
		return nil, err
	}
	if !all && len(accounts) == 0 {
		accounts = []string{}
	}
	return s.repo.GetLeadMiningStatsScopedWithRange(ctx, start, end, accounts)
}

func (s *ClueService) GetClueStatisticsWithRange(ctx context.Context, start, end int64) (map[string]any, error) {
	stats, err := s.repo.GetLeadMiningStatsWithRange(ctx, start, end)
	if err != nil {
		return nil, err
	}
	if stats == nil {
		stats = map[string]any{
			"total": 0, "truncated": false,
			"by_type": []map[string]any{}, "by_lead_role": []map[string]any{},
			"by_status": []map[string]any{}, "by_channel": []map[string]any{},
			"by_conversation": []map[string]any{}, "today_by_type": []map[string]any{},
			"today_total": int64(0), "month_total": int64(0), "daily": []map[string]any{},
		}
	}
	return stats, nil
}

func (s *ClueService) GetLeadMiningStats(ctx context.Context) (map[string]any, error) {
	return s.repo.GetLeadMiningStats(ctx)
}

// GetLeadMiningStatsScoped 按员工可见来源账号聚合线索挖掘统计。
// accounts=nil 表示管理员全量；空切片表示受限且无授权（返回全零，不查库）。
func (s *ClueService) GetLeadMiningStatsScoped(ctx context.Context, accounts []string) (map[string]any, error) {
	return s.repo.GetLeadMiningStatsScoped(ctx, accounts)
}

func (s *ClueService) GetClueAllList(ctx context.Context, clueType int64) ([]*model.Clue, int64, error) {
	return s.repo.GetClueAllList(ctx, clueType)
}

// GetWhatsappClues 取全部 WhatsApp 线索（type IN (5,7)，兼容历史错误类型）
// GetByIDs 按主键批量取线索（群发目标是用户选中的具体线索，与线索类型无关）。
func (s *ClueService) GetByIDs(ctx context.Context, ids []string) ([]*model.Clue, error) {
	return s.repo.GetByIDs(ctx, ids)
}

func (s *ClueService) GetWhatsappClues(ctx context.Context) ([]*model.Clue, int64, error) {
	return s.repo.GetWhatsappClues(ctx)
}

func (s *ClueService) BatchImportClues(ctx context.Context, clues []*model.Clue) (successCount, skipCount int64, err error) {
	return s.repo.BatchCreateWithDedup(ctx, clues)
}

// ClueType 线索类型
type ClueType struct {
	Value string `json:"value"`
	Label string `json:"label"`
}

const (
	ClueTypeQQ          int64 = 1
	ClueTypeWeChat      int64 = 2
	ClueTypePhone       int64 = 3
	ClueTypeTelegram    int64 = 4
	ClueTypeWhatsapp    int64 = 5
	ClueTypeTwitter     int64 = 6
	ClueTypeWeCom       int64 = 7
	ClueTypeLeadMining  int64 = 8
	ClueTypeDouyin      int64 = 9
	ClueTypeKuaishou    int64 = 10
	ClueTypeXiaohongshu int64 = 11
	ClueTypeXianyu      int64 = 12
	ClueTypeFeishu      int64 = 13
	ClueTypeTikTok      int64 = 14
	ClueTypeWebWidget   int64 = 15
	ClueTypeEmail       int64 = 16
	ClueTypeSMS         int64 = 17
	// ClueTypeGeoCapture GEO 决策链捕获线索（v3）：SourceID 存思维链 chain_id 供转化归因回写。
	//
	// 它早先等于 9，与 ClueTypeDouyin 撞号 —— 撞号不是显示瑕疵，是三处实打实的错账：
	// GEO 捕获的线索在列表页显示成「抖音」、评分走抖音档、并且与抖音线索共用
	// (type, account) 去重键（同一个联系人被两个来源各抓一次时，第二个会被当成重复丢掉）。
	// 18 是这张表第一个没被占用的号（1-17 连续、99 留给自定义）。
	//
	// 改值必须连同存量 clues.type 一起迁移，否则老库里 GEO 捕获的行仍写着 9、
	// 新写入的行写 18，同一个来源被拆成两类。迁移见 v3.56.0；
	// 判据是 source_id 命中 geo_query_chains.chain_id（chain_id 形如
	// "verify:<品牌>:<uuid>"，与抖音侧的群号/lead_mining 字面量不同形，误伤面为零）。
	ClueTypeGeoCapture int64 = 18
	ClueTypeCustom     int64 = 99
)

// PlatformToClueType 平台渠道名 → 线索类型 ID 映射
func PlatformToClueType(platform string) int64 {
	switch platform {
	case "qq":
		return ClueTypeQQ
	case "wechat", "wx":
		return ClueTypeWeChat
	case "phone", "tel":
		return ClueTypePhone
	case "telegram", "tg":
		return ClueTypeTelegram
	case "whatsapp", "wa":
		return ClueTypeWhatsapp
	case "twitter", "x":
		return ClueTypeTwitter
	case "wecom", "wechat_work":
		return ClueTypeWeCom
	case "douyin":
		return ClueTypeDouyin
	case "kuaishou":
		return ClueTypeKuaishou
	case "xiaohongshu", "xhs":
		return ClueTypeXiaohongshu
	case "xianyu":
		return ClueTypeXianyu
	case "feishu", "lark":
		return ClueTypeFeishu
	case "tiktok":
		return ClueTypeTikTok
	case "web", "web_embed", "widget":
		return ClueTypeWebWidget
	case "email", "mail":
		return ClueTypeEmail
	case "sms":
		return ClueTypeSMS
	case "lead_mining":
		return ClueTypeLeadMining
	default:
		return ClueTypeCustom
	}
}

var defaultClueTypes = []ClueType{
	{Value: "1", Label: "QQ"},
	{Value: "2", Label: "微信"},
	{Value: "3", Label: "电话"},
	{Value: "4", Label: "Telegram"},
	{Value: "5", Label: "WhatsApp"},
	{Value: "6", Label: "Twitter/X"},
	{Value: "7", Label: "企业微信"},
	{Value: "8", Label: "智能线索发掘"},
	{Value: "9", Label: "抖音"},
	{Value: "10", Label: "快手"},
	{Value: "11", Label: "小红书"},
	{Value: "12", Label: "闲鱼"},
	{Value: "13", Label: "飞书"},
	{Value: "14", Label: "TikTok"},
	{Value: "15", Label: "网页组件"},
	{Value: "16", Label: "邮件"},
	{Value: "17", Label: "短信"},
	// 18 = GEO 决策链捕获。这一档以前不存在：它和抖音共用 9，所以列表页把 GEO 捕获
	// 显示成「抖音」、按类型筛选时也筛不出来。类型号由 v3.56.0 迁移从存量 9 里分出来。
	{Value: "18", Label: "GEO 决策链捕获"},
	{Value: "99", Label: "自定义"},
}

// IsValidClueType 判断线索类型是否为产品对外暴露的类型号（1-18 + 99 自定义）。
// 导入时必须挡掉未知类型：否则一条 type=999 的线索会写进库，列表里显示成
// 空类型、按类型筛选永远筛不出来，统计里还多出一档无名分类。
func IsValidClueType(t int64) bool {
	switch t {
	case ClueTypeQQ, ClueTypeWeChat, ClueTypePhone, ClueTypeTelegram, ClueTypeWhatsapp,
		ClueTypeTwitter, ClueTypeWeCom, ClueTypeLeadMining, ClueTypeDouyin, ClueTypeKuaishou,
		ClueTypeXiaohongshu, ClueTypeXianyu, ClueTypeFeishu, ClueTypeTikTok, ClueTypeWebWidget,
		ClueTypeEmail, ClueTypeSMS, ClueTypeGeoCapture, ClueTypeCustom:
		return true
	}
	return false
}

// GetClueTypes 获取线索类型列表
func (s *ClueService) GetClueTypes(ctx context.Context) ([]ClueType, error) {
	return defaultClueTypes, nil
}

// ErrClueNoFields 编辑请求没有携带任何可更新字段。
var ErrClueNoFields = errors.New("没有需要更新的字段")

// UpdateClue 单条线索编辑 / 改派跟进人。
//
// 字段白名单（dto.UpdateClueRequest）：account/type 参与来源去重与渠道语义，
// 不允许通过单条编辑改写（改写会让「同来源同账号」去重与渠道报表错位）。
// 指针语义：nil = 不改；串 = 写入（TrimSpace 后落库，空串 = 清空字段）。
// 先取一次实体把「不存在」翻译成 ErrRecordNotFound（上层映射 404），
// 再走仓库 UpdateByID（0 行同样按不存在上报）。
func (s *ClueService) UpdateClue(ctx context.Context, id string, req *dto.UpdateClueRequest) error {
	if strings.TrimSpace(id) == "" {
		return errors.New("线索 ID 不能为空")
	}
	if req == nil {
		return ErrClueNoFields
	}
	updates := make(map[string]any, 5)
	if req.Name != nil {
		updates["name"] = strings.TrimSpace(*req.Name)
	}
	if req.City != nil {
		updates["city"] = strings.TrimSpace(*req.City)
	}
	if req.Address != nil {
		updates["address"] = strings.TrimSpace(*req.Address)
	}
	if req.Desc != nil {
		updates["desc"] = strings.TrimSpace(*req.Desc)
	}
	if req.OwnerAccount != nil {
		updates["owner_account"] = strings.TrimSpace(*req.OwnerAccount)
	}
	if len(updates) == 0 {
		return ErrClueNoFields
	}
	if _, err := s.repo.GetByID(ctx, id); err != nil {
		return err
	}
	return s.repo.UpdateByID(ctx, id, updates)
}

// SubmitFeedback 标记线索误报/有效（LM-PR6）。
func (s *ClueService) SubmitFeedback(ctx context.Context, id, status, reason, by string) error {
	if strings.TrimSpace(id) == "" {
		return errors.New("线索 ID 不能为空")
	}
	status = strings.TrimSpace(strings.ToLower(status))
	if status != "false_positive" && status != "valid" && status != "none" {
		return errors.New("feedback_status 仅支持 none/false_positive/valid")
	}
	if _, err := s.repo.GetByID(ctx, id); err != nil {
		return err
	}
	now := time.Now().Unix()
	updates := map[string]any{
		"feedback_status": status,
		"feedback_reason": strings.TrimSpace(reason),
		"feedback_by":     strings.TrimSpace(by),
		"feedback_at":     now,
	}
	if status == "false_positive" {
		updates["status"] = "false_positive"
	}
	if status == "valid" {
		updates["status"] = "valid_lead"
	}
	return s.repo.UpdateByID(ctx, id, updates)
}

// clueMatchedKeywords 从证据数组还原命中关键词与语义词，供列表单独成列。
//
// 列表要能直接回答「凭什么判定」，命中的词是最短的可核对依据；摘要里再复述一遍
// 会让同一信息出现在两列，因此这里只取词，不取理由。
func clueMatchedKeywords(raw string) []string {
	raw = strings.TrimSpace(raw)
	if raw == "" || raw == "[]" {
		return nil
	}
	var items []struct {
		Type  string   `json:"type"`
		Words []string `json:"matched_words"`
		// MatchedKeywords 兼容判定记录里 result_json 的另一种命名。
		MatchedKeywords []string `json:"matched_keywords"`
	}
	if err := json.Unmarshal([]byte(raw), &items); err != nil {
		return nil
	}
	words := make([]string, 0, 8)
	for _, item := range items {
		switch strings.ToLower(item.Type) {
		case "keyword", "semantic":
			words = append(words, item.Words...)
			words = append(words, item.MatchedKeywords...)
		}
	}
	return uniqueTrimmed(words)
}

// clueMatchedKeywordsFromUserInfo 从线索自身保存的判定事实里取命中词。
//
// 两层管线把命中词写在 user_info.matched_keywords（归档时随线索一起落库），
// 这是最直接、无需回查判定表的一手来源；旧数据没有该键时回落到 evidence_json
// 里三路检测的 matched_words。
func clueMatchedKeywordsFromUserInfo(userInfo, evidenceJSON string) []string {
	if trimmed := strings.TrimSpace(userInfo); trimmed != "" && trimmed != "{}" {
		var payload struct {
			MatchedKeywords []string `json:"matched_keywords"`
		}
		if err := json.Unmarshal([]byte(trimmed), &payload); err == nil {
			if words := uniqueTrimmed(payload.MatchedKeywords); len(words) > 0 {
				return words
			}
		}
	}
	return clueMatchedKeywords(evidenceJSON)
}
