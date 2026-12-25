package service

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/tracing"
	"hivemtk-user/internal/repository"

	"github.com/google/uuid"
)

type OutboundOrigin string

const (
	OutboundOriginAI    OutboundOrigin = "ai"
	OutboundOriginHuman OutboundOrigin = "human"
)

const (
	OutboundStatusPending    = "pending"
	OutboundStatusSent       = "sent"
	OutboundStatusSendFailed = "send_failed"
	OutboundStatusUnknown    = "unknown"
)

const (
	OutboundArtifactSent     = "sent"
	OutboundArtifactFailed   = "failed"
	OutboundArtifactUnknown  = "unknown"
	OutboundArtifactDeferred = "deferred"
)

type OutboundArtifactReceipt = repository.OutboundArtifactReceipt

type OutboundSettlement = repository.OutboundSettlement

type OutboundLifecycleStore interface {
	PrepareOutbound(context.Context, *model.MessageHub) (*model.MessageHub, error)
	SettleOutbound(context.Context, OutboundSettlement) (*model.MessageHub, error)
	AlignOutboundSession(context.Context, *model.MessageHub, *time.Time) error
}

type outboundLifecycle struct {
	store OutboundLifecycleStore
}

type outboundLifecycleRequest struct {
	Channel            WebhookChannel
	AccountID          string
	Payload            *ParsedPayload
	Content            string
	Cards              []model.RichCard
	Source             *model.MessageHub
	Origin             OutboundOrigin
	SessionID          string
	CardsFallbackCount int
	QuietHoursDeferred bool
}

type outboundCorrelationCtxKey struct{}
type outboundOriginCtxKey struct{}
type outboundSessionIDCtxKey struct{}
type outboundCanonicalCtxKey struct{}

func OutboundCorrelationToContext(ctx context.Context, correlationID string) context.Context {
	if ctx == nil || strings.TrimSpace(correlationID) == "" {
		return ctx
	}
	return context.WithValue(ctx, outboundCorrelationCtxKey{}, strings.TrimSpace(correlationID))
}

func OutboundCorrelationFromContext(ctx context.Context) string {
	if ctx == nil {
		return ""
	}
	value, _ := ctx.Value(outboundCorrelationCtxKey{}).(string)
	return strings.TrimSpace(value)
}

func OutboundOriginToContext(ctx context.Context, origin OutboundOrigin) context.Context {
	if ctx == nil {
		return ctx
	}
	return context.WithValue(ctx, outboundOriginCtxKey{}, origin)
}

func OutboundOriginFromContext(ctx context.Context) OutboundOrigin {
	if ctx != nil {
		if origin, ok := ctx.Value(outboundOriginCtxKey{}).(OutboundOrigin); ok {
			switch origin {
			case OutboundOriginAI, OutboundOriginHuman:
				return origin
			}
		}
	}
	return OutboundOriginAI
}

func OutboundSessionIDToContext(ctx context.Context, sessionID string) context.Context {
	if ctx == nil || strings.TrimSpace(sessionID) == "" {
		return ctx
	}
	return context.WithValue(ctx, outboundSessionIDCtxKey{}, strings.TrimSpace(sessionID))
}

func outboundSessionIDFromContext(ctx context.Context) string {
	if ctx == nil {
		return ""
	}
	value, _ := ctx.Value(outboundSessionIDCtxKey{}).(string)
	return strings.TrimSpace(value)
}

func outboundCanonicalToContext(ctx context.Context, row *model.MessageHub) context.Context {
	if ctx == nil || row == nil {
		return ctx
	}
	return context.WithValue(ctx, outboundCanonicalCtxKey{}, row)
}

func outboundCanonicalFromContext(ctx context.Context) *model.MessageHub {
	if ctx == nil {
		return nil
	}
	row, _ := ctx.Value(outboundCanonicalCtxKey{}).(*model.MessageHub)
	return row
}

func newOutboundLifecycle(store OutboundLifecycleStore) *outboundLifecycle {
	return &outboundLifecycle{store: store}
}

func newOutboundCorrelation(channel WebhookChannel, accountID, conversationID, eventID string) string {
	if strings.TrimSpace(eventID) == "" {
		return "out-" + uuid.NewString()
	}
	sum := sha256.Sum256([]byte(strings.Join([]string{
		string(channel), accountID, conversationID, eventID,
	}, "\x00")))
	return fmt.Sprintf("out-%x", sum[:16])
}

var (
	errOutboundLifecycleStoreUnavailable  = errors.New("outbound lifecycle store unavailable")
	errOutboundLifecycleSourceUnavailable = errors.New("outbound lifecycle source scope unavailable")
	errOutboundLifecycleTargetUnavailable = errors.New("outbound lifecycle target scope unavailable")
)

func outboundHubMsgID(channel WebhookChannel, correlationID string) string {
	return string(channel) + "-out-" + correlationID
}

func (l *outboundLifecycle) Begin(ctx context.Context, req outboundLifecycleRequest) (*model.MessageHub, error) {
	prepared, err := l.prepare(ctx, req)
	return prepared.row, err
}

type outboundPreparation struct {
	row      *model.MessageHub
	created  bool
	deferred bool
}

func matchesPrivateChannelBusBatch(ctx context.Context, req outboundLifecycleRequest) bool {
	switch req.Channel {
	case ChannelDouyin, ChannelXiaohongshu, ChannelQQ:
	default:
		return false
	}
	source := req.Source
	if source.IsGroup || source.Direction != "inbound" || strings.TrimSpace(source.SenderName) == "" {
		return false
	}
	if source.Extra["account_namespace"] != "channel" {
		return false
	}
	claim := replyMessageBatchClaimFromContext(ctx)
	if claim == nil || claim.batch == nil || claim.batch.BatchID == "" {
		return false
	}
	identity := claim.identity
	requestedGroup := normalizeServiceGroupCode(string(req.Channel))
	return claim.batch.TenantID == source.TenantID && claim.batch.BatchID == source.Extra["reply_message_batch_id"] &&
		normalizeServiceGroupCode(identity.GroupCode) == requestedGroup &&
		normalizeServiceGroupCode(identity.GroupCode) == normalizeServiceGroupCode(source.GroupCode) && identity.Namespace == "channel" &&
		identity.AccountID == req.AccountID && identity.AccountID == source.AccountID &&
		!identity.IsGroup && identity.ConversationID == source.ConversationID
}

func (l *outboundLifecycle) prepare(ctx context.Context, req outboundLifecycleRequest) (outboundPreparation, error) {
	if l == nil || l.store == nil {
		return outboundPreparation{}, errOutboundLifecycleStoreUnavailable
	}
	if req.Source == nil {
		return outboundPreparation{}, errOutboundLifecycleSourceUnavailable
	}
	if req.Channel == "" || req.AccountID == "" || req.Source.ConversationID == "" {
		return outboundPreparation{}, errOutboundLifecycleTargetUnavailable
	}
	origin := req.Origin
	if origin == "" {
		origin = OutboundOriginAI
	}
	if origin != OutboundOriginAI && origin != OutboundOriginHuman {
		return outboundPreparation{}, fmt.Errorf("outbound lifecycle unsupported origin %q", origin)
	}
	req.Source = canonicalOutboundSource(req.Source, req.Channel)
	groupCode := normalizeServiceGroupCode(req.Source.GroupCode)
	if groupCode == "" {
		groupCode = canonicalOutboundGroupForChannel(req.Channel)
	}
	if groupCode != "" && req.Source.GroupCode != groupCode {
		source := *req.Source
		source.GroupCode = groupCode
		req.Source = &source
	}
	correlationID := OutboundCorrelationFromContext(ctx)
	if correlationID == "" {
		correlationID = newOutboundCorrelation(req.Channel, req.AccountID, req.Source.ConversationID, payloadEventID(req.Payload))
	}
	ctx = OutboundCorrelationToContext(ctx, correlationID)

	extra := make(model.JSONMap, len(req.Source.Extra)+16)
	for key, value := range req.Source.Extra {
		extra[key] = value
	}
	for key, value := range bridgeOutboundExtra(ctx, req.Source, req.CardsFallbackCount) {
		extra[key] = value
	}
	if _, exists := extra["handler_type"]; !exists {
		extra["handler_type"] = "unknown"
	}
	if sourceCorrelation := hubCorrelationID(req.Source.Extra); sourceCorrelation != "" && sourceCorrelation != correlationID {
		extra["source_correlation_id"] = sourceCorrelation
	}
	extra["correlation_id"] = correlationID
	extra["llm_correlation_id"] = correlationID
	extra["origin"] = string(origin)
	extra["canonical_outbound"] = true
	delete(extra, "delivery_route")
	if origin == OutboundOriginAI && matchesPrivateChannelBusBatch(ctx, req) {
		extra["delivery_route"] = "channelbus"
		delete(extra, autoReplySageXMarker)
		delete(extra, autoReplySageXContextMarker)
	}
	extra["source_message_id"] = req.Source.MsgID
	extra["source_direction"] = req.Source.Direction
	if req.Source.ID != 0 {
		extra["source_hub_id"] = req.Source.ID
	}
	if req.QuietHoursDeferred {
		extra["quiet_hours_hold"] = true
	} else {
		delete(extra, "quiet_hours_hold")
	}
	if req.SessionID != "" {
		extra["session_id"] = req.SessionID
	}
	delete(extra, "cards")
	if len(req.Cards) > 0 {
		if raw, err := json.Marshal(req.Cards); err == nil {
			extra["cards"] = json.RawMessage(raw)
		}
	}

	now := time.Now()
	visibility := req.Source.Visibility
	if visibility == "" {
		visibility = model.VisibilityUnknown
	}
	traceID := req.Source.TraceID
	if traceID == "" {
		traceID = tracing.LinkOutboundTraceID(ctx, req.Source.ConversationID)
	}
	agentID := ""
	if origin == OutboundOriginAI {
		agentID = extractAgentIDFromCtx(ctx)
	}
	receiverID := req.Source.SenderID
	if receiverID == "" && req.Payload != nil {
		receiverID = req.Payload.Sender
	}
	row := &model.MessageHub{
		TenantID:           req.Source.TenantID,
		GroupCode:          groupCode,
		MsgID:              outboundHubMsgID(req.Channel, correlationID),
		Direction:          "outbound",
		Status:             OutboundStatusPending,
		MsgType:            model.MsgTypeText,
		AccountID:          req.AccountID,
		SenderID:           req.AccountID,
		ReceiverID:         receiverID,
		Content:            req.Content,
		ConversationID:     req.Source.ConversationID,
		IsGroup:            req.Source.IsGroup,
		GroupID:            req.Source.GroupID,
		Visibility:         visibility,
		AudienceJSON:       append(model.JSONStrings{}, req.Source.AudienceJSON...),
		VisibilityEvidence: cloneJSONMap(req.Source.VisibilityEvidence),
		IsAIReply:          origin == OutboundOriginAI,
		AIAgent:            agentID,
		TraceID:            traceID,
		DedupHash:          ContentHashWithSender(string(req.Channel), req.AccountID, correlationID),
		IsRead:             true,
		SentAt:             now,
		Extra:              extra,
	}
	persisted, err := l.store.PrepareOutbound(ctx, row)
	if err != nil {
		tracing.Start(ctx, tracing.NodeOutboundEnqueue).
			Input(map[string]any{
				"channel":     string(req.Channel),
				"account_id":  req.AccountID,
				"conv_id":     req.Source.ConversationID,
				"content_len": len(req.Content),
				"direction":   "outbound",
				"is_ai_reply": origin == OutboundOriginAI,
			}).
			Expected("canonical 出站行落库 outbox(status=pending)，待下行出库").
			MsgID(row.MsgID).
			Direction("outbound").
			TraceID(traceID).
			End(map[string]any{"msg_id": row.MsgID, "status": "prepare_failed"}, err)
		return outboundPreparation{}, fmt.Errorf("prepare canonical outbound: %w", err)
	}
	if persisted == nil || persisted.ID == 0 {
		err = errors.New("prepare canonical outbound: row identity missing")
		tracing.Start(ctx, tracing.NodeOutboundEnqueue).
			Input(map[string]any{
				"channel":     string(req.Channel),
				"account_id":  req.AccountID,
				"conv_id":     req.Source.ConversationID,
				"content_len": len(req.Content),
				"direction":   "outbound",
				"is_ai_reply": origin == OutboundOriginAI,
			}).
			Expected("canonical 出站行落库 outbox(status=pending)，待下行出库").
			MsgID(row.MsgID).
			Direction("outbound").
			TraceID(traceID).
			End(map[string]any{"msg_id": row.MsgID, "status": "identity_missing"}, err)
		return outboundPreparation{}, err
	}
	enqueueSpan := tracing.Start(ctx, tracing.NodeOutboundEnqueue).
		Input(map[string]any{
			"channel":     string(req.Channel),
			"account_id":  req.AccountID,
			"conv_id":     req.Source.ConversationID,
			"content_len": len(req.Content),
			"direction":   "outbound",
			"is_ai_reply": origin == OutboundOriginAI,
		}).
		Expected("canonical 出站行落库 outbox(status=pending)，待下行出库").
		MsgID(persisted.MsgID).
		Direction("outbound").
		TraceID(traceID)
	if err := l.store.AlignOutboundSession(ctx, persisted, nil); err != nil {
		enqueueSpan.End(map[string]any{"msg_id": persisted.MsgID, "status": "session_align_failed"}, err)
		return outboundPreparation{}, fmt.Errorf("align canonical outbound session: %w", err)
	}
	prepared := outboundPreparation{
		row:      persisted,
		created:  row.ID == persisted.ID,
		deferred: req.QuietHoursDeferred || quietHoursHeld(persisted),
	}
	enqueueSpan.Output(map[string]any{
		"msg_id":           persisted.MsgID,
		"status":           persisted.Status,
		"id":               persisted.ID,
		"enqueued":         !prepared.deferred && (persisted.Status == OutboundStatusPending || persisted.Status == "inflight"),
		"quiet_hours_hold": quietHoursHeld(persisted),
	}).End(nil, nil)
	return prepared, nil
}

func (l *outboundLifecycle) Settle(ctx context.Context, row *model.MessageHub, result *OutboundResult, sendErr error) (*model.MessageHub, error) {
	if l == nil || l.store == nil {
		return nil, errors.New("outbound lifecycle store unavailable")
	}
	if row == nil || row.ID == 0 || row.TenantID == 0 {
		return nil, errors.New("outbound lifecycle settlement row unavailable")
	}
	correlationID := hubCorrelationID(row.Extra)
	if correlationID == "" {
		return nil, errors.New("outbound lifecycle settlement correlation unavailable")
	}

	status := OutboundStatusSendFailed
	partial := false
	unknown := false
	platformMsgID := ""
	receipts := []OutboundArtifactReceipt{}
	if result != nil {
		receipts = append(receipts, result.Receipts...)
		platformMsgID = strings.TrimSpace(result.PlatformMsgID)
		partial = result.Partial
		unknown = result.Unknown
		if result.Sent {
			status = OutboundStatusSent
		} else if result.Queued {
			status = OutboundStatusPending
		} else if result.Unknown {
			status = OutboundStatusUnknown
		} else if ce := AsChannelError(sendErr); ce != nil && ce.Retryable {
			status = OutboundStatusPending
		}
	} else if ce := AsChannelError(sendErr); ce != nil && ce.Retryable {
		status = OutboundStatusPending
	} else if sendErr == nil {
		status = OutboundStatusUnknown
		unknown = true
	}
	if platformMsgID == "" {
		for _, receipt := range receipts {
			if value := strings.TrimSpace(receipt.PlatformMsgID); value != "" {
				platformMsgID = value
				break
			}
		}
	}
	if len(receipts) == 0 && platformMsgID != "" {
		receipts = append(receipts, OutboundArtifactReceipt{
			ArtifactID: "text", PlatformMsgID: platformMsgID, Status: status,
		})
	}
	reason := ""
	if sendErr != nil {
		reason = sendErr.Error()
	}
	if result != nil && result.Sent && sendErr != nil {
		partial = true
	}
	extra := model.JSONMap{
		"retryable": status == OutboundStatusPending,
	}
	if row.GroupCode == model.ChannelWeComCS {
		extra[repository.WeComCSReplyReservation] = row.Extra[repository.WeComCSReplyReservation]
	}
	if status == OutboundStatusSendFailed || status == OutboundStatusUnknown {
		extra["delivery_state"] = status
	}
	if ce := AsChannelError(sendErr); ce != nil && status != OutboundStatusSent {
		extra["send_failed_category"] = string(ce.Category)
		extra["send_failed_reason"] = ce.Raw
		extra["send_failed_at"] = time.Now().Unix()
	}
	var sentAt *time.Time
	if status == OutboundStatusSent {
		now := time.Now()
		sentAt = &now
	}
	settled, err := l.store.SettleOutbound(ctx, OutboundSettlement{
		RowID:         row.ID,
		TenantID:      row.TenantID,
		CorrelationID: correlationID,
		Status:        status,
		PlatformMsgID: platformMsgID,
		Reason:        reason,
		Receipts:      receipts,
		Partial:       partial,
		Unknown:       unknown,
		SentAt:        sentAt,
		Extra:         extra,
	})
	if err != nil {
		return nil, fmt.Errorf("settle canonical outbound: %w", err)
	}
	return settled, nil
}

func payloadEventID(payload *ParsedPayload) string {
	if payload == nil {
		return ""
	}
	return payload.EventID
}

func cloneJSONMap(source model.JSONMap) model.JSONMap {
	if source == nil {
		return nil
	}
	cloned := make(model.JSONMap, len(source))
	for key, value := range source {
		cloned[key] = value
	}
	return cloned
}

func (s *WebhookService) ensureOutboundLifecycleStore() OutboundLifecycleStore {
	if s == nil {
		return nil
	}
	if s.outboundLifecycleStore != nil {
		return s.outboundLifecycleStore
	}
	s.ensureReposFromDB(context.Background())
	if s.messageHubRepo == nil {
		return nil
	}
	return s.messageHubRepo
}

func outboundTenantID(ctx context.Context, source *model.MessageHub) uint {
	if source != nil && source.TenantID != 0 {
		return source.TenantID
	}
	if tid, ok := tenant.FromContext(ctx); ok && tid != 0 {
		return tid
	}
	if !tenant.IsMultiTenant() {
		return tenant.DefaultTenantID
	}
	return 0
}
