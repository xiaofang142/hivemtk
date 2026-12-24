// seed_messages.go 模块 H：消息中台种子数据
//
// 覆盖表：
// platform_accounts (8) 平台账号配置，覆盖 douyin/kuaishou/xiaohongshu/xianyu/wecom/web 等平台
// message_hub (40) 消息中台聚合消息，覆盖 inbound/outbound 双向
package main

import (
	"encoding/json"
	"fmt"
	"log"
	"time"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/channelgroup"

	"gorm.io/gorm"
)

type messagesSeeder struct{}

func (s *messagesSeeder) Name() string { return "messages" }
func (s *messagesSeeder) Description() string {
	return "平台账号(8)+消息中台(40)"
}

func (s *messagesSeeder) Clean(database *gorm.DB) error {
	if _, err := cleanByCondition(database, &model.MessageHub{}, "msg_id LIKE ?", "seed-hub-%"); err != nil {
		return fmt.Errorf("清空 message_hub 失败: %w", err)
	}
	if _, err := cleanByCondition(database, &model.PlatformAccount{}, "account_name LIKE ?", "%"+seedTag+"%"); err != nil {
		return fmt.Errorf("清空 platform_accounts 失败: %w", err)
	}
	return nil
}

func (s *messagesSeeder) Seed(database *gorm.DB, ctx *SeedContext) error {
	accounts := s.buildPlatformAccounts()
	if err := batchInsert(database, accounts, 50); err != nil {
		return fmt.Errorf("写入 platform_accounts 失败: %w", err)
	}
	for _, a := range accounts {
		ctx.PlatformAccountIDs = append(ctx.PlatformAccountIDs, a.ID)
	}

	hubMessages := s.buildMessageHub(accounts, ctx)
	if err := batchInsert(database, hubMessages, 50); err != nil {
		return fmt.Errorf("写入 message_hub 失败: %w", err)
	}

	log.Printf("  ✓ 已写入 平台账号%d+消息中台%d", len(accounts), len(hubMessages))
	return nil
}

func (s *messagesSeeder) buildPlatformAccounts() []model.PlatformAccount {
	specs := []struct {
		Platform    model.Platform
		AccountID   string
		AccountName string
		Status      int
	}{
		{model.PlatformDouyin, "seed-douyin-acc-01", "抖音演示账号·美妆旗舰店 " + seedTag, 1},
		{model.PlatformKuaishou, "seed-kuaishou-acc-01", "快手演示账号·3C官方店 " + seedTag, 1},
		{model.PlatformXiaohongshu, "seed-xhs-acc-01", "小红书演示账号·穿搭达人 " + seedTag, 1},
		{model.PlatformXianyu, "seed-xianyu-acc-01", "闲鱼演示账号·二手数码 " + seedTag, 1},
		{model.PlatformTiktok, "seed-tiktok-acc-01", "TikTok 演示账号·出海电商 " + seedTag, 1},
		{model.PlatformWeChat, "seed-wechat-acc-01", "微信演示公众号·品牌官方 " + seedTag, 1},
		{model.PlatformWeb, "seed-web-acc-01", "官网在线客服 " + seedTag, 1},
		{model.PlatformWebEmbed, "seed-embed-acc-01", "第三方网站 Widget " + seedTag, 0},
	}
	accounts := make([]model.PlatformAccount, 0, len(specs))
	for i, sp := range specs {
		var lastSync, expires *time.Time
		if sp.Status == 1 {
			t := hoursAgo(randInt(1, 48))
			lastSync = &t
			exp := daysAgo(-30)
			expires = &exp
		} else {
			exp := daysAgo(3)
			expires = &exp
		}
		acc := model.PlatformAccount{
			GroupCode:     channelgroup.LegacyChannelGroupCode(string(sp.Platform)),
			AccountID:     sp.AccountID,
			AccountName:   sp.AccountName,
			AccountAvatar: fmt.Sprintf("https://example.com/seed/avatar-%d.png", i+1),
			Config:        fmt.Sprintf(`{"app_id":"seed-app-%d","scope":["messages","comments"]}`, i+1),
			Cookie:        fmt.Sprintf("enc-cookie-seed-%d", i+1),
			Token:         fmt.Sprintf("enc-token-seed-%d", i+1),
			Status:        sp.Status,
			LastSyncAt:    lastSync,
			ExpiresAt:     expires,
		}
		accounts = append(accounts, acc)
	}
	return accounts
}

// inboxSeedPlatforms 必须与 reachSeeder.buildInboxConversations 的平台轮转一致，
// 否则 message_hub 与 inbox 的 (platform,account,customer) 三元组对不上。
var inboxSeedPlatforms = []string{"wecom", "douyin", "xiaohongshu", "feishu", "dingtalk", "whatsapp", "telegram"}

func (s *messagesSeeder) buildMessageHub(accounts []model.PlatformAccount, ctx *SeedContext) []model.MessageHub {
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
		accountID := acc.AccountID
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
			GroupCode:      channelgroup.LegacyChannelGroupCode(platform),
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
