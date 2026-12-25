package service

import (
	"bytes"
	"context"

	"crypto/aes"

	"crypto/cipher"

	"crypto/subtle"

	"encoding/base64"

	"encoding/binary"

	"encoding/json"

	"encoding/xml"

	"errors"

	"fmt"

	"strconv"

	"strings"

	"time"

	"hivemtk-user/internal/channelbot/wecombot"
	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"

	"hivemtk-user/internal/pkg/utils"
	"hivemtk-user/internal/pkg/utils/logger"
)

const wecomXMLMaxDepth = 16

func wecomFlatXMLMap(raw []byte) map[string]any {
	if !bytes.Contains(raw, []byte("<xml")) {
		return nil
	}
	p := &wecomXMLParser{dec: xml.NewDecoder(bytes.NewReader(raw))}
	for {
		tok, err := p.dec.Token()
		if err != nil {
			return nil
		}
		if se, ok := tok.(xml.StartElement); ok && se.Name.Local == "xml" {
			m, _ := p.element(1).(map[string]any)
			if p.tooDeep || len(m) == 0 {
				return nil
			}
			return m
		}
	}
}

type wecomXMLParser struct {
	dec     *xml.Decoder
	tooDeep bool
}

func (p *wecomXMLParser) element(depth int) any {
	if depth > wecomXMLMaxDepth {
		p.tooDeep = true
		return nil
	}
	var text strings.Builder
	var child map[string]any
	for {
		tok, err := p.dec.Token()
		if err != nil {
			if child != nil {
				return child
			}
			return strings.TrimSpace(text.String())
		}
		switch t := tok.(type) {
		case xml.CharData:
			text.Write(t)
		case xml.StartElement:
			if child == nil {
				child = map[string]any{}
			}
			child[t.Name.Local] = p.element(depth + 1)
			if p.tooDeep {
				return nil
			}
		case xml.EndElement:
			if child != nil {
				return child
			}
			return strings.TrimSpace(text.String())
		}
	}
}

var wecomMediaContainers = []string{"Image", "image", "Voice", "voice", "Video", "video", "File", "file", "ShortVideo", "shortvideo"}

var wecomLinkContainers = []string{"Link", "link"}

func wecomSubString(plain map[string]any, containers []string, keys ...string) string {
	if v := getString(plain, keys...); v != "" {
		return v
	}
	for _, name := range containers {
		if sub, ok := plain[name].(map[string]any); ok {
			if v := getString(sub, keys...); v != "" {
				return v
			}
		}
	}
	return ""
}

func wecomEnvelopeMap(body []byte) map[string]any {
	var j map[string]any
	decoder := json.NewDecoder(bytes.NewReader(body))
	decoder.UseNumber()
	if json.Valid(body) && decoder.Decode(&j) == nil {
		for key, value := range j {
			if number, ok := value.(json.Number); ok {
				j[key] = number.String()
			}
		}
		return j
	}
	return wecomFlatXMLMap(body)
}

func DecryptWeComMessage(aesKey, encrypted string) ([]byte, error) {
	if len(aesKey) != 43 {
		return nil, fmt.Errorf("invalid EncodingAESKey length: %d", len(aesKey))
	}

	key := aesKey + "="
	keyB, err := base64.StdEncoding.DecodeString(key)
	if err != nil {
		return nil, fmt.Errorf("decode key: %w", err)
	}
	cipherB, err := base64.StdEncoding.DecodeString(encrypted)
	if err != nil {
		return nil, fmt.Errorf("decode cipher: %w", err)
	}
	if len(cipherB) < 32 || len(cipherB)%16 != 0 {
		return nil, fmt.Errorf("invalid cipher length: %d", len(cipherB))
	}
	block, err := aes.NewCipher(keyB)
	if err != nil {
		return nil, err
	}
	iv := keyB[:16]
	mode := cipher.NewCBCDecrypter(block, iv)
	plain := make([]byte, len(cipherB))
	mode.CryptBlocks(plain, cipherB)

	plen := int(plain[len(plain)-1])
	if plen < 1 || plen > 32 {
		return nil, fmt.Errorf("invalid padding: %d", plen)
	}
	plain = plain[:len(plain)-plen]

	if len(plain) < 20 {
		return nil, fmt.Errorf("plain too short: %d", len(plain))
	}
	msgLen := int(binary.BigEndian.Uint32(plain[16:20]))
	if 20+msgLen > len(plain) {
		return nil, fmt.Errorf("msg_len overflow: %d", msgLen)
	}
	return plain[20 : 20+msgLen], nil
}

func VerifyURL(token, aesKey, msgSignature, timestamp, nonce, echostr string) (string, error) {
	if len(aesKey) != 43 {
		return "", errors.New("invalid EncodingAESKey")
	}

	parts := []string{token, timestamp, nonce, echostr}
	sortStrings(parts)
	h := sha1Hex([]byte(strings.Join(parts, "")))
	if subtle.ConstantTimeCompare([]byte(h), []byte(msgSignature)) != 1 {
		return "", errors.New("signature mismatch")
	}

	plain, err := DecryptWeComMessage(aesKey, echostr)
	if err != nil {
		return "", fmt.Errorf("decrypt echostr: %w", err)
	}
	return strings.TrimRight(string(plain), "\x00"), nil
}

func (s *WebhookService) dispatchWeCom(ctx context.Context, accountID string, p *ParsedPayload, raw []byte, headers map[string]string) (*model.MessageHub, error) {
	account, err := s.weComCallbackAccount(ctx, accountID)
	if err != nil {
		return nil, err
	}
	plain, err := parseWeComPlain(account, wecomEnvelopeMap(raw))
	if err != nil {
		return nil, err
	}

	fromUser := getString(plain, "FromUserName", "from")
	fromName := getString(plain, "FromUserName")
	msgType := strings.ToLower(getString(plain, "MsgType", "msg_type"))
	content := getString(plain, "Content", "content", "Text", "text")
	if content == "" {

		switch msgType {
		case "image":
			content = "[图片]"
		case "voice":
			content = "[语音]"
		case "video":
			content = "[视频]"
		case "shortvideo":
			content = "[小视频]"
		case "file":
			content = "[文件]"
		case "location":
			content = "[位置]"
		case "link":
			content = strings.TrimSpace(wecomSubString(plain, wecomLinkContainers, "Title", "title") + " " +
				wecomSubString(plain, wecomLinkContainers, "Url", "url"))
		default:
			content = getString(plain, "Content", "content", "Text", "text")
		}
		if content == "" {
			content = "[" + msgType + "]"
		}
	}
	mediaID := wecomSubString(plain, wecomMediaContainers, "MediaId", "media_id")
	chatID := getString(plain, "ChatId", "chat_id")
	chatType := getString(plain, "ChatType", "chat_type")
	msgID := getString(plain, "MsgId", "MsgID", "msg_id")
	if msgType == "event" || getString(plain, "Event", "event") != "" {
		if strings.EqualFold(getString(plain, "Event", "event"), "kf_msg_or_event") && s.wecomCSRepo != nil {
			openKfID := getString(plain, "OpenKfId", "OpenKfID", "open_kfid")
			notifyToken := getString(plain, "Token", "token")
			created, _ := strconv.ParseInt(getString(plain, "CreateTime", "create_time"), 10, 64)
			if openKfID != "" && notifyToken != "" && (created == 0 || time.Since(time.Unix(created, 0)) < 10*time.Minute) {
				acc, lookupErr := s.wecomCSRepo.GetActiveByCorpOpenKfID(ctx, account.CorpID, openKfID)
				if lookupErr != nil {
					logger.Ctx(ctx).Warn().Err(lookupErr).Str("open_kfid", openKfID).Msg("[WeComCS] 回调匹配客服账号失败")
				} else if acc != nil {
					if err := s.ensureWeComCS().pullNotification(ctx, acc.ID, notifyToken); err != nil {
						logger.Ctx(ctx).Warn().Err(err).Uint("wecomcs_account_id", acc.ID).Msg("[WeComCS] 回调触发拉取失败")
					}
				}
			}
		}
		return nil, nil
	}
	created, _ := strconv.ParseInt(getString(plain, "CreateTime", "create_time"), 10, 64)
	isGroup := chatID != "" || chatType != "" && !strings.EqualFold(chatType, "single")
	convID := "wecom-" + accountID + "-" + fromUser
	if isGroup {
		if chatID == "" {
			return nil, nil
		}
		convID = "wecom-group-" + accountID + "-" + chatID
	}
	hubType := InboundHubMsgType(msgType)
	if hubType == model.MsgTypeText && msgType != "text" {
		hubType = model.MsgTypeFile
	}
	ingestEvent := &model.MessageEvent{
		EventID:        msgID,
		GroupCode:      model.ChannelWeCom,
		SenderID:       fromUser,
		SenderName:     fromName,
		SenderType:     "customer",
		ReceiverID:     accountID,
		ConversationID: convID,
		MsgType:        hubType,
		Content:        content,
		MediaURL:       mediaID,
		IsGroup:        isGroup,
		GroupID:        chatID,
		Timestamp:      time.Unix(created, 0),
		Extra: map[string]any{
			"account_id":        accountID,
			"account_namespace": AccountNamespacePlatform,
			"wecom_member_id":   fromUser,
			"wecom_msg_type":    msgType,
			"channel_msg_id":    msgID,
		},
	}
	result, err := s.ingressHandler(ctx).handleIngressMessageWithResult(ctx, ingestEvent)
	if err != nil {
		return nil, err
	}
	if result != nil && (!result.Accepted || result.Duplicate) {
		return nil, nil
	}

	p.Content = content
	p.Sender = fromUser
	p.ChatID = convID

	hubMsg := &model.MessageHub{
		GroupCode:      string(model.ChannelWeCom),
		AccountID:      accountID,
		MsgID:          msgID,
		Direction:      "inbound",
		SenderID:       fromUser,
		SenderName:     fromName,
		ReceiverID:     accountID,
		ConversationID: convID,
		MsgType:        hubType,
		Content:        content,
		MediaURL:       mediaID,
		IsGroup:        isGroup,
		GroupID:        chatID,
		SentAt:         ingestEvent.Timestamp,
		TenantID:       account.TenantID,
		Extra:          ingestEvent.Extra,
	}

	if mediaID != "" && isWeComMediaMsgType(msgType) {
		s.persistWeComMediaAsync(ctx, accountID, hubMsg.MsgID, mediaID, msgType)
	}
	return hubMsg, nil
}

func weComApplicationReplyEligible(event *model.MessageEvent) bool {
	member, _ := event.Extra["wecom_member_id"].(string)
	account, _ := event.Extra["account_id"].(string)
	base := event.MsgType == model.MsgTypeText && event.Extra["wecom_msg_type"] == "text" &&
		event.Extra["account_namespace"] == AccountNamespacePlatform && validWeComMember(member) && member == event.SenderID && account != ""
	if !base {
		return false
	}
	if event.IsGroup || event.GroupID != "" {
		groupID := strings.TrimSpace(event.GroupID)
		return event.IsGroup && groupID != "" && event.ConversationID == "wecom-group-"+account+"-"+groupID
	}
	return event.ConversationID == "wecom-"+account+"-"+member
}

func copyWeComApplicationIdentity(extra model.JSONMap, last *model.MessageHub) {
	if last.GroupCode == model.ChannelWeCom {
		extra["wecom_member_id"] = last.Extra["wecom_member_id"]
		extra["wecom_msg_type"] = last.Extra["wecom_msg_type"]
		extra["channel_msg_id"] = last.MsgID
	}
}

func isWeComMediaMsgType(msgType string) bool {
	switch msgType {
	case "image", "voice", "video", "shortvideo", "file":
		return true
	}
	return false
}

var (
	wecomTokenFn = func(ctx context.Context, s *WebhookService, accID uint) (string, error) {
		return s.wecomAccessToken(ctx, accID)
	}
	wecomMediaFetchFn = FetchWeComMedia
	wecomMediaStoreFn = channelMediaPersist
)

func (s *WebhookService) persistWeComMediaAsync(ctx context.Context, accountID, msgID, mediaID, msgType string) {
	if s.wecomRepo == nil {
		return
	}
	tokenFn, mediaFetchFn, mediaStoreFn := wecomTokenFn, wecomMediaFetchFn, wecomMediaStoreFn
	utils.SafeGo(ctx, "wecom.media_persist", func(gctx context.Context) {
		accID, _ := strconv.ParseUint(accountID, 10, 64)
		if accID == 0 {
			return
		}
		token, terr := tokenFn(gctx, s, uint(accID))
		if terr != nil || token == "" {
			logger.Ctx(gctx).Warn().Err(terr).Str("account_id", accountID).Msg("[WeCom] 媒体转存跳过：access_token 获取失败")
			return
		}
		rc, contentType, derr := mediaFetchFn(gctx, token, mediaID)
		if derr != nil {
			logger.Ctx(gctx).Warn().Err(derr).Str("media_id", mediaID).Msg("[WeCom] 媒体下载失败（占位符保留）")
			return
		}
		defer func() { _ = rc.Close() }()
		data, rerr := readInboundMedia(rc, maxInboundMediaBytes)
		if rerr != nil {
			logger.Ctx(gctx).Warn().Err(rerr).Str("media_id", mediaID).Msg("[WeCom] 媒体读取失败（占位符保留）")
			return
		}
		if contentType == "" || contentType == "application/octet-stream" {
			contentType = wecomDefaultContentType(msgType)
		}
		publicURL, serr := mediaStoreFn(gctx, "wecom", mediaID, data, contentType, "")
		if serr != nil {
			logger.Ctx(gctx).Warn().Err(serr).Str("media_id", mediaID).Msg("[WeCom] 媒体转存失败")
			return
		}
		if s.messageHubRepo == nil {
			s.ensureReposFromDB(gctx)
		}
		EnrichHubMediaURLByMsgID(gctx, s.messageHubRepo, "wecom", accountID, msgID, publicURL)
		logger.Ctx(gctx).Info().Str("media_id", mediaID).Str("url", publicURL).Msg("[WeCom] 媒体已转存")
	})
}

func wecomDefaultContentType(msgType string) string {
	switch msgType {
	case "image":
		return "image/jpeg"
	case "voice":
		return "audio/amr"
	case "video", "shortvideo":
		return "video/mp4"
	default:
		return "application/octet-stream"
	}
}

func (s *WebhookService) wecomAccessToken(ctx context.Context, accountID uint) (string, error) {
	acc, err := s.wecomRepo.GetByID(ctx, accountID)
	if err != nil || acc == nil {
		return "", fmt.Errorf("wecom account %d not found", accountID)
	}
	svc := NewWeComService()
	return svc.GetAccessToken(ctx, acc)
}

func (s *WebhookService) weComCallbackAccount(ctx context.Context, accountID string) (*model.AdapterAccount, error) {
	id, err := strconv.ParseUint(accountID, 10, 64)
	if err != nil || id == 0 || strconv.FormatUint(id, 10) != accountID || !s.connected() || s.wecomRepo == nil {
		return nil, ErrWeComAccountNotFound
	}
	account, err := s.wecomRepo.GetByID(ctx, uint(id))
	if err != nil {
		return nil, err
	}
	if account == nil || account.TenantID != tenant.WriteTenantID(ctx) || account.Status != 1 || account.LoginState == WeComLoginBanned || !account.WebhookEnabled || account.AgentID <= 0 || account.CorpID == "" || account.CallbackToken == "" || account.EncodingAESKey == "" {
		return nil, ErrWeComConfiguration
	}
	return account, nil
}

func validWeComSignature(account *model.AdapterAccount, encrypted string, query map[string]string) bool {
	return encrypted != "" && query["nonce"] != "" && wecombot.VerifySignature(account.CallbackToken, query["msg_signature"], query["timestamp"], query["nonce"], encrypted)
}

func (s *WebhookService) VerifyWeComApplication(ctx context.Context, accountID, encrypted string, query map[string]string) ([]byte, error) {
	account, err := s.weComCallbackAccount(ctx, accountID)
	if err != nil || !validWeComSignature(account, encrypted, query) {
		return nil, ErrWeComConfiguration
	}
	return wecombot.DecryptWithReceiveID(account.EncodingAESKey, account.CorpID, encrypted)
}

func parseWeComPlain(account *model.AdapterAccount, envelope map[string]any) (map[string]any, error) {
	decoded, err := wecombot.DecryptWithReceiveID(account.EncodingAESKey, account.CorpID, getString(envelope, "Encrypt", "encrypt"))
	if err != nil {
		return nil, err
	}
	plain := wecomEnvelopeMap(decoded)
	agent := strconv.Itoa(account.AgentID)
	outerAgent := getString(envelope, "AgentID", "agent_id")
	outerCorp := getString(envelope, "ToUserName", "to")
	if getString(plain, "ToUserName", "to") != account.CorpID || getString(plain, "AgentID", "agent_id") != agent || outerAgent != "" && outerAgent != agent || outerCorp != "" && outerCorp != account.CorpID {
		return nil, ErrWeComConfiguration
	}
	kind := strings.ToLower(getString(plain, "MsgType", "msg_type"))
	if kind == "event" {
		return plain, nil
	}
	created, err := strconv.ParseInt(getString(plain, "CreateTime", "create_time"), 10, 64)
	if err != nil || created <= 0 || kind == "" || !validWeComMember(getString(plain, "FromUserName", "from")) || getString(plain, "MsgId", "MsgID", "msg_id") == "" || kind == "text" && strings.TrimSpace(getString(plain, "Content", "content", "Text", "text")) == "" {
		return nil, errors.New("企业微信应用消息缺少有效身份、时间或正文")
	}
	return plain, nil
}

func (s *WebhookService) verifiedWeComPayload(ctx context.Context, req *ReceiveRequest) (*ParsedPayload, error) {
	account, err := s.weComCallbackAccount(ctx, req.AccountID)
	envelope := wecomEnvelopeMap(req.Body)
	if err != nil || !validWeComSignature(account, getString(envelope, "Encrypt", "encrypt"), req.Query) {
		return nil, ErrWeComConfiguration
	}
	plain, err := parseWeComPlain(account, envelope)
	if err != nil {
		return nil, err
	}
	identity := getString(plain, "MsgId", "MsgID", "msg_id")
	if identity == "" {
		identity = getString(plain, "Event", "event") + ":" + getString(plain, "FromUserName", "from") + ":" + getString(plain, "CreateTime", "create_time")
	}
	scope := fmt.Sprintf("%d:%s", account.TenantID, req.AccountID)
	return &ParsedPayload{EventID: s.generateEventID(ctx, ChannelWeCom, scope, []byte(identity)), EventType: getString(plain, "MsgType", "msg_type")}, nil
}

func (s *WebhookService) GetWeComSecrets(ctx context.Context, accountID string) (string, string, error) {
	return s.getWeComSecrets(ctx, accountID)
}

func (s *WebhookService) getWeComSecrets(ctx context.Context, accountID string) (string, string, error) {
	if s.wecomRepo == nil {
		return "", "", errors.New("wecomRepo nil")
	}
	if !s.connected() {
		return "", "", nil
	}

	if id, err := strconv.ParseUint(accountID, 10, 64); err == nil && id > 0 {
		acc, err := s.wecomRepo.GetByID(ctx, uint(id))
		if err != nil {
			return "", "", err
		}
		if acc == nil {
			return "", "", fmt.Errorf("%w: wecom account %d", ErrChannelAccountNotFoundById, id)
		}
		return acc.CallbackToken, acc.EncodingAESKey, nil
	}

	// 不回落「取第一个启用账号」：那会让任一回调都用别人的回调 Token 验签，
	// 多租户下直接跨租户。账号 ID 必须能定位到唯一一行。
	return "", "", fmt.Errorf("%w: wecom account id %q", ErrChannelAccountNotFoundById, accountID)
}
