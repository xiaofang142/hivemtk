package service

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"strings"
	"sync"

	"hivemtk-user/internal/model"
)

func leadRoleOf(jd *LeadJudgement) string {
	if jd == nil {
		return "unknown"
	}
	return normalizeLeadRole(jd.LeadRole)
}

func leadDemandKeyFor(hub model.MessageHub, subject, project, direction string) string {
	scope := strings.TrimSpace(hub.GroupCode) + ":" + strings.TrimSpace(hub.AccountID)
	if hub.IsGroup {
		scope += ":g:" + strings.TrimSpace(hub.GroupID)
	} else {
		scope += ":c:" + strings.TrimSpace(hub.ConversationID)
	}
	s := strings.TrimSpace(subject)
	if s == "" {
		s = "unknown"
	}
	p := strings.TrimSpace(project)
	if p == "" {
		p = "unknown"
	}
	d := strings.TrimSpace(direction)
	if d == "" {
		d = "unknown"
	}
	raw := fmt.Sprintf("%s|%s|%s|%s", scope, s, p, d)
	sum := sha256.Sum256([]byte(raw))
	return "demand:" + hex.EncodeToString(sum[:12])
}

func leadDemandIDFor(hub model.MessageHub, subject string, firstEvidenceHubID uint) string {
	scope := strings.TrimSpace(hub.GroupCode) + ":" + strings.TrimSpace(hub.AccountID)
	if hub.IsGroup {
		scope += ":g:" + strings.TrimSpace(hub.GroupID)
	} else {
		scope += ":c:" + strings.TrimSpace(hub.ConversationID)
	}
	if firstEvidenceHubID == 0 || strings.TrimSpace(subject) == "" || scope == "" {
		return ""
	}
	encoded, err := json.Marshal([]any{hub.TenantID, scope, strings.TrimSpace(subject), firstEvidenceHubID})
	if err != nil {
		return ""
	}
	sum := sha256.Sum256(encoded)
	return "demand:" + hex.EncodeToString(sum[:24])
}

type LeadEvidenceVersions struct {
	mu   sync.Mutex
	seen map[string]leadEvidenceState
}

type leadEvidenceState struct {
	version uint64
	ids     map[string]bool
}

func NewLeadEvidenceVersions() *LeadEvidenceVersions {
	return &LeadEvidenceVersions{seen: make(map[string]leadEvidenceState)}
}

func (v *LeadEvidenceVersions) ShouldAppend(clueID string, version uint64, messageID string) bool {
	v.mu.Lock()
	defer v.mu.Unlock()
	if v.seen == nil {
		v.seen = make(map[string]leadEvidenceState)
	}
	st := v.seen[clueID]
	if st.ids == nil {
		st.ids = make(map[string]bool)
	}
	if version <= st.version {
		return false
	}
	st.version, st.ids = version, make(map[string]bool)
	if st.ids[messageID] {
		return false
	}
	st.ids[messageID] = true
	v.seen[clueID] = st
	return true
}
