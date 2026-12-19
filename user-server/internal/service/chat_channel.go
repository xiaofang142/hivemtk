package service

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"math/big"
	"strconv"
	"strings"

	"github.com/google/uuid"
	"gorm.io/gorm"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/dbstate"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/repository"
)

// ErrChatChannelNotFound 渠道不存在（控制器据此回 404，而不是 400）
var ErrChatChannelNotFound = errors.New("渠道不存在")

type chatChannelStore interface {
	Create(ctx context.Context, channel *model.ChatChannel) error
	CreateWithAccount(ctx context.Context, channel *model.ChatChannel, account *model.ChannelAccount) error
	Updates(ctx context.Context, id uint, updates map[string]any) error
	UpdateField(ctx context.Context, id uint, field string, value any) error
	GetByID(ctx context.Context, id uint) (*model.ChatChannel, error)
	GetByChannelID(ctx context.Context, channelID string) (*model.ChatChannel, error)
	GetByAppKey(ctx context.Context, appKey string) (*model.ChatChannel, error)
	ListByQuery(ctx context.Context, q repository.ChatChannelListQuery) ([]model.ChatChannel, int64, error)
	IncrementVisitorCount(ctx context.Context, channelID string) error
	IncrementSessionCount(ctx context.Context, channelID string) error
}

// chatChannelLinkedAccountStore 仅按已认证账号解析展示配置，不猜测其他表的主键。
// 仓储必须在显式租户域按 linked_account_id 唯一查询；多行匹配必须返回歧义错误。
type chatChannelLinkedAccountStore interface {
	GetByLinkedAccountID(context.Context, uint) (*model.ChatChannel, error)
}

// ChatChannelService 客服 Web Widget 渠道管理服务
//
// 职责：
//   - 渠道（channel）CRUD
//   - AppKey 签发（生成、轮换、吊销）
//   - AppSecret 哈希校验
//   - 渠道使用统计（visitor_count / session_count）
//
// 五层架构：Service 层，依赖 Repository，被 Controller 调用。
// service 层禁止直接持有/调用 *gorm.DB，db 仅在构造期用于绑定 repository。
type ChatChannelService struct {
	repo chatChannelStore
}

// NewChatChannelService 构造 ChatChannelService
//
// 严格模式：repo 为 nil 时返回 error（不再 panic），由调用方决定降级或 fail-fast。
func NewChatChannelService(repo *repository.ChatChannelRepository) (*ChatChannelService, error) {
	if repo == nil {
		return nil, errors.New("ChatChannelService: repo is nil")
	}
	return &ChatChannelService{repo: repo}, nil
}

// MustNewChatChannelService 兼容性构造（repo 为 nil 时 panic）
//
// 适用于 router/启动阶段（已确保 repo 已初始化），保留旧调用形态
func MustNewChatChannelService(repo *repository.ChatChannelRepository) *ChatChannelService {
	svc, err := NewChatChannelService(repo)
	if err != nil {
		panic(err.Error())
	}
	return svc
}

// ChatChannelIsActive 渠道是否启用（从 model.ChatChannel 迁出，五层架构合规）
func ChatChannelIsActive(c *model.ChatChannel) bool {
	return c.Status == model.ChatChannelStatusActive
}

// ChatChannelAllowedOriginsList 解析允许的 origin 列表（从 model.ChatChannel 迁出）
func ChatChannelAllowedOriginsList(c *model.ChatChannel) []string {
	if c.AllowedOrigins == "" {
		return []string{}
	}
	result := []string{}
	current := ""
	for _, ch := range c.AllowedOrigins {
		if ch == ',' || ch == ';' || ch == ' ' || ch == '\n' {
			if current != "" {
				result = append(result, current)
				current = ""
			}
		} else {
			current += string(ch)
		}
	}
	if current != "" {
		result = append(result, current)
	}
	return result
}

// AllowedOriginsInput 渠道「允许的 origin」入参。
//
// 为什么不是一个裸 []string：
//
//   - 存储层 model.ChatChannel.AllowedOrigins 是 **text**（逗号分隔串），
//     读接口（GET /api/chat-channels/:id）返回的也就是**字符串**；
//   - 前端 user-web/src/views/chatChannel/Create.vue 与 Edit.vue 收发两侧都按
//     **字符串**处理（`originsText` / `res.allowed_origins.split(',')`）。
//
// 而改造前这个入参被声明成 `[]string`，于是前端发字符串 ⇒ Go 反序列化直接报
// "json: cannot unmarshal string into Go struct field ...allowed_origins of type
// []string" ⇒ **渠道新建/编辑页 100% 不可用**（而 GET 又能正常显示，缺陷被
// 藏在"只有保存才报错"里）。
//
// 这里改成能同时吃下两种形状的自定义类型：
//   - 字符串 "a.com,b.com"（前端现状、读接口口径）
//   - 数组   ["a.com","b.com"]（旧调用方 / 脚本 / 文档里的写法）
//
// 归一化后一律以**逗号分隔串**落库（与列类型一致），并保留空白/分隔符清洗。
type AllowedOriginsInput struct {
	values []string
}

// UnmarshalJSON 兼容字符串与数组两种入参。
func (a *AllowedOriginsInput) UnmarshalJSON(data []byte) error {
	trimmed := strings.TrimSpace(string(data))
	if trimmed == "" || trimmed == "null" {
		a.values = nil
		return nil
	}
	switch trimmed[0] {
	case '"':
		var s string
		if err := json.Unmarshal(data, &s); err != nil {
			return err
		}
		a.values = splitOrigins(s)
		return nil
	case '[':
		var list []string
		if err := json.Unmarshal(data, &list); err != nil {
			return err
		}
		a.values = splitOrigins(strings.Join(list, ","))
		return nil
	default:
		return fmt.Errorf("allowed_origins 必须是字符串或字符串数组")
	}
}

// MarshalJSON 归一化为字符串（与读接口口径一致）。
func (a AllowedOriginsInput) MarshalJSON() ([]byte, error) {
	return json.Marshal(a.String())
}

// Values 返回归一化后的 origin 列表（已去空白、已丢弃空项）。
func (a AllowedOriginsInput) Values() []string {
	if a.values == nil {
		return []string{}
	}
	return a.values
}

// String 返回逗号分隔串（落库形态）。
func (a AllowedOriginsInput) String() string {
	return strings.Join(a.Values(), ",")
}

// IsEmpty 是否一个 origin 都没有。
func (a AllowedOriginsInput) IsEmpty() bool {
	return len(a.Values()) == 0
}

// splitOrigins 按逗号/分号/空白/换行切分并清洗。
func splitOrigins(s string) []string {
	out := []string{}
	for _, part := range strings.FieldsFunc(s, func(r rune) bool {
		return r == ',' || r == ';' || r == ' ' || r == '\n' || r == '\t' || r == '\r'
	}) {
		if p := strings.TrimSpace(part); p != "" {
			out = append(out, p)
		}
	}
	return out
}

// MustAllowedOriginsInput 由逗号分隔串构造入参（测试与内部调用用）。
//
// 与 json.Unmarshal 走的路径同源：逗号/分号/空白都当分隔符，空白项丢弃。
func MustAllowedOriginsInput(s string) AllowedOriginsInput {
	return AllowedOriginsInput{values: splitOrigins(s)}
}

// CreateChannelRequest 创建渠道请求
type CreateChannelRequest struct {
	ChannelName         string              `json:"channel_name" binding:"required,min=1,max=100"`
	AllowedOrigins      AllowedOriginsInput `json:"allowed_origins" binding:"required"`
	DefaultRAGProductID string              `json:"default_rag_product_id"`
	WelcomeMessage      string              `json:"welcome_message"`
	WidgetColor         string              `json:"widget_color"`
	WidgetPosition      string              `json:"widget_position"`
	WidgetTitle         string              `json:"widget_title"`
	AutoAssign          *bool               `json:"auto_assign"`
	ConfidenceThreshold *float64            `json:"confidence_threshold"`
	TargetLanguage      string              `json:"target_language"`
}

// UpdateChannelRequest 更新渠道请求
type UpdateChannelRequest struct {
	ChannelName         *string              `json:"channel_name"`
	AllowedOrigins      *AllowedOriginsInput `json:"allowed_origins"`
	DefaultRAGProductID *string              `json:"default_rag_product_id"`
	WelcomeMessage      *string              `json:"welcome_message"`
	WidgetColor         *string              `json:"widget_color"`
	WidgetPosition      *string              `json:"widget_position"`
	WidgetTitle         *string              `json:"widget_title"`
	Status              *string              `json:"status"`
	AutoAssign          *bool                `json:"auto_assign"`
	ConfidenceThreshold *float64             `json:"confidence_threshold"`
	TargetLanguage      *string              `json:"target_language"`
}

// ChannelCreateResult 渠道创建结果（含一次性返回的明文凭证）
type ChannelCreateResult struct {
	Channel   *model.ChatChannel `json:"channel"`
	AppKey    string             `json:"app_key"`
	AppSecret string             `json:"app_secret"`
}

func (s *ChatChannelService) Create(ctx context.Context, req *CreateChannelRequest, createdBy uint) (*ChannelCreateResult, error) {
	if req == nil {
		return nil, errors.New("请求不能为空")
	}
	if strings.TrimSpace(req.ChannelName) == "" {
		return nil, errors.New("渠道名称不能为空")
	}
	if req.AllowedOrigins.IsEmpty() {
		return nil, errors.New("至少配置一个允许的 origin")
	}
	tenantID := tenant.WriteTenantID(ctx)
	if tenantID == 0 || tenant.IsSystemScope(ctx) {
		return nil, errors.New("创建渠道需要有效的租户上下文")
	}

	identifyCode, err := generateIdentifyCode()
	if err != nil {
		return nil, fmt.Errorf("生成渠道识别码失败: %w", err)
	}
	appKey, err := generateAppKey()
	if err != nil {
		return nil, fmt.Errorf("生成 AppKey 失败: %w", err)
	}
	appSecret, err := generateAppSecret()
	if err != nil {
		return nil, fmt.Errorf("生成 AppSecret 失败: %w", err)
	}

	channel := &model.ChatChannel{
		TenantID:            tenantID,
		ChannelID:           uuid.NewString(),
		ChannelName:         req.ChannelName,
		AppKey:              appKey,
		AppSecretHash:       hashAppSecret(appSecret),
		AllowedOrigins:      req.AllowedOrigins.String(),
		DefaultRAGProductID: ragProductIDStringToUint(req.DefaultRAGProductID),
		WelcomeMessage:      req.WelcomeMessage,
		WidgetColor:         defaultIfEmpty(req.WidgetColor, "#1989fa"),
		WidgetPosition:      defaultIfEmpty(req.WidgetPosition, "bottom-right"),
		WidgetTitle:         defaultIfEmpty(req.WidgetTitle, "在线客服"),
		Status:              model.ChatChannelStatusActive,
		AutoAssign:          true,
		ConfidenceThreshold: 0.70,
		TargetLanguage:      req.TargetLanguage,
		CreatedBy:           createdBy,
	}
	if req.AutoAssign != nil {
		channel.AutoAssign = *req.AutoAssign
	}
	if req.ConfidenceThreshold != nil {
		channel.ConfidenceThreshold = *req.ConfidenceThreshold
	}

	account := &model.ChannelAccount{
		TenantID:     tenantID,
		Name:         channel.ChannelName,
		Type:         "dm",
		Status:       1,
		DataScope:    "{}",
		OwnerUserIDs: model.JSONStrings{},
		IdentifyCode: identifyCode,
	}
	if err := s.repo.CreateWithAccount(tenant.WithTenantID(ctx, tenantID), channel, account); err != nil {
		return nil, fmt.Errorf("保存渠道失败: %w", err)
	}

	return &ChannelCreateResult{
		Channel:   channel,
		AppKey:    appKey,
		AppSecret: appSecret,
	}, nil
}

// EnsureForLinkedAccount 为已存在的渠道账号补齐唯一展示配置，不改变账号所属渠道。
func (s *ChatChannelService) EnsureForLinkedAccount(ctx context.Context, tenantID, accountID uint, accountName string) error {
	if s == nil || tenantID == 0 || accountID == 0 {
		return errors.New("展示渠道参数无效")
	}
	channelCtx := tenant.OnlyTenant(ctx, tenantID)
	linked, ok := s.repo.(chatChannelLinkedAccountStore)
	if !ok {
		return errors.New("展示渠道仓储未配置关联账号查询")
	}
	if _, err := linked.GetByLinkedAccountID(channelCtx, accountID); err == nil {
		return nil
	} else if !errors.Is(err, gorm.ErrRecordNotFound) && !errors.Is(err, ErrChatChannelNotFound) {
		return err
	}
	appKey, err := generateAppKey()
	if err != nil {
		return fmt.Errorf("生成 AppKey 失败: %w", err)
	}
	appSecret, err := generateAppSecret()
	if err != nil {
		return fmt.Errorf("生成 AppSecret 失败: %w", err)
	}
	name := strings.TrimSpace(accountName)
	if name == "" {
		name = "Web Widget"
	}
	channel := &model.ChatChannel{
		TenantID:            tenantID,
		ChannelID:           uuid.NewString(),
		ChannelName:         name,
		AppKey:              appKey,
		AppSecretHash:       hashAppSecret(appSecret),
		WidgetColor:         "#1989fa",
		WidgetPosition:      "bottom-right",
		WidgetTitle:         "在线客服",
		Status:              model.ChatChannelStatusActive,
		AutoAssign:          true,
		ConfidenceThreshold: 0.70,
		LinkedAccountID:     &accountID,
	}
	if err := s.repo.Create(channelCtx, channel); err != nil {
		return fmt.Errorf("创建展示渠道失败: %w", err)
	}
	return nil
}

// Update 更新渠道（不重置 AppKey/AppSecret）
func (s *ChatChannelService) Update(ctx context.Context, channelID string, req *UpdateChannelRequest) (*model.ChatChannel, error) {
	channel, err := s.GetByChannelID(ctx, channelID)
	if err != nil {
		return nil, err
	}

	updates := map[string]any{}
	if req.ChannelName != nil {
		updates["channel_name"] = *req.ChannelName
	}
	if req.AllowedOrigins != nil {
		updates["allowed_origins"] = req.AllowedOrigins.String()
	}
	if req.DefaultRAGProductID != nil {
		updates["default_rag_product_id"] = ragProductIDStringToUint(*req.DefaultRAGProductID)
	}
	if req.WelcomeMessage != nil {
		updates["welcome_message"] = *req.WelcomeMessage
	}
	if req.WidgetColor != nil {
		updates["widget_color"] = *req.WidgetColor
	}
	if req.WidgetPosition != nil {
		updates["widget_position"] = *req.WidgetPosition
	}
	if req.WidgetTitle != nil {
		updates["widget_title"] = *req.WidgetTitle
	}
	if req.Status != nil {
		// 值域守在这里：chat_channels.status 没有 CHECK 约束，拼错一格的行既不会被
		// ChatChannelIsActive 认成启用，也不会被任何读侧报错 —— 访客 widget 静默失效。
		status := strings.TrimSpace(*req.Status)
		if status != string(model.ChatChannelStatusActive) && status != string(model.ChatChannelStatusDisabled) {
			return nil, fmt.Errorf("渠道状态非法: %q（只接受 %s / %s）",
				status, model.ChatChannelStatusActive, model.ChatChannelStatusDisabled)
		}
		updates["status"] = status
	}
	if req.AutoAssign != nil {
		updates["auto_assign"] = *req.AutoAssign
	}
	if req.ConfidenceThreshold != nil {
		updates["confidence_threshold"] = *req.ConfidenceThreshold
	}
	if req.TargetLanguage != nil {
		updates["target_language"] = *req.TargetLanguage
	}

	if len(updates) == 0 {
		return channel, nil
	}

	if err := s.repo.Updates(ctx, channel.ID, updates); err != nil {
		return nil, fmt.Errorf("更新渠道失败: %w", err)
	}
	return s.GetByChannelID(ctx, channelID)
}

// Delete 删除渠道（软删除：实际改为 disabled）
func (s *ChatChannelService) Delete(ctx context.Context, channelID string) error {
	channel, err := s.GetByChannelID(ctx, channelID)
	if err != nil {
		return err
	}
	return s.repo.UpdateField(ctx, channel.ID, "status", model.ChatChannelStatusDisabled)
}

// guardSystemScopeChannelKey 系统作用域下的业务键歧义守卫。
//
// 渠道行是公开访客链唯一的租户线索，所以"按业务键取渠道"这一步必须用系统作用域
// （请求此时还没有租户）。但 T008 把 chat_channels 的业务唯一索引复合化成
// (tenant_id, channel_id) / (tenant_id, app_key) 之后，同一个 ref 可以在 A、B 两个
// 租户各有一行——`default` 是每租户自动建的，`{platform}_card_app_key` 是固定字面量，
// 两者注定重复。此时 `First()` 取到哪一行由数据库返回顺序决定，等于把访客随机指派
// 给某个租户：他的会话、消息和 AI 回复全部落进另一个租户的收件箱。
//
// 判据只取"命中行分属几个租户"，多于一个就拒（ErrAmbiguousTenantKey 系）。
// 没有命中行时放行——让后续的 record-not-found 分支给出它原有的错误。
// 已绑定租户的 ctx 不需要这一道：隔离 callback 会把读取限死在本租户。
func guardSystemScopeChannelKey(ctx context.Context, column, value string) error {
	if !tenant.IsSystemScope(ctx) {
		return nil
	}
	gdb := dbstate.Get()
	if gdb == nil {
		return nil // 无库：随后的读取自己失败，这里不额外造错误
	}
	_, err := tenant.SingleTenantByKey(ctx, gdb, "chat_channels", column+" = ?", value)
	return err
}

// ChannelReadScope 选取读取渠道行的作用域：ctx 已绑定租户就沿用绑定，
// 未绑定才用系统作用域（判据见 guardSystemScopeChannelKey）。
// 渠道解析是建立租户上下文的引导步骤，公开入口在绑定前后都可能读到这里，
// 因此作用域选择只有这一处事实源——调用方不许自己包 WithSystemScope，
// 那会把中间件已经定好的归属重新摊成跨租户并集。
func ChannelReadScope(ctx context.Context) context.Context {
	if tid, bound := tenant.FromContext(ctx); bound && tid != 0 {
		return ctx
	}
	return tenant.WithSystemScope(ctx)
}

// GetByChannelID 根据 channel_id 查询
func (s *ChatChannelService) GetByChannelID(ctx context.Context, channelID string) (*model.ChatChannel, error) {
	if strings.TrimSpace(channelID) == "" {
		return nil, errors.New("channel_id 不能为空")
	}
	// F-S078-02：系统作用域（公开入口尚未绑定租户）绝不接受自增主键引用；
	// 它绕过 channel_id/app_key 的租户自证守卫，等于拿任意 id 认领别人的租户。
	if !tenant.IsSystemScope(ctx) {
		if id, err := strconv.ParseUint(channelID, 10, 64); err == nil {
			if ch, err2 := s.repo.GetByID(ctx, uint(id)); err2 == nil && ch != nil {
				return ch, nil
			}
		}
	}
	if err := guardSystemScopeChannelKey(ctx, "channel_id", channelID); err != nil {
		return nil, err
	}
	ch, err := s.repo.GetByChannelID(ctx, channelID)
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, fmt.Errorf("%w: %s", ErrChatChannelNotFound, channelID)
		}
		return nil, err
	}
	return ch, nil
}

// GetByLinkedAccountID 为已认证渠道账号读取唯一的 widget 展示配置。
// 身份已由上游识别码确定，禁止退到系统作用域查找或自动创建默认渠道。
func (s *ChatChannelService) GetByLinkedAccountID(ctx context.Context, accountID uint) (*model.ChatChannel, error) {
	tenantID, bound := tenant.FromContext(ctx)
	if !bound || tenantID == 0 || tenant.IsSystemScope(ctx) {
		return nil, errors.New("按关联账号读取展示渠道必须绑定租户且不能使用系统作用域")
	}
	if accountID == 0 {
		return nil, errors.New("关联账号 ID 不能为空")
	}
	if s == nil {
		return nil, errors.New("展示渠道服务未配置")
	}
	store, ok := s.repo.(chatChannelLinkedAccountStore)
	if !ok {
		return nil, errors.New("展示渠道仓储未配置关联账号查询")
	}
	channel, err := store.GetByLinkedAccountID(ctx, accountID)
	if err != nil {
		return nil, err
	}
	if channel == nil {
		return nil, ErrChatChannelNotFound
	}
	if channel.TenantID != tenantID || channel.LinkedAccountID == nil || *channel.LinkedAccountID != accountID {
		return nil, errors.New("展示渠道与已认证租户或账号不匹配")
	}
	if channel.ID == 0 || strings.TrimSpace(channel.ChannelID) == "" {
		return nil, errors.New("展示渠道缺少有效标识")
	}
	return channel, nil
}

// GetByAppKey 根据 AppKey 查询
func (s *ChatChannelService) GetByAppKey(ctx context.Context, appKey string) (*model.ChatChannel, error) {
	if strings.TrimSpace(appKey) == "" {
		return nil, errors.New("app_key 不能为空")
	}
	if err := guardSystemScopeChannelKey(ctx, "app_key", appKey); err != nil {
		return nil, err
	}
	channel, err := s.repo.GetByAppKey(ctx, appKey)
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, fmt.Errorf("AppKey 无效: %s", appKey)
		}
		return nil, err
	}
	return channel, nil
}

// List 列出渠道
func (s *ChatChannelService) List(ctx context.Context, keyword string, status string, page, pageSize int) ([]model.ChatChannel, int64, error) {
	return s.repo.ListByQuery(ctx, repository.ChatChannelListQuery{
		Keyword:  keyword,
		Status:   status,
		Page:     page,
		PageSize: pageSize,
	})
}

// RotateAppKey 轮换 AppKey（保留 AppSecret 不变）
func (s *ChatChannelService) RotateAppKey(ctx context.Context, channelID string) (string, error) {
	channel, err := s.GetByChannelID(ctx, channelID)
	if err != nil {
		return "", err
	}
	newKey, err := generateAppKey()
	if err != nil {
		return "", fmt.Errorf("生成 AppKey 失败: %w", err)
	}
	if err := s.repo.UpdateField(ctx, channel.ID, "app_key", newKey); err != nil {
		return "", err
	}
	return newKey, nil
}

// ResetAppSecret 重置 AppSecret（返回明文，仅返回一次）
func (s *ChatChannelService) ResetAppSecret(ctx context.Context, channelID string) (string, error) {
	channel, err := s.GetByChannelID(ctx, channelID)
	if err != nil {
		return "", err
	}
	newSecret, err := generateAppSecret()
	if err != nil {
		return "", fmt.Errorf("生成 AppSecret 失败: %w", err)
	}
	if err := s.repo.UpdateField(ctx, channel.ID, "app_secret_hash", hashAppSecret(newSecret)); err != nil {
		return "", err
	}
	return newSecret, nil
}

// IncrementVisitorCount 增加访客计数
func (s *ChatChannelService) IncrementVisitorCount(ctx context.Context, channelID string) error {
	return s.repo.IncrementVisitorCount(ctx, channelID)
}

// IncrementSessionCount 增加会话计数
func (s *ChatChannelService) IncrementSessionCount(ctx context.Context, channelID string) error {
	return s.repo.IncrementSessionCount(ctx, channelID)
}

const appKeyAlphabet = "abcdefghjkmnpqrstuvwxyzABCDEFGHJKMNPQRSTUVWXYZ23456789"

func generateAppKey() (string, error) {
	const length = 32
	result := make([]byte, length)
	alphabetLen := big.NewInt(int64(len(appKeyAlphabet)))
	for i := 0; i < length; i++ {
		n, err := rand.Int(rand.Reader, alphabetLen)
		if err != nil {
			return "", err
		}
		result[i] = appKeyAlphabet[n.Int64()]
	}
	return "ak_" + string(result[:24]), nil
}

func generateAppSecret() (string, error) {
	const length = 48
	buf := make([]byte, length)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	return "sk_" + hex.EncodeToString(buf), nil
}

func hashAppSecret(secret string) string {
	h := sha256.Sum256([]byte(secret))
	return hex.EncodeToString(h[:])
}

func ragProductIDStringToUint(s string) uint {
	if s == "" {
		return 0
	}
	const (
		offset64 = 1469598103934665603
		prime64  = 1099511628211
	)
	var h uint64 = offset64
	for i := 0; i < len(s); i++ {
		h ^= uint64(s[i])
		h *= prime64
	}
	return uint(h & 0x7FFFFFFFFFFFFFFF)
}

// VerifyAppSecret 校验 AppSecret
func (s *ChatChannelService) VerifyAppSecret(ctx context.Context, channel *model.ChatChannel, secret string) bool {
	if channel == nil || secret == "" {
		return false
	}
	return channel.AppSecretHash == hashAppSecret(secret)
}

func defaultIfEmpty(s, def string) string {
	if strings.TrimSpace(s) == "" {
		return def
	}
	return s
}
