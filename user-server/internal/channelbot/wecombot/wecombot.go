// Package wecombot 封装企业微信智能机器人回调：签名校验、AES-CBC 解密、webhook 推送。
//
// 与 wecom 自建应用的区别：智能机器人走独立回调协议（同一套 EncodingAESKey
// 加解密算法，但事件体与推送地址不同）。
package wecombot

import (
	"bytes"
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/base64"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"

	"hivemtk-user/internal/channelbot/core"
	"hivemtk-user/internal/pkg/protocolhash"
	"hivemtk-user/internal/pkg/urlguard"
)

// signatureWindow 回调时间戳的新鲜度窗口（±5 分钟）。
// timestamp 参与 sha1 摘要只保证「未被篡改」，不保证「不是旧的」；
// 捕获到的合法回调若不比对当前时间可以永久重放（企微官方也要求时效校验）。
const signatureWindow = 5 * time.Minute

const weComPaddingBlockSize = 32

// VerifySignature 校验回调签名：sha1(sort(token,timestamp,nonce,encrypt) 拼接)。
// SHA-1 由企微智能机器人回调协议强制规定，非本项目自选；仅在受控封装内使用。
func VerifySignature(token, signature, timestamp, nonce, encrypt string) bool {
	return VerifySignatureAt(token, signature, timestamp, nonce, encrypt, time.Now())
}

// VerifySignatureAt 显式传入「当前时间」的验签入口（测试注入固定时钟用）。
func VerifySignatureAt(token, signature, timestamp, nonce, encrypt string, now time.Time) bool {
	if token == "" || signature == "" || timestamp == "" {
		return false
	}
	ts, err := strconv.ParseInt(strings.TrimSpace(timestamp), 10, 64)
	if err != nil || ts <= 0 {
		return false
	}
	if now.IsZero() {
		now = time.Now()
	}
	if d := now.Sub(time.Unix(ts, 0)); d > signatureWindow || d < -signatureWindow {
		return false
	}
	parts := []string{token, timestamp, nonce, encrypt}
	sort.Strings(parts)
	sum := protocolhash.LegacyProtocolSHA1([]byte(strings.Join(parts, "")))
	return core.SecureEqual(strings.ToLower(signature), hex.EncodeToString(sum[:]))
}

// aesKey 把 43 位 EncodingAESKey 还原为 32 字节密钥。
func aesKey(encodingAESKey string) ([]byte, error) {
	if len(encodingAESKey) != 43 {
		return nil, fmt.Errorf("wecombot: EncodingAESKey 长度必须为 43，实际 %d", len(encodingAESKey))
	}
	raw, err := base64.StdEncoding.DecodeString(encodingAESKey + "=")
	if err != nil {
		return nil, fmt.Errorf("wecombot: EncodingAESKey base64 解码失败: %w", err)
	}
	if len(raw) != 32 {
		return nil, fmt.Errorf("wecombot: AES key 长度必须为 32，实际 %d", len(raw))
	}
	return raw, nil
}

// Decrypt 解密回调密文（AES-256-CBC，PKCS#7）。
//
// 明文结构：16 字节随机 + 4 字节网络序 msg_len + msg + receiveid。
// 本入口不校验 receiveid（保留给只关心明文的离线工具）；webhook 链路必须走
// DecryptWithReceiveID，把密文与「收件方」绑定起来。
func Decrypt(encodingAESKey, ciphertext string) ([]byte, error) {
	return DecryptWithReceiveID(encodingAESKey, "", ciphertext)
}

// DecryptWithReceiveID 解密并校验明文尾部的 receiveid。
//
// WeCom 的语料绑定全靠这段尾部：同一条消息在别的 corp/bot 下是合法密文，但没有
// receiveid 比对就无法证明「这条回调是发给本账号的」。expectedReceiveID 为空表
// 示未配置（跳过校验，由调用方记录告警）；非空且不一致一律报错。
func DecryptWithReceiveID(encodingAESKey, expectedReceiveID, ciphertext string) ([]byte, error) {
	key, err := aesKey(encodingAESKey)
	if err != nil {
		return nil, err
	}
	data, err := base64.StdEncoding.DecodeString(ciphertext)
	if err != nil {
		return nil, fmt.Errorf("wecombot: 密文 base64 解码失败: %w", err)
	}
	if len(data) < aes.BlockSize || len(data)%aes.BlockSize != 0 {
		return nil, fmt.Errorf("wecombot: 密文长度非法 %d", len(data))
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, fmt.Errorf("wecombot: aes.NewCipher: %w", err)
	}
	iv := key[:aes.BlockSize]
	plain := make([]byte, len(data))
	cipher.NewCBCDecrypter(block, iv).CryptBlocks(plain, data)

	plain, err = pkcs7Unpad(plain, weComPaddingBlockSize)
	if err != nil {
		return nil, err
	}
	if len(plain) < 20 {
		return nil, fmt.Errorf("wecombot: 明文太短 %d", len(plain))
	}
	msgLen := int(binary.BigEndian.Uint32(plain[16:20]))
	if msgLen < 0 || 20+msgLen > len(plain) {
		return nil, fmt.Errorf("wecombot: msg_len 越界 %d (plain=%d)", msgLen, len(plain))
	}
	if expectedReceiveID != "" {
		got := string(plain[20+msgLen:])
		if got != expectedReceiveID {
			return nil, fmt.Errorf("wecombot: receiveid 不匹配（got %q, want %q）", got, expectedReceiveID)
		}
	}
	return plain[20 : 20+msgLen], nil
}

// Encrypt 加密（与 Decrypt 互逆，供测试与本地联调构造固定向量）。
func Encrypt(encodingAESKey, receiveID string, msg []byte) (string, error) {
	key, err := aesKey(encodingAESKey)
	if err != nil {
		return "", err
	}
	var buf bytes.Buffer
	iv := make([]byte, 16)
	if _, err := io.ReadFull(rand.Reader, iv); err != nil {
		return "", err
	}
	buf.Write(iv)
	if err := binary.Write(&buf, binary.BigEndian, uint32(len(msg))); err != nil {
		return "", err
	}
	buf.Write(msg)
	buf.WriteString(receiveID)
	plain := pkcs7Pad(buf.Bytes(), weComPaddingBlockSize)
	block, err := aes.NewCipher(key)
	if err != nil {
		return "", err
	}
	out := make([]byte, len(plain))
	cipher.NewCBCEncrypter(block, key[:aes.BlockSize]).CryptBlocks(out, plain)
	return base64.StdEncoding.EncodeToString(out), nil
}

func pkcs7Pad(b []byte, size int) []byte {
	pad := size - len(b)%size
	return append(b, bytes.Repeat([]byte{byte(pad)}, pad)...)
}

func pkcs7Unpad(b []byte, size int) ([]byte, error) {
	if len(b) == 0 || len(b)%size != 0 {
		return nil, fmt.Errorf("wecombot: 明文长度非法 %d", len(b))
	}
	pad := int(b[len(b)-1])
	if pad == 0 || pad > size || pad > len(b) {
		return nil, fmt.Errorf("wecombot: PKCS#7 填充非法 %d", pad)
	}
	for _, c := range b[len(b)-pad:] {
		if int(c) != pad {
			return nil, fmt.Errorf("wecombot: PKCS#7 填充不一致")
		}
	}
	return b[:len(b)-pad], nil
}

// Message 解密后的机器人事件（只取本项目消费的字段）。
type Message struct {
	MsgType string `json:"msgtype"`
	MsgID   string `json:"msgid"`
	ChatID  string `json:"chatid"`
	From    struct {
		UserID string `json:"userid"`
		Name   string `json:"name"`
	} `json:"from"`
	Text *struct {
		Content string `json:"content"`
	} `json:"text,omitempty"`
	Image *struct {
		MediaID string `json:"media_id"`
	} `json:"image,omitempty"`
	Markdown *struct {
		Content string `json:"content"`
	} `json:"markdown,omitempty"`
	Event *struct {
		EventType         string `json:"eventtype"`
		TemplateCardEvent struct {
			EventKey string `json:"event_key"`
			TaskID   string `json:"task_id"`
		} `json:"template_card_event"`
	} `json:"event,omitempty"`
	CreateTime int64 `json:"create_time"`
}

// ParseMessage 解析解密后的 JSON。
func ParseMessage(plain []byte) (*Message, error) {
	var m Message
	if err := json.Unmarshal(plain, &m); err != nil {
		return nil, fmt.Errorf("wecombot parse message: %w", err)
	}
	return &m, nil
}

// Client 智能机器人推送客户端（webhook 地址按账号配置）。
type Client struct {
	core.BaseClient
}

func NewClient(opts ...core.ClientOption) *Client {
	return &Client{BaseClient: core.NewBaseClient(opts...)}
}

// wecombotPushHost 群机器人推送的唯一官方域名。
// webhook_url 建在租户可写的账号行上，不加白名单就等于把 user-server 变成
// 任意内网地址的 POST 代理（127.0.0.1 / 169.254.169.254 / 内网管理端点）。
const wecombotPushHost = "qyapi.weixin.qq.com"

// 以下两个变量是测试接缝：生产默认走 https + 官方域名白名单 + 拨号期复校，
// 测试替换为放行以对接 httptest 假平台。默认值即安全姿态，替换必须显式发生。
var (
	pushURLValidator     = validatePushURL
	pushTransportFactory = func() http.RoundTripper { return urlguard.GuardedTransport() }
)

// validatePushURL 推送地址的配置期校验：https + 官方域名 + 解析结果不得是内网/保留地址。
// 运行期还有 pushTransportFactory 的拨号期复校兜底（DNS rebinding / 重定向）。
func validatePushURL(raw string) error {
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" {
		return fmt.Errorf("wecombot: webhook 地址非法: %q", raw)
	}
	if u.Scheme != "https" {
		return fmt.Errorf("wecombot: webhook 地址必须为 https，实际 %q", u.Scheme)
	}
	if !strings.EqualFold(u.Hostname(), wecombotPushHost) {
		return fmt.Errorf("wecombot: webhook 主机 %q 不在白名单 %q", u.Hostname(), wecombotPushHost)
	}
	if err := urlguard.CheckHost(u.Host); err != nil {
		return fmt.Errorf("wecombot: webhook 目标不可达/指向内网: %w", err)
	}
	return nil
}

// maxPushResponse 推送响应体上限：企微成功/失败响应只有几百字节，
// 不设上限时一个畸形代理就能让每次推送分配整页 body。
const maxPushResponse = 1 << 20

// PushMessage 向机器人 webhook 推送消息。msgType 支持 markdown / text。
//
// SSRF 闸门与营销流 webhook 动作同口径（urlguard 单一事实源）：
//   - 配置期：https + 官方域名白名单 + DNS 解析结果公网校验
//   - 运行期：拨号期 Control 复校（防 rebinding），并拒绝任何重定向
func (c *Client) PushMessage(ctx context.Context, webhookURL, msgType, content string) error {
	if webhookURL == "" {
		return fmt.Errorf("wecombot: webhook 地址为空")
	}
	if err := pushURLValidator(webhookURL); err != nil {
		return err
	}
	if msgType == "" {
		msgType = "markdown"
	}
	payload := map[string]any{"msgtype": msgType, msgType: map[string]any{"content": content}}
	body, _ := json.Marshal(payload)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, webhookURL, bytes.NewReader(body))
	if err != nil {
		return fmt.Errorf("wecombot: new request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	client := &http.Client{
		Timeout:   core.HTTPTimeoutEffective(),
		Transport: pushTransportFactory(),
		// 重定向后的地址没有经过配置期校验；直接返回原响应即视为失败。
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer func() { _ = resp.Body.Close() }()
	status := resp.StatusCode
	raw, err := io.ReadAll(io.LimitReader(resp.Body, maxPushResponse+1))
	if err != nil {
		return fmt.Errorf("wecombot push read: %w (status=%d)", err, status)
	}
	if int64(len(raw)) > maxPushResponse {
		return fmt.Errorf("wecombot push: 响应体超过 %d 字节 (status=%d)", maxPushResponse, status)
	}
	var r struct {
		ErrCode int    `json:"errcode"`
		ErrMsg  string `json:"errmsg"`
	}
	if err := json.Unmarshal(raw, &r); err != nil {
		return fmt.Errorf("wecombot push decode: %w (status=%d)", err, status)
	}
	if r.ErrCode != 0 {
		return &core.APIError{Channel: "wecombot", StatusCode: status, Code: fmt.Sprint(r.ErrCode),
			Raw: fmt.Sprintf("wecombot push: errcode=%d errmsg=%s", r.ErrCode, r.ErrMsg)}
	}
	return nil
}
