// Package core 提供 channelbot 跨渠道复用能力：HTTP 客户端、安全比较、入站消息标准化。
//
// 拆分动机：telegram/whatsapp 等子包均为纯协议层（零外部依赖，独立可开源），
// 把它们共享的 HTTP/BaseClient/常量时间比较/入站消息结构提到本包，避免每个子包重复实现。
//
// 设计原则：
//   - 依赖标准库与 model.MessageEvent（消息中台统一事件协议）
//   - 不依赖业务侧 service/repository（与 channelbot 子包同侧，service 经适配器实现 IngressHandler）
//   - 暴露的方法与字段保持稳定（被 telegram.NewClient / whatsapp.NewCloudClient 使用）
package core

import (
	"bytes"
	"context"
	"crypto/subtle"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	neturl "net/url"
	"regexp"
	"sort"
	"strings"
	"time"

	"hivemtk-user/internal/model"
)

// DefaultHTTPTimeout 默认 HTTP 超时（外部依赖默认 30s）
const DefaultHTTPTimeout = 30 * time.Second

// httpTimeoutProvider 由 internal/app 层在启动时注入（读 config_params
// group=channelbot, key=http_timeout）。nil 即未注入，走兜底常量。
var httpTimeoutProvider func() time.Duration

// SetHTTPTimeoutProvider 注入外部依赖默认 HTTP 超时读取函数。
// fn 传 nil 视为「不注入」，保留兜底值。
func SetHTTPTimeoutProvider(fn func() time.Duration) {
	if fn != nil {
		httpTimeoutProvider = fn
	}
}

// HTTPTimeoutEffective 返回实际生效的外部依赖默认 HTTP 超时。
// 非正值一律回落兜底：超时 0 在 net/http 语义里是「不设超时」，
// 一次外部依赖挂起就能把整个请求 goroutine 挂死。
func HTTPTimeoutEffective() time.Duration {
	if httpTimeoutProvider != nil {
		if v := httpTimeoutProvider(); v > 0 {
			return v
		}
	}
	return DefaultHTTPTimeout
}

// ProbeHTTPTimeout 导出读口，供装配层测试断言注入是否真的生效。
func ProbeHTTPTimeout() time.Duration { return HTTPTimeoutEffective() }

// ClientOption BaseClient 配置项
type ClientOption func(*BaseClient)

// WithTimeout 覆盖默认超时
func WithTimeout(d time.Duration) ClientOption {
	return func(c *BaseClient) { c.Timeout = d }
}

// WithHTTPClient 注入自定义 http.Client（用于测试或复用连接池）
func WithHTTPClient(hc *http.Client) ClientOption {
	return func(c *BaseClient) { c.HTTPClient = hc }
}

// WithBaseURL 覆盖默认 base URL（用于测试或代理）
func WithBaseURL(u string) ClientOption {
	return func(c *BaseClient) { c.BaseURL = u }
}

// WithProxyTransport 注入自定义代理 Transport
//
// 用于在需要代理的环境中（如中国访问 Telegram API）注入配置好的 Transport。
// 传入 nil 等价于直连。
func WithProxyTransport(t *http.Transport) ClientOption {
	return func(c *BaseClient) {
		if t != nil {
			c.HTTPClient.Transport = t
		}
	}
}

// BaseClient 跨渠道共享的 HTTP 客户端封装
//
// 复用项目既有 httpclient 模式（如 internal/pkg/utils/httpclient 不可见时独立维护）：
//   - Timeout 默认 30s，可由 WithTimeout 覆盖
//   - HTTPClient 复用同一实例以复用连接池（避免每次新建 transport）
//   - DoJSON 统一 JSON 编解码 + 状态码校验透传业务侧
//
// 子包通过嵌入 BaseClient 获得 DoJSON 能力：
//
//	type Client struct {
//	    core.BaseClient
//	    token string
//	}
type BaseClient struct {
	HTTPClient *http.Client
	Timeout    time.Duration
	BaseURL    string
}

// NewBaseClient 创建 BaseClient
func NewBaseClient(opts ...ClientOption) BaseClient {
	bc := BaseClient{
		HTTPClient: &http.Client{
			Timeout: HTTPTimeoutEffective(),
			Transport: &http.Transport{
				Proxy:                 http.ProxyFromEnvironment,
				MaxIdleConns:          100,
				MaxIdleConnsPerHost:   10,
				IdleConnTimeout:       90 * time.Second,
				DisableCompression:    false,
				DisableKeepAlives:     false,
				TLSHandshakeTimeout:   10 * time.Second,
				ResponseHeaderTimeout: 30 * time.Second,
				DialContext: (&net.Dialer{
					Timeout:   10 * time.Second,
					KeepAlive: 30 * time.Second,
				}).DialContext,
			},
		},
		Timeout: HTTPTimeoutEffective(),
	}
	for _, opt := range opts {
		opt(&bc)
	}
	if bc.HTTPClient.Timeout == 0 {
		bc.HTTPClient.Timeout = bc.Timeout
	}
	return bc
}

// DoJSON 发送 JSON 请求并读取响应
//
// 返回：响应体（已读完整 body，可由调用方丢弃），HTTP 状态码，错误
//   - 网络/IO 错误返回 error
//   - 业务侧 HTTP 4xx/5xx 仍返回 body 和 status，由调用方决定如何处理（典型场景：WA Cloud 200/201 为成功，其他为业务失败）
//   - body io.ReadCloser 由本方法负责关闭
func (c *BaseClient) DoJSON(ctx context.Context, method, url string, body io.Reader, headers map[string]string) ([]byte, int, error) {
	if c.HTTPClient == nil {
		return nil, 0, fmt.Errorf("core: HTTPClient not initialized")
	}
	req, err := http.NewRequestWithContext(ctx, method, url, body)
	if err != nil {
		return nil, 0, fmt.Errorf("core: new request: %w", RedactError(err, url))
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	if body != nil && req.Header.Get("Content-Type") == "" {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := c.HTTPClient.Do(req)
	if err != nil {
		return nil, 0, fmt.Errorf("core: do request: %w", RedactError(err, url))
	}
	defer func() { _ = resp.Body.Close() }()
	respBody, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, resp.StatusCode, fmt.Errorf("core: read body: %w", RedactError(err, url))
	}
	return respBody, resp.StatusCode, nil
}

// DoJSONBytes 便捷方法：把 []body 包装为 bytes.NewReader
func (c *BaseClient) DoJSONBytes(ctx context.Context, method, url string, body []byte, headers map[string]string) ([]byte, int, error) {
	return c.DoJSON(ctx, method, url, bytes.NewReader(body), headers)
}

// 错误脱敏：渠道客户端的网络错误（*url.Error）会把完整请求 URL 写进 Error()。
// Telegram 把长期 bot token 放在 path（/bot<token>/<method>），企业微信把
// access_token 放在 query；这些错误被 service 层 logger 以 %v 落盘，等于把凭证
// 写进日志集中存储。根因边界收在 DoJSON：任何渠道的网络错误离开本包前都先脱敏。
const (
	// redactedMarker 文本中的秘密替换标记。
	redactedMarker = "<redacted>"
	// redactedURLValue 替换进 URL 的值：只含字母，避免 url.String() 再转义。
	redactedURLValue = "REDACTED"
)

// sensitiveQueryKeys URL query 中按参数名判定的凭证键（小写）。
// 命中的值一律替换为 REDACTED，键名保留——日志仍能看出是哪条腿失败。
var sensitiveQueryKeys = map[string]struct{}{
	"access_token":     {},
	"bot_token":        {},
	"token":            {},
	"secret":           {},
	"client_secret":    {},
	"app_secret":       {},
	"api_key":          {},
	"apikey":           {},
	"key":              {},
	"password":         {},
	"passwd":           {},
	"signature":        {},
	"sig":              {},
	"auth":             {},
	"authorization":    {},
	"ticket":           {},
	"session_key":      {},
	"encodingaeskey":   {},
	"encoding_aes_key": {},
}

var (
	// tgBotTokenInText 匹配 URL path 里的 Telegram 凭证段 /bot<botID>:<secret>，
	// 以及文件下载腿的 /file/bot<botID>:<secret>。
	tgBotTokenInText = regexp.MustCompile(`(?i)/(file/)?bot[0-9][A-Za-z0-9_-]*:[^/\s"'?#]+`)
	// tgOpaqueBotTokenInText 兜底匹配无冒号的 opaque bot token（自建网关/测试桩）。
	// 阈值 20 是为了不误伤 /botbuilder、/bottom 这类普通 path。
	tgOpaqueBotTokenInText = regexp.MustCompile(`(?i)/(file/)?bot[A-Za-z0-9_-]{20,}`)
	// tgBareTokenInText 匹配脱离 URL 单独出现的 Telegram token（<botID>:<secret>）。
	// 底层 net error 或被上游重新格式化的错误可能只剩 token 本身，此时 URL 规则够不到。
	tgBareTokenInText = regexp.MustCompile(`\b[0-9]{5,}:[A-Za-z0-9_-]{20,}`)
	// querySecretInText 把 query 中凭证参数的值抹掉（键名保留）。
	querySecretInText = compileQuerySecretPattern()
)

// compileQuerySecretPattern 从 sensitiveQueryKeys 生成 query 脱敏正则，避免键名单两份漂移。
func compileQuerySecretPattern() *regexp.Regexp {
	keys := make([]string, 0, len(sensitiveQueryKeys))
	for k := range sensitiveQueryKeys {
		keys = append(keys, regexp.QuoteMeta(k))
	}
	sort.Strings(keys)
	return regexp.MustCompile(`(?i)([?&](?:` + strings.Join(keys, "|") + `)=)[^&\s"'#]*`)
}

// RedactURL 返回脱敏后的 URL：保留 scheme/host/path 结构与非敏感 query，
// 只把 path 里的 bot token 段、敏感 query 值和 userinfo 口令替换掉。
// 无法解析的 URL 走文本兜底；没有可脱敏内容时原样返回（调用方可据此判断是否改动）。
func RedactURL(raw string) string {
	if raw == "" {
		return ""
	}
	u, err := neturl.Parse(raw)
	if err != nil {
		return RedactText(raw)
	}
	changed := false
	if u.User != nil {
		if _, hasPassword := u.User.Password(); hasPassword {
			u.User = neturl.UserPassword(u.User.Username(), redactedURLValue)
			changed = true
		}
	}
	if u.Path != "" {
		segs := strings.Split(u.Path, "/")
		pathChanged := false
		for i, seg := range segs {
			if isSecretPathSegment(seg) {
				segs[i] = "bot" + redactedURLValue
				pathChanged = true
			}
		}
		if pathChanged {
			u.Path = strings.Join(segs, "/")
			// RawPath 是解析时保留的原始转义形态；不清掉会让 String() 继续吐旧值。
			u.RawPath = ""
			changed = true
		}
	}
	if u.RawQuery != "" {
		if q := redactRawQuery(u.RawQuery); q != u.RawQuery {
			u.RawQuery = q
			changed = true
		}
	}
	if !changed {
		return raw
	}
	return u.String()
}

// RedactText 从任意文本（错误串/日志消息）里抹掉凭证：URL path 中的 bot token 与
// 敏感 query 值。用于调用方只拿到格式化后的错误串、没有原始 URL 的场景。
func RedactText(s string) string {
	if s == "" {
		return ""
	}
	out := tgBotTokenInText.ReplaceAllString(s, "/${1}bot"+redactedURLValue)
	out = tgOpaqueBotTokenInText.ReplaceAllString(out, "/${1}bot"+redactedURLValue)
	out = tgBareTokenInText.ReplaceAllString(out, redactedMarker)
	out = querySecretInText.ReplaceAllString(out, "${1}"+redactedURLValue)
	return out
}

// RedactError 返回脱敏后的错误；nil 原样返回。
//
// rawURLs 是调用方已知的请求 URL（可传 0 个，此时仅做文本级脱敏）。
// 无可脱敏内容时返回原 error（保持指针/链路不变）；需要包装时 Unwrap 原错误，
// errors.Is / errors.As 分类不受影响。
func RedactError(err error, rawURLs ...string) error {
	if err == nil {
		return nil
	}
	msg := err.Error()
	out := msg
	for _, raw := range rawURLs {
		out = redactURLInMessage(out, raw)
	}
	var ue *neturl.Error
	if errors.As(err, &ue) && ue.URL != "" {
		out = redactURLInMessage(out, ue.URL)
	}
	out = RedactText(out)
	if out == msg {
		return err
	}
	return &redactedError{msg: out, err: err}
}

// redactedError 文本已脱敏、但保留错误链的包装（Unwrap）。
type redactedError struct {
	msg string
	err error
}

func (e *redactedError) Error() string { return e.msg }
func (e *redactedError) Unwrap() error { return e.err }

// redactURLInMessage 在错误串里替换 URL 的原始/规范形态，并兜底替换凭证原文
// （少数错误只带 secret，不带完整 URL）。
func redactURLInMessage(msg, rawURL string) string {
	if rawURL == "" {
		return msg
	}
	if redacted := RedactURL(rawURL); redacted != rawURL {
		msg = strings.ReplaceAll(msg, rawURL, redacted)
	}
	// *url.Error 记录的是解析后的规范形态，入参可能有转义差异。
	if u, err := neturl.Parse(rawURL); err == nil {
		if norm := u.String(); norm != rawURL {
			if redacted := RedactURL(norm); redacted != norm {
				msg = strings.ReplaceAll(msg, norm, redacted)
			}
		}
	}
	for _, secret := range urlSecrets(rawURL) {
		// 太短的 secret 全量替换会误伤普通文本；URL 与 query 正则已覆盖主要路径。
		if len(secret) >= 8 {
			msg = strings.ReplaceAll(msg, secret, redactedMarker)
		}
	}
	return msg
}

// urlSecrets 抽出 URL 中携带的凭证原文（path token、query 值、userinfo 口令）。
func urlSecrets(rawURL string) []string {
	u, err := neturl.Parse(rawURL)
	if err != nil {
		return nil
	}
	secrets := make([]string, 0, 4)
	if u.User != nil {
		if pass, ok := u.User.Password(); ok && pass != "" {
			secrets = append(secrets, pass)
		}
	}
	for _, seg := range strings.Split(u.Path, "/") {
		if !isSecretPathSegment(seg) {
			continue
		}
		secrets = append(secrets, seg, seg[3:]) // 整段与去掉 "bot" 前缀的 token 原文
	}
	for key, values := range u.Query() {
		if _, hit := sensitiveQueryKeys[strings.ToLower(key)]; !hit {
			continue
		}
		secrets = append(secrets, values...)
	}
	for _, pair := range strings.Split(u.RawQuery, "&") {
		key, value, ok := strings.Cut(pair, "=")
		if !ok || value == "" {
			continue
		}
		if _, hit := sensitiveQueryKeys[strings.ToLower(key)]; hit {
			secrets = append(secrets, value) // 未解码形态（可能含 %XX）
		}
	}
	return secrets
}

// isSecretPathSegment 判断单个 path 段是否是凭证。
//
// Telegram 官方 token 形如 123456789:AAH…（必有冒号）；少数自建网关/测试桩用
// 无冒号 opaque 串，只在足够长且含数字/下划线/横线时判定，避免误伤普通单词路径。
func isSecretPathSegment(seg string) bool {
	if len(seg) < 4 || !strings.HasPrefix(strings.ToLower(seg), "bot") {
		return false
	}
	rest := seg[3:]
	if rest == "" {
		return false
	}
	if strings.Contains(rest, ":") {
		return true
	}
	return len(rest) >= 20 && strings.ContainsAny(rest, "0123456789_-")
}

// redactRawQuery 只替换敏感键的值，保留其余参数与顺序，便于诊断。
func redactRawQuery(rawQuery string) string {
	parts := strings.Split(rawQuery, "&")
	changed := false
	for i, part := range parts {
		key, _, hasValue := strings.Cut(part, "=")
		if !hasValue {
			continue
		}
		decoded, err := neturl.QueryUnescape(key)
		if err != nil {
			decoded = key
		}
		if _, hit := sensitiveQueryKeys[strings.ToLower(decoded)]; !hit {
			continue
		}
		parts[i] = key + "=" + redactedURLValue
		changed = true
	}
	if !changed {
		return rawQuery
	}
	return strings.Join(parts, "&")
}

// SecureEqual 常量时间字符串比较（防时序攻击）
//
// 使用 crypto/subtle 实现。空字符串与任何非空字符串比较均返回 false。
// 适用于：webhook secret / signature / verify_token 等敏感字段比较。
func SecureEqual(a, b string) bool {
	if a == "" || b == "" {
		return a == b
	}
	return subtle.ConstantTimeCompare([]byte(a), []byte(b)) == 1
}

// InboundMessage 归一化入站消息（跨渠道统一结构）
//
// 由各渠道子包的 ToInbound() 方法产出，service 层无差别消费。
// 字段命名遵循：Platform / AccountID / MessageID / ConversationID / SenderID / SenderName /
// Content / MsgType / IsGroup / GroupID / GroupName / Timestamp。
type InboundMessage struct {
	GroupCode      string
	AccountID      string
	MessageID      string
	ConversationID string
	SenderID       string
	SenderName     string
	Content        string
	MsgType        string
	IsGroup        bool
	GroupID        string
	GroupName      string
	Timestamp      int64
	// EventType 事件类型（specs/024 T205）；空串由中台归一为 message.received。
	// 渠道把「不是一条新消息」的平台事件（编辑/撤回/入群/按钮回调）填成对应类型，
	// 中台据此分流：不落 message_hub、不计未读、不触发 AI。
	EventType string
	// Extra 渠道特有字段（inbound 语义）：interaction_id / action / platform_msg_id 等。
	// 只由渠道填，中台读取；与业务无关的字段不要塞进来。
	Extra map[string]any
}

// IngressHandler 渠道入站消息中台接口。
// 由 service.InboxIngressService 经适配器实现（避免 channelbot 反向依赖 service 层，
// 适配器把 (*InboxIngressResult, error) 收敛为 error，并对 message_hub 唯一冲突做幂等容忍）。
//
// 渠道适配器解析完原始 webhook 后，构造 model.MessageEvent 并调用本接口，
// 由中台统一完成：标准化 → 人工锁判定 → AI 串行锁 → 落库 message_hub → 触发 AgentRuntime。
type IngressHandler interface {
	HandleIngressMessage(ctx context.Context, event *model.MessageEvent) error
}

// InteractionAnswerer 可交互卡片的即时答复能力（specs/024 T210）。
//
// 平台差异只在这里：Telegram 是 answerCallbackQuery，企微/飞书是回执事件。
// Service 层按接口断言调用，不认识具体渠道类型；未实现该接口的渠道退化为
// 「空 ack + 审计」——点击仍被记录，只是客户看不到平台级 toast。
type InteractionAnswerer interface {
	AnswerInteraction(ctx context.Context, interactionID, text string, showAlert bool) error
}

// ToMessageEvent 把归一化入站消息转换为消息中台的 MessageEvent。
// accountID 由调用方（webhook 层）填充；EventID/SessionID 缺失时由中台 NormalizeEvent 补齐。
// 渠道特有字段（如 TG update_id 幂等键、WA 非文本内容映射）由各渠道 Ingress 方法在调用前覆写。
func (m InboundMessage) ToMessageEvent(accountID string) *model.MessageEvent {
	event := &model.MessageEvent{
		EventID:        m.MessageID,
		GroupCode:      m.GroupCode,
		SenderID:       m.SenderID,
		SenderName:     m.SenderName,
		ReceiverID:     accountID,
		ConversationID: m.ConversationID,
		MsgType:        m.MsgType,
		Content:        m.Content,
		IsGroup:        m.IsGroup,
		GroupID:        m.GroupID,
		EventType:      m.EventType,
		Extra: map[string]any{
			"account_id":     accountID,
			"channel_msg_id": m.MessageID,
			"group_name":     m.GroupName,
		},
	}
	// 渠道特有字段后写：同名字段以渠道为准（例如 TG 的 interaction_id）。
	for k, v := range m.Extra {
		event.Extra[k] = v
	}
	if m.Timestamp != 0 {
		event.Timestamp = time.Unix(m.Timestamp, 0)
	}
	if m.ConversationID != "" {
		event.SessionID = m.GroupCode + ":" + m.ConversationID
	}
	return event
}

// TemplateComponent WhatsApp 模板消息组件
//
// 文档参考：https://developers.facebook.com/docs/whatsapp/cloud-api/reference/messages#template
// 业务侧只关心 parameters（header/body/button 子段），结构化封装以便序列化。
type TemplateComponent struct {
	Type       string              `json:"type"`
	Parameters []TemplateParameter `json:"parameters"`
	SubType    string              `json:"sub_type,omitempty"`
	Index      string              `json:"index,omitempty"`
}

// TemplateParameter 模板参数
type TemplateParameter struct {
	Type     string         `json:"type"`
	Text     string         `json:"text,omitempty"`
	Currency *TemplateMoney `json:"currency,omitempty"`
	DateTime *TemplateTime  `json:"date_time,omitempty"`
	Image    *TemplateMedia `json:"image,omitempty"`
}

// TemplateMoney 货币参数
type TemplateMoney struct {
	FallbackValue string `json:"fallback_value"`
	Code          string `json:"code"`
	Amount1000    int64  `json:"amount_1000"`
}

// TemplateTime 时间参数
type TemplateTime struct {
	FallbackValue string `json:"fallback_value"`
}

// TemplateMedia 媒体参数
type TemplateMedia struct {
	Link string `json:"link,omitempty"`
	ID   string `json:"id,omitempty"`
}
