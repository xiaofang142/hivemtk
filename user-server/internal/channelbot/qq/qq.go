package qq

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"path"
	"strconv"
	"strings"
	"sync"
	"time"

	"hivemtk-user/internal/channelbot/core"
	"hivemtk-user/internal/model"
)

const (
	defaultAPIBase   = "https://api.bot.qq.com"
	defaultSandbox   = "https://sandbox.api.sgroup.qq.com"
	QQMessageMaxLen  = 2000
	qqTokenRefreshLe = 300 * time.Second
)

var qqMessageMaxLenProvider func() int

var errMessageNotSubmitted = errors.New("qq message not submitted")

func SetQQMessageMaxLenProvider(fn func() int) {
	if fn != nil {
		qqMessageMaxLenProvider = fn
	}
}

func QQMessageMaxLenEffective() int {
	if qqMessageMaxLenProvider != nil {
		if v := qqMessageMaxLenProvider(); v > 0 {
			return v
		}
	}
	return QQMessageMaxLen
}

func ProbeQQMessageMaxLen() int { return QQMessageMaxLenEffective() }

type Client struct {
	core.BaseClient
	appID     string
	appSecret string
	apiBase   string

	mu          sync.Mutex
	accessToken string
	tokenExpAt  time.Time
}

func NewClient(appID, appSecret string, opts ...core.ClientOption) *Client {
	c := &Client{appID: appID, appSecret: appSecret, apiBase: defaultAPIBase}
	c.BaseClient = core.NewBaseClient(opts...)
	if c.BaseURL != "" {
		c.apiBase = c.BaseURL
	}
	return c
}

func WithSandbox(c *Client) { c.apiBase = defaultSandbox }

type tokenResp struct {
	AccessToken string          `json:"access_token"`
	ExpiresIn   json.RawMessage `json:"expires_in"`
	Code        int             `json:"code"`
	Message     string          `json:"message"`
}

func (t *tokenResp) expiresInSeconds() int {
	if len(t.ExpiresIn) == 0 {
		return 0
	}
	raw := strings.TrimSpace(string(t.ExpiresIn))
	if n, err := strconv.Atoi(raw); err == nil {
		return n
	}
	var f float64
	if err := json.Unmarshal(t.ExpiresIn, &f); err == nil && f > 0 {
		return int(f)
	}
	return 0
}

func (c *Client) GetAccessToken(ctx context.Context) (string, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.accessToken != "" && time.Now().Before(c.tokenExpAt.Add(-qqTokenRefreshLe)) {
		return c.accessToken, nil
	}
	payload, err := json.Marshal(map[string]string{"appId": c.appID, "clientSecret": c.appSecret})
	if err != nil {
		return "", fmt.Errorf("qq token marshal: %w", err)
	}
	url := c.apiBase + "/app/getAppAccessToken"
	body, status, err := c.DoJSON(ctx, "POST", url, bytes.NewReader(payload), map[string]string{"Content-Type": "application/json"})
	if err != nil {
		return "", fmt.Errorf("qq token request: %w", err)
	}
	var tr tokenResp
	if err := json.Unmarshal(body, &tr); err != nil {
		return "", fmt.Errorf("qq token parse (status %d): %w", status, err)
	}
	if tr.AccessToken == "" {
		return "", fmt.Errorf("qq token empty (status %d code=%d msg=%s)", status, tr.Code, tr.Message)
	}
	expire := 7200 * time.Second
	if n := tr.expiresInSeconds(); n > 0 {
		expire = time.Duration(n) * time.Second
	}
	c.accessToken = tr.AccessToken
	c.tokenExpAt = time.Now().Add(expire)
	return c.accessToken, nil
}

func (c *Client) InvalidateToken() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.accessToken = ""
	c.tokenExpAt = time.Time{}
}

func (c *Client) authHeaders(ctx context.Context) (map[string]string, error) {
	token, err := c.GetAccessToken(ctx)
	if err != nil {
		return nil, err
	}
	return map[string]string{
		"Authorization": "QQBot " + token,
		"Content-Type":  "application/json",
	}, nil
}

type SendTarget struct {
	GroupOpenID string
	UserOpenID  string
	MsgID       string
	MsgSeq      int
}

func (t SendTarget) apiPath() string {
	if t.GroupOpenID != "" {
		return "/v2/groups/" + t.GroupOpenID + "/messages"
	}
	return "/v2/users/" + t.UserOpenID + "/messages"
}

func (c *Client) SendMessage(ctx context.Context, target SendTarget, text string) (string, error) {
	result, err := c.SendMessageWithReceipts(ctx, target, text)
	return result.PlatformMsgID, err
}

type MessageReceipt struct {
	ArtifactID    string
	PlatformMsgID string
	Status        string
	Error         string
}

type MessageSendResult struct {
	PlatformMsgID string
	Receipts      []MessageReceipt
	Partial       bool
	Unknown       bool
}

func (c *Client) SendMessageWithReceipts(ctx context.Context, target SendTarget, text string) (MessageSendResult, error) {
	result := MessageSendResult{}
	if target.GroupOpenID == "" && target.UserOpenID == "" {
		return result, errors.New("qq send: empty target")
	}
	chunks := splitQQMessage(text, QQMessageMaxLenEffective())
	if len(chunks) == 0 {
		return result, errors.New("qq send: empty text")
	}
	for i, chunk := range chunks {
		artifactID := "text"
		if len(chunks) > 1 {
			artifactID = fmt.Sprintf("text:%d", i+1)
		}
		seq := target.MsgSeq
		if target.MsgID == "" {
			seq = 1 + int(time.Now().UnixNano()%1000)
		} else {
			seq += i
		}
		msgID, err := c.sendSingle(ctx, target, chunk, seq)
		msgID = strings.TrimSpace(msgID)
		if err == nil && msgID == "" {
			err = errors.New("qq send: response has no native message id")
		}
		if err != nil {
			status := "unknown"
			var apiErr *core.APIError
			if errors.Is(err, errMessageNotSubmitted) || (errors.As(err, &apiErr) && ((apiErr.StatusCode >= 400 && apiErr.StatusCode < 500 && apiErr.StatusCode != 408 && apiErr.StatusCode != 409) || (apiErr.StatusCode >= 200 && apiErr.StatusCode < 300 && apiErr.Code != "0"))) {
				status = "failed"
			}
			result.Receipts = append(result.Receipts, MessageReceipt{ArtifactID: artifactID, Status: status, Error: err.Error()})
			result.Partial = result.PlatformMsgID != ""
			result.Unknown = status == "unknown" || result.Partial
			for remaining := i + 1; remaining < len(chunks); remaining++ {
				result.Receipts = append(result.Receipts, MessageReceipt{ArtifactID: fmt.Sprintf("text:%d", remaining+1), Status: "deferred", Error: "not submitted after earlier chunk failure"})
			}
			return result, fmt.Errorf("qq send chunk %d/%d failed: %w", i+1, len(chunks), err)
		}
		if result.PlatformMsgID == "" {
			result.PlatformMsgID = msgID
		}
		result.Receipts = append(result.Receipts, MessageReceipt{ArtifactID: artifactID, PlatformMsgID: msgID, Status: "sent"})
	}
	return result, nil
}

type sendResp struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
	Data    struct {
		MsgID string `json:"msg_id"`
	} `json:"data"`
}

func (c *Client) sendSingle(ctx context.Context, target SendTarget, text string, seq int) (string, error) {
	payload := map[string]any{
		"content":  text,
		"msg_type": 0,
		"msg_seq":  seq,
	}
	if target.MsgID != "" {
		payload["msg_id"] = target.MsgID
	}
	b, err := json.Marshal(payload)
	if err != nil {
		return "", fmt.Errorf("qq send marshal: %w", err)
	}
	headers, err := c.authHeaders(ctx)
	if err != nil {
		return "", fmt.Errorf("%w: %w", errMessageNotSubmitted, err)
	}
	body, status, err := c.DoJSON(ctx, "POST", c.apiBase+target.apiPath(), bytes.NewReader(b), headers)
	if err != nil {
		return "", fmt.Errorf("qq send: %w", err)
	}
	if status == 401 {
		c.InvalidateToken()
		headers, herr := c.authHeaders(ctx)
		if herr != nil {
			return "", herr
		}
		body, status, err = c.DoJSON(ctx, "POST", c.apiBase+target.apiPath(), bytes.NewReader(b), headers)
		if err != nil {
			return "", fmt.Errorf("qq send retry after 401: %w", err)
		}
	}
	var sr sendResp
	if uerr := json.Unmarshal(body, &sr); uerr != nil {
		if status >= 200 && status < 300 {
			return "", fmt.Errorf("qq send non-json response (status %d): %s", status, truncateForLog(body))
		}
		return "", fmt.Errorf("qq send status %d body=%s", status, truncateForLog(body))
	}
	if status < 200 || status >= 300 || sr.Code != 0 {
		return "", &core.APIError{
			Channel:    "qq",
			StatusCode: status,
			Code:       strconv.Itoa(sr.Code),
			Raw:        fmt.Sprintf("qq send status %d code=%d msg=%s body=%s", status, sr.Code, sr.Message, truncateForLog(body)),
		}
	}
	return sr.Data.MsgID, nil
}

func truncateForLog(b []byte) string {
	s := string(b)
	if len(s) > 256 {
		s = s[:256]
	}
	return s
}

func splitQQMessage(text string, limit int) []string {
	if limit <= 0 {
		limit = QQMessageMaxLenEffective()
	}
	text = strings.TrimRight(text, "\n")
	if text == "" {
		return []string{}
	}
	runes := []rune(text)
	if len(runes) <= limit {
		return []string{text}
	}
	var out []string
	for len(runes) > limit {
		split := -1
		for i := limit - 1; i > 0; i-- {
			if runes[i] == '\n' {
				split = i + 1
				break
			}
		}
		if split == -1 {
			for i := limit - 1; i > 0; i-- {
				if runes[i] == '。' || runes[i] == '！' || runes[i] == '？' || runes[i] == '.' || runes[i] == '!' || runes[i] == '?' {
					split = i + 1
					break
				}
			}
		}
		if split == -1 {
			for i := limit - 1; i > 0; i-- {
				if runes[i] == ' ' {
					split = i + 1
					break
				}
			}
		}
		if split <= 0 {
			split = limit
		}
		head := strings.TrimRight(string(runes[:split]), " \n")
		if head == "" {
			head = string(runes[:split])
		}
		out = append(out, head)
		runes = runes[split:]
	}
	if len(runes) > 0 {
		out = append(out, strings.TrimRight(string(runes), " \n"))
	}
	return out
}

func DerivePrivateKey(secret string) ed25519.PrivateKey {
	if secret == "" {
		return nil
	}
	seed := make([]byte, 0, 32)
	for len(seed) < 32 {
		seed = append(seed, []byte(secret)...)
	}
	return ed25519.NewKeyFromSeed(seed[:32])
}

const signatureWindow = 5 * time.Minute

func VerifySignature(secret, sigHex, timestamp string, body []byte) bool {
	return VerifySignatureAt(secret, sigHex, timestamp, body, time.Now())
}

func VerifySignatureAt(secret, sigHex, timestamp string, body []byte, now time.Time) bool {
	if secret == "" || sigHex == "" || timestamp == "" {
		return false
	}
	ts, terr := strconv.ParseInt(strings.TrimSpace(timestamp), 10, 64)
	if terr != nil || ts <= 0 {
		return false
	}
	if now.IsZero() {
		now = time.Now()
	}
	if d := now.Sub(time.Unix(ts, 0)); d > signatureWindow || d < -signatureWindow {
		return false
	}
	sig, err := hex.DecodeString(sigHex)
	if err != nil || len(sig) != ed25519.SignatureSize || sig[ed25519.SignatureSize-1]&224 != 0 {
		return false
	}
	pub, ok := DerivePrivateKey(secret).Public().(ed25519.PublicKey)
	if !ok {
		return false
	}
	msg := append([]byte(timestamp), body...)
	return ed25519.Verify(pub, msg, sig)
}

func GenerateCallbackTestSignature(secret, eventTS, plainToken string) (signature string, err error) {
	priv := DerivePrivateKey(secret)
	if priv == nil {
		return "", errors.New("qq callback verify: empty secret")
	}
	sig := ed25519.Sign(priv, []byte(eventTS+plainToken))
	return hex.EncodeToString(sig), nil
}

const (
	op13PlainTokenMaxLen = 64
	op13EventTSWindow    = 5 * time.Minute
)

func IsValidChallenge(plainToken, eventTS string) bool {
	if plainToken == "" || len(plainToken) > op13PlainTokenMaxLen ||
		strings.ContainsAny(plainToken, "{}[]\"\\ \n\r\t") {
		return false
	}
	ts, err := strconv.ParseInt(eventTS, 10, 64)
	if err != nil || ts <= 0 {
		return false
	}
	diff := time.Since(time.Unix(ts, 0))
	if diff < 0 {
		diff = -diff
	}
	return diff <= op13EventTSWindow
}

const (
	EventGroupAtMessage = "GROUP_AT_MESSAGE_CREATE"
	EventGroupMessage   = "GROUP_MESSAGE_CREATE"
	EventC2CMessage     = "C2C_MESSAGE_CREATE"
)

const CallbackOpVerify = 13

type Event struct {
	ID         string          `json:"id"`
	Op         int             `json:"op"`
	T          string          `json:"t"`
	S          int64           `json:"s"`
	PlainToken string          `json:"plain_token"`
	EventTS    string          `json:"event_ts"`
	D          json.RawMessage `json:"d"`
}

type Attachment struct {
	URL          string `json:"url"`
	Filename     string `json:"filename"`
	Width        int    `json:"width"`
	Height       int    `json:"height"`
	Size         int    `json:"size"`
	ContentType  string `json:"content_type"`
	VoiceWavURL  string `json:"voice_wav_url"`
	AsrReferText string `json:"asr_refer_text"`
}

func (a Attachment) mediaKind() string {
	ct := strings.ToLower(strings.TrimSpace(a.ContentType))
	switch {
	case ct == "voice":
		return kindAudio
	case strings.HasPrefix(ct, "image/"):
		return kindImage
	case strings.HasPrefix(ct, "video/"):
		return kindVideo
	case ct == "file":
		return kindFile
	}
	switch strings.ToLower(path.Ext(strings.SplitN(a.URL, "?", 2)[0])) {
	case ".jpg", ".jpeg", ".png", ".gif", ".bmp", ".webp":
		return kindImage
	case ".mp4", ".mov", ".avi":
		return kindVideo
	case ".amr", ".silk", ".mp3", ".wav", ".ogg":
		return kindAudio
	}
	return kindFile
}

func (a Attachment) placeholder() string {
	switch a.mediaKind() {
	case kindImage:
		return "[图片]"
	case kindVideo:
		return "[视频]"
	case kindAudio:
		return "[语音]"
	default:
		name := strings.TrimSpace(a.Filename)
		if name == "" {
			return "[文件]"
		}
		return "[文件] " + name
	}
}

const (
	kindImage = "image"
	kindVideo = "video"
	kindAudio = "audio"
	kindFile  = "file"
)

func normalizeQQInbound(text string, atts []Attachment) (msgType, content string) {
	if len(atts) == 0 {
		return "text", text
	}
	var b strings.Builder
	b.WriteString(text)
	for _, a := range atts {
		if a.mediaKind() == kindAudio && strings.TrimSpace(a.AsrReferText) != "" {
			if b.Len() > 0 {
				b.WriteByte(' ')
			}
			b.WriteString(strings.TrimSpace(a.AsrReferText))
			continue
		}
		b.WriteString(a.placeholder())
	}
	return atts[0].mediaKind(), b.String()
}

type GroupMessageData struct {
	ID          string `json:"id"`
	GroupOpenID string `json:"group_openid"`
	Content     string `json:"content"`
	Author      struct {
		MemberOpenID string `json:"member_openid"`
	} `json:"author"`
	Timestamp   string       `json:"timestamp"`
	Attachments []Attachment `json:"attachments"`
}

type C2CMessageData struct {
	ID          string       `json:"id"`
	UserOpenID  string       `json:"user_openid"`
	Content     string       `json:"content"`
	Timestamp   string       `json:"timestamp"`
	Attachments []Attachment `json:"attachments"`
}

func ParseEvent(body []byte) (*Event, error) {
	var e Event
	if err := json.Unmarshal(body, &e); err != nil {
		return nil, fmt.Errorf("qq parse event: %w", err)
	}
	return &e, nil
}

func (e *Event) IsCallbackVerify() bool { return e.Op == CallbackOpVerify }

type parsedInbound struct {
	msgID        string
	conversation string
	sender       string
	content      string
	msgType      string
	isGroup      bool
	timestamp    string
	attachments  []Attachment
}

func (e *Event) inbound() *parsedInbound {
	switch e.T {
	case EventGroupAtMessage, EventGroupMessage:
		var d GroupMessageData
		if err := json.Unmarshal(e.D, &d); err != nil {
			return nil
		}
		msgType, content := normalizeQQInbound(d.Content, d.Attachments)
		return &parsedInbound{
			msgID: d.ID, conversation: d.GroupOpenID, sender: d.Author.MemberOpenID,
			content: content, msgType: msgType, isGroup: true,
			timestamp: d.Timestamp, attachments: d.Attachments,
		}
	case EventC2CMessage:
		var d C2CMessageData
		if err := json.Unmarshal(e.D, &d); err != nil {
			return nil
		}
		msgType, content := normalizeQQInbound(d.Content, d.Attachments)
		return &parsedInbound{
			msgID: d.ID, conversation: d.UserOpenID, sender: d.UserOpenID,
			content: content, msgType: msgType, timestamp: d.Timestamp, attachments: d.Attachments,
		}
	default:
		return nil
	}
}

func (e *Event) Attachments() []Attachment {
	if in := e.inbound(); in != nil {
		return in.attachments
	}
	return nil
}

func (e *Event) OfficialMsgID() string {
	if in := e.inbound(); in != nil {
		return in.msgID
	}
	return ""
}

func (e *Event) HubMsgID() string {
	if e.ID != "" {
		return "qq_evt_" + e.ID
	}
	if id := e.OfficialMsgID(); id != "" {
		return "qq_" + id
	}
	return ""
}

func (e *Event) ToInbound(accountID string) *core.InboundMessage {
	in := e.inbound()
	if in == nil {
		switch e.T {
		case "GROUP_ADD_ROBOT", "GROUP_DEL_ROBOT":
			var d struct {
				GroupOpenID    string `json:"group_openid"`
				OpMemberOpenID string `json:"op_member_openid"`
			}
			_ = json.Unmarshal(e.D, &d)
			eventType := model.EventTypeBotInvited
			if e.T == "GROUP_DEL_ROBOT" {
				eventType = model.EventTypeBotRemoved
			}
			return &core.InboundMessage{
				Platform:       "qq",
				AccountID:      accountID,
				MessageID:      e.HubMsgID(),
				ConversationID: d.GroupOpenID,
				SenderID:       d.OpMemberOpenID,
				Content:        "",
				MsgType:        model.MsgTypeText,
				IsGroup:        true,
				GroupID:        d.GroupOpenID,
				EventType:      eventType,
				Extra:          map[string]any{"group_openid": d.GroupOpenID, "op_member_openid": d.OpMemberOpenID},
			}
		}
		return nil
	}
	namespaced := ""
	if in.msgID != "" {
		namespaced = "qq_" + in.msgID
	}
	inbound := core.InboundMessage{
		Platform:       "qq",
		AccountID:      accountID,
		MessageID:      namespaced,
		ConversationID: in.conversation,
		SenderID:       in.sender,
		Content:        in.content,
		MsgType:        in.msgType,
		IsGroup:        in.isGroup,
		Timestamp:      parseQQTimestamp(in.timestamp),
	}
	if in.isGroup {
		inbound.GroupID = in.conversation
	}
	return &inbound
}

func (e *Event) Ingress(ctx context.Context, h core.IngressHandler, accountID string) error {
	if h == nil {
		return nil
	}
	inbound := e.ToInbound(accountID)
	if inbound == nil {
		return nil
	}
	event := inbound.ToMessageEvent(accountID)
	switch e.T {
	case EventGroupAtMessage, EventGroupMessage, EventC2CMessage:
		event.SenderType = "customer"
	case "GROUP_ADD_ROBOT", "GROUP_DEL_ROBOT":
		event.SenderType = "system"
	}
	if event.Extra == nil {
		event.Extra = map[string]any{}
	}
	event.Extra["sender_type"] = event.SenderType
	event.Extra["account_namespace"] = "platform"
	if id := e.HubMsgID(); id != "" {
		event.EventID = id
	}
	if msgID := e.OfficialMsgID(); msgID != "" {
		event.Extra["channel_msg_id"] = msgID
	}
	return h.HandleIngressMessage(ctx, event)
}

func parseQQTimestamp(ts string) int64 {
	if ts == "" {
		return 0
	}
	if t, err := time.Parse(time.RFC3339, ts); err == nil {
		return t.Unix()
	}
	if t, err := time.ParseInLocation("2006-01-02 15:04:05", ts, time.Local); err == nil {
		return t.Unix()
	}
	return 0
}
