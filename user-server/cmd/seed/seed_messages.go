// seed_messages.go 模块 H：消息中台种子数据
//
// 覆盖表：
// adapter_accounts 适配器账号配置，覆盖 sagex/wechat_official/wecom/web 等分组
// message_hub (40) 消息中台聚合消息，覆盖 inbound/outbound 双向
package main

import (
	"encoding/json"
	"fmt"
	"log"
	"time"

	"hivemtk-user/internal/model"

	"gorm.io/gorm"
)

type messagesSeeder struct{}

func (s *messagesSeeder) Name() string { return "messages" }
func (s *messagesSeeder) Description() string {
	return "适配器账号+消息中台(40)"
}

func (s *messagesSeeder) Clean(database *gorm.DB) error {
	if _, err := cleanByCondition(database, &model.MessageHub{}, "msg_id LIKE ?", "seed-hub-%"); err != nil {
		return fmt.Errorf("清空 message_hub 失败: %w", err)
	}
	if _, err := cleanByCondition(database, &model.AdapterAccount{}, "account_name LIKE ?", "%"+seedTag+"%"); err != nil {
		return fmt.Errorf("清空 adapter_accounts 失败: %w", err)
	}
	return nil
}

func (s *messagesSeeder) Seed(database *gorm.DB, ctx *SeedContext) error {
	accounts := s.buildAdapterAccounts()
	if err := batchInsert(database, accounts, 50); err != nil {
		return fmt.Errorf("写入 adapter_accounts 失败: %w", err)
	}
	if ctx.AdapterAccountIDs == nil {
		ctx.AdapterAccountIDs = map[string]uint{}
	}
	for _, a := range accounts {
		if _, exists := ctx.AdapterAccountIDs[a.GroupCode]; !exists {
			ctx.AdapterAccountIDs[a.GroupCode] = a.ID
		}
	}

	hubMessages := s.buildMessageHub(accounts, ctx)
	if err := batchInsert(database, hubMessages, 50); err != nil {
		return fmt.Errorf("写入 message_hub 失败: %w", err)
	}

	log.Printf("  ✓ 已写入 平台账号%d+消息中台%d", len(accounts), len(hubMessages))
	return nil
}

func (s *messagesSeeder) buildAdapterAccounts() []model.AdapterAccount {
	specs := []struct {
		Platform    string
		AccountName string
		Status      int
	}{
		{model.PlatformDouyin, "抖音演示账号·美妆旗舰店 " + seedTag, 1},
		{model.PlatformKuaishou, "快手演示账号·3C官方店 " + seedTag, 1},
		{model.PlatformXiaohongshu, "小红书演示账号·穿搭达人 " + seedTag, 1},
		{model.PlatformXianyu, "闲鱼演示账号·二手数码 " + seedTag, 1},
		{model.PlatformTiktok, "TikTok 演示账号·出海电商 " + seedTag, 1},
		{model.PlatformWeChat, "微信演示公众号·品牌官方 " + seedTag, 1},
		{model.PlatformWeb, "官网在线客服 " + seedTag, 1},
		{model.PlatformWebEmbed, "第三方网站 Widget " + seedTag, 0},
		{"wecom", "企业微信演示账号 " + seedTag, 1},
	}
	nextID := map[string]uint{}
	accounts := make([]model.AdapterAccount, 0, len(specs))
	for i, sp := range specs {
		groupCode := seedGroupCode(sp.Platform)
		nextID[groupCode]++
		var lastSync *time.Time
		if sp.Status == 1 {
			t := hoursAgo(randInt(1, 48))
			lastSync = &t
		}
		acc := model.AdapterAccount{
			TenantID:    1,
			GroupCode:   groupCode,
			ID:          nextID[groupCode],
			AccountName: sp.AccountName,
			Status:      sp.Status,
			LastSyncAt:  lastSync,
			Config: model.JSONMap{
				"seed":   true,
				"app_id": fmt.Sprintf("seed-app-%d", i+1),
				"scope":  []string{"messages", "comments"},
			},
		}
		accounts = append(accounts, acc)
	}
	return accounts
}

func seedAdapterMessageAccountID(acc model.AdapterAccount) string {
	switch acc.GroupCode {
	case "sagex":
		legacy := []string{"seed-douyin-acc-01", "seed-kuaishou-acc-01", "seed-xhs-acc-01", "seed-xianyu-acc-01", "seed-tiktok-acc-01"}
		if int(acc.ID) >= 1 && int(acc.ID) <= len(legacy) {
			return legacy[acc.ID-1]
		}
	case "wechat_official":
		return "seed-wechat-acc-01"
	case "web":
		if acc.ID == 1 {
			return "seed-web-acc-01"
		}
		return "seed-embed-acc-01"
	case "wecom":
		return "seed-wecom-acc-01"
	}
	return fmt.Sprintf("seed-%s-acc-%02d", acc.GroupCode, acc.ID)
}

// inboxSeedPlatforms 必须与 reachSeeder.buildInboxConversations 的平台轮转一致，
// 否则 message_hub 与 inbox 的 (platform,account,customer) 三元组对不上。
var inboxSeedPlatforms = []string{"wecom", "douyin", "xiaohongshu", "feishu", "dingtalk", "whatsapp", "telegram"}

func (s *messagesSeeder) buildMessageHub(accounts []model.AdapterAccount, ctx *SeedContext) []model.MessageHub {
	if len(accounts) == 0 {
		return nil
	}
	platforms := []string{"douyin", "kuaishou", "xiaohongshu", "xianyu", "tiktok", "wechat", "wecom", "feishu"}
	msgTypes := []string{"text", "text", "text", "image", "file", "link", "card"}
	directions := []string{"inbound", "inbound", "outbound"}
	extras := []string{
		"咨询产品规格",
		"询问发货进度",
		"售后问题反馈",
		"价格优惠咨询",
		"活动信息查询",
		"复购意向表达",
		"投诉处理",
		"邀约到店",
	}
	hub := make([]model.MessageHub, 0, 40)
	for i := 0; i < 40; i++ {
		platform := platforms[i%len(platforms)]
		direction := directions[i%len(directions)]
		msgType := msgTypes[i%len(msgTypes)]
		acc := accounts[i%len(accounts)]
		// 收件箱会话由 reachSeeder 生成（platforms 7 循环、account seed-account-N、
		// 会话/客户取 ctx 中已播种的真实行）。message_hub 必须落进同一组
		// (platform, account, customer) 三元组，否则 /monitor/anomalies 会把这些
		// 历史消息报成 sync_gap（2026-11-28 深审计实测 5 条常驻）。
		conversationID := fmt.Sprintf("seed-conv-%d", (i%8)+1)
		accountID := seedAdapterMessageAccountID(acc)
		customerID := fmt.Sprintf("seed-hub-customer-%d", (i%5)+1)
		if len(ctx.SessionIDs) > 0 {
			idx := i % 15
			platform = inboxSeedPlatforms[idx%len(inboxSeedPlatforms)]
			conversationID = ctx.SessionIDs[idx%len(ctx.SessionIDs)]
			accountID = fmt.Sprintf("seed-account-%d", idx+1)
			if len(ctx.CustomerIDs) > 0 {
				customerID = ctx.CustomerIDs[idx%len(ctx.CustomerIDs)]
			}
		} else if len(ctx.CustomerIDs) > 0 {
			customerID = ctx.CustomerIDs[i%len(ctx.CustomerIDs)]
		}
		sentAt := hoursAgo(randInt(1, 96))
		isAI := i%4 == 0
		var aiAgent string
		if isAI {
			aiAgent = fmt.Sprintf("seed-ai-agent-%d", (i%3)+1)
		}
		var content string
		if msgType == "text" {
			content = fmt.Sprintf("%s %s #%d", extras[i%len(extras)], seedTag, i+1)
		} else {
			content = fmt.Sprintf(`{"type":"%s","url":"https://example.com/seed/hub-%d","desc":"%s %s"}`, msgType, i+1, extras[i%len(extras)], seedTag)
		}
		// 收件箱会话是单聊（REACH seedInboxConversations）；把同一会话里的消息
		// 标成群聊会让 inboxCustomerID 改用 conversation_id，而 inbox 行是按
		// 客户 UUID 建的，monitor 会把这些行永久报成 sync_gap。
		isGroup := i%6 == 0 && len(ctx.SessionIDs) == 0
		// 出站行的 inbox 客户键取 receiver_id（inboxCustomerID）；种子里写
		// seed-recv-N 会让纯出站会话与收件箱客户 UUID 对不上，产生 sync_gap。
		receiverID := fmt.Sprintf("seed-recv-%d", (i%3)+1)
		if len(ctx.SessionIDs) > 0 {
			receiverID = customerID
		}
		h := model.MessageHub{
			MsgID:          fmt.Sprintf("seed-hub-%d", i+1),
			GroupCode:      seedGroupCode(platform),
			AccountID:      accountID,
			Direction:      direction,
			MsgType:        msgType,
			SenderID:       customerID,
			SenderName:     fmt.Sprintf("客户%d号", (i%5)+1),
			ReceiverID:     receiverID,
			ReceiverName:   fmt.Sprintf("客服%d号", (i%3)+1),
			Content:        content,
			MediaURL:       fmt.Sprintf("https://example.com/seed/hub-media-%d", i+1),
			ConversationID: conversationID,
			IsGroup:        isGroup,
			GroupID: func() string {
				if isGroup {
					return fmt.Sprintf("seed-group-%d", (i%4)+1)
				}
				return ""
			}(),
			IsAIReply: isAI,
			AIAgent:   aiAgent,
			IsRead:    direction == "outbound" || i%3 == 0,
			ReadAt: func() *time.Time {
				if direction == "outbound" || i%3 == 0 {
					t := hoursAgo(randInt(0, 24))
					return &t
				}
				return nil
			}(),
			SentAt: sentAt,
			Extra: model.JSONMap{
				"seed":     seedTag,
				"scenario": extras[i%len(extras)],
			},
		}
		hub = append(hub, h)
	}
	return hub
}

// 防止未使用 import 警告（json 在某些扩展场景使用）
var _ = json.Marshal
