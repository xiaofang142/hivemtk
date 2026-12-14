package repository

import (
	"testing"

	"hivemtk-user/internal/browser_automation/model"
	"hivemtk-user/internal/pkg/testutil"
)

func TestAuditDigestSequenceFollowsSessionOrdinalAcrossBatches(t *testing.T) {
	db := testutil.NewTestDB(t, &model.BrowserAuditDigest{})
	digests := []model.BrowserAuditDigest{
		{SessionID: 7, Ordinal: 2, FirstSeq: 4, LastSeq: 5, PrevSeq: 3, RowCount: 2},
		{SessionID: 8, Ordinal: 1, FirstSeq: 1, LastSeq: 2, RowCount: 2},
		{SessionID: 7, Ordinal: 1, FirstSeq: 1, LastSeq: 3, RowCount: 3},
	}
	if err := db.Create(&digests).Error; err != nil {
		t.Fatal(err)
	}
	rows, err := NewBrowserAuditDigestRepositoryWithDB(db).ListBySessionID(t.Context(), 7)
	if err != nil || len(rows) != 2 || rows[0].ID != digests[2].ID || rows[1].ID != digests[0].ID || rows[1].PrevSeq != rows[0].LastSeq {
		t.Fatalf("会话摘要顺序 %v，错误 %v", rows, err)
	}
}
