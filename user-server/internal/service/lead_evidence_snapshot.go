package service

import (
	"strings"

	"hivemtk-user/internal/model"
)

type LeadEvidenceSnapshot struct {
	Messages  []model.MessageHub
	byID      map[string]bool
	Watermark uint64
	Version   uint64
}

func NewLeadEvidenceSnapshot(hubs []model.MessageHub) *LeadEvidenceSnapshot {
	s := &LeadEvidenceSnapshot{byID: make(map[string]bool)}
	seen := make(map[string]bool)
	for _, h := range hubs {
		id := strings.TrimSpace(h.MsgID)
		if id == "" || seen[id] || strings.HasPrefix(id, "history_") {
			continue
		}
		seen[id] = true
		s.byID[id] = true
		s.Messages = append(s.Messages, h)
		if uint64(h.ID) > s.Watermark {
			s.Watermark = uint64(h.ID)
		}
	}
	return s
}

func (s *LeadEvidenceSnapshot) ReferencesValid(ids []string) bool {
	if s == nil || len(ids) == 0 {
		return false
	}
	for _, id := range ids {
		id = strings.TrimSpace(id)
		if id == "" || strings.HasPrefix(id, "history_") || !s.byID[id] {
			return false
		}
	}
	return true
}

func (s *LeadEvidenceSnapshot) RealMessageIDs() []string {
	if s == nil {
		return nil
	}
	out := make([]string, 0, len(s.Messages))
	for _, m := range s.Messages {
		id := strings.TrimSpace(m.MsgID)
		if id != "" && !strings.HasPrefix(id, "history_") {
			out = append(out, id)
		}
	}
	return out
}
