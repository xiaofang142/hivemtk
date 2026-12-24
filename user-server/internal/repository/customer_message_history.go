package repository

import (
	"context"
	"strconv"
	"strings"
	"time"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"

	"gorm.io/gorm"
)

type CustomerMessagePosition struct {
	OccurredAt time.Time
	Sequence   int64
	Channel    bool
	RowID      uint
}

type CustomerMessageRow struct {
	CustomerMessagePosition `gorm:"embedded"`
	MessageID               string
	SessionID               string
	SenderID                string
	SenderName              string
	SenderType              string
	Direction               string
	Content                 string
	ContentType             string
	AIConfidence            float64
	ReplyToEventID          string
	ReplyToSeq              int64
	InstallationID          string
	QuoteAuthorID           string
	QuoteAuthorName         string
}

type CustomerMessageWindow struct {
	Origin     *model.MessageHub
	SessionIDs []string
	Before     *CustomerMessagePosition
	Inclusive  bool
	Limit      int
}

func customerConversation(ctx context.Context, database *gorm.DB, origin *model.MessageHub) (*gorm.DB, error) {
	tid, ok := tenant.FromContext(ctx)
	if !ok || tenant.IsSystemScope(ctx) || origin == nil || tid != origin.TenantID || origin.Direction != "inbound" ||
		strings.TrimSpace(origin.AccountID) == "" || strings.TrimSpace(origin.Platform) == "" || strings.TrimSpace(origin.SenderID) == "" ||
		strings.TrimSpace(origin.ConversationID) == "" || (origin.IsGroup && strings.TrimSpace(origin.GroupID) == "") {
		return nil, ErrMessageHubHistoryScope
	}
	query := database.WithContext(ctx).Model(&model.MessageHub{}).
		Scopes(messageHubGroupScope(origin.Platform)).Where("tenant_id = ? AND account_id = ? AND conversation_id = ? AND is_group = ?", tid, origin.AccountID, origin.ConversationID, origin.IsGroup)
	if origin.IsGroup {
		return query.Where("group_id = ?", origin.GroupID), nil
	}
	return query.Where("(direction = 'inbound' AND sender_id = ?) OR (direction = 'outbound' AND receiver_id = ?)", origin.SenderID, origin.SenderID), nil
}

func customerChannelTimeline(ctx context.Context, database *gorm.DB, origin *model.MessageHub) (*gorm.DB, error) {
	query, err := customerConversation(ctx, database, origin)
	if err != nil {
		return nil, err
	}
	if origin.IsGroup {
		query = query.Where("direction = 'inbound' AND sender_id = ?", origin.SenderID)
	}
	return query.Where(`direction = 'outbound' OR (NOT is_ai_reply AND
		LOWER(TRIM(COALESCE(NULLIF(extra, '')::jsonb->>'sender_type',''))) NOT IN ('agent','ai','staff','system','self','human','bot'))`).
		Select(`id AS row_id, TRUE AS channel,
			COALESCE(occurred_at, NULLIF(sent_at, '0001-01-01 00:00:00+00'), created_at) AS occurred_at,
			COALESCE(client_seq,0) AS sequence, msg_id AS message_id, '' AS session_id,
			sender_id, sender_name, direction, content, msg_type AS content_type, 0 AS ai_confidence,
			CASE WHEN direction = 'inbound' THEN 'customer' WHEN is_ai_reply THEN 'ai'
			ELSE COALESCE(NULLIF(NULLIF(extra,'')::jsonb->>'sender_type',''),'agent') END AS sender_type,
			COALESCE(NULLIF(reply_to_event_id,''),NULLIF(extra,'')::jsonb->>'reply_to_event_id','') AS reply_to_event_id,
			COALESCE(reply_to_seq, CASE WHEN NULLIF(extra,'')::jsonb->>'reply_to_seq' ~ '^[1-9][0-9]{0,17}$'
				THEN (extra::jsonb->>'reply_to_seq')::bigint ELSE 0 END) AS reply_to_seq, installation_id,
			COALESCE(NULLIF(TRIM(NULLIF(extra,'')::jsonb->>'correlation_id'),''), TRIM(NULLIF(extra,'')::jsonb->>'llm_correlation_id'),'') AS correlation_id`), nil
}

func customerSessionTimeline(ctx context.Context, database *gorm.DB, tid uint, ids []string) *gorm.DB {
	return database.WithContext(ctx).Model(&model.SessionMessage{}).
		Where("tenant_id = ? AND session_id IN ? AND NOT is_internal", tid, ids).
		Select(`id AS row_id, FALSE AS channel, created_at AS occurred_at, 0 AS sequence,
			'' AS message_id, session_id, sender_id, sender_name,
			CASE WHEN LOWER(TRIM(sender_type)) IN ('user','visitor','customer') THEN 'inbound'
			WHEN LOWER(TRIM(sender_type)) = 'system' THEN 'system' ELSE 'outbound' END AS direction,
			content, content_type, ai_confidence, sender_type, '' AS reply_to_event_id, 0 AS reply_to_seq, '' AS installation_id,
			COALESCE(TRIM(correlation_id),'') AS correlation_id`)
}

func pairedCustomerTimeline(database *gorm.DB, channel, sessions *gorm.DB) *gorm.DB {
	combined := database.Table("(? UNION ALL ?) AS messages", channel, sessions).
		Select(`*, ROW_NUMBER() OVER (PARTITION BY channel, direction, correlation_id, content ORDER BY occurred_at, row_id) AS copy_number`)
	paired := database.Table("(?) AS numbered", combined).
		Select(`*, BOOL_OR(channel) OVER (PARTITION BY direction, correlation_id, content, copy_number) AS has_channel,
			MAX(session_id) OVER (PARTITION BY direction, correlation_id, content, copy_number) AS paired_session`)
	return database.Table("(?) AS paired", paired).
		Where("channel OR correlation_id = '' OR NOT has_channel").
		Select(`row_id, channel, occurred_at, sequence, message_id,
			CASE WHEN correlation_id <> '' THEN paired_session ELSE session_id END AS session_id,
			sender_id, sender_name, direction, content, content_type, ai_confidence, sender_type,
			reply_to_event_id, reply_to_seq, installation_id`)
}

func (r *SessionMessageRepository) CustomerMessagePage(ctx context.Context, window CustomerMessageWindow) ([]CustomerMessageRow, int64, error) {
	tid, ok := tenant.FromContext(ctx)
	if !ok || tenant.IsSystemScope(ctx) || window.Limit < 1 || window.Limit > 201 {
		return nil, 0, ErrMessageHubHistoryScope
	}
	if r == nil || r.db == nil {
		return nil, 0, errSessionMessageUnavailable
	}
	database := r.db.WithContext(ctx)
	var timeline *gorm.DB
	if window.Origin != nil {
		var err error
		timeline, err = customerChannelTimeline(ctx, database, window.Origin)
		if err != nil {
			return nil, 0, err
		}
	}
	if len(window.SessionIDs) > 0 && (window.Origin == nil || !window.Origin.IsGroup) {
		sessions := customerSessionTimeline(ctx, database, tid, window.SessionIDs)
		if timeline == nil {
			timeline = sessions
		} else {
			sessions = sessions.Where("LOWER(TRIM(sender_type)) NOT IN ('user','visitor','customer') OR COALESCE(sender_id,'') IN ?", []string{"", window.Origin.SenderID})
			timeline = pairedCustomerTimeline(database, timeline, sessions)
		}
	}
	if timeline == nil {
		return nil, 0, nil
	}
	var total int64
	if err := database.Table("(?) AS history", timeline).Count(&total).Error; err != nil {
		return nil, 0, err
	}
	page := database.Table("(?) AS history", timeline)
	if cursor := window.Before; cursor != nil {
		predicate := "(occurred_at, sequence, channel, row_id) < (?, ?, ?, ?)"
		if window.Inclusive {
			predicate = "(occurred_at, sequence, channel, row_id) <= (?, ?, ?, ?)"
		}
		page = page.Where(predicate, cursor.OccurredAt, cursor.Sequence, cursor.Channel, cursor.RowID)
	}
	var rows []CustomerMessageRow
	err := page.Order("occurred_at DESC, sequence DESC, channel DESC, row_id DESC").Limit(window.Limit).Scan(&rows).Error
	return rows, total, err
}

func (r *MessageHubRepository) FindCustomerConversationMessage(ctx context.Context, origin *model.MessageHub, reference string) (*model.MessageHub, error) {
	if r == nil || r.db == nil {
		return nil, ErrMessageHubHistoryScope
	}
	query, err := customerConversation(ctx, r.db, origin)
	if err != nil {
		return nil, err
	}
	reference = strings.TrimSpace(reference)
	if reference == "" {
		return nil, nil
	}
	numericReference := reference
	messageReference := reference
	if trimmed, ok := strings.CutPrefix(reference, "hub:"); ok {
		numericReference = strings.TrimSpace(trimmed)
		messageReference = numericReference
	}
	if parsed, parseErr := strconv.ParseUint(numericReference, 10, 64); parseErr == nil && parsed > 0 && strconv.FormatUint(parsed, 10) == numericReference {
		query = query.Where("id = ?", parsed)
	} else {
		query = query.Where("msg_id = ?", messageReference)
	}
	var rows []model.MessageHub
	if err := query.Order("id ASC").Limit(2).Find(&rows).Error; err != nil {
		return nil, err
	}
	if len(rows) != 1 {
		return nil, nil
	}
	return &rows[0], nil
}

func (r *MessageHubRepository) CustomerQuoteAuthors(ctx context.Context, origin *model.MessageHub, events []string, sequences []int64) ([]model.MessageHub, error) {
	if len(events) == 0 && len(sequences) == 0 {
		return nil, nil
	}
	query, err := customerConversation(ctx, r.db, origin)
	if err != nil {
		return nil, err
	}
	var authors []model.MessageHub
	err = query.Select("msg_id", "sender_id", "sender_name", "client_seq", "installation_id").
		Where("msg_id IN ? OR client_seq IN ?", events, sequences).Find(&authors).Error
	return authors, err
}
