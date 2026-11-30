package service

import (
	"strings"

	"hivemtk-user/internal/model"
)

// normalizeHubBeforePersist 是**直落库路径**的契约收敛点。
//
// 背景：本项目有四类落库路径
//
//	A. ingressSvc.HandleIngressMessage → persistMessage      （Bridge / SageX / WebEmbed / QQ / WhatsApp / im_platforms）
//	B. integration.ReceiveCallback → hub.Push               （企业微信客服）
//	C. messageHubRepo.Create(ctx, hub)  ← 直落库           （抖音 2 处 / 飞书 1 处 / TG 入退群事件 2 处）
//
// A 路径在 persistMessage 里已经有完整收敛（account_id 强校验、occurred_at 搬移、
// visibility 推导、msg_type 归一、Extra 复制）。B 路径经 hub.Push 也有自己的 Normalize。
// **只有 C 路径什么都没有**——直接写 MessageHub 就入库。
//
// 后果（2026-12-01 线上实测）：
//   - 抖音 55 条里 35 条 visibility='unknown'（63%），群聊上下文授权因此全部 fail-closed
//   - 飞书 2 条 visibility 全 unknown
//   - occurred_at / client_seq / conversation_key 全空，跨链路按发生时间排序失效
//
// 本函数把 A 路径的那套收敛规则提取出来，作用于直落库的 MessageHub。
// 不改动任何渠道的业务逻辑（入群事件、卡片、留资等渠道特有处理照旧），
// 只在**落库前**把通用契约补齐。
//
// 幂等：已有值不覆盖，只补空。
func normalizeHubBeforePersist(hub *model.MessageHub) {
	if hub == nil {
		return
	}

	// ── 1. Platform 归一 ─────────────────────────────────────────────
	// 四个渠道里只有抖音/飞书写死小写字面量，其余从常量来。统一 trim + lower，
	// 避免 "Douyin" / "douyin " 这类脏值让按 platform 聚合与索引命中失效。
	hub.Platform = strings.ToLower(strings.TrimSpace(hub.Platform))

	// ── 2. Direction 兜底 ────────────────────────────────────────────
	// MessageHub.direction 参与唯一索引 (platform,msg_id,conv,direction)，
	// 空串会让同一条消息在两个方向各存一行。直落库路径全部是入站，
	// 但显式兜住比依赖调用方自觉更可靠。
	if strings.TrimSpace(hub.Direction) == "" {
		hub.Direction = "inbound"
	}

	// ── 3. MsgType 归一 ─────────────────────────────────────────────
	// 与 persistMessage 同一口径：官方名（WA 的 document/sticker、企微的 voice）
	// 原样写进去，工作台「按类型筛选」与 by_msg_type 统计永远筛不到。
	if strings.TrimSpace(hub.MsgType) == "" {
		hub.MsgType = model.MsgTypeText
	} else {
		hub.MsgType = InboundHubMsgType(hub.MsgType)
	}

	// ── 4. Visibility 推导 ──────────────────────────────────────────
	// 这是直落库路径最严重的缺失：群消息靠 (IsGroup, GroupID) 能判出
	// visibility=member + audience=[group_id]；私聊能判出 direct。
	// 不补就落 unknown，读取方按「不可证明」fail-closed —— 群聊 AI 全部不触发。
	if strings.TrimSpace(hub.Visibility) == "" || hub.Visibility == model.VisibilityUnknown {
		v := hubVisibilityFromHub(hub)
		hub.Visibility = v.Visibility
		if len(v.Audience) > 0 {
			hub.AudienceJSON = v.Audience
		}
		if len(v.Evidence) > 0 {
			hub.VisibilityEvidence = v.Evidence
		}
	}

	// ── 5. Extra 非 nil ─────────────────────────────────────────────
	// 下游多处 `hub.Extra[k] = v` 直接下标赋值，nil map 会 panic。
	if hub.Extra == nil {
		hub.Extra = model.JSONMap{}
	}
}

// hubVisibilityFromHub 按 MessageHub 已有字段推导可见性。
//
// 与 hubIngressVisibilityFromEvent 保持同一口径（同样的 evidence 键），
// 只是输入从 MessageEvent 换成 MessageHub —— 直的落库路径手里只有 hub。
func hubVisibilityFromHub(hub *model.MessageHub) hubIngressVisibility {
	out := hubIngressVisibility{
		Visibility: model.VisibilityUnknown,
		Audience:   []string{},
		Evidence:   model.JSONMap{},
	}
	if hub == nil {
		return out
	}

	if hub.IsGroup {
		groupID := strings.TrimSpace(hub.GroupID)
		if groupID == "" {
			// 群标识缺失时不能声称 member —— audience 无法证明，读取方必须 fail-closed。
			return out
		}
		out.Visibility = model.VisibilityMember
		out.Audience = []string{groupID}
		out.Evidence = model.JSONMap{
			"source":   "channel_ingress",
			"is_group": true,
			"group_id": groupID,
		}
		return out
	}

	// 与 hubIngressVisibilityFromEvent 逐字同口径：私聊用 public（不是 direct），
	// evidence 只有 source 一个键。两边不一致会让同一条私聊在两条链路里
	// 存成不同的 visibility，按 visibility 过滤的统计口径就分叉了。
	peer := strings.TrimSpace(hub.SenderID)
	if peer == "" {
		peer = strings.TrimSpace(hub.ConversationID)
	}
	if peer == "" {
		return out
	}
	out.Visibility = model.VisibilityPublic
	out.Audience = []string{peer}
	out.Evidence = model.JSONMap{"source": "channel_ingress"}
	return out
}
