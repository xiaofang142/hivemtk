// Package whatsapp 封装 WhatsApp Business Cloud API 的主动发消息与被动收消息（Webhook 验签/解析）。
// 采用官方合规路线（Meta Graph API），纯协议层，零外部依赖，可独立开源。
// 业务侧在通信层调用，不入侵核心代码。
package whatsapp

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"

	"hivemtk-user/internal/channelbot/core"
	"hivemtk-user/internal/pkg/utils/logger"
)

const defaultGraphBase = "https://graph.facebook.com"
const defaultAPIVersion = "v21.0"

// CloudClient WhatsApp Cloud API 客户端（官方合规）
type CloudClient struct {
	core.BaseClient
	phoneID     string
	accessToken string
	apiVersion  string
}

// NewCloudClient 创建 WhatsApp Cloud 客户端
func NewCloudClient(phoneID, accessToken string, opts ...core.ClientOption) *CloudClient {
	c := &CloudClient{phoneID: phoneID, accessToken: accessToken, apiVersion: defaultAPIVersion}
	c.BaseClient = core.NewBaseClient(opts...)
	return c
}

func (c *CloudClient) apiBase() string {
	// WithBaseURL 注入的测试/代理地址优先（与 qq/telegram 客户端保持一致）。
	// 缺陷：本方法曾硬编码返回 defaultGraphBase，使 core.WithBaseURL
	// 这个文档写着"用于测试或代理"的选项在此静默失效。
	if c.BaseURL != "" {
		return c.BaseURL
	}
	return defaultGraphBase + "/" + c.apiVersion
}

func (c *CloudClient) authHeaders() map[string]string {
	return map[string]string{
		"Authorization": "Bearer " + c.accessToken,
		"Content-Type":  "application/json",
	}
}

// SendText 主动发文本（24h 客服窗口内免费）
func (c *CloudClient) SendText(ctx context.Context, to, text string) (string, error) {
	url := fmt.Sprintf("%s/%s/messages", c.apiBase(), c.phoneID)
	body := map[string]any{
		"messaging_product": "whatsapp",
		"to":                to,
		"type":              "text",
		"text":              map[string]string{"body": text},
	}
	b, _ := json.Marshal(body)
	respB, status, err := c.DoJSON(ctx, http.MethodPost, url, bytes.NewReader(b), c.authHeaders())
	if err != nil {
		return "", fmt.Errorf("wa send: %w", err)
	}
	if status != 200 && status != 201 {
		return "", waAPIError("wa send", status, respB)
	}
	return extractWAID(respB)
}

// SendTemplate 主动发模板消息（客服窗口外必须走审核过的模板）
func (c *CloudClient) SendTemplate(ctx context.Context, to, name, language string, components []core.TemplateComponent) (string, error) {
	url := fmt.Sprintf("%s/%s/messages", c.apiBase(), c.phoneID)
	tmpl := map[string]any{"name": name, "language": map[string]string{"code": language}}
	if len(components) > 0 {
		tmpl["components"] = components
	}
	body := map[string]any{
		"messaging_product": "whatsapp",
		"to":                to,
		"type":              "template",
		"template":          tmpl,
	}
	b, _ := json.Marshal(body)
	respB, status, err := c.DoJSON(ctx, http.MethodPost, url, bytes.NewReader(b), c.authHeaders())
	if err != nil {
		return "", fmt.Errorf("wa template: %w", err)
	}
	if status != 200 && status != 201 {
		return "", waAPIError("wa template", status, respB)
	}
	return extractWAID(respB)
}

// waAPIError Graph API 的失败响应。HTTP 状态码在 WhatsApp 这边几乎总是 400，
// 真正定性的是 error.code（官方稳定字段：130429 吞吐到顶、131056 同一收方过快、
// 131047 re-engagement 窗口外……），所以在这里就把码取出来交给上层。
func waAPIError(op string, status int, respB []byte) *core.APIError {
	out := &core.APIError{
		Channel:    "whatsapp",
		StatusCode: status,
		Raw:        fmt.Sprintf("%s status %d: %s", op, status, string(respB)),
	}
	var e struct {
		Error struct {
			Code int `json:"code"`
		} `json:"error"`
	}
	if json.Unmarshal(respB, &e) == nil && e.Error.Code != 0 {
		out.Code = strconv.Itoa(e.Error.Code)
	}
	return out
}

var ErrMissingReceipt = errors.New("whatsapp: provider returned no valid message id")

func extractWAID(respB []byte) (string, error) {
	var r struct {
		Messages []struct {
			ID string `json:"id"`
		} `json:"messages"`
	}
	if err := json.Unmarshal(respB, &r); err != nil || len(r.Messages) == 0 || strings.TrimSpace(r.Messages[0].ID) == "" {
		return "", ErrMissingReceipt
	}
	return strings.TrimSpace(r.Messages[0].ID), nil
}

// VerifySubscribe 处理 Webhook 订阅的 GET 校验；校验通过返回 challenge
//
// verify_token 未配置时一律拒绝：core.SecureEqual 的空串分支是 `"" == ""`，
// 若直接放行，未配置 verify_token 的账号会被任意匿名 GET（hub.verify_token= 空）
// 握手成功，并让 Meta 把后续投递指向该租户。这是本系列最后一处 fail-open 比较。
func VerifySubscribe(mode, token, challenge, verifyToken string) (string, bool) {
	if verifyToken == "" || token == "" {
		return "", false
	}
	if strings.EqualFold(mode, "subscribe") && core.SecureEqual(token, verifyToken) {
		return challenge, true
	}
	return "", false
}

// VerifyWebhook 校验 X-Hub-Signature-256（HMAC-SHA256）。
//
// appSecret 为空一律**拒签**（fail-closed）。若在空密钥时直接 return true，
// 注释还写着「与项目既有行为一致」——那是本仓验签链路里唯一一处 fail-open，
// 且形状比任何 env 旁路都危险：不带任何开关、不记任何日志、调用方漏掉前置
// 守卫就静默放行伪造回调。
//
// 生产链路今天走到这里时 secret 必然非空（webhook.go:661-666 已先拒了空密钥
// 账号），所以这一分支实际不可达；改 fail-closed 属于拆掉未爆的雷，不改变
// 现有行为。真要在联调期放行无密钥的回调，走全局 ALLOW_INSECURE_WEBHOOK
// （有启动护栏 + 每次放行打 warn），别在这里开暗门。
func VerifyWebhook(appSecret string, body []byte, signature string) bool {
	if appSecret == "" {
		logger.Warnf("[whatsapp] VerifyWebhook 收到空 appSecret，直接拒签（未配置密钥的账号不应走到验签）")
		return false
	}
	signature = strings.TrimPrefix(signature, "sha256=")
	mac := hmac.New(sha256.New, []byte(appSecret))
	mac.Write(body)
	expected := hex.EncodeToString(mac.Sum(nil))
	return core.SecureEqual(expected, signature)
}

// WebhookStatus WhatsApp statuses 回执（T3，ChatbotX 模式移植）。
// Meta 文档：出站消息状态回执按 wamid 推送，status ∈ sent/delivered/read/failed/deleted。
type WebhookStatus struct {
	ID          string `json:"id"`
	Status      string `json:"status"`
	Timestamp   string `json:"timestamp"`
	RecipientID string `json:"recipient_id"`
	Errors      []struct {
		Code    int    `json:"code"`
		Title   string `json:"title"`
		Message string `json:"message"`
	} `json:"errors"`
}

// WebhookEvent Meta webhook 推送结构（精简版）
type WebhookEvent struct {
	Object string `json:"object"`
	Entry  []struct {
		ID      string `json:"id"`
		Changes []struct {
			Field string `json:"field"`
			Value struct {
				Metadata struct {
					PhoneNumberID      string `json:"phone_number_id"`
					DisplayPhoneNumber string `json:"display_phone_number"`
				} `json:"metadata"`
				Contacts []struct {
					Profile struct {
						Name string `json:"name"`
					} `json:"profile"`
					WAID string `json:"wa_id"`
				} `json:"contacts"`
				Messages []struct {
					From      string `json:"from"`
					ID        string `json:"id"`
					Timestamp string `json:"timestamp"`
					Type      string `json:"type"`
					Text      struct {
						Body string `json:"body"`
					} `json:"text"`
					Image    *WAMedia `json:"image,omitempty"`
					Audio    *WAMedia `json:"audio,omitempty"`
					Video    *WAMedia `json:"video,omitempty"`
					Document *struct {
						WAMedia
						Filename string `json:"filename"`
					} `json:"document,omitempty"`
					Sticker *WAMedia `json:"sticker,omitempty"`
				} `json:"messages"`
				Statuses []WebhookStatus `json:"statuses"`
			} `json:"value"`
		} `json:"changes"`
	} `json:"entry"`
}

// ParseWebhook 解析 Meta webhook body
func ParseWebhook(body []byte) (*WebhookEvent, error) {
	var ev WebhookEvent
	if err := json.Unmarshal(body, &ev); err != nil {
		return nil, fmt.Errorf("wa parse webhook: %w", err)
	}
	return &ev, nil
}

// PrimaryPhoneNumberID 返回本次推送声明的目标号码 ID（metadata.phone_number_id）。
//
// Meta 的 X-Hub-Signature-256 认证的是「应用」，不是「目标号码」：同一个 App 下
// 多个商户号码共用 App Secret 时，仅凭签名无法判断这条回调属于哪个租户的账号行。
// service 层因此用本方法取目标号码反查账号，再核对回调 URL 里的 account_id。
func (e *WebhookEvent) PrimaryPhoneNumberID() (string, bool) {
	if e == nil {
		return "", false
	}
	for _, ent := range e.Entry {
		for _, ch := range ent.Changes {
			if id := strings.TrimSpace(ch.Value.Metadata.PhoneNumberID); id != "" {
				return id, true
			}
		}
	}
	return "", false
}

// MatchesPhoneNumber 校验本次推送里出现的每个目标号码都等于 phoneID。
//
// 一次批量推送理论上可以携带多个号码；只要有一个号码不属于该账号就整体拒绝，
// 避免「一部分消息落进别人的租户」。没有任何 metadata.phone_number_id 时返回 false
// （WhatsApp 消息类推送必带该字段，缺失说明载荷不可信）。
func (e *WebhookEvent) MatchesPhoneNumber(phoneID string) bool {
	if e == nil || phoneID == "" {
		return false
	}
	seen := false
	for _, ent := range e.Entry {
		for _, ch := range ent.Changes {
			id := strings.TrimSpace(ch.Value.Metadata.PhoneNumberID)
			if id == "" {
				continue
			}
			seen = true
			if id != phoneID {
				return false
			}
		}
	}
	return seen
}

// InboundPlaceholder 非文本消息的可读正文占位符。
//
// 导出给 service 层复用：这张表原本在两处各写一份（本文件的 Ingress 与
// service.waMessageContent），而 Ingress 才是真正落库的那一份 —— 结果就是
// sticker 在服务侧改成了「[表情]」、库里仍是英文 "[sticker]"，两边各自都不算错。
// 一处维护，漏项只可能出现在这一处。
func InboundPlaceholder(msgType string) string {
	switch msgType {
	case "image":
		return "[图片]"
	case "sticker":
		return "[表情]"
	case "audio":
		return "[语音]"
	case "video":
		return "[视频]"
	case "document":
		return "[文件]"
	case "location":
		return "[位置]"
	case "contacts":
		return "[联系人]"
	case "unsupported":
		return "[暂不支持的消息]"
	}
	// 未知类型留官方原值：新增类型要「看得见是哪种」，不是变成一个中文词。
	return "[" + msgType + "]"
}

// FirstMessage 取第一条消息（若无则返回 ok=false）
func (e *WebhookEvent) FirstMessage() (from, msgID, msgType, content, name string, ts int64, ok bool) {
	for _, ent := range e.Entry {
		for _, ch := range ent.Changes {
			if len(ch.Value.Messages) == 0 {
				continue
			}
			m := ch.Value.Messages[0]
			contactName := ""
			for _, c := range ch.Value.Contacts {
				if c.WAID == m.From {
					contactName = c.Profile.Name
					break
				}
			}
			tsVal, _ := strconv.ParseInt(m.Timestamp, 10, 64)
			return m.From, m.ID, m.Type, m.Text.Body, contactName, tsVal, true
		}
	}
	return "", "", "", "", "", 0, false
}

// WAMedia WhatsApp 媒体消息公共字段（image/audio/video/document/sticker 共用）
type WAMedia struct {
	MimeType string `json:"mime_type"`
	SHA256   string `json:"sha256"`
	MediaID  string `json:"id"`
}

// WAMessageRef 单条消息的媒体引用视图（供 service 层按消息提取 media_id/mime）。
// Type 取值与 Meta webhook 的 message.type 一致。
//
// MsgID 即本条消息的 wamid，也就是 message_hub.msg_id 的取值键；media_id 只在
// Extra 里，拿它去查 hub 行必然 0 行命中（N-10 的根因）。
type WAMessageRef struct {
	MsgID    string
	Type     string
	Image    *WAMedia
	Audio    *WAMedia
	Video    *WAMedia
	Sticker  *WAMedia
	Document *struct {
		WAMedia
		Filename string `json:"filename"`
	}
}

// Media 展平本条消息的媒体引用（media_id + mime_type + 文件名）。
// 按 type 取对应的媒体字段：type 是媒体但指针为空（畸形推送）时 ok=false。
func (r *WAMessageRef) Media() (mediaID, mimeType, filename string, ok bool) {
	switch r.Type {
	case "image":
		if r.Image != nil {
			return r.Image.MediaID, r.Image.MimeType, "", true
		}
	case "audio":
		if r.Audio != nil {
			return r.Audio.MediaID, r.Audio.MimeType, "", true
		}
	case "video":
		if r.Video != nil {
			return r.Video.MediaID, r.Video.MimeType, "", true
		}
	case "sticker":
		if r.Sticker != nil {
			return r.Sticker.MediaID, r.Sticker.MimeType, "", true
		}
	case "document":
		if r.Document != nil {
			return r.Document.MediaID, r.Document.MimeType, r.Document.Filename, true
		}
	}
	return "", "", "", false
}

// MediaRefs 遍历 webhook 中所有媒体消息，返回引用列表（按出现顺序）。
func (e *WebhookEvent) MediaRefs() []WAMessageRef {
	var out []WAMessageRef
	for _, ent := range e.Entry {
		for _, ch := range ent.Changes {
			for i := range ch.Value.Messages {
				m := &ch.Value.Messages[i]
				if m.Type == "text" || m.Type == "" {
					continue
				}
				ref := WAMessageRef{
					MsgID:    m.ID,
					Type:     m.Type,
					Image:    m.Image,
					Audio:    m.Audio,
					Video:    m.Video,
					Sticker:  m.Sticker,
					Document: m.Document,
				}
				out = append(out, ref)
			}
		}
	}
	return out
}

// MediaByMsgID 按 wamid 索引本推送里的媒体消息（落库 Extra 与逐条转存共用同一份映射）。
func (e *WebhookEvent) MediaByMsgID() map[string]WAMessageRef {
	out := make(map[string]WAMessageRef)
	for _, r := range e.MediaRefs() {
		if r.MsgID != "" {
			out[r.MsgID] = r
		}
	}
	return out
}

// ToInbound 归一化为 core.InboundMessage（accountID 由调用方填充）
func (e *WebhookEvent) ToInbound(accountID string) *core.InboundMessage {
	from, msgID, msgType, content, name, ts, ok := e.FirstMessage()
	if !ok {
		return nil
	}
	return &core.InboundMessage{
		GroupCode:      "whatsapp",
		AccountID:      accountID,
		MessageID:      msgID,
		ConversationID: from,
		SenderID:       from,
		SenderName:     name,
		Content:        content,
		MsgType:        msgType,
		Timestamp:      ts,
	}
}

// Ingress 把解析后的 WA 入站消息经消息中台统一处理（构造 MessageEvent → 调用 HandleIngressMessage）。
// 渠道特有预处理：非文本消息（image/audio/video/document）内容映射为占位符，
// 与原 dispatch 行为一致；msg.ID 作为 EventID 幂等键。
// 遍历 webhook 中的所有消息（entry/changes/messages 可能出现多条），避免漏收。
func (e *WebhookEvent) Ingress(ctx context.Context, h core.IngressHandler, accountID string) error {
	if h == nil {
		return nil
	}
	var firstErr error
	mediaByID := e.MediaByMsgID()
	for _, ent := range e.Entry {
		for _, ch := range ent.Changes {
			for _, m := range ch.Value.Messages {
				from := m.From
				msgType := m.Type
				content := m.Text.Body
				name := ""
				for _, c := range ch.Value.Contacts {
					if c.WAID == from {
						name = c.Profile.Name
						break
					}
				}
				if content == "" {
					content = InboundPlaceholder(msgType)
				}
				ts, _ := strconv.ParseInt(m.Timestamp, 10, 64)
				inbound := &core.InboundMessage{
					GroupCode:      "whatsapp",
					AccountID:      accountID,
					MessageID:      m.ID,
					ConversationID: from,
					SenderID:       from,
					SenderName:     name,
					Content:        content,
					MsgType:        msgType,
					Timestamp:      ts,
				}
				event := inbound.ToMessageEvent(accountID)
				// 渠道原生媒体引用随事件落进 message_hub.Extra：media_id 只有 7 天有效，
				// 转存成功与否都要留痕，AI 侧理解「[图片]」背后的原件也靠这几个字段。
				if ref, ok := mediaByID[m.ID]; ok {
					if id, mime, fname, mok := ref.Media(); mok {
						event.Extra["media_id"] = id
						event.Extra["mime_type"] = mime
						if fname != "" {
							event.Extra["filename"] = fname
						}
					}
				}
				if err := h.HandleIngressMessage(ctx, event); err != nil {
					if firstErr == nil {
						firstErr = err
					}
				}
			}
		}
	}
	return firstErr
}
