package service

import (
	"context"
	"regexp"
	"sort"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/utils/logger"
)

type IngressDecision struct {
	Blocked    bool
	IsSelfEcho bool
	IsDup      bool
	Reason     string
	DedupKey   string
}

func (s *InboxIngressService) resolveSenderKey(event *model.MessageEvent) string {
	if event.SenderName != "" {
		return event.SenderName
	}
	if event.SenderID != "" {
		return event.SenderID
	}
	if event.ConversationID != "" {
		return event.ConversationID
	}
	return "unknown"
}

func resolveAccountID(event *model.MessageEvent) string {
	if event.Extra != nil {
		if v, ok := event.Extra["account_id"].(string); ok && v != "" {
			return v
		}
	}
	return ""
}

func channelMsgIDOf(event *model.MessageEvent) string {
	if event == nil || event.Extra == nil {
		return ""
	}
	id, _ := event.Extra["channel_msg_id"].(string)
	if id == "" || strings.HasPrefix(id, "wa-out-") || strings.HasPrefix(id, "tg-out-") {
		return ""
	}
	return id
}

var occurrenceMsgIDRe = regexp.MustCompile(`^mh:[0-9a-f]{8}#[1-9][0-9]*$`)

func stripOccurrenceSuffix(eventID string) string {
	if idx := strings.LastIndex(eventID, "#"); idx > 0 {
		base := eventID[:idx]
		if occurrenceMsgIDRe.MatchString(eventID) {
			return base
		}
	}
	return eventID
}

func eventAssertsDistinctMessage(eventID string) bool {
	return occurrenceMsgIDRe.MatchString(eventID)
}

// leadNotifyFragmentMinRunes 碎片判定的最短比较长度。太短的正文（"好""收到"）
// 与既有出站内容的包含关系不足以证明是碎片，容易误伤正常重复发言。
const leadNotifyFragmentMinRunes = 8

// isOutboundFragmentOfRecent 判断本次要落库的出站正文是否是同会话近期出站内容的
// 截断碎片/字符打乱变体。
//
// 线上现象（2026-12-07）：小红书同一秒落库 4 条 is_ai_reply=true，长度 72/74/80/97，
// 结尾是打乱重排的字符（"…想让它向 P 的 自动接待哪知② ① 挂先接待"）。根因在
// 客户端：发送后从 DOM 回读自己发的气泡，长气泡按可视分片逐个解析、拼接顺序错乱，
// 然后每条都以 `mh:<hash>#1` 声称"这是不同消息"。服务端 eventAssertsDistinctMessage
// 见到 #1 就跳过内容去重，于是同一段回复被切成多条入库。
//
// 客户端脚本（content-xhs.js 等）是运行时注入的构建产物，不在源码树里，改不动；
// 因此在服务端做最后一道完整性闸：新出站正文若与近期某条出站正文字符多重集高度
// 重合（即同一批字符的重排），或互为前缀包含，判定为碎片并拒绝落库。
func (s *InboxIngressService) isOutboundFragmentOfRecent(ctx context.Context, event *model.MessageEvent, content string) bool {
	if s == nil || s.hubRepo == nil || event == nil {
		return false
	}
	if event.ConversationID == "" {
		return false
	}
	norm := normalizeEchoText(content)
	if utf8.RuneCountInString(norm) < leadNotifyFragmentMinRunes {
		return false
	}
	rows, err := s.hubRepo.ListRecentOutboundInConv(ctx, event.GroupCode, resolveAccountID(event),
		event.ConversationID, time.Now().Add(-InboxOutboundEchoWindow), 20)
	if err != nil || len(rows) == 0 {
		return false
	}
	for i := range rows {
		if outboundContentIsFragment(rows[i].Content, content) {
			return true
		}
	}
	return false
}

// outboundContentIsFragment 是碎片判定的纯函数内核（无 DB），线上与单测共用同一实现。
// existing 为已落库的出站正文，candidate 为本次待落库的正文。
//
// 判据三条，任一成立即视为碎片：
//  1. 归一化后完全相同 —— 同一内容的纯重复。
//  2. 字符多重集相同 —— 同一批字符被重新排序（客户端拼接顺序错乱）。
//  3. 一方是另一方的前缀 —— 长消息被按可视分片截断后逐片上报。
func outboundContentIsFragment(existing, candidate string) bool {
	normExisting := normalizeEchoText(existing)
	normCand := normalizeEchoText(candidate)
	rc := []rune(normCand)
	if len(rc) < leadNotifyFragmentMinRunes {
		return false
	}
	if normExisting == normCand {
		return true
	}
	if sortedRunes(normExisting) == sortedRunes(normCand) {
		return true
	}
	re := []rune(normExisting)
	if len(re) >= len(rc) && string(re[:len(rc)]) == normCand {
		return true
	}
	if len(rc) >= len(re) && string(rc[:len(re)]) == normExisting {
		return true
	}
	// 客户端实际形态：截一段原文前缀，再在后面拼上乱序尾巴（"…按 SOP 自动 按SOP"）。
	// 这种既不是纯前缀也不是纯重排，但它与原文共享一段足够长的前缀——用前缀重合度
	// 兜住：取较短一方前 60% 作为探针，若该探针完整出现在另一方的开头即为碎片。
	short, long := rc, re
	if len(short) > len(long) {
		short, long = long, short
	}
	probeLen := len(short) * 3 / 5
	if probeLen >= leadNotifyFragmentMinRunes && probeLen <= len(long) && string(long[:probeLen]) == string(short[:probeLen]) {
		return true
	}
	return false
}

func (s *InboxIngressService) senderKeyForDedup(event *model.MessageEvent) string {
	sk := s.resolveSenderKey(event)
	if event.SenderType == "self" || event.SenderType == "agent" {
		if acc := resolveAccountID(event); acc != "" {
			sk = acc
		}
	}
	return sk
}

func (s *InboxIngressService) senderDefinitelyDiffers(event *model.MessageEvent, ob *model.MessageHub) bool {
	if event == nil || ob == nil {
		return false
	}
	switch event.SenderType {
	case "self", "agent":
		return false
	}
	inSender := strings.TrimSpace(event.SenderID)
	outSender := strings.TrimSpace(ob.SenderID)
	if inSender == "" || outSender == "" {
		return false
	}
	return inSender != outSender
}

func (s *InboxIngressService) interceptInbound(ctx context.Context, event *model.MessageEvent) (*IngressDecision, error) {
	if s.hubRepo == nil {

		return &IngressDecision{}, nil
	}
	content := strings.TrimSpace(event.Content)
	if content == "" || event.GroupCode == "" {

		return &IngressDecision{}, nil
	}

	if IsPlatformSystemNotice(content) {
		return &IngressDecision{Blocked: true, Reason: "platform-system-notice(输入卫生，留痕不触发)"}, nil
	}

	chanMsgID := channelMsgIDOf(event)
	if chanMsgID != "" && s.hubRepo != nil {
		accID := resolveAccountID(event)
		if event.ConversationID != "" && accID != "" {

			if _, err := s.hubRepo.GetOutgoingByPlatformMsgIDInConv(ctx, event.GroupCode, accID, event.ConversationID, chanMsgID); err == nil {
				return &IngressDecision{Blocked: true, IsSelfEcho: true, Reason: "self-echo(platform msg_id exact match)"}, nil
			}
		} else if _, err := s.hubRepo.GetOutgoingByPlatformMsgID(ctx, event.GroupCode, accID, chanMsgID); err == nil {
			return &IngressDecision{Blocked: true, IsSelfEcho: true, Reason: "self-echo(platform msg_id exact match)"}, nil
		}
	}

	accountID := resolveAccountID(event)
	hasEchoScope := accountID != "" && event.ConversationID != ""
	if event.EventID != "" && hasEchoScope {
		baseID := stripOccurrenceSuffix(event.EventID)
		rows, err := s.hubRepo.GetByMsgIDsInScopeWithConv(
			ctx,
			event.GroupCode,
			accountID,
			event.ConversationID,
			[]string{baseID},
		)
		if err == nil && len(rows) > 0 {
			return &IngressDecision{Blocked: true, IsSelfEcho: true, Reason: "self-echo(event_id base hash match)"}, nil
		}
	}

	if ob, oerr := s.hubRepo.GetOutboundByPlatformSenderContentConv(ctx, event.GroupCode, event.SenderName, content, event.ConversationID); oerr == nil && ob != nil && !s.senderDefinitelyDiffers(event, ob) {
		return &IngressDecision{Blocked: true, IsSelfEcho: true, Reason: "self-echo(matched outbound by platform+sender_name+content)"}, nil
	}

	if event.ConversationID != "" && s.hubRepo != nil {
		echoWindow := InboxOutboundEchoWindow
		if _, isBridge := bridgeChannels[string(event.GroupCode)]; !isBridge {
			echoWindow = InboxOutboundEchoWindowShort
		}
		rows, rerr := s.hubRepo.ListRecentOutboundInConv(ctx, event.GroupCode, resolveAccountID(event), event.ConversationID, time.Now().Add(-echoWindow), 20)
		if rerr == nil && len(rows) > 0 {
			norm := normalizeEchoText(content)
			if norm != "" {
				remainder := norm
				strippedAny := false
				for i := range rows {
					outNorm := normalizeEchoText(rows[i].Content)
					if outNorm == norm {
						return &IngressDecision{Blocked: true, IsSelfEcho: true, Reason: "self-echo(recent outbound normalized match)"}, nil
					}
					if len([]rune(outNorm)) >= 16 && strings.Contains(remainder, outNorm) {
						remainder = strings.ReplaceAll(remainder, outNorm, "")
						strippedAny = true
					}
					if len([]rune(outNorm)) >= 16 {
						inSorted := sortedRunes(norm)
						outSorted := sortedRunes(outNorm)
						if inSorted == outSorted || inSorted == doubleSorted(outSorted) {
							return &IngressDecision{Blocked: true, IsSelfEcho: true, Reason: "self-echo(recent outbound char-multiset match)"}, nil
						}
						recentSent := rows[i].SentAt.After(time.Now().Add(-5 * time.Minute))
						coverGate := 0.85
						if recentSent {
							coverGate = 0.70
						}
						if cover, stray, ok := charCoverage(inSorted, outSorted); ok && cover >= coverGate && stray == 0 {
							return &IngressDecision{Blocked: true, IsSelfEcho: true, Reason: "self-echo(recent outbound char-frequency match)"}, nil
						}
					}
				}
				if inRunes := []rune(norm); len(inRunes) >= echoTailWindowRunes {
					tail := string(inRunes[len(inRunes)-echoTailWindowRunes:])
					for i := range rows {
						outNorm := normalizeEchoText(rows[i].Content)
						if len([]rune(outNorm)) < echoTailMinOutboundRunes {
							continue
						}
						if strings.Contains(outNorm, tail) {
							return &IngressDecision{Blocked: true, IsSelfEcho: true, Reason: "self-echo(recent outbound tail match)"}, nil
						}
					}
				}
				if strippedAny && len([]rune(remainder)) >= 4 {
					return nil, nil
				}
				if strippedAny && len([]rune(remainder)) < 4 {
					return &IngressDecision{Blocked: true, IsSelfEcho: true, Reason: "self-echo(recent outbound contained in inbound)"}, nil
				}
			}
		}
	}

	if s.hubRepo != nil && event.ConversationID != "" && !eventAssertsDistinctMessage(event.EventID) {
		misID := event.EventID
		if chanMsgID != "" {
			misID = chanMsgID
		}
		if misID != "" && !occurrenceMsgIDRe.MatchString(misID) {
			if dup, derr := s.hubRepo.GetRecentByMsgIDAnyConv(ctx, misID, time.Now().Add(-InboundMisattribWindow)); derr == nil && dup != nil && dup.ConversationID != event.ConversationID {
				return &IngressDecision{Blocked: true, IsDup: true,
					Reason: "duplicate(same msg_id ingested in another conversation within misattribution window)"}, nil
			}
		}
	}

	claimedKey := ""
	if s.cache != nil && chanMsgID == "" && !eventAssertsDistinctMessage(event.EventID) {
		dedupHash := ContentHashWithSender(event.GroupCode, s.senderKeyForDedup(event), MediaAwareDedupInput(event.MsgType, event.MediaURL, content))
		dupKey := inboxConversationKey(ctx, InboxSenderContentDedupKey+dedupHash+":", event.ConversationID, inboxScopeForEvent(event))
		ok, derr := s.cache.SetNX(ctx, dupKey, "1", s.contentDedupWindow())
		if derr == nil {
			if !ok {
				return &IngressDecision{Blocked: true, IsDup: true, Reason: "duplicate(channel+sender+content) within window"}, nil
			}
			claimedKey = dupKey
		}
	}

	return &IngressDecision{DedupKey: claimedKey}, nil
}

func (s *InboxIngressService) releaseInboundDedup(ctx context.Context, decision *IngressDecision) {
	if s.cache == nil || decision == nil || decision.DedupKey == "" {
		return
	}
	if err := s.cache.Delete(ctx, decision.DedupKey); err != nil {
		logger.Ctx(ctx).Warn().Err(err).Str("module", "inbox").
			Str("dedup_key", decision.DedupKey).
			Msg("[Inbox] 落库失败后的内容窗口键释放失败，等 TTL 自愈")
	}
}

func groupNameOf(event *model.MessageEvent) string {
	if event == nil {
		return ""
	}
	if event.Extra != nil {
		if v, ok := event.Extra["group_name"]; ok {
			if s, _ := v.(string); s != "" {
				return s
			}
		}
	}
	return ""
}

const (
	echoTailWindowRunes = 12

	InboundMisattribWindow   = 2 * time.Minute
	echoTailMinOutboundRunes = 12
)

func normalizeEchoText(s string) string {
	var b strings.Builder
	b.Grow(len(s))
	for _, r := range s {
		if unicode.IsSpace(r) || unicode.Is(unicode.Cf, r) {
			continue
		}
		b.WriteRune(r)
	}
	return b.String()
}

func sortedRunes(s string) string {
	rs := []rune(s)
	sort.Slice(rs, func(i, j int) bool { return rs[i] < rs[j] })
	return string(rs)
}

func doubleSorted(s string) string {
	rs := []rune(s)
	dbl := make([]rune, 0, len(rs)*2)
	for _, r := range rs {
		dbl = append(dbl, r, r)
	}
	return string(dbl)
}

func charCoverage(inSorted, outSorted string) (float64, int, bool) {
	in, out := []rune(inSorted), []rune(outSorted)
	if len(out) == 0 || len(in) < len(out)*7/10 {
		return 0, 0, false
	}
	outFreq := make(map[rune]int, len(out))
	for _, r := range out {
		outFreq[r]++
	}
	inFreq := make(map[rune]int, len(in))
	for _, r := range in {
		inFreq[r]++
	}
	covered := 0
	for r, of := range outFreq {
		covered += min(inFreq[r], of)
	}
	strayKinds := 0
	for r := range inFreq {
		if _, inSet := outFreq[r]; !inSet {
			strayKinds++
		}
	}
	return float64(covered) / float64(len(out)), strayKinds, true
}
