package bridge

// outbox 查询器测试替身。
//
// 原定义在 handler_http_b3_test.go（该文件因 SSE 端点下线被删），但
// sse_outbound_claim_b11_test.go 仍复用它们；这些类型描述的是
// GET /outbox 的游标语义，与 SSE 传输本身无关，故单独保留。

import (
	"context"

	"hivemtk-user/internal/model"
)

type fakeOutboxQuerier struct {
	rows []model.MessageHub

	lastSinceID uint64

	firstSinceID   uint64
	firstSinceSeen bool
}

func (f *fakeOutboxQuerier) FetchOutboundSince(_ context.Context, channel, accountID string, sinceID uint64, limit int) ([]model.MessageHub, error) {
	if !f.firstSinceSeen {
		f.firstSinceID = sinceID
		f.firstSinceSeen = true
	}
	f.lastSinceID = sinceID
	out := make([]model.MessageHub, 0, len(f.rows))
	for _, r := range f.rows {
		if r.GroupCode != channel || r.AccountID != accountID {
			continue
		}
		if uint64(r.ID) <= sinceID {
			continue
		}
		cp := r
		out = append(out, cp)
		if len(out) >= limit {
			break
		}
	}
	return out, nil
}

func b3Rows() []model.MessageHub {
	mk := func(id uint, conv, content string) model.MessageHub {
		return model.MessageHub{
			ID:             id,
			GroupCode:      "douyin",
			AccountID:      "1",
			ConversationID: conv,
			Direction:      "outbound",
			Status:         "pending",
			MsgType:        "text",
			Content:        content,
		}
	}
	return []model.MessageHub{mk(1, "conv_a", "m1"), mk(2, "conv_b", "m2"), mk(3, "conv_c", "m3")}
}
