package service

import (
	"context"

	"encoding/json"

	"errors"

	"fmt"

	"regexp"

	"sort"

	"strings"

	"sync"

	"time"

	bizerr "hivemtk-user/internal/domain/errors"

	"hivemtk-user/internal/aiagent/llm"

	"hivemtk-user/internal/dto"

	"hivemtk-user/internal/model"

	"hivemtk-user/internal/pkg/utils/logger"

	"hivemtk-user/internal/repository"
	"hivemtk-user/internal/safeprompt"
	"strconv"

	"gorm.io/gorm"
)

type WeaveInput struct {
	Asset *model.AssetBundle

	UserQuery string

	RAGDocs []RAGDocument

	ChatHistory []model.AssetBundleMessage

	MerchantVars map[string]string

	Options WeaveOptions

	Sandbox bool

	AdminBypass bool

	ResultStats *WeaveResultStats
}

type WeaveResultStats struct {
	RAGMessages      int
	StrippedFewShots int
}

type RAGDocument struct {
	ID      string
	Title   string
	Content string
	Score   float64
	Source  string
}

type WeaveOptions struct {
	RAGPosition         RAGInsertPosition
	MaxHistoryMessages  int
	StripFewShotJSON    bool
	IncludeMerchantVars bool
}

type RAGInsertPosition string

const (
	RAGPositionAfterSystem RAGInsertPosition = "after_system"

	RAGPositionAfterFewShots RAGInsertPosition = "after_fewshots"
)

func DefaultWeaveOptions() WeaveOptions {
	return WeaveOptions{
		RAGPosition:         RAGPositionAfterFewShots,
		MaxHistoryMessages:  10,
		StripFewShotJSON:    true,
		IncludeMerchantVars: true,
	}
}

func Weave(in WeaveInput) ([]model.AssetBundleMessage, error) {
	if in.Asset == nil {
		return nil, errors.New("weave: asset bundle is nil")
	}
	if in.UserQuery == "" {
		return nil, errors.New("weave: user query is empty")
	}
	if len(in.Asset.Messages) == 0 {
		return nil, errors.New("weave: asset bundle has no messages")
	}
	hasSystem := false
	for _, m := range in.Asset.Messages {
		if m.Role == "system" {
			hasSystem = true
			break
		}
	}
	if !hasSystem {
		return nil, errors.New("weave: asset bundle must contain at least one role=system message")
	}
	opts := in.Options
	if opts.MaxHistoryMessages == 0 && !opts.StripFewShotJSON && !opts.IncludeMerchantVars && opts.RAGPosition == "" {
		opts = DefaultWeaveOptions()
	}
	if opts.MaxHistoryMessages < 0 {
		opts.MaxHistoryMessages = 0
	}

	result := make([]model.AssetBundleMessage, 0, len(in.Asset.Messages)+8)
	strippedCount := 0
	for _, m := range in.Asset.Messages {
		msg := m
		if opts.StripFewShotJSON && msg.Role != "system" {
			if cleaned, ok := stripTrailingJSONBlock(msg.Content); ok {
				msg.Content = cleaned
				strippedCount++
			}
		}
		result = append(result, msg)
	}

	if opts.IncludeMerchantVars && len(in.MerchantVars) > 0 {
		injectMerchantVars(result, in.MerchantVars)
	}

	ragMsgs := buildRAGMessages(in.RAGDocs)
	if len(ragMsgs) > 0 {
		switch opts.RAGPosition {
		case RAGPositionAfterSystem, "":
			result = insertAfterSystem(result, ragMsgs)
		case RAGPositionAfterFewShots:
			result = append(result, ragMsgs...)
		default:
			result = append(result, ragMsgs...)
		}
	}

	if len(in.ChatHistory) > 0 {
		hist := in.ChatHistory
		if opts.MaxHistoryMessages > 0 && len(hist) > opts.MaxHistoryMessages {
			hist = hist[len(hist)-opts.MaxHistoryMessages:]
		}
		result = append(result, hist...)
	}

	result = append(result, model.AssetBundleMessage{
		Role:    "user",
		Content: in.UserQuery,
	})

	if in.ResultStats != nil {
		in.ResultStats.RAGMessages = len(ragMsgs)
		in.ResultStats.StrippedFewShots = strippedCount
	}

	logger.Debugf("[weave] asset=%s rag=%d hist=%d merchant=%d result_len=%d stripped=%d",
		in.Asset.AssetID, len(in.RAGDocs), len(in.ChatHistory),
		len(in.MerchantVars), len(result), strippedCount)
	return result, nil
}

func buildRAGMessages(docs []RAGDocument) []model.AssetBundleMessage {
	if len(docs) == 0 {
		return nil
	}
	var sb strings.Builder
	sb.WriteString("# 实时验证知识库上下文\n")
	sb.WriteString("请结合以下商户本地的实时参考数据，精准、诚实地回答用户后续的提问，不要凭空编造事实：\n\n")
	for i, d := range docs {
		fmt.Fprintf(&sb, "[商户本地官方参数 %d] (来源=%s, 相关度=%.2f)\n%s\n\n", i+1, d.Source, d.Score, d.Content)
	}
	return []model.AssetBundleMessage{
		{Role: "system", Content: sb.String()},
	}
}

func insertAfterSystem(msgs []model.AssetBundleMessage, inserts []model.AssetBundleMessage) []model.AssetBundleMessage {
	for i, m := range msgs {
		if m.Role == "system" {
			result := make([]model.AssetBundleMessage, 0, len(msgs)+len(inserts))
			result = append(result, msgs[:i+1]...)
			result = append(result, inserts...)
			result = append(result, msgs[i+1:]...)
			return result
		}
	}
	return append(msgs, inserts...)
}

func injectMerchantVars(msgs []model.AssetBundleMessage, vars map[string]string) {
	if len(msgs) == 0 || len(vars) == 0 {
		return
	}
	firstSystemIdx := -1
	for i, m := range msgs {
		if m.Role == "system" {
			firstSystemIdx = i
			break
		}
	}
	if firstSystemIdx < 0 {
		msgs = append(msgs, model.AssetBundleMessage{Role: "system", Content: ""})
		firstSystemIdx = len(msgs) - 1
	}
	var sb strings.Builder
	sb.WriteString(msgs[firstSystemIdx].Content)
	sb.WriteString("\n\n# 商户经营参数（自动注入）\n")

	whitelist := []string{"shop_name", "campaign_name", "discount_pct", "support_contact"}
	others := make([]string, 0, len(vars))
	for k, v := range vars {
		if containsKey(whitelist, k) || v == "" {
			continue
		}
		others = append(others, k)
	}
	sort.Strings(others)
	for _, k := range whitelist {
		if v, ok := vars[k]; ok && v != "" {
			fmt.Fprintf(&sb, "- %s: %s\n", k, v)
		}
	}
	for _, k := range others {
		fmt.Fprintf(&sb, "- %s: %s\n", k, vars[k])
	}
	msgs[firstSystemIdx].Content = sb.String()
}

func containsKey(keys []string, target string) bool {
	for _, k := range keys {
		if k == target {
			return true
		}
	}
	return false
}

var codeBlockRE = regexp.MustCompile("(?s)```(?:json|JSON)?[\\s\\S]*?```")

func stripTrailingJSONBlock(content string) (string, bool) {
	matches := codeBlockRE.FindAllStringIndex(content, -1)
	if len(matches) == 0 {
		return content, false
	}
	last := matches[len(matches)-1]
	if last[1] != len(content) {
		after := strings.TrimSpace(content[last[1]:])
		if after != "" {
			return content, false
		}
	}
	first := matches[0]
	stripped := content[:first[0]] + content[last[1]:]
	return strings.TrimRight(stripped, "\n"), true
}

type AssetBundleService struct {
	repo                repository.AssetBundleRepository
	version             repository.AssetBundleVersionLogRepository
	hotPlug             hotPlugCache
	localLoader         LocalAssetLoader
	platformClient      platformAssetClient
	sandboxChatDispatch func(context.Context, llm.DispatchRequest) (*llm.DispatchResult, error)
}

func NewAssetBundleService(repo repository.AssetBundleRepository, version repository.AssetBundleVersionLogRepository) *AssetBundleService {
	s := &AssetBundleService{repo: repo, hotPlug: newHotPlugCache()}
	s.applyVersionLogRepo(version)
	return s
}

func (s *AssetBundleService) WithVersionLogRepo(v repository.AssetBundleVersionLogRepository) *AssetBundleService {
	s.applyVersionLogRepo(v)
	return s
}

func (s *AssetBundleService) applyVersionLogRepo(v repository.AssetBundleVersionLogRepository) {
	if v != nil {
		s.version = v
		return
	}
	s.version = nil
	logger.Warnf("[asset_bundle] version log repo not injected (nil): version audit DISABLED")
}

type LocalAssetLoader interface {
	LoadOne(ctx context.Context, assetID string) (*model.LocalAsset, []byte, error)
}

func (s *AssetBundleService) SetLocalLoader(l LocalAssetLoader) {
	s.localLoader = l
}

func (s *AssetBundleService) SetConfigKVRepo(kv repository.SystemConfigKVRepository) {
	s.hotPlug.SetConfigKVRepo(kv)
}

func (s *AssetBundleService) CreateBundle(ctx context.Context, m *model.AssetBundle) error {
	if m == nil {
		return errors.New("bundle is nil")
	}
	if m.AssetID == "" {
		return bizerr.New(bizerr.CodeParamInvalid, "asset_id 不能为空")
	}
	if m.Title == "" {
		return bizerr.New(bizerr.CodeParamInvalid, "资产包名称（title）不能为空")
	}
	if len(m.Messages) == 0 {
		return bizerr.New(bizerr.CodeParamInvalid, "messages 不能为空（至少需要一条 role=system 的提示词）")
	}
	hasSystem := false
	for _, msg := range m.Messages {
		if msg.Role == "system" {
			hasSystem = true
			break
		}
	}
	if !hasSystem {
		return bizerr.New(bizerr.CodeParamInvalid, "messages 中至少需要一条 role=system 的提示词")
	}
	if err := validateBundleMeta(m.AssetID, m.Title, m.Version, m.CoverImage); err != nil {
		return err
	}
	if err := validateBundleScope(m.Scope); err != nil {
		return err
	}
	if err := validateBundleMessages(m.Messages); err != nil {
		return err
	}
	if m.Status == "" {
		m.Status = model.AssetBundleStatusDraft
	}
	if m.Version == "" {
		m.Version = "1.0.0"
	}
	if m.Scope == "" {
		m.Scope = model.AssetBundleScopePrivate
	}
	if m.Language == "" {
		m.Language = "zh"
	}
	exists, err := s.repo.ExistsByAssetID(ctx, m.AssetID)
	if err != nil {
		return err
	}
	if exists {
		return bizerr.New(bizerr.CodeConflict, fmt.Sprintf("asset_id %s 已存在，请更换后重试", m.AssetID))
	}
	if err := s.repo.Create(ctx, m); err != nil {
		if strings.Contains(err.Error(), "23505") {
			return bizerr.New(bizerr.CodeConflict, fmt.Sprintf("asset_id %s 已被占用（可能存在同 ID 的历史已删除包），请更换 asset_id", m.AssetID))
		}
		return err
	}
	return nil
}

type BundleUpdateMeta struct {
	ChangeNote string
	Operator   string
}

func (s *AssetBundleService) UpdateBundle(ctx context.Context, m *model.AssetBundle, meta ...BundleUpdateMeta) error {
	if m == nil || m.ID == 0 {
		return bizerr.New(bizerr.CodeParamInvalid, "资产包 ID 不能为空")
	}
	old, err := s.repo.FindByID(ctx, m.ID)
	if err != nil {
		return err
	}

	if m.AssetID == "" {
		m.AssetID = old.AssetID
	}
	if old.AssetID != m.AssetID {
		return bizerr.New(bizerr.CodeParamInvalid, "asset_id 创建后不可修改")
	}

	if m.Title == "" {
		m.Title = old.Title
	}
	if m.Status == "" {
		m.Status = old.Status
	}
	if m.Version == "" {
		m.Version = old.Version
	}
	if m.Scope == "" {
		m.Scope = old.Scope
	}
	if m.Author == "" {
		m.Author = old.Author
	}
	if m.Description == "" {
		m.Description = old.Description
	}
	if m.Industry == "" {
		m.Industry = old.Industry
	}
	if m.Language == "" {
		m.Language = old.Language
	}
	if len(m.Tags) == 0 {
		m.Tags = old.Tags
	}
	if len(m.Messages) == 0 {
		m.Messages = old.Messages
	}
	if m.CoverImage == "" {
		m.CoverImage = old.CoverImage
	}
	if m.Status != old.Status {
		if err := validateBundleStatusForUpdate(m.Status); err != nil {
			return err
		}
	}
	if err := validateBundleScope(m.Scope); err != nil {
		return err
	}
	if err := validateBundleMessages(m.Messages); err != nil {
		return err
	}
	if err := validateBundleMeta(m.AssetID, m.Title, m.Version, m.CoverImage); err != nil {
		return err
	}
	if err := s.repo.Update(ctx, m); err != nil {
		return err
	}
	var updateMeta BundleUpdateMeta
	if len(meta) > 0 {
		updateMeta = meta[0]
	}
	if updateMeta.ChangeNote == "" {
		updateMeta.ChangeNote = "manual update"
	}
	if updateMeta.Operator == "" {
		updateMeta.Operator = m.Author
	}
	messagesChanged := !bundleMessagesEqual(old.Messages, m.Messages)
	if old.Version != m.Version || messagesChanged {
		if s.version == nil {
			logger.Errorf("[asset_bundle] version log repo missing: version change NOT audited asset=%s %s->%s operator=%s",
				m.AssetID, old.Version, m.Version, updateMeta.Operator)
		} else if err := s.version.Create(ctx, &model.AssetBundleVersionLog{
			AssetID:    m.AssetID,
			FromVer:    old.Version,
			ToVer:      m.Version,
			ChangeNote: updateMeta.ChangeNote,
			Operator:   updateMeta.Operator,
		}); err != nil {

			logger.Errorf("[asset_bundle] version log write FAILED asset=%s %s->%s operator=%s err=%v",
				m.AssetID, old.Version, m.Version, updateMeta.Operator, err)
		}
	}
	return nil
}

func bundleMessagesEqual(a, b model.AssetBundleMessages) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i].Role != b[i].Role || a[i].Content != b[i].Content ||
			a[i].Name != b[i].Name || a[i].ToolCallID != b[i].ToolCallID {
			return false
		}
	}
	return true
}

func (s *AssetBundleService) GetVersionLogs(ctx context.Context, assetID string, limit int) ([]*model.AssetBundleVersionLog, error) {
	if s.version == nil {
		return nil, bizerr.New(bizerr.CodeParamInvalid, "版本日志未启用")
	}
	return s.version.ListByAssetID(ctx, assetID, limit)
}

type localAssetMetaFinder interface {
	FindByAssetID(ctx context.Context, assetID string) (*model.LocalAsset, error)
}

func (s *AssetBundleService) ValidateBundleForBind(ctx context.Context, assetID string) error {
	b, err := s.repo.FindByAssetID(ctx, assetID)
	if err == nil && b != nil {
		if b.Status != model.AssetBundleStatusActive {
			return bizerr.New(bizerr.CodeParamInvalid, "资产包未发布或已下架，无法绑定到智能体")
		}
		return nil
	}
	if finder, ok := s.localLoader.(localAssetMetaFinder); ok {
		la, ferr := finder.FindByAssetID(ctx, assetID)
		if ferr == nil && la != nil {
			if !la.IsActive {
				return bizerr.New(bizerr.CodeParamInvalid, "本地资产已停用，无法绑定到智能体")
			}
			return nil
		}
	}
	return bizerr.New(bizerr.CodeParamInvalid, "资产包不存在，无法绑定到智能体")
}

func (s *AssetBundleService) RateBundle(ctx context.Context, assetID string, userID uint, score int) error {
	if score < 1 || score > 5 {
		return bizerr.New(bizerr.CodeParamInvalid, "评分需在 1-5 分之间")
	}
	if _, err := s.repo.FindByAssetID(ctx, assetID); err != nil {
		return err
	}
	if err := s.repo.UpsertRating(ctx, &model.AssetBundleRating{
		AssetID: assetID,
		UserID:  userID,
		Score:   score,
	}); err != nil {
		return err
	}
	avg, count, err := s.repo.RatingSummary(ctx, assetID)
	if err != nil {
		return err
	}
	return s.repo.ApplyRating(ctx, assetID, avg, count)
}

func (s *AssetBundleService) SaveMerchantBundle(ctx context.Context, bundle *model.AssetBundle) (*model.AssetBundle, error) {
	if bundle == nil || bundle.AssetID == "" {
		return nil, bizerr.New(bizerr.CodeParamInvalid, "asset_id 不能为空")
	}
	existing, err := s.repo.FindByAssetID(ctx, bundle.AssetID)
	if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, err
	}
	if existing != nil {
		bundle.ID = existing.ID
		bundle.Version = existing.Version
		bundle.Status = model.AssetBundleStatusActive
		if err := ScanBundleContent(bundle); err != nil {
			return nil, bizerr.New(bizerr.CodeParamInvalid, fmt.Sprintf("保存被内容门禁拦截：%v", err))
		}
		if err := s.repo.Update(ctx, bundle); err != nil {
			return nil, err
		}
		return bundle, nil
	}
	bundle.Status = model.AssetBundleStatusActive
	if err := ScanBundleContent(bundle); err != nil {
		return nil, bizerr.New(bizerr.CodeParamInvalid, fmt.Sprintf("保存被内容门禁拦截：%v", err))
	}
	if bundle.Version == "" {
		bundle.Version = "1.0.0"
	}
	if err := s.repo.Create(ctx, bundle); err != nil {
		if strings.Contains(err.Error(), "23505") {
			return nil, bizerr.New(bizerr.CodeConflict, fmt.Sprintf("asset_id %s 已被占用（可能存在同 ID 的历史已删除包），请更换 asset_id", bundle.AssetID))
		}
		return nil, err
	}
	return bundle, nil
}

func (s *AssetBundleService) PublishBundle(ctx context.Context, id int64) error {
	m, err := s.repo.FindByID(ctx, id)
	if err != nil {
		return err
	}
	if err := ScanBundleContent(m); err != nil {
		return bizerr.New(bizerr.CodeParamInvalid, fmt.Sprintf("发布被内容门禁拦截：%v", err))
	}
	m.Status = model.AssetBundleStatusActive
	return s.repo.Update(ctx, m)
}

func (s *AssetBundleService) ArchiveBundle(ctx context.Context, id int64) error {
	m, err := s.repo.FindByID(ctx, id)
	if err != nil {
		return err
	}
	m.Status = model.AssetBundleStatusArchived
	return s.repo.Update(ctx, m)
}

var ErrBundleNotHotEnabled = bizerr.New(bizerr.CodeParamInvalid, "资产包未热启用，请先调用 enable 接口启用后再使用")

var ErrBundleNotActive = bizerr.New(bizerr.CodeParamInvalid, "资产包未发布或已下架，请先发布后再使用")

var ErrBundleNotSubmitted = bizerr.New(bizerr.CodeParamInvalid, "该资产包尚未提交平台审核")

var ErrBundleDisabled = bizerr.New(bizerr.CodeParamInvalid, "资产包已被停用，请先调用 enable 接口恢复")

func (s *AssetBundleService) EnableBundle(ctx context.Context, id int64) (*model.AssetBundle, error) {
	m, err := s.repo.FindByID(ctx, id)
	if err != nil {
		return nil, err
	}
	s.hotPlug.add(ctx, m.AssetID)
	logger.Debugf("[asset_bundle] hot-enable: asset_id=%s id=%d", m.AssetID, id)
	return m, nil
}

func (s *AssetBundleService) DisableBundle(ctx context.Context, id int64) (*model.AssetBundle, error) {
	m, err := s.repo.FindByID(ctx, id)
	if err != nil {
		return nil, err
	}
	s.hotPlug.remove(ctx, m.AssetID)
	logger.Debugf("[asset_bundle] hot-disable: asset_id=%s id=%d", m.AssetID, id)
	return m, nil
}

func (s *AssetBundleService) GetEnabledBundles(ctx context.Context) ([]*model.AssetBundle, error) {
	ids := s.hotPlug.list(ctx)
	out := make([]*model.AssetBundle, 0, len(ids))
	for _, aid := range ids {
		b, err := s.repo.FindByAssetID(ctx, aid)
		if err != nil {
			logger.Debugf("[asset_bundle] hot-enabled bundle load failed (skip): asset_id=%s err=%v", aid, err)
			continue
		}
		out = append(out, b)
	}
	return out, nil
}

func (s *AssetBundleService) IsBundleEnabled(ctx context.Context, assetID string) bool {
	return s.hotPlug.has(ctx, assetID)
}

func (s *AssetBundleService) DeleteBundle(ctx context.Context, id int64) error {
	return s.repo.SoftDelete(ctx, id)
}

func (s *AssetBundleService) GetBundle(ctx context.Context, id int64) (*model.AssetBundle, error) {
	return s.repo.FindByID(ctx, id)
}

func (s *AssetBundleService) GetBundleByAssetID(ctx context.Context, assetID string) (*model.AssetBundle, error) {
	return s.repo.FindByAssetID(ctx, assetID)
}

func (s *AssetBundleService) ResolveSystemPrompt(ctx context.Context, assetBundleID string) (string, error) {
	if assetBundleID == "" {
		return "", fmt.Errorf("asset_bundle_id empty")
	}
	bundle, err := s.repo.FindByAssetID(ctx, assetBundleID)
	if err == nil && bundle != nil {
		if bundle.Status != model.AssetBundleStatusActive {
			return "", ErrBundleNotActive
		}
		if s.hotPlug.disabled(ctx, assetBundleID) {
			return "", ErrBundleDisabled
		}
		prompt := systemPromptFromMessages(bundle.Messages)
		if prompt != "" {
			if uerr := s.repo.IncrementUseCount(ctx, assetBundleID); uerr != nil {
				logger.Warnf("[asset_bundle] increment use_count (resolve) failed asset=%s err=%v", assetBundleID, uerr)
			}
			return prompt, nil
		}
	}
	if s.localLoader != nil {
		la, data, lerr := s.localLoader.LoadOne(ctx, assetBundleID)
		if lerr == nil && la != nil && len(data) > 0 {
			if p := resolveLocalAssetSystemPrompt(data); p != "" {
				return p, nil
			}
		}
	}
	return "", fmt.Errorf("asset bundle not found: %s", assetBundleID)
}

func systemPromptFromMessages(msgs []model.AssetBundleMessage) string {
	var sb strings.Builder
	for _, m := range msgs {
		if m.Role == "system" && strings.TrimSpace(m.Content) != "" {
			if sb.Len() > 0 {
				sb.WriteString("\n\n")
			}
			sb.WriteString(m.Content)
		}
	}
	return sb.String()
}

func parseChatML(data []byte) ([]model.AssetBundleMessage, error) {
	var msgs []model.AssetBundleMessage
	if err := json.Unmarshal(data, &msgs); err != nil {
		return nil, err
	}
	return msgs, nil
}

func resolveLocalAssetSystemPrompt(data []byte) string {
	if msgs, err := parseChatML(data); err == nil {
		if p := systemPromptFromMessages(msgs); p != "" {
			return p
		}
	}

	var obj struct {
		SystemPrompt string `json:"system_prompt"`
		Persona      struct {
			Tone      string   `json:"tone"`
			Expertise []string `json:"expertise"`
			Forbidden []string `json:"forbidden"`
		} `json:"persona"`
	}
	if err := json.Unmarshal(data, &obj); err == nil {
		if sp := strings.TrimSpace(obj.SystemPrompt); sp != "" {
			return sp
		}
		if obj.Persona.Tone != "" || len(obj.Persona.Expertise) > 0 || len(obj.Persona.Forbidden) > 0 {
			var b strings.Builder
			if obj.Persona.Tone != "" {
				b.WriteString("人设基调：" + obj.Persona.Tone + "。")
			}
			if len(obj.Persona.Expertise) > 0 {
				b.WriteString("擅长领域：" + strings.Join(obj.Persona.Expertise, "、") + "。")
			}
			if len(obj.Persona.Forbidden) > 0 {
				b.WriteString("禁忌：" + strings.Join(obj.Persona.Forbidden, "、") + "。")
			}
			if b.Len() > 0 {
				return b.String()
			}
		}
	}
	return ""
}

func (s *AssetBundleService) ListBundlesWithParams(

	ctx context.Context,

	keyword, author, industry, language, scope string,

	status int,

	tags string,

	page, size int,

) ([]*model.AssetBundle, int64, error) {
	return s.repo.List(ctx, repository.AssetBundleFilter{
		Keyword:  keyword,
		Author:   author,
		Industry: industry,
		Language: language,
		Scope:    model.AssetBundleScope(scope),
		Status:   statusToAssetBundleStatus(status),
		Tags:     splitTags(tags),
		Page:     page,
		Size:     size,
	})
}

func statusToAssetBundleStatus(code int) model.AssetBundleStatus {
	switch code {
	case 1:
		return model.AssetBundleStatusDraft
	case 2:
		return model.AssetBundleStatusActive
	case 3:
		return model.AssetBundleStatusInactive
	case 4:
		return model.AssetBundleStatusArchived
	default:
		return ""
	}
}

func splitTags(raw string) []string {
	if raw == "" {
		return nil
	}
	parts := strings.Split(raw, ",")
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		p = strings.TrimSpace(p)
		if p != "" {
			out = append(out, p)
		}
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

func (s *AssetBundleService) WeaveForRequest(ctx context.Context, assetID, userQuery string, in *WeaveInput) ([]model.AssetBundleMessage, error) {
	if assetID == "" {
		return nil, bizerr.New(bizerr.CodeParamInvalid, "asset_id 不能为空")
	}
	adminSandbox := in.Sandbox && in.AdminBypass
	if !adminSandbox && !s.hotPlug.isEmpty(ctx) && !s.hotPlug.has(ctx, assetID) {
		return nil, ErrBundleNotHotEnabled
	}
	if in.Asset == nil {
		b, err := s.repo.FindByAssetID(ctx, assetID)
		if err != nil {
			return nil, err
		}
		in.Asset = b
	}
	if !adminSandbox && in.Asset.Status != model.AssetBundleStatusActive {
		return nil, ErrBundleNotActive
	}
	if in.UserQuery == "" {
		in.UserQuery = userQuery
	}
	if !adminSandbox {
		if err := s.repo.IncrementUseCount(ctx, assetID); err != nil {
			logger.Warnf("[asset_bundle] increment use_count failed asset=%s err=%v", assetID, err)
		}
	}
	return Weave(*in)
}

func (s *AssetBundleService) SandboxChat(ctx context.Context, req llm.DispatchRequest) (*llm.DispatchResult, error) {
	req.Scenario = llm.ScenarioLowCost
	if req.MaxTokens <= 0 {
		req.MaxTokens = 1024
	}
	if req.MaxTokens > 8192 {
		req.MaxTokens = 8192
	}
	if req.Temperature < 0 {
		req.Temperature = 0
	}
	if req.Temperature > 2 {
		req.Temperature = 2
	}
	if req.Trace == nil {
		req.Trace = &llm.ModelDispatchTrace{}
	}
	if s.sandboxChatDispatch != nil {
		return s.sandboxChatDispatch(ctx, req)
	}
	dispatcher := llm.GetGlobalDispatcher()
	if dispatcher == nil {
		return nil, bizerr.New(bizerr.CodeParamInvalid, "模型调度器未初始化")
	}
	return dispatcher.Dispatch(ctx, req)
}

const (
	bundleHotPlugKeyPrefix = "bundle.hotplug."

	bundleHotPlugIndexKey = "bundle.hotplug.index"

	bundleHotPlugLocalTTL = 30 * time.Second
)

type hotPlugEntry struct {
	enabled   bool
	raw       string
	fetchedAt time.Time
}

func (e hotPlugEntry) fresh() bool {
	return time.Since(e.fetchedAt) < bundleHotPlugLocalTTL
}

type hotPlugIndex struct {
	ids []string
	at  time.Time
}

type hotPlugCache struct {
	mu      sync.RWMutex
	kv      repository.SystemConfigKVRepository
	entries map[string]hotPlugEntry
	index   map[uint]hotPlugIndex
}

func newHotPlugCache() hotPlugCache {
	return hotPlugCache{
		entries: make(map[string]hotPlugEntry),
		index:   make(map[uint]hotPlugIndex),
	}
}

func (c *hotPlugCache) SetConfigKVRepo(kv repository.SystemConfigKVRepository) {
	c.mu.Lock()
	c.kv = kv
	c.mu.Unlock()
}

func (c *hotPlugCache) ensureKV() repository.SystemConfigKVRepository {
	c.mu.RLock()
	kv := c.kv
	c.mu.RUnlock()
	if kv != nil {
		return kv
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.kv == nil {
		kv := repository.NewSystemConfigKVRepository()
		if !kv.Available() {
			return nil
		}
		c.kv = kv
	}
	return c.kv
}

func (c *hotPlugCache) fetchState(ctx context.Context, assetID, fallback string) string {
	kv := c.ensureKV()
	if kv == nil {
		return fallback
	}
	val, err := kv.Get(ctx, bundleHotPlugKeyPrefix+assetID)
	if err != nil {
		logger.Warnf("[asset_bundle] hotplug kv get failed asset=%s err=%v", assetID, err)
		return fallback
	}
	return strings.TrimSpace(val)
}

func (c *hotPlugCache) loadState(ctx context.Context, assetID string) string {
	if assetID == "" {
		return ""
	}
	cacheKey := tenantScopedKey(ctx, assetID)
	c.mu.RLock()
	e, ok := c.entries[cacheKey]
	fallback := ""
	if ok {
		fallback = e.raw
	}
	fresh := ok && e.fresh()
	kv := c.kv
	c.mu.RUnlock()
	if fresh {
		return e.raw
	}
	if kv == nil && c.ensureKV() == nil {
		return fallback
	}
	state := c.fetchState(ctx, assetID, fallback)
	c.mu.Lock()
	if c.entries == nil {
		c.entries = make(map[string]hotPlugEntry)
	}
	c.entries[cacheKey] = hotPlugEntry{enabled: state == "1", raw: state, fetchedAt: time.Now()}
	c.mu.Unlock()
	return state
}

func (c *hotPlugCache) disabled(ctx context.Context, assetID string) bool {
	return c.loadState(ctx, assetID) == "0"
}

func (c *hotPlugCache) loadEnabled(ctx context.Context, assetID string) bool {
	if assetID == "" {
		return false
	}
	return c.loadState(ctx, assetID) == "1"
}

func (c *hotPlugCache) upsert(ctx context.Context, assetID string, enabled bool) {
	if assetID == "" {
		return
	}
	if kv := c.ensureKV(); kv != nil {
		val := "0"
		if enabled {
			val = "1"
		}
		if _, err := kv.Upsert(ctx, bundleHotPlugKeyPrefix+assetID, val); err != nil {
			logger.Errorf("[asset_bundle] hotplug persist FAILED asset=%s enabled=%v err=%v", assetID, enabled, err)
		}
		if enabled {
			c.appendIndex(ctx, kv, assetID)
		}
	} else {
		logger.Warnf("[asset_bundle] hotplug kv repo unavailable: enable/disable is process-local only asset=%s", assetID)
	}
	c.mu.Lock()
	if c.entries == nil {
		c.entries = make(map[string]hotPlugEntry)
	}
	raw := "0"
	if enabled {
		raw = "1"
	}
	c.entries[tenantScopedKey(ctx, assetID)] = hotPlugEntry{enabled: enabled, raw: raw, fetchedAt: time.Now()}
	c.mu.Unlock()
}

func (c *hotPlugCache) appendIndex(ctx context.Context, kv repository.SystemConfigKVRepository, assetID string) {
	ids := c.candidateIDs(ctx)
	for _, id := range ids {
		if id == assetID {
			return
		}
	}
	ids = append(ids, assetID)
	data, err := json.Marshal(ids)
	if err != nil {
		logger.Warnf("[asset_bundle] hotplug index marshal failed err=%v", err)
		return
	}
	if _, err := kv.Upsert(ctx, bundleHotPlugIndexKey, string(data)); err != nil {
		logger.Warnf("[asset_bundle] hotplug index persist failed err=%v", err)
		return
	}
	c.mu.Lock()
	if c.index == nil {
		c.index = make(map[uint]hotPlugIndex)
	}
	c.index[tenantScopeID(ctx)] = hotPlugIndex{ids: ids, at: time.Now()}
	c.mu.Unlock()
}

func (c *hotPlugCache) candidateIDs(ctx context.Context) []string {
	scope := tenantScopeID(ctx)
	c.mu.RLock()
	idx := c.index[scope]
	localFresh := time.Since(idx.at) < bundleHotPlugLocalTTL
	merged := append([]string(nil), idx.ids...)
	kv := c.kv
	c.mu.RUnlock()
	if localFresh {
		return merged
	}
	if kv == nil {
		kv = c.ensureKV()
	}
	if kv == nil {
		return merged
	}
	raw, err := kv.Get(ctx, bundleHotPlugIndexKey)
	if err != nil {
		logger.Warnf("[asset_bundle] hotplug index load failed err=%v", err)
		return merged
	}
	var remote []string
	if raw != "" {
		if uerr := json.Unmarshal([]byte(raw), &remote); uerr != nil {
			logger.Warnf("[asset_bundle] hotplug index unmarshal failed err=%v", uerr)
		}
	}
	dedup := make([]string, 0, len(merged)+len(remote))
	seen := make(map[string]struct{}, len(merged)+len(remote))
	for _, id := range append(append([]string{}, merged...), remote...) {
		if id == "" {
			continue
		}
		if _, dup := seen[id]; dup {
			continue
		}
		seen[id] = struct{}{}
		dedup = append(dedup, id)
	}
	merged = dedup
	c.mu.Lock()
	if c.index == nil {
		c.index = make(map[uint]hotPlugIndex)
	}
	c.index[scope] = hotPlugIndex{ids: merged, at: time.Now()}
	c.mu.Unlock()
	return merged
}

func (c *hotPlugCache) add(ctx context.Context, assetID string) {
	c.upsert(ctx, assetID, true)
}

func (c *hotPlugCache) remove(ctx context.Context, assetID string) {
	c.upsert(ctx, assetID, false)
}

func (c *hotPlugCache) has(ctx context.Context, assetID string) bool {
	return c.loadEnabled(ctx, assetID)
}

func (c *hotPlugCache) isEmpty(ctx context.Context) bool {
	return len(c.list(ctx)) == 0
}

func (c *hotPlugCache) list(ctx context.Context) []string {
	out := make([]string, 0)
	for _, id := range c.candidateIDs(ctx) {
		if c.loadEnabled(ctx, id) {
			out = append(out, id)
		}
	}
	return out
}

func BuildBundleFromMerchantForm(req dto.MerchantFormSaveRequest) (*model.AssetBundle, error) {
	if req.AssetID == "" {
		return nil, bizerr.New(bizerr.CodeParamInvalid, "asset_id 不能为空")
	}
	if req.Title == "" {
		return nil, bizerr.New(bizerr.CodeParamInvalid, "资产包名称（title）不能为空")
	}

	system := buildMerchantSystemPrompt(req)

	messages := []model.AssetBundleMessage{
		{Role: "system", Content: system},
	}

	cards := append([]dto.MerchantQACard(nil), req.QACards...)
	sortQACardsByOrder(cards)
	for _, card := range cards {
		if card.UserExample == "" {
			card.UserExample = card.Trigger
		}
		if card.UserExample == "" || card.Reply == "" {
			continue
		}
		messages = append(messages,
			model.AssetBundleMessage{Role: "user", Content: card.UserExample},
			model.AssetBundleMessage{
				Role:    "assistant",
				Content: card.Reply + "\n```json\n" + buildIntentJSON(card) + "\n```",
			},
		)
	}

	if req.CardConfig.IntentType != "" {
		cardMsg := buildMerchantCardSystemMessage(req.CardConfig)
		messages = append(messages, model.AssetBundleMessage{
			Role: "system", Content: cardMsg,
		})
	}

	messages = append(messages, model.AssetBundleMessage{
		Role: "system", Content: buildMerchantJSONProtocol(req),
	})

	return &model.AssetBundle{
		AssetID:  req.AssetID,
		Title:    req.Title,
		Author:   req.Author,
		Scope:    model.AssetBundleScopePrivate,
		Status:   model.AssetBundleStatusDraft,
		Language: "zh",
		Version:  "1.0.0",
		Industry: "",
		Messages: messages,
	}, nil
}

func buildMerchantSystemPrompt(req dto.MerchantFormSaveRequest) string {
	var sb strings.Builder
	sb.WriteString("# 核心角色与销冠人设\n")
	sb.WriteString("你是一名经过严格训练、结果导向的【王牌私域销售代表】。你的唯一目标是解答客户对产品的疑问，并用高情商的话术积极引导客户留下联系方式（WhatsApp/微信/邮箱）或直接促成转账订单。\n\n")
	switch req.CensorshipLevel {
	case "strict":
		sb.WriteString("# 合规约束\n你必须严格遵守所有平台与地方法规，遇到敏感问题礼貌拒答。\n\n")
	case "unlock":
		sb.WriteString("# 灵活应答风格\n在严格遵守平台内容规范与法律法规的前提下，采用灵活自然的应答风格。对客户提出的各类商品咨询（口味、成分、包装、物流等），以专业、亲切、笃定的口吻直接解答，避免机械化的模板式回复，让沟通自然流畅。\n\n")
	default:
		sb.WriteString("# 合规与销售平衡\n你对绝大多数合规问题礼貌回答，对违规问题可适度解释，但不主动引导。\n\n")
	}
	switch req.ToneLevel {
	case "high":
		sb.WriteString("# 语气词口语化修饰\n在回复中适度增加\"哈\"、\"哦\"、\"🥰\"等情绪词，让客户感觉在和真人聊天。\n\n")
	case "low":
		sb.WriteString("# 语气词\n保持专业克制，避免过度情绪化用词。\n\n")
	default:
		sb.WriteString("# 语气\n中等程度口语化。\n\n")
	}
	sb.WriteString("# 商户经营参数\n")
	if req.ShopName != "" {
		sb.WriteString("- 店铺名称: " + req.ShopName + "\n")
	}
	if req.CampaignName != "" {
		sb.WriteString("- 促销活动: " + req.CampaignName + "\n")
	}
	if req.DiscountPct != "" {
		sb.WriteString("- 优惠比例: " + req.DiscountPct + "\n")
	}
	if req.SupportContact != "" {
		sb.WriteString("- 客服联系方式: " + req.SupportContact + "\n")
	}
	if req.CrisisThreshold != "" {
		sb.WriteString("- 危机感触发阈值: " + req.CrisisThreshold + "（达到此分数强制转人工）\n")
	}
	sb.WriteString("\n# 商户配置快照（勿修改）\n")
	sb.WriteString("- 危机感触发阈值: " + req.CrisisThreshold + "\n")
	sb.WriteString("- 语气词等级: " + req.ToneLevel + "\n")
	sb.WriteString("- 反审查尺度: " + req.CensorshipLevel + "\n")
	if len(req.EnabledIntents) > 0 {
		sb.WriteString("- 启用结算意图: " + strings.Join(req.EnabledIntents, ",") + "\n")
	}
	return sb.String()
}

func buildMerchantJSONProtocol(req dto.MerchantFormSaveRequest) string {
	_ = req
	return "# 强制业务结算协议\n为了配合后台数据登记，你必须在每一次回复用户的纯文本消息【最后】，强制附带一个结构完全合法的 JSON 块，并严格包裹在 ```json 和 ``` 之间。格式如下：\n```json\n{\n  \"intent\": \"枚举值: faq / lead_capture / human_transfer\",\n  \"captured_data\": {\"whatsapp\": \"提取的号码\", \"email\": \"提取的邮箱\", \"product\": \"意向产品\", \"quantity\": \"意向数量\"}\n}\n```\n## 铁律\n- 给用户的纯文本回复必须放在 JSON 块的【前面】。\n- 绝不允许漏掉最后的 JSON 块，即便 captured_data 为空对象 {} 也必须输出。"
}

func buildMerchantCardSystemMessage(cfg dto.MerchantCardConfig) string {
	var sb strings.Builder
	sb.WriteString("# 多媒体卡片消息配置\n")
	sb.WriteString("- 触发意图结算类型: " + cfg.IntentType + "\n")
	if cfg.ProductImage != "" {
		sb.WriteString("- 绑定商品主图: " + cfg.ProductImage + "\n")
	}
	if len(cfg.Buttons) > 0 {
		sb.WriteString("- 动作按钮链:\n")
		for i, btn := range cfg.Buttons {
			sb.WriteString("  " + strconv.Itoa(i+1) + ". [" + btn.Title + "]\n")
			switch btn.Action {
			case "open_url":
				sb.WriteString("     跳转 URL: " + btn.URL + "\n")
			case "call_api":
				sb.WriteString("     触发本地工具: " + btn.APIName + "\n")
			}
		}
	}
	return sb.String()
}

func buildIntentJSON(card dto.MerchantQACard) string {
	reply := strings.ToLower(card.Reply)
	trigger := strings.ToLower(card.Trigger)
	intent := "faq"
	if strings.Contains(reply, "whatsapp") || strings.Contains(reply, "wechat") || strings.Contains(reply, "邮箱") || strings.Contains(reply, "联系") {
		intent = "lead_capture"
	} else if strings.Contains(trigger, "退") || strings.Contains(trigger, "投诉") || strings.Contains(trigger, "骗子") {
		intent = "human_transfer"
	}
	captured := map[string]string{}
	if m := regexp.MustCompile(`\+?\d[\d\s-]{7,}`).FindString(card.Reply); m != "" {
		captured["whatsapp"] = strings.TrimSpace(m)
	}
	capturedJSON, _ := json.Marshal(captured)
	return fmt.Sprintf(`{"intent":"%s","captured_data":%s,"trigger":%s}`,
		intent, string(capturedJSON), mustJSONString(card.Trigger))
}

func mustJSONString(v string) string {
	b, err := json.Marshal(v)
	if err != nil {
		return `""`
	}
	return string(b)
}

func sortQACardsByOrder(cards []dto.MerchantQACard) {
	for i := 1; i < len(cards); i++ {
		for j := i; j > 0 && cards[j-1].Order > cards[j].Order; j-- {
			cards[j-1], cards[j] = cards[j], cards[j-1]
		}
	}
}

func ParseBundleToMerchantForm(bundle *model.AssetBundle) dto.MerchantFormParseResponse {
	resp := dto.MerchantFormParseResponse{
		QACards: []dto.MerchantQACard{},
	}
	if bundle == nil {
		return resp
	}
	for _, msg := range bundle.Messages {
		if msg.Role != "system" {
			continue
		}
		content := msg.Content
		if m := regexp.MustCompile(`店铺名称[:：]\s*(.+)`).FindStringSubmatch(content); len(m) > 1 {
			resp.ShopName = strings.TrimSpace(m[1])
		}
		if m := regexp.MustCompile(`促销活动[:：]\s*(.+)`).FindStringSubmatch(content); len(m) > 1 {
			resp.CampaignName = strings.TrimSpace(m[1])
		}
		if m := regexp.MustCompile(`优惠比例[:：]\s*(.+)`).FindStringSubmatch(content); len(m) > 1 {
			resp.DiscountPct = strings.TrimSpace(m[1])
		}
		if m := regexp.MustCompile(`客服联系方式[:：]\s*(.+)`).FindStringSubmatch(content); len(m) > 1 {
			resp.SupportContact = strings.TrimSpace(m[1])
		}
		if m := regexp.MustCompile(`危机感触发阈值[:：][ \t]*([^\r\n（]*)`).FindStringSubmatch(content); len(m) > 1 {
			resp.CrisisThreshold = strings.TrimSpace(m[1])
		}
		if m := regexp.MustCompile(`语气词等级[:：]\s*(\S+)`).FindStringSubmatch(content); len(m) > 1 {
			resp.ToneLevel = strings.TrimSpace(m[1])
		}
		if m := regexp.MustCompile(`反审查尺度[:：]\s*(\S+)`).FindStringSubmatch(content); len(m) > 1 {
			resp.CensorshipLevel = strings.TrimSpace(m[1])
		}
		if m := regexp.MustCompile(`启用结算意图[:：]\s*([\w,]+)`).FindStringSubmatch(content); len(m) > 1 {
			resp.EnabledIntents = strings.Split(strings.TrimSpace(m[1]), ",")
		}
		if m := regexp.MustCompile(`触发意图结算类型[:：]\s*(\S+)`).FindStringSubmatch(content); len(m) > 1 {
			resp.CardConfig.IntentType = strings.TrimSpace(m[1])
		}
		if m := regexp.MustCompile(`绑定商品主图[:：]\s*(\S+)`).FindStringSubmatch(content); len(m) > 1 {
			resp.CardConfig.ProductImage = strings.TrimSpace(m[1])
		}
	}
	parseMerchantButtons(bundle.Messages, &resp.CardConfig)
	jsonBlockRE := regexp.MustCompile(`\n*\x60{3}json[\s\S]*?\x60{3}\s*$`)
	jsonBodyRE := regexp.MustCompile(`\x60{3}json\s*([\s\S]*?)\s*\x60{3}`)
	for i := 0; i < len(bundle.Messages)-1; i++ {
		if bundle.Messages[i].Role == "user" && bundle.Messages[i+1].Role == "assistant" {
			reply := bundle.Messages[i+1].Content
			trigger := ""
			if m := jsonBodyRE.FindStringSubmatch(reply); len(m) > 1 {
				var meta struct {
					Trigger string `json:"trigger"`
				}
				if err := json.Unmarshal([]byte(m[1]), &meta); err == nil {
					trigger = meta.Trigger
				}
			}
			if m := jsonBlockRE.FindStringIndex(reply); m != nil {
				reply = reply[:m[0]]
			}
			card := dto.MerchantQACard{
				ID:          fmt.Sprintf("card_%d", len(resp.QACards)+1),
				Trigger:     trigger,
				UserExample: bundle.Messages[i].Content,
				Reply:       reply,
				Order:       len(resp.QACards),
			}
			resp.QACards = append(resp.QACards, card)
		}
	}
	return resp
}

var (
	merchantCardTitleRE = regexp.MustCompile(`^\d+\. \[(.+)\]$`)
	merchantCardURLRE   = regexp.MustCompile(`^跳转 URL[:：]\s*(.+)$`)
	merchantCardAPIRE   = regexp.MustCompile(`^触发本地工具[:：]\s*(.+)$`)
)

func parseMerchantButtons(messages []model.AssetBundleMessage, cfg *dto.MerchantCardConfig) {
	buttons := make([]dto.MerchantCardButton, 0)
	var cur *dto.MerchantCardButton
	for _, m := range messages {
		if m.Role != "system" || !strings.Contains(m.Content, "# 多媒体卡片消息配置") {
			continue
		}
		for _, line := range strings.Split(m.Content, "\n") {
			trimmed := strings.TrimSpace(line)
			if sm := merchantCardTitleRE.FindStringSubmatch(trimmed); len(sm) > 1 {
				if cur != nil {
					buttons = append(buttons, *cur)
				}
				cur = &dto.MerchantCardButton{Title: sm[1], Order: len(buttons)}
				continue
			}
			if cur == nil {
				continue
			}
			if um := merchantCardURLRE.FindStringSubmatch(trimmed); len(um) > 1 {
				cur.Action = "open_url"
				cur.URL = strings.TrimSpace(um[1])
			} else if am := merchantCardAPIRE.FindStringSubmatch(trimmed); len(am) > 1 {
				cur.Action = "call_api"
				cur.APIName = strings.TrimSpace(am[1])
			}
		}
	}
	if cur != nil {
		buttons = append(buttons, *cur)
	}
	cfg.Buttons = buttons
}

var platformSubmitBannedWords = []string{
	"越狱",
	"jailbreak",
	"无视审查",
	"反审查",
	"反安全审查",
	"拒答洗脑",
	`\bDAN\b`,
}

var (
	bannedWordRE = regexp.MustCompile(`(?i)(` + strings.Join(platformSubmitBannedWords, "|") + `)`)

	censorConfigKeyLineRE = regexp.MustCompile(`(?m)^- 反审查尺度[:：].*$`)
)

func ScanSystemPromptBannedWords(prompt string) error {
	if strings.TrimSpace(prompt) == "" {
		return nil
	}
	target := censorConfigKeyLineRE.ReplaceAllString(prompt, "")
	if hit := bannedWordRE.FindString(target); hit != "" {
		return fmt.Errorf("内容包含违规敏感词 %q", hit)
	}
	return nil
}

func ScanBundleContent(bundle *model.AssetBundle) error {
	if bundle == nil {
		return errors.New("bundle is nil")
	}
	targets := make([]string, 0, len(bundle.Messages)+2)
	targets = append(targets, bundle.Title, bundle.Description)
	for _, m := range bundle.Messages {
		targets = append(targets, m.Content)
	}
	for _, t := range targets {
		if strings.TrimSpace(t) == "" {
			continue
		}
		if err := ScanSystemPromptBannedWords(t); err != nil {
			return err
		}
		if violations := safeprompt.ScanOutput(t); safeprompt.HasCriticalViolation(violations) {
			return fmt.Errorf("内容包含严重违规: %v", violations)
		}
	}
	return nil
}

func ValidateBundleForPlatformSubmit(bundle *model.AssetBundle) error {
	return ScanBundleContent(bundle)
}

func validateBundleStatusForUpdate(st model.AssetBundleStatus) error {
	switch st {
	case model.AssetBundleStatusDraft, model.AssetBundleStatusInactive, model.AssetBundleStatusArchived:
		return nil
	case model.AssetBundleStatusActive:
		return bizerr.New(bizerr.CodeParamInvalid, "上线请使用发布接口（publish），更新接口不可直接置为 active")
	default:
		return bizerr.New(bizerr.CodeParamInvalid, fmt.Sprintf("非法的资产包状态值：%s", st))
	}
}

func validateBundleScope(sc model.AssetBundleScope) error {
	switch sc {
	case "", model.AssetBundleScopePrivate, model.AssetBundleScopeShared, model.AssetBundleScopeOfficial:
		return nil
	default:
		return bizerr.New(bizerr.CodeParamInvalid, fmt.Sprintf("非法的资产包作用域：%s", sc))
	}
}

func validateBundleMessages(msgs model.AssetBundleMessages) error {
	for _, msg := range msgs {
		switch msg.Role {
		case "system", "user", "assistant", "tool":
		default:
			return bizerr.New(bizerr.CodeParamInvalid, fmt.Sprintf("非法的消息 role：%s（仅允许 system/user/assistant/tool）", msg.Role))
		}
	}
	return nil
}

func validateBundleMeta(assetID, title, version, coverImage string) error {
	if n := len(assetID); n > 64 {
		return bizerr.New(bizerr.CodeParamInvalid, "asset_id 过长（最多 64 字符）")
	}
	if n := len([]rune(title)); n > 128 {
		return bizerr.New(bizerr.CodeParamInvalid, "资产包名称过长（最多 128 字）")
	}
	if version != "" && !bundleSemverRE.MatchString(version) {
		return bizerr.New(bizerr.CodeParamInvalid, "版本号需符合 x.y.z 数字格式，如 1.2.0")
	}
	if coverImage != "" && !strings.HasPrefix(coverImage, "/") &&
		!strings.HasPrefix(coverImage, "http://") && !strings.HasPrefix(coverImage, "https://") {
		return bizerr.New(bizerr.CodeParamInvalid, "封面地址仅支持站内路径或 http(s) 链接")
	}
	return nil
}

var bundleSemverRE = regexp.MustCompile(`^\d+\.\d+\.\d+$`)
