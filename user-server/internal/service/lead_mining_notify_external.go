package service

import (
	"context"
	"encoding/json"
	"strings"
	"time"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/sourcechannel"
	"hivemtk-user/internal/pkg/utils/logger"
	"hivemtk-user/internal/repository"
)

const (
	leadMiningExternalMaxContent = 280
)

func init() {
	RegisterLeadMiningExternalDispatchHook(dispatchLeadMiningExternalFromNotification)
}

func dispatchLeadMiningExternalFromNotification(ctx context.Context, n *model.Notification) {
	if n == nil || !isLeadMiningDiscoveryNotification(n) {
		return
	}
	if strings.TrimSpace(n.Metadata) != "" {
		var metadata struct {
			SchemaVersion string `json:"schema_version"`
		}
		if err := json.Unmarshal([]byte(n.Metadata), &metadata); err == nil && metadata.SchemaVersion == "hivemtk.lead_notify.v1" {
			return
		}
	}
	clue, err := findRecentLeadMiningClueForNotification(ctx, n)
	if err != nil {
		logger.Warnf("[lead-mining-notify] 查找线索失败，跳过外发: %v", err)
		return
	}
	if clue == nil {
		logger.Warnf("[lead-mining-notify] 未找到匹配线索，跳过外发 title=%q", n.Title)
		return
	}
	if !enrichLeadMiningClueCustomer(ctx, clue) {
		logger.Warnf("[lead-mining-notify] 客户归属未核实，跳过外发 clue=%s", clue.ID)
		return
	}
	dispatchLeadMiningExternalNotifications(ctx, clue)
}

func leadNotificationClueID(n *model.Notification) string {
	if n == nil || strings.TrimSpace(n.Metadata) == "" {
		return ""
	}
	var meta struct {
		ClueID string `json:"clue_id"`
	}
	if err := json.Unmarshal([]byte(n.Metadata), &meta); err != nil {
		return ""
	}
	return strings.TrimSpace(meta.ClueID)
}

func isLeadMiningDiscoveryNotification(n *model.Notification) bool {
	if n == nil {
		return false
	}
	if n.Link == "/lead-mining" && strings.HasPrefix(strings.TrimSpace(n.Title), "发现新线索：") {
		return true
	}
	return n.Source == model.NotificationSourceLocal && strings.Contains(n.Link, "lead-mining") && strings.Contains(n.Title, "新线索")
}

func findRecentLeadMiningClueForNotification(ctx context.Context, n *model.Notification) (*model.Clue, error) {
	repo := repository.NewClueRepositoryDefault()
	if clueID := leadNotificationClueID(n); clueID != "" {
		clue, err := repo.GetByID(ctx, clueID)
		if err != nil {
			return nil, err
		}
		if clue != nil && clue.Type == ClueTypeLeadMining {
			return clue, nil
		}
	}
	name := strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(n.Title), "发现新线索："))
	if name == "" {
		return nil, nil
	}
	clues, _, err := repo.ListWithQuery(ctx, repository.ClueQuery{Keyword: name, Type: clueTypePtr(ClueTypeLeadMining)}, 1, 20)
	if err != nil {
		clues, _, err = repo.ListWithQuery(ctx, repository.ClueQuery{Keyword: name}, 1, 20)
		if err != nil {
			return nil, err
		}
	}
	var best *model.Clue
	var bestAt int64
	for _, c := range clues {
		if c == nil {
			continue
		}
		if c.Type != ClueTypeLeadMining && c.SourceID != "lead_mining" {
			continue
		}
		if strings.TrimSpace(c.Name) != name && !strings.Contains(strings.TrimSpace(c.Name), name) {
			continue
		}
		if isPersonalWechatClue(c) {
			return nil, nil
		}
		at := c.CreateTime
		if c.UpdatedAt > at {
			at = c.UpdatedAt
		}
		if best == nil || at > bestAt {
			cc := *c
			best = &cc
			bestAt = at
		}
	}
	if best != nil {
		return best, nil
	}
	clues, _, err = repo.ListWithQuery(ctx, repository.ClueQuery{Type: clueTypePtr(ClueTypeLeadMining)}, 1, 20)
	if err != nil {
		return nil, err
	}
	cutoff := time.Now().Add(-5 * time.Minute).Unix()
	for _, c := range clues {
		if c == nil || c.CreateTime < cutoff {
			continue
		}
		at := c.CreateTime
		if best == nil || at > bestAt {
			cc := *c
			best = &cc
			bestAt = at
		}
	}
	if best != nil && isPersonalWechatClue(best) {
		return nil, nil
	}
	return best, nil
}

func clueTypePtr(v int64) *int64 { return &v }

// dispatchLeadMiningExternalNotifications 将旧的 best-effort 外发路径收口到耐久 outbox。
// 这里不再直接启动发送 goroutine；即时尝试与后台重试都由 LeadNotifyService 统一处理。
func dispatchLeadMiningExternalNotifications(ctx context.Context, clue *model.Clue) {
	if clue == nil {
		return
	}
	svc := GlobalLeadNotifyService()
	if svc == nil {
		logger.Warnf("[lead-mining-notify] 耐久通知服务未装配，跳过外发 clue=%s", clue.ID)
		return
	}
	if err := svc.EnqueueExternalForClue(ctx, clue); err != nil {
		logger.Warnf("[lead-mining-notify] 外部通知入队失败 clue=%s: %v", clue.ID, err)
	}
}

func selectLeadMiningNotifyRoutes(routes []model.LeadMiningNotifyRoute, channel, accountID string) []model.LeadMiningNotifyRoute {
	if len(routes) == 0 {
		return nil
	}
	channel = strings.ToLower(strings.TrimSpace(channel))
	accountID = strings.TrimSpace(accountID)
	// account+channel exact > channel default > global default
	var exact, channelDefault, globalDefault []model.LeadMiningNotifyRoute
	for _, r := range routes {
		if !r.Enabled {
			continue
		}
		rc := strings.ToLower(strings.TrimSpace(r.GroupCode))
		ra := strings.TrimSpace(r.AccountID)
		switch {
		case ra != "" && accountID != "" && ra == accountID && (rc == "" || rc == channel):
			exact = append(exact, r)
		case ra == "" && rc != "" && rc == channel:
			channelDefault = append(channelDefault, r)
		case ra == "" && rc == "":
			globalDefault = append(globalDefault, r)
		}
	}
	if len(exact) > 0 {
		return exact
	}
	if len(channelDefault) > 0 {
		return channelDefault
	}
	return globalDefault
}

// buildLeadMiningExternalMessage 生成外部通道的线索通知正文。
//
// 曾经这里输出 `渠道: douyin` + 「详情请登录系统查看 /lead-mining」：
// 渠道是代码、路径是内部常量，运营两头都得自己翻译。现在统一走
// buildLeadNotifyCard —— 发布路径（NotifyOwner）和补发路径（本条）共用
// 同一套文案，避免两条链路各写一份、改一处漏一处。
func buildLeadMiningExternalMessage(clue *model.Clue, detailURL string) string {
	if clue == nil {
		return ""
	}
	_, content := buildLeadNotifyCard(leadNotifyNames{
		Channel:  channelDisplayName(clue.SourceChannel),
		Account:  strings.TrimSpace(clue.OwnerAccount),
		Customer: leadNotifyCustomerLabel(clue),
		Keywords: sanitizeLeadMiningNotifyText(leadNotifyKeywords(ArchiveClueInput{}, clue)),
		Role:     leadRoleDisplayName(clue.LeadRole),
		Status:   clueStatusDisplayName(clue.Status),
		Score:    clue.IntentScore,
		// 脱敏必须显式做：buildLeadNotifyCard 只管排版，不做 PII 处理。
		Summary:   sanitizeLeadMiningNotifyText(firstNonEmptyTrimmed(clue.Summary, clue.Desc)),
		DetailURL: detailURL,
	})
	return truncateLeadMiningRunes(content, leadMiningExternalMaxContent)
}

// leadNotifyCustomerLabel 群聊线索要带上群名，否则「谁在哪个群里说的」丢失。
func leadNotifyCustomerLabel(clue *model.Clue) string {
	name := strings.TrimSpace(clue.Name)
	group := strings.TrimSpace(clue.GroupName)
	switch {
	case clue.IsGroup && group != "" && name != "":
		return group + "（群）" + name
	case clue.IsGroup && group != "":
		return group + "（群）"
	case name != "":
		return name
	}
	return "未知客户"
}

func firstNonEmptyTrimmed(values ...string) string {
	for _, v := range values {
		if s := strings.TrimSpace(v); s != "" {
			return s
		}
	}
	return ""
}

func sanitizeLeadMiningNotifyText(s string) string {
	s = strings.TrimSpace(s)
	if s == "" {
		return ""
	}
	// simple desensitization: mask phone/email-like tokens
	fields := strings.Fields(s)
	for i, f := range fields {
		ff := f
		if leadMiningLooksLikePhone(ff) {
			fields[i] = leadMiningMaskPhone(ff)
			continue
		}
		if strings.Contains(ff, "@") && strings.Contains(ff, ".") {
			fields[i] = leadMiningMaskEmail(ff)
		}
	}
	return strings.Join(fields, " ")
}

func leadMiningLooksLikePhone(s string) bool {
	digits := 0
	for _, r := range s {
		if r >= '0' && r <= '9' {
			digits++
		}
	}
	return digits >= 7 && digits <= 15
}

func leadMiningMaskPhone(s string) string {
	var b strings.Builder
	digits := 0
	for _, r := range s {
		if r >= '0' && r <= '9' {
			digits++
		}
	}
	idx := 0
	for _, r := range s {
		if r >= '0' && r <= '9' {
			idx++
			if idx > 3 && idx <= digits-2 {
				b.WriteRune('*')
			} else {
				b.WriteRune(r)
			}
		} else {
			b.WriteRune(r)
		}
	}
	return b.String()
}

func leadMiningMaskEmail(s string) string {
	at := strings.Index(s, "@")
	if at <= 1 {
		return "***" + s[at:]
	}
	return s[:1] + "***" + s[at:]
}

func truncateLeadMiningRunes(s string, n int) string {
	if n <= 0 {
		return ""
	}
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n]) + "…"
}

func maskLeadMiningTarget(t string) string {
	t = strings.TrimSpace(t)
	if len(t) <= 4 {
		return "***"
	}
	return t[:2] + "***" + t[len(t)-2:]
}

func personalWechatNotificationCustomer(ctx context.Context, customers repository.CustomerRepository, clue *model.Clue) *model.Customer {
	senderID, err := personalWechatClueSender(clue)
	if err != nil {
		return nil
	}
	identity, err := newPersonalWechatIdentity(ctx, clue.TenantID, clue.SourceChannel, clue.SourceAccountID, senderID)
	if err != nil {
		return nil
	}
	customer, err := identity.find(ctx, customers)
	if err != nil || customer == nil || (clue.CustomerID != "" && clue.CustomerID != customer.ID) ||
		(clue.OneID != "" && clue.OneID != customer.UnifiedID) {
		return nil
	}
	return customer
}

func enrichLeadMiningClueCustomer(ctx context.Context, clue *model.Clue) bool {
	if clue == nil {
		return false
	}
	defer func() {
		if r := recover(); r != nil {
			logger.Warnf("[lead-mining-enrich] panic clue=%s: %v", clue.ID, r)
		}
	}()
	custRepo := repository.NewCustomerRepository()
	clueRepo := repository.NewClueRepositoryDefault()
	var customer *model.Customer
	if isPersonalWechatClue(clue) {
		customer = personalWechatNotificationCustomer(ctx, custRepo, clue)
		if customer == nil {
			return false
		}
	} else if strings.TrimSpace(clue.OneID) != "" {
		if c, err := custRepo.GetByUnifiedID(ctx, strings.TrimSpace(clue.OneID)); err == nil && c != nil {
			customer = c
		}
	}
	if customer == nil {
		platform := sourcechannel.Normalize(clue.SourceChannel)
		if platform == "" {
			platform = strings.TrimSpace(strings.SplitN(clue.Account, ":", 2)[0])
		}
		senderID := ""
		if parts := strings.SplitN(clue.Account, ":", 2); len(parts) == 2 {
			senderID = strings.TrimSpace(parts[1])
		}
		if senderID != "" {
			candidate := &model.Customer{}
			applyLeadMiningIdentity(candidate, platform, senderID)
			uid := model.GenerateCustomerUnifiedID(candidate)
			if uid != "" {
				if c, err := custRepo.GetByUnifiedID(ctx, uid); err == nil && c != nil {
					customer = c
				}
			}
			if customer == nil {
				if c, err := custRepo.FindByIdentity(ctx, candidate.Phone, candidate.Email, candidate.WechatOpenID, candidate.DouyinOpenID, candidate.XiaohongshuID); err == nil && c != nil {
					customer = c
				}
			}
			if customer == nil && platform != "" {
				legacy := "lm:" + platform + ":" + senderID
				if c, err := custRepo.GetByUnifiedID(ctx, legacy); err == nil && c != nil {
					customer = c
				}
			}
		}
	}
	if customer == nil {
		return true
	}
	now := time.Now()
	updates := map[string]any{}
	if strings.TrimSpace(clue.OneID) == "" || strings.HasPrefix(strings.TrimSpace(clue.OneID), "lm:") {
		if strings.TrimSpace(customer.UnifiedID) != "" {
			updates["one_id"] = strings.TrimSpace(customer.UnifiedID)
			clue.OneID = strings.TrimSpace(customer.UnifiedID)
		}
	}
	if strings.TrimSpace(clue.SourceChannel) != "" && strings.TrimSpace(customer.SourceChannel) == "" {
		customer.SourceChannel = sourcechannel.Normalize(clue.SourceChannel)
	}
	if strings.TrimSpace(clue.SourceAccountID) != "" && strings.TrimSpace(customer.SourceAccountID) == "" {
		customer.SourceAccountID = strings.TrimSpace(clue.SourceAccountID)
	}
	if customer.LastTouchAt == nil || now.After(*customer.LastTouchAt) {
		t := now
		customer.LastTouchAt = &t
	}
	_ = custRepo.Update(ctx, customer)
	if len(updates) > 0 {
		_ = clueRepo.UpdateByID(ctx, clue.ID, updates)
	}
	return true
}
