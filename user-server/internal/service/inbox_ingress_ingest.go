package service

import (
	"context"
	"regexp"
	"sort"
	"strings"
	"time"
	"unicode"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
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
	if content == "" || event.Channel == "" {

		return &IngressDecision{}, nil
	}

	if IsPlatformSystemNotice(content) {
		return &IngressDecision{Blocked: true, Reason: "platform-system-notice(输入卫生，留痕不触发)"}, nil
	}

	chanMsgID := channelMsgIDOf(event)
	if chanMsgID != "" && s.hubRepo != nil {
		accID := resolveAccountID(event)
		if event.ConversationID != "" && accID != "" {

			if _, err := s.hubRepo.GetOutgoingByPlatformMsgIDInConv(ctx, event.Channel, accID, event.ConversationID, chanMsgID); err == nil {
				return &IngressDecision{Blocked: true, IsSelfEcho: true, Reason: "self-echo(platform msg_id exact match)"}, nil
			}
		} else if _, err := s.hubRepo.GetOutgoingByPlatformMsgID(ctx, event.Channel, accID, chanMsgID); err == nil {
			return &IngressDecision{Blocked: true, IsSelfEcho: true, Reason: "self-echo(platform msg_id exact match)"}, nil
		}
	}

	accountID := resolveAccountID(event)
	hasEchoScope := accountID != "" && event.ConversationID != ""
	if event.EventID != "" && hasEchoScope {
		baseID := stripOccurrenceSuffix(event.EventID)
		rows, err := s.hubRepo.GetByMsgIDsInScopeWithConv(
			ctx,
			event.Channel,
			accountID,
			event.ConversationID,
			[]string{baseID},
		)
		if err == nil && len(rows) > 0 {
			return &IngressDecision{Blocked: true, IsSelfEcho: true, Reason: "self-echo(event_id base hash match)"}, nil
		}
	}

	if ob, oerr := s.hubRepo.GetOutboundByPlatformSenderContentConv(ctx, event.Channel, event.SenderName, content, event.ConversationID); oerr == nil && ob != nil && !s.senderDefinitelyDiffers(event, ob) {
		return &IngressDecision{Blocked: true, IsSelfEcho: true, Reason: "self-echo(matched outbound by platform+sender_name+content)"}, nil
	}

	if event.ConversationID != "" && s.hubRepo != nil {
		echoWindow := InboxOutboundEchoWindow
		if _, isBridge := bridgeChannels[string(event.Channel)]; !isBridge {
			echoWindow = InboxOutboundEchoWindowShort
		}
		rows, rerr := s.hubRepo.ListRecentOutboundInConv(ctx, event.Channel, resolveAccountID(event), event.ConversationID, time.Now().Add(-echoWindow), 20)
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
		dedupHash := ContentHashWithSender(event.Channel, s.senderKeyForDedup(event), MediaAwareDedupInput(event.MsgType, event.MediaURL, content))
		dupKey := tenant.RedisKey(ctx, InboxSenderContentDedupKey+dedupHash+":"+event.ConversationID)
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
