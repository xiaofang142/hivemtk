package service

import (
	"context"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/protocolhash"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"
)

// 仅供既有回归夹具使用。生产入口已退役或改走统一实现，不得重新接回线上。
const leadMiningExternalDedupWindow = 10 * time.Minute

func retryDelaysFor(ce *ChannelError) []time.Duration {
	if ce == nil {
		return []time.Duration{2 * time.Second, 10 * time.Second, 30 * time.Second}
	}
	switch ce.Category {
	case CategoryRateLimited:
		if ce.RetryAfter > 0 {
			return []time.Duration{ce.RetryAfter}
		}
		return []time.Duration{2 * time.Second, 10 * time.Second, 30 * time.Second}
	case CategoryNetwork, CategoryUnknown:
		return []time.Duration{2 * time.Second, 10 * time.Second, 30 * time.Second}
	default:
		return nil
	}
}

type leadMiningExternalDedupEntry struct {
	at time.Time
}

var leadMiningExternalDedupMu sync.Mutex

var leadMiningExternalDedup = map[string]leadMiningExternalDedupEntry{}

func claimLeadMiningExternalDedup(key string) bool {
	now := time.Now()
	leadMiningExternalDedupMu.Lock()
	defer leadMiningExternalDedupMu.Unlock()
	if e, ok := leadMiningExternalDedup[key]; ok && now.Sub(e.at) < leadMiningExternalDedupWindow {
		return false
	}
	// lazy cleanup
	if len(leadMiningExternalDedup) > 4096 {
		cutoff := now.Add(-leadMiningExternalDedupWindow)
		for k, v := range leadMiningExternalDedup {
			if v.at.Before(cutoff) {
				delete(leadMiningExternalDedup, k)
			}
		}
	}
	leadMiningExternalDedup[key] = leadMiningExternalDedupEntry{at: now}
	return true
}

func marshalLeadNotifyDeliveryRecords(records []model.JSONPayload) (string, error) {
	raw, err := json.Marshal(records)
	if err != nil {
		return "", err
	}
	return string(raw), nil
}

// ProcessIncomingMessage 处理 incoming 消息，决定是否创建/更新会话并分配
func (s *SessionAssignmentService) findActiveSession(ctx context.Context, userID, chatID string) (*model.CustomerSession, error) {
	if chatID != "" {
		if session, err := s.sessionRepo.GetBySessionID(ctx, chatID); err == nil && session != nil && isActiveSession(session) {
			return session, nil
		}
	}
	if userID == "" {
		return nil, ErrSessionNotFound
	}
	sessions, err := s.sessionRepo.GetByUserID(ctx, userID)
	if err != nil {
		return nil, err
	}
	for _, session := range sessions {
		if isActiveSession(session) {
			return session, nil
		}
	}

	return nil, ErrSessionNotFound
}

func isActiveSession(session *model.CustomerSession) bool {
	return session.Status == model.SessionStatusPending ||
		session.Status == model.SessionStatusAIHandling ||
		session.Status == model.SessionStatusHumanHandling ||
		session.Status == model.SessionStatusWaiting
}

func (s *SessionAssignmentService) isUrgentOrComplaint(ctx context.Context, content string) bool {
	urgentKeywords := []string{
		"投诉", "举报", "曝光", "315", "消协", "工商局",
		"紧急", "着急", "马上", "立刻", "赶紧", "快点",
		"骗子", "假货", "垃圾", "垃圾东西", "再也不买",
		"退钱", "退款", "赔钱", "赔偿",
	}

	content = strings.ToLower(content)
	for _, keyword := range urgentKeywords {
		if strings.Contains(content, keyword) {
			return true
		}
	}

	return false
}

func deliverTelegramUpdate(ctx context.Context, client *http.Client, accountID uint, webhookSecret string, raw json.RawMessage) error {
	return deliverTelegramUpdateWithIdentity(ctx, client, accountID, webhookSecret, "", raw)
}

// notifyLeadMined 在渠道 handler 成功落 hub 后调用，触发统一发掘入口。
// 只走已注入的出口，绝不在 service 内隐式构造带 DB 的服务（五层架构）。
func (s *WebhookService) notifyLeadMined(ctx context.Context, hub *model.MessageHub) {
	if s == nil || hub == nil || hub.Direction != "inbound" || strings.TrimSpace(hub.Content) == "" {
		return
	}
	if s.leadDiscoverySvc != nil {
		s.leadDiscoverySvc.Process(ctx, hub)
	}
}

// tiktokSignatureHeader 是 TikTok 官方回调携带签名的请求头名。
// 注意 Go 的 textproto 规范化会把它写成 Tiktok-Signature，所以查头一律走
// headerFold，不能按字面量直取。
const tiktokSignatureHeader = "TikTok-Signature"

// parseTiktokSignature 拆 `t=<ts>,s=<sig>`。两段都必须存在且时间戳为纯数字，
// 否则无法复原被签字符串 —— 结构问题必须报错，不能静默判「签名不对」。
func parseTiktokSignature(header string) (sig, ts string, err error) {
	if header == "" {
		return "", "", fmt.Errorf("missing %s header", tiktokSignatureHeader)
	}
	for _, part := range strings.Split(header, ",") {
		k, v, ok := strings.Cut(strings.TrimSpace(part), "=")
		if !ok {
			continue
		}
		switch strings.TrimSpace(k) {
		case "t":
			ts = strings.TrimSpace(v)
		case "s":
			sig = strings.TrimSpace(v)
		}
	}
	if ts == "" || sig == "" {
		return "", "", fmt.Errorf("%s 必须同时带 t=<timestamp> 与 s=<signature>，got %q", tiktokSignatureHeader, header)
	}
	if _, convErr := strconv.ParseInt(ts, 10, 64); convErr != nil {
		return "", "", fmt.Errorf("%s 的 t= 段不是数字时间戳: %q", tiktokSignatureHeader, ts)
	}
	return sig, ts, nil
}

// douyinSignatureHeader 是抖音开放平台回调携带签名的请求头名。
// 同 tiktok：HTTP 层会把头名规范化成 X-douyin-signature，取值必须走 headerFold。
const douyinSignatureHeader = "X-Douyin-Signature"

// douyinSignature 官方被签字符串：client_secret 直接前置拼接原始 body，无分隔符、无时间戳。
// SHA-1 由抖音开放平台回调协议强制规定，非本项目自选；换 SHA-256 会 100% 验签失败。
func douyinSignature(secret string, body []byte) string {
	signed := make([]byte, 0, len(secret)+len(body))
	signed = append(signed, secret...)
	signed = append(signed, body...)
	sum := protocolhash.LegacyProtocolSHA1(signed)
	return hex.EncodeToString(sum[:])
}

// headerFold 在头 map 里按大小写不敏感取值：调用方可能是 HTTP 层（键为 Go 规范形
// 式 Tiktok-Signature），也可能是直接构造 map 的内部调用方（键为官方拼写）。
func headerFold(headers map[string]string, name string) string {
	if v := headers[name]; v != "" {
		return v
	}
	for k, v := range headers {
		if strings.EqualFold(k, name) {
			return v
		}
	}
	return ""
}

// wecomCallbackWindow 回调 timestamp 的可接受偏差。
// 本地策略：官方只声明 nonce 在两小时内唯一，未直接给出时间戳校验规则，
const wecomCallbackWindow = 2 * time.Hour

func verifyWeCom(token, aesKey string, body []byte, query map[string]string) (bool, error) {
	if token == "" {
		return false, errors.New("missing token")
	}

	// N-08：外壳不再限定 JSON —— 官方回调是 <xml>，本仓历史用例是 JSON，两种都取得出四段。
	env := wecomEnvelopeMap(body)
	msgSignature := getString(env, "msg_signature", "MsgSignature")
	timestamp := getString(env, "timestamp", "TimeStamp")
	nonce := getString(env, "nonce", "Nonce")
	if query != nil {
		if msgSignature == "" {
			msgSignature = query["msg_signature"]
			timestamp = query["timestamp"]
			nonce = query["nonce"]
		}
		if timestamp == "" {
			timestamp = query["timestamp"]
		}
		if nonce == "" {
			nonce = query["nonce"]
		}
	}
	if msgSignature == "" || timestamp == "" || nonce == "" {
		return false, errors.New("missing msg_signature/timestamp/nonce")
	}
	secs, err := strconv.ParseInt(timestamp, 10, 64)
	if err != nil {
		return false, fmt.Errorf("invalid timestamp %q", timestamp)
	}
	if drift := time.Since(time.Unix(secs, 0)); drift > wecomCallbackWindow || drift < -wecomCallbackWindow {
		return false, fmt.Errorf("timestamp %q outside %s window", timestamp, wecomCallbackWindow)
	}

	fourth := getString(env, "encrypt", "Encrypt")
	if fourth == "" && query != nil {
		fourth = query["echostr"]
	}
	parts := []string{token, timestamp, nonce, fourth}
	sortStrings(parts)
	h := sha1Hex([]byte(strings.Join(parts, "")))
	if subtle.ConstantTimeCompare([]byte(h), []byte(msgSignature)) != 1 {
		return false, errors.New("signature mismatch")
	}
	return true, nil
}

func verifyWechat(token string, body []byte, headers map[string]string) bool {
	if token == "" {
		return false
	}
	ts := headers["X-Wechat-Timestamp"]
	nonce := headers["X-Wechat-Nonce"]
	sig := headers["X-Wechat-Signature"]
	if sig == "" {
		sig = headers["signature"]
	}
	if ts == "" || nonce == "" || sig == "" {
		return false
	}

	parts := []string{token, ts, nonce}
	sortStrings(parts)
	h := sha1Hex([]byte(strings.Join(parts, "")))
	return subtle.ConstantTimeCompare([]byte(h), []byte(sig)) == 1
}

func (s *WebhookService) getWechatSecrets(ctx context.Context, accountID string) (string, string) {
	if s.wechatIntegration == nil {
		if !s.connected() {
			return "", ""
		}
		s.wechatIntegration = s.integrations.wechat()
	}
	var acc *model.AdapterAccount
	if id, err := strconv.ParseUint(accountID, 10, 64); err == nil && id > 0 {
		if a, gerr := s.wechatIntegration.GetAccount(ctx, uint(id)); gerr == nil {
			acc = a
		}
	}
	if acc == nil || acc.Token == "" {
		if a, gerr := s.wechatIntegration.GetFirstActiveAccount(ctx); gerr == nil {
			acc = a
		}
	}
	if acc == nil {
		return "", ""
	}
	return acc.Token, acc.EncodingAESKey
}
