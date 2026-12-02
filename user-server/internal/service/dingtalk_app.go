package service

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/hmac"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"hivemtk-user/internal/pkg/utils/logger"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/repository"
)

type DingTalkAppService struct {
	repo       repository.DingTalkAppRepository
	webhookSvc *WebhookService
	hubRepo    *repository.MessageHubRepository
}

func NewDingTalkAppService(webhookSvc *WebhookService) *DingTalkAppService {
	return &DingTalkAppService{
		repo:       repository.NewDingTalkAppRepositoryDefault(),
		webhookSvc: webhookSvc,
		hubRepo:    repository.NewMessageHubRepository(),
	}
}

func (s *DingTalkAppService) CreateAccount(ctx context.Context, acc *model.DingTalkAppAccount) error {
	return s.repo.Create(ctx, acc)
}

func (s *DingTalkAppService) GetAccount(ctx context.Context, id uint) (*model.DingTalkAppAccount, error) {
	return s.repo.FindByID(ctx, id)
}

func (s *DingTalkAppService) UpdateAccount(ctx context.Context, acc *model.DingTalkAppAccount) error {
	return s.repo.Update(ctx, acc)
}

func (s *DingTalkAppService) ListAccounts(ctx context.Context) ([]model.DingTalkAppAccount, error) {
	return s.repo.ListAll(ctx)
}

func (s *DingTalkAppService) DeleteAccount(ctx context.Context, id uint) error {
	return s.repo.DeleteByID(ctx, id)
}

func (s *DingTalkAppService) VerifyCallback(ctx context.Context, accountID uint, signature, timestamp, nonce, echostr string) (string, error) {
	acc, err := s.GetAccount(ctx, accountID)
	if err != nil {
		return "", errors.New("account not found")
	}
	if acc.Token == "" {
		return "", errors.New("callback token not configured")
	}

	mac := hmac.New(sha256.New, []byte(acc.Token))
	mac.Write([]byte(timestamp + "\n" + nonce))
	expect := base64.StdEncoding.EncodeToString(mac.Sum(nil))
	if subtle.ConstantTimeCompare([]byte(expect), []byte(signature)) != 1 {
		return "", errors.New("signature verify failed")
	}
	if acc.AESKey == "" {
		return echostr, nil
	}
	plain, err := dingTalkDecrypt(acc.AESKey, echostr)
	if err != nil {
		return "", fmt.Errorf("decrypt echostr: %w", err)
	}
	return plain, nil
}

const dingTalkRobotCallbackWindow = time.Hour

func (s *DingTalkAppService) ReceiveMessage(ctx context.Context, accountID uint, raw []byte, query, headers map[string]string) error {
	acc, err := s.GetAccount(ctx, accountID)
	if err != nil {
		return errors.New("account not found")
	}
	if !acc.InboundEnabled {
		return errors.New("inbound not enabled")
	}
	var env struct {
		Encrypt string `json:"encrypt"`
	}
	if err := json.Unmarshal(raw, &env); err != nil {
		return fmt.Errorf("parse envelope: %w", err)
	}
	payload := raw
	if env.Encrypt != "" {
		if err := verifyDingTalkEventSignature(acc.Token, env.Encrypt, query); err != nil {
			return err
		}
		plain, derr := dingTalkDecrypt(acc.AESKey, env.Encrypt)
		if derr != nil {
			return fmt.Errorf("decrypt message: %w", derr)
		}
		payload = []byte(plain)
	} else if err := verifyDingTalkRobotSign(acc.AppSecret, headers); err != nil {
		return err
	}
	var msg dingTalkInboundMessage
	if err := json.Unmarshal(payload, &msg); err != nil {
		return fmt.Errorf("parse message: %w", err)
	}
	msgType, content, downloadCodes := dingTalkInboundBody(msg.MsgType, &msg.Content, msg.Text.Content)

	sender := msg.SenderStaffID
	if sender == "" {
		sender = msg.SenderID
	}
	if sender == "" {
		sender = msg.ConversationID
	}
	agent := acc.AIAgentID
	if agent == "" {
		agent = "sales_engine"
	}
	isGroup := msg.ConversationType == "2"
	event := &model.MessageEvent{
		EventID:        fmt.Sprintf("dt-%d-%s", accountID, dingTalkDedupKey(payload, msg.MsgID)),
		SessionID:      fmt.Sprintf("dt-%d-%s", accountID, msg.ConversationID),
		Channel:        model.ChannelDingTalk,
		SenderID:       sender,
		SenderName:     msg.SenderNick,
		SenderType:     "customer",
		MsgType:        msgType,
		Content:        content,
		ConversationID: msg.ConversationID,
		IsGroup:        isGroup,
		Timestamp:      dingTalkMessageTime(msg.CreateAt),
		AIAgent:        agent,
		Extra: map[string]any{
			"account_id":                 fmt.Sprintf("%d", accountID),
			"sender_type":                "customer",
			"channel_msg_id":             msg.MsgID,
			"session_webhook":            msg.SessionWebhook,
			"session_webhook_expired_at": msg.SessionWebhookExpiredTime,
			"conversation_type":          string(msg.ConversationType),
		},
	}
	if isGroup {
		event.GroupID = msg.ConversationID
		if msg.ConversationTitle != "" {
			event.Extra["group_name"] = msg.ConversationTitle
		}
	}
	if msg.IsAdmin.Set {
		event.Extra["is_admin"] = msg.IsAdmin.Val
	}
	if msg.IsInAtList.Set {
		event.Extra["is_in_at_list"] = msg.IsInAtList.Val
	}
	if msg.RobotCode != "" {
		event.Extra["robot_code"] = msg.RobotCode
	}
	if len(downloadCodes) > 0 {
		event.Extra["media_download_code"] = downloadCodes[0]
	}
	if msg.Content.FileName != "" {
		event.Extra["file_name"] = msg.Content.FileName
	}
	if msg.Content.Duration > 0 {
		event.Extra["media_duration"] = strconv.FormatInt(int64(msg.Content.Duration), 10)
	}
	if s.webhookSvc == nil {
		return errors.New("webhook service not configured")
	}

	if err := s.webhookSvc.ingressHandler(ctx).HandleIngressMessage(ctx, event); err != nil {
		logger.Errorf("[dingtalk] 入站消息处理失败 accountID=%d eventID=%s: %v", accountID, event.EventID, err)
		return err
	}
	if len(downloadCodes) > 0 {
		s.persistDingTalkMediaAsync(ctx, accountID, event.EventID, event.ConversationID,
			acc.AppKey, acc.AppSecret, msg.RobotCode, downloadCodes, msg.Content.FileName)
	}
	return nil
}

type dingTalkInboundMessage struct {
	MsgType        string          `json:"msgtype"`
	SenderID       string          `json:"senderId"`
	SenderStaffID  string          `json:"senderStaffId"`
	SenderNick     string          `json:"senderNick"`
	ConversationID string          `json:"conversationId"`
	MsgID          string          `json:"msgId"`
	CreateAt       dingTalkFlexInt `json:"createAt"`

	SessionWebhook            string `json:"sessionWebhook"`
	SessionWebhookExpiredTime int64  `json:"sessionWebhookExpiredTime"`
	RobotCode                 string `json:"robotCode"`

	ConversationType  dingTalkFlexString     `json:"conversationType"`
	ConversationTitle string                 `json:"conversationTitle"`
	IsAdmin           dingTalkFlexBool       `json:"isAdmin"`
	IsInAtList        dingTalkFlexBool       `json:"isInAtList"`
	Content           dingTalkInboundContent `json:"content"`
	Text              struct {
		Content string `json:"content"`
	} `json:"text"`
}

type dingTalkFlexInt int64

func (f *dingTalkFlexInt) UnmarshalJSON(b []byte) error {
	s := strings.Trim(string(b), `"`)
	if s == "" || s == "null" {
		*f = 0
		return nil
	}
	v, err := strconv.ParseInt(s, 10, 64)
	if err != nil {
		return fmt.Errorf("parse numeric field %q: %w", s, err)
	}
	*f = dingTalkFlexInt(v)
	return nil
}

type dingTalkFlexString string

func (s *dingTalkFlexString) UnmarshalJSON(b []byte) error {
	v := strings.Trim(string(b), `"`)
	if v == "null" {
		v = ""
	}
	*s = dingTalkFlexString(v)
	return nil
}

type dingTalkFlexBool struct {
	Set bool
	Val bool
}

func (b *dingTalkFlexBool) UnmarshalJSON(raw []byte) error {
	s := strings.Trim(string(raw), `"`)
	switch s {
	case "true":
		*b = dingTalkFlexBool{Set: true, Val: true}
	case "false":
		*b = dingTalkFlexBool{Set: true, Val: false}
	default:
		*b = dingTalkFlexBool{}
	}
	return nil
}

type dingTalkInboundContent struct {
	Content      string          `json:"content"`
	DownloadCode string          `json:"downloadCode"`
	Recognition  string          `json:"recognition"`
	Duration     dingTalkFlexInt `json:"duration"`
	VideoType    string          `json:"videoType"`
	FileName     string          `json:"fileName"`
	FileType     string          `json:"fileType"`
	RichText     []struct {
		Text         string `json:"text"`
		DownloadCode string `json:"downloadCode"`
		Type         string `json:"type"`
	} `json:"richText"`
}

func dingTalkInboundBody(msgtype string, c *dingTalkInboundContent, textBody string) (string, string, []string) {
	switch msgtype {
	case "", "text":
		content := c.Content
		if content == "" {
			content = textBody
		}
		return model.MsgTypeText, content, nil
	case "picture":
		return model.MsgTypeImage, "[图片]", c.downloadCodes()
	case "audio":
		content := c.Recognition
		if content == "" {
			content = "[语音]"
		}
		return model.MsgTypeAudio, content, c.downloadCodes()
	case "video":
		return model.MsgTypeVideo, "[视频]", c.downloadCodes()
	case "file":
		content := "[文件]"
		if c.FileName != "" {
			content = "[文件] " + c.FileName
		}
		return model.MsgTypeFile, content, c.downloadCodes()
	case "richText":
		var sb strings.Builder
		for _, item := range c.RichText {
			if item.Text != "" {
				sb.WriteString(item.Text)
				continue
			}
			if item.DownloadCode != "" {
				sb.WriteString("[图片]")
			}
		}
		content := sb.String()
		if content == "" {
			content = "[富文本]"
		}
		return model.MsgTypeText, content, c.downloadCodes()
	default:
		return InboundHubMsgType(msgtype), "[" + msgtype + "]", c.downloadCodes()
	}
}

func (c *dingTalkInboundContent) downloadCodes() []string {
	codes := make([]string, 0, len(c.RichText)+1)
	seen := make(map[string]bool, len(c.RichText)+1)
	appendCode := func(code string) {
		if code == "" || seen[code] {
			return
		}
		seen[code] = true
		codes = append(codes, code)
	}
	appendCode(c.DownloadCode)
	for _, item := range c.RichText {
		appendCode(item.DownloadCode)
	}
	return codes
}

func dingTalkMessageTime(createAt dingTalkFlexInt) time.Time {
	ms := int64(createAt)
	if ms <= 0 {
		return time.Now()
	}
	if ms < 1_000_000_000_000 {
		ms *= 1000
	}
	return time.UnixMilli(ms)
}

func dingTalkDedupKey(payload []byte, msgID string) string {
	if msgID != "" {
		return msgID
	}
	sum := sha256.Sum256(payload)
	return "h-" + hex.EncodeToString(sum[:])[:16]
}

func dingTalkDecrypt(aesKey, cipherText string) (string, error) {
	key, err := base64.StdEncoding.DecodeString(aesKey + "=")
	if err != nil {
		key, err = base64.StdEncoding.DecodeString(aesKey)
		if err != nil {
			return "", fmt.Errorf("decode aes key: %w", err)
		}
	}
	if len(key) > 32 {
		key = key[:32]
	} else if len(key) < 32 {
		padded := make([]byte, 32)
		copy(padded, key)
		key = padded
	}
	ct, err := base64.StdEncoding.DecodeString(cipherText)
	if err != nil {
		return "", fmt.Errorf("decode ciphertext: %w", err)
	}
	if len(ct)%aes.BlockSize != 0 {
		return "", errors.New("ciphertext is not a multiple of block size")
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return "", err
	}
	iv := key[:aes.BlockSize]
	mode := cipher.NewCBCDecrypter(block, iv)
	plain := make([]byte, len(ct))
	mode.CryptBlocks(plain, ct)
	n := len(plain)
	if n == 0 {
		return "", errors.New("empty plaintext")
	}
	pad := int(plain[n-1])
	if pad < 1 || pad > aes.BlockSize || pad > n {
		return "", errors.New("invalid padding")
	}
	for _, b := range plain[n-pad:] {
		if int(b) != pad {
			return "", errors.New("invalid padding")
		}
	}
	body := plain[:n-pad]
	if len(body) < 20 {
		return "", fmt.Errorf("dingtalk plaintext too short: %d", len(body))
	}
	msgLen := int(binary.BigEndian.Uint32(body[16:20]))
	if msgLen < 0 || 20+msgLen > len(body) {
		return "", fmt.Errorf("dingtalk plaintext msg_len %d out of range (payload %d bytes)", msgLen, len(body))
	}
	return string(body[20 : 20+msgLen]), nil
}

func verifyDingTalkRobotSign(secret string, headers map[string]string) error {
	if secret == "" {
		if insecureWebhookAllowed() {
			logger.Warnf("[DingTalk] app_secret 未配置，ALLOW_INSECURE_WEBHOOK=true 已启用，跳过机器人回调验签")
			return nil
		}
		return errors.New("dingtalk app_secret 未配置，无法验签明文机器人回调；开发放行需显式 ALLOW_INSECURE_WEBHOOK=true")
	}
	tsValue := dingTalkHeader(headers, "timestamp")
	sign := dingTalkHeader(headers, "sign")
	if tsValue == "" || sign == "" {
		return errors.New("missing timestamp/sign header")
	}
	ms, err := strconv.ParseInt(tsValue, 10, 64)
	if err != nil {
		return fmt.Errorf("dingtalk timestamp not epoch-millis: %w", err)
	}
	drift := time.Since(time.UnixMilli(ms))
	if drift < 0 {
		drift = -drift
	}
	if drift > dingTalkRobotCallbackWindow {
		return fmt.Errorf("dingtalk timestamp stale by %s（官方窗口 1 小时）", drift.Round(time.Second))
	}
	if subtle.ConstantTimeCompare([]byte(dingtalkSign(secret, ms)), []byte(sign)) != 1 {
		return errors.New("dingtalk robot callback signature mismatch")
	}
	return nil
}

func verifyDingTalkEventSignature(token, encrypt string, query map[string]string) error {
	if token == "" {
		if insecureWebhookAllowed() {
			logger.Warnf("[DingTalk] token 未配置，ALLOW_INSECURE_WEBHOOK=true 已启用，跳过事件订阅回调验签")
			return nil
		}
		return errors.New("dingtalk 事件订阅 token 未配置，无法验签；开发放行需显式 ALLOW_INSECURE_WEBHOOK=true")
	}
	sig := dingTalkQueryValue(query, "signature", "msg_signature")
	ts := dingTalkQueryValue(query, "timestamp")
	nonce := dingTalkQueryValue(query, "nonce")
	if sig == "" || ts == "" || nonce == "" {
		return errors.New("missing signature/timestamp/nonce query params")
	}
	parts := []string{token, ts, nonce, encrypt}
	sortStrings(parts)
	if subtle.ConstantTimeCompare([]byte(sha1Hex([]byte(strings.Join(parts, "")))), []byte(sig)) != 1 {
		return errors.New("dingtalk event signature mismatch")
	}
	return nil
}

func dingTalkHeader(headers map[string]string, name string) string {
	for k, v := range headers {
		if strings.EqualFold(k, name) {
			return v
		}
	}
	return ""
}

func dingTalkQueryValue(query map[string]string, names ...string) string {
	for _, name := range names {
		for k, v := range query {
			if strings.EqualFold(k, name) && v != "" {
				return v
			}
		}
	}
	return ""
}
