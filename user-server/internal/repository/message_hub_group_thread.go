package repository

import (
	"context"
	"encoding/json"
	"sort"
	"strings"
	"time"

	"hivemtk-user/internal/model"

	"gorm.io/gorm"
)

// T10 统一收件箱群聊展示的只读查询。
//
// 硬纪律：这里只做投影与筛选，不写库、不回填历史行——线上 215 条会话中 20 组
// 旧 APK 群聊数据保持原样，群聊归并完全在读路径完成。

// InboxGroupMember 群内发言人（去重后给前端做「高亮成员」下拉）。
type InboxGroupMember struct {
	SenderID     string `json:"sender_id"`
	SenderName   string `json:"sender_name"`
	SenderAvatar string `json:"sender_avatar"`
	MessageCount int    `json:"message_count"`
}

func inboxGroupThreadScope(q *gorm.DB, tenantID uint, platform, accountID, groupIdentity string) *gorm.DB {
	subqueryCondition, scopeArgs := groupCodeScopeSQLWithAlias("", platform)
	args := []any{groupIdentity, tenantID, accountID}
	args = append(args, scopeArgs...)
	args = append(args, groupIdentity)
	return q.Where("mh.tenant_id = ? AND mh.account_id = ?", tenantID, accountID).Scopes(groupCodeScopeWithAlias("mh", platform)).
		Where(`(COALESCE(NULLIF(mh.conversation_key, ''), NULLIF(mh.group_id, ''), mh.conversation_id) = ?
			OR (COALESCE(mh.conversation_key, '') = '' AND mh.group_id <> '' AND mh.group_id IN (
				SELECT group_id FROM message_hub WHERE tenant_id = ? AND account_id = ? AND `+subqueryCondition+` AND conversation_key <> '' AND group_id <> ''
				GROUP BY group_id HAVING COUNT(DISTINCT conversation_key) = 1 AND MIN(conversation_key) = ?
			)))`, args...)
}

func (r *MessageHubRepository) ResolveGroupConversationIDs(ctx context.Context, tenantID uint, platform, accountID, groupIdentity string) ([]string, error) {
	if r == nil || r.db == nil || platform == "" || accountID == "" || groupIdentity == "" {
		return nil, nil
	}
	var rows []struct{ ConversationID string }
	if err := inboxGroupThreadScope(r.db.WithContext(ctx).Table("message_hub AS mh"), tenantID, platform, accountID, groupIdentity).
		Select("DISTINCT mh.conversation_id").
		Scan(&rows).Error; err != nil {
		return nil, err
	}
	var convIDs []string
	for _, row := range rows {
		if row.ConversationID != "" {
			convIDs = append(convIDs, row.ConversationID)
		}
	}
	sort.Strings(convIDs)
	return convIDs, nil
}

func (r *InboxConversationRepository) HasVisibleConversationInGroup(ctx context.Context, tenantID uint, platform, accountID, groupIdentity, username string) (bool, error) {
	if r == nil || r.db == nil || platform == "" || accountID == "" || groupIdentity == "" || username == "" {
		return false, nil
	}
	var n int64
	err := inboxGroupThreadScope(r.db.WithContext(ctx).Table("message_hub AS mh"), tenantID, platform, accountID, groupIdentity).
		Joins("JOIN inbox_conversations AS c ON c.conversation_id = mh.conversation_id AND c.group_code = mh.group_code AND c.account_id = mh.account_id AND c.tenant_id = mh.tenant_id").
		Where("c.assigned_to = ?", username).
		Count(&n).Error
	return n > 0, err
}

func (r *MessageHubRepository) ListByConversationIDs(ctx context.Context, tenantID uint, platform, accountID, groupIdentity string, convIDs []string, page, pageSize int) ([]*model.MessageHub, int64, error) {
	if r == nil || r.db == nil || len(convIDs) == 0 {
		return []*model.MessageHub{}, 0, nil
	}
	if page <= 0 {
		page = 1
	}
	if pageSize <= 0 || pageSize > 200 {
		pageSize = 20
	}
	q := inboxGroupThreadScope(r.db.WithContext(ctx).Table("message_hub AS mh"), tenantID, platform, accountID, groupIdentity).
		Where("mh.conversation_id IN ?", convIDs)
	var total int64
	if err := q.Count(&total).Error; err != nil {
		return nil, 0, err
	}
	var list []*model.MessageHub
	if err := q.Order("mh.sent_at DESC, mh.id DESC").Offset((page - 1) * pageSize).Limit(pageSize).Find(&list).Error; err != nil {
		return nil, 0, err
	}
	return list, total, nil
}

func (r *MessageHubRepository) ListGroupMembers(ctx context.Context, tenantID uint, platform, accountID, groupIdentity string, convIDs []string) ([]InboxGroupMember, error) {
	if r == nil || r.db == nil || len(convIDs) == 0 {
		return []InboxGroupMember{}, nil
	}
	type row struct {
		SenderID     string
		SenderName   string
		SenderAvatar string
		C            int64
	}
	var rows []row
	if err := inboxGroupThreadScope(r.db.WithContext(ctx).Table("message_hub AS mh"), tenantID, platform, accountID, groupIdentity).
		Select("mh.sender_id, MAX(mh.sender_name) AS sender_name, MAX(mh.sender_avatar) AS sender_avatar, COUNT(*) AS c").
		Where("mh.conversation_id IN ? AND mh.sender_id <> ''", convIDs).
		Group("mh.sender_id").Order("c DESC, mh.sender_id ASC").Limit(200).
		Scan(&rows).Error; err != nil {
		return nil, err
	}
	out := make([]InboxGroupMember, 0, len(rows))
	for _, x := range rows {
		out = append(out, InboxGroupMember{
			SenderID: x.SenderID, SenderName: x.SenderName,
			SenderAvatar: x.SenderAvatar, MessageCount: int(x.C),
		})
	}
	return out, nil
}

// AttachT10ConversationMeta 给会话列表页附加 T10 展示字段（只读投影）。
//
// 群聊判定与 SQL 谓词 inboxGroupConvPredicate 同口径：消息侧标记 OR 共享 conversation_id。
func (r *InboxConversationRepository) AttachT10ConversationMeta(ctx context.Context, list []*model.InboxConversation) error {
	if r == nil || r.db == nil || len(list) == 0 {
		return nil
	}
	ids := make([]string, 0, len(list))
	for _, c := range list {
		if c != nil && c.ConversationID != "" {
			ids = append(ids, c.ConversationID)
		}
	}
	if len(ids) == 0 {
		return nil
	}

	// 1) 共享会话键 → 成员数（旧 APK 群聊的真实形态）。
	type sharedRow struct {
		TenantID       uint
		GroupCode      string
		AccountID      string
		ConversationID string
		CustomerID     string
	}
	var shared []sharedRow
	if err := r.db.WithContext(ctx).Model(&model.InboxConversation{}).
		Select("tenant_id, group_code, account_id, conversation_id, customer_id").
		Where("conversation_id IN ? AND conversation_id <> ''", ids).
		Scan(&shared).Error; err != nil {
		return err
	}
	customerSet := map[string]map[string]bool{} // key: tenant|platform|account|convID
	for _, row := range shared {
		k := convScopeKey(row.TenantID, row.GroupCode, row.AccountID, row.ConversationID)
		if customerSet[k] == nil {
			customerSet[k] = map[string]bool{}
		}
		if row.CustomerID != "" {
			customerSet[k][row.CustomerID] = true
		}
	}

	// 2) 消息侧群标记 / 群名 / 群 ID / 稳定会话键（新 APK / 官方群渠道）。
	//    conversation_key 由 SageX 在捕获时按 group_key 冻结，通知标题变化不会漂移；
	//    extra.group_name 只做展示名，绝不能再当归并键。
	type hubRow struct {
		TenantID        uint
		GroupCode       string
		AccountID       string
		ConversationID  string
		SenderID        string
		IsGroup         bool
		GroupID         string
		ConversationKey string
		Extra           string
		OccurredAt      *time.Time
		ClientSeq       *int64
		ID              uint
	}
	var hubs []hubRow
	if err := r.db.WithContext(ctx).Model(&model.MessageHub{}).
		Select("tenant_id, group_code, account_id, conversation_id, sender_id, is_group, COALESCE(group_id, '') AS group_id, COALESCE(conversation_key, '') AS conversation_key, COALESCE(extra, '') AS extra, occurred_at, client_seq, id").
		Where("conversation_id IN ?", ids).
		Scan(&hubs).Error; err != nil {
		return err
	}
	type hubRank struct {
		time int64
		seq  int64
		id   uint
	}
	newerHubRank := func(a, b hubRank) bool {
		if a.time != b.time {
			return a.time > b.time
		}
		if a.seq != b.seq {
			return a.seq > b.seq
		}
		return a.id > b.id
	}
	type hubMeta struct {
		isGroup    bool
		groupID    string
		groupName  string
		stableKey  string
		latestRank hubRank
		senders    map[string]bool
	}
	hubByConv := map[string]*hubMeta{}
	stableByConv := map[string]string{}
	nameToStable := map[string]string{}
	displayNameByStable := map[string]string{}
	nameRankByStable := map[string]hubRank{}
	stableConvKeyByGroupID := map[string]string{}
	ambiguousGroupIDs := map[string]bool{}
	type groupScope struct {
		tenantID  uint
		groupCode string
		accountID string
		groupID   string
	}
	groupScopes := []groupScope{}
	seenGroupScopes := map[string]bool{}
	for _, h := range hubs {
		gid := strings.TrimSpace(h.GroupID)
		if gid != "" {
			key := stableScopeKey(t10ScopePrefix(h.TenantID, h.GroupCode, h.AccountID), gid)
			if !seenGroupScopes[key] {
				seenGroupScopes[key] = true
				groupScopes = append(groupScopes, groupScope{
					tenantID:  h.TenantID,
					groupCode: h.GroupCode,
					accountID: h.AccountID,
					groupID:   gid,
				})
			}
		}
	}
	if len(groupScopes) > 0 {
		var groupKeys []struct {
			TenantID        uint
			GroupCode       string
			AccountID       string
			GroupID         string
			ConversationKey string
			KeyCount        int64
		}
		placeholders := make([]string, len(groupScopes))
		scopeArgs := make([]any, 0, len(groupScopes)*4)
		for i, scope := range groupScopes {
			placeholders[i] = "(?, ?, ?, ?)"
			scopeArgs = append(scopeArgs, scope.tenantID, scope.groupCode, scope.accountID, scope.groupID)
		}
		if err := r.db.WithContext(ctx).Model(&model.MessageHub{}).
			Select("tenant_id, group_code, account_id, group_id, MIN(conversation_key) AS conversation_key, COUNT(DISTINCT conversation_key) AS key_count").
			Where("conversation_key <> ''").
			Where("(tenant_id, group_code, account_id, group_id) IN ("+strings.Join(placeholders, ", ")+")", scopeArgs...).
			Group("tenant_id, group_code, account_id, group_id").Scan(&groupKeys).Error; err != nil {
			return err
		}
		for _, group := range groupKeys {
			key := stableScopeKey(t10ScopePrefix(group.TenantID, group.GroupCode, group.AccountID), group.GroupID)
			stableConvKeyByGroupID[key] = group.ConversationKey
			ambiguousGroupIDs[key] = group.KeyCount > 1
		}
	}
	rowRank := func(h *hubRow) hubRank {
		r := hubRank{id: h.ID}
		if h.OccurredAt != nil {
			r.time = h.OccurredAt.UnixNano()
		}
		if h.ClientSeq != nil {
			r.seq = *h.ClientSeq
		}
		return r
	}
	for i := range hubs {
		h := &hubs[i]
		k := convScopeKey(h.TenantID, h.GroupCode, h.AccountID, h.ConversationID)
		m := hubByConv[k]
		if m == nil {
			m = &hubMeta{senders: map[string]bool{}}
			hubByConv[k] = m
		}
		if m.senders == nil {
			m.senders = map[string]bool{}
		}
		if h.SenderID != "" {
			m.senders[h.SenderID] = true
		}
		if h.IsGroup {
			m.isGroup = true
		}
		if strings.TrimSpace(h.GroupID) != "" {
			m.groupID = strings.TrimSpace(h.GroupID)
		}
		var extra map[string]any
		if h.Extra != "" && json.Unmarshal([]byte(h.Extra), &extra) == nil {
			if name, ok := extra["group_name"].(string); ok && strings.TrimSpace(name) != "" {
				m.groupName = strings.TrimSpace(name)
			}
		}
		stable := strings.TrimSpace(h.ConversationKey)
		if stable == "" && m.groupID != "" {
			key := stableScopeKey(t10ScopePrefix(h.TenantID, h.GroupCode, h.AccountID), m.groupID)
			if !ambiguousGroupIDs[key] {
				stable = stableConvKeyByGroupID[key]
			}
			stable = t10FirstNonEmpty(stable, m.groupID)
		}
		stable = t10FirstNonEmpty(stable, m.groupName)
		if stable == "" {
			continue
		}
		rank := rowRank(h)
		if stableByConv[k] == "" || newerHubRank(rank, m.latestRank) {
			m.latestRank = rank
			m.stableKey = stable
			stableByConv[k] = stable
		}
		prefix := t10ScopePrefix(h.TenantID, h.GroupCode, h.AccountID)
		sk := stableScopeKey(prefix, stable)
		if m.groupName != "" {
			nameToStable[stableNameKey(prefix, m.groupName)] = stable
			if displayNameByStable[sk] == "" || newerHubRank(rank, nameRankByStable[sk]) {
				displayNameByStable[sk] = m.groupName
				nameRankByStable[sk] = rank
			}
		}
		if displayNameByStable[sk] == "" {
			displayNameByStable[sk] = stable
		}
	}

	// 2b) 成员数按稳定群键聚合：旧 APK 的会话名会被 nameToStable 映射到同一稳定键。
	customerSetByStable := map[string]map[string]bool{}
	for _, row := range shared {
		prefix := t10ScopePrefix(row.TenantID, row.GroupCode, row.AccountID)
		convKey := convScopeKey(row.TenantID, row.GroupCode, row.AccountID, row.ConversationID)
		stable := stableByConv[convKey]
		if stable == "" {
			stable = nameToStable[stableNameKey(prefix, row.ConversationID)]
		}
		if stable == "" {
			stable = row.ConversationID
		}
		sk := stableScopeKey(prefix, stable)
		if customerSetByStable[sk] == nil {
			customerSetByStable[sk] = map[string]bool{}
		}
		if row.CustomerID != "" {
			customerSetByStable[sk][row.CustomerID] = true
		}
	}

	// 3) 投影到每个会话。group_key 优先用客户端冻结的 conversation_key；
	//    旧 APK 没有稳定键，用 group_name/conversation_id 兜底，空名 fail-closed 落单聊。
	for _, c := range list {
		if c == nil {
			continue
		}
		c.ConversationType = "single"
		if c.ConversationID == "" {
			continue
		}
		k := convScopeKey(c.TenantID, c.GroupCode, c.AccountID, c.ConversationID)
		hm := hubByConv[k]
		isGroup := len(customerSet[k]) >= 2
		groupName, groupID, stable := "", "", ""
		if hm != nil {
			isGroup = isGroup || hm.isGroup || hm.groupID != "" || hm.groupName != ""
			groupName, groupID, stable = hm.groupName, hm.groupID, hm.stableKey
		}
		if !isGroup {
			continue
		}
		prefix := t10ScopePrefix(c.TenantID, c.GroupCode, c.AccountID)
		if stable == "" {
			// 旧 APK 会话名就是群名；新 APK 不同通知标题都指向同一稳定键。
			stable = nameToStable[stableNameKey(prefix, strings.TrimSpace(c.ConversationID))]
		}
		stable = t10FirstNonEmpty(stable, groupID, groupName, strings.TrimSpace(c.ConversationID))
		if stable == "" {
			continue
		}
		sk := stableScopeKey(prefix, stable)
		name := t10FirstNonEmpty(displayNameByStable[sk], groupName, groupID, stable)
		c.IsGroup = true
		c.ConversationType = "group"
		c.GroupName = name
		c.GroupID = groupID
		c.GroupKey = c.GroupCode + "|" + c.AccountID + "|" + stable
		c.MemberCount = len(customerSetByStable[sk])
		if hm != nil && len(hm.senders) > c.MemberCount {
			c.MemberCount = len(hm.senders)
		}
		c.ConversationIDs = []string{c.ConversationID}
	}
	return nil
}

func t10ScopePrefix(tenant uint, platform, accountID string) string {
	return strings.Join([]string{itoaUint(tenant), platform, accountID}, "|")
}

func stableScopeKey(prefix, stable string) string {
	return prefix + "|" + stable
}

func stableNameKey(prefix, name string) string {
	return prefix + "|" + name
}

func convScopeKey(tenant uint, platform, accountID, convID string) string {
	return strings.Join([]string{
		itoaUint(tenant), platform, accountID, convID,
	}, "|")
}

func itoaUint(v uint) string {
	if v == 0 {
		return "0"
	}
	var buf [20]byte
	i := len(buf)
	for v > 0 {
		i--
		buf[i] = byte('0' + v%10)
		v /= 10
	}
	return string(buf[i:])
}

func t10FirstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if strings.TrimSpace(v) != "" {
			return strings.TrimSpace(v)
		}
	}
	return ""
}
