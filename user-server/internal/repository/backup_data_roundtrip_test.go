// backup_data_roundtrip_test.go 备份恢复字段完整性回归（F-S013-03/04）。
//
// clues / short_links 的旧导出只投影少量列：灾难恢复后线索丢了 one_id/customer_id/
// status/lead_role/evidence 等列，短链丢了 password/expire_time/status，且软删线索
// 会被当成活行复活。这里做真实库 round-trip：导出 → 解析 → 抹掉活行 → 恢复 → 字段比对。
package repository

import (
	"context"
	"testing"
	"time"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/utils/bcrypt"
)

// TestBackupDataClueRoundTripPreservesAllColumnsAndDeleted 线索全列往返 + 软删不复活。
func TestBackupDataClueRoundTripPreservesAllColumnsAndDeleted(t *testing.T) {
	db := bdSetupDB(t)
	repo := NewBackupDataRepositoryWithDB(db)
	sys := tenant.WithSystemScope(context.Background())

	const liveID = "bd-clue-full-1"
	const deletedID = "bd-clue-deleted-1"

	bdSeedMap(t, db, "clues", map[string]any{
		"tenant_id":           bdTenantA,
		"id":                  liveID,
		"source_id":           "src-1",
		"account":             "acc-1",
		"type":                int64(2),
		"is_verify":           int64(1),
		"name":                "Full Clue",
		"city":                "Shanghai",
		"address":             "Somewhere 1",
		"desc":                "desc",
		"one_id":              "one-abc",
		"customer_id":         "cust-9",
		"status":              "qualified",
		"lead_role":           "demand",
		"level":               "hot",
		"intent_score":        int64(88),
		"message_id":          "msg-1",
		"conversation_id":     "conv-1",
		"source_channel":      "wecom",
		"evidence_json":       `[{"kind":"quote","text":"hello"}]`,
		"summary":             "summary text",
		"feedback_status":     "valid",
		"followup_suggestion": "call back",
		"create_time":         int64(1733000000),
	})
	bdSeedMap(t, db, "clues", map[string]any{
		"tenant_id": bdTenantB,
		"id":        deletedID,
		"name":      "Deleted Clue",
		"status":    "new",
	})
	if err := db.WithContext(sys).Where("id = ?", deletedID).Delete(&model.Clue{}).Error; err != nil {
		t.Fatalf("软删线索种子失败: %v", err)
	}

	raw, err := repo.DumpClues(sys)
	if err != nil {
		t.Fatalf("DumpClues: %v", err)
	}
	rows := bdDecodeRows(t, raw)
	if len(rows) != 1 {
		t.Fatalf("DumpClues 行数 = %d, want 1（软删线索不得导出）: %v", len(rows), rows)
	}
	got := rows[0]

	checks := map[string]any{
		"tenant_id":       float64(bdTenantA),
		"id":              liveID,
		"one_id":          "one-abc",
		"customer_id":     "cust-9",
		"status":          "qualified",
		"lead_role":       "demand",
		"level":           "hot",
		"intent_score":    float64(88),
		"message_id":      "msg-1",
		"conversation_id": "conv-1",
		"source_channel":  "wecom",
		"summary":         "summary text",
		"feedback_status": "valid",
		"create_time":     float64(1733000000),
	}
	for k, want := range checks {
		if got[k] != want {
			t.Errorf("导出列 %s = %v (%T), want %v (%T)", k, got[k], got[k], want, want)
		}
	}
	if got["evidence_json"] == nil {
		t.Errorf("导出缺 evidence_json: %v", got)
	}

	// 模拟灾难恢复：抹掉活行（含硬删，软删行保留），再用导出 JSON 恢复。
	if err := db.WithContext(sys).Unscoped().Where("id = ?", liveID).Delete(&model.Clue{}).Error; err != nil {
		t.Fatalf("清空线索失败: %v", err)
	}
	for _, row := range rows {
		if err := repo.RestoreClue(sys, row); err != nil {
			t.Fatalf("RestoreClue: %v", err)
		}
	}

	var restored model.Clue
	if err := db.WithContext(sys).Unscoped().Where("id = ?", liveID).First(&restored).Error; err != nil {
		t.Fatalf("回读恢复线索失败: %v", err)
	}
	if restored.OneID != "one-abc" || restored.CustomerID != "cust-9" ||
		restored.Status != "qualified" || restored.LeadRole != "demand" ||
		restored.Level != "hot" || restored.IntentScore != 88 ||
		restored.SourceChannel != "wecom" || restored.Summary != "summary text" ||
		restored.EvidenceJSON == "" || restored.CreateTime != 1733000000 {
		t.Errorf("恢复后线索字段丢失: %+v", restored)
	}
	if restored.DeletedAt.Valid {
		t.Error("恢复出的线索带 deleted_at")
	}

	var liveDeleted int64
	if err := db.WithContext(sys).Model(&model.Clue{}).Where("id = ?", deletedID).Count(&liveDeleted).Error; err != nil {
		t.Fatalf("统计已删线索失败: %v", err)
	}
	if liveDeleted != 0 {
		t.Error("已软删线索被备份恢复复活成活行")
	}
	var softDeleted int64
	if err := db.WithContext(sys).Unscoped().Model(&model.Clue{}).
		Where("id = ? AND deleted_at IS NOT NULL", deletedID).Count(&softDeleted).Error; err != nil {
		t.Fatalf("统计软删线索失败: %v", err)
	}
	if softDeleted != 1 {
		t.Errorf("软删线索行数 = %d, want 1（应保持删除状态）", softDeleted)
	}
}

// TestBackupDataShortLinkRoundTripPreservesSecurityFields 短链安全字段往返。
func TestBackupDataShortLinkRoundTripPreservesSecurityFields(t *testing.T) {
	db := bdSetupDB(t)
	repo := NewBackupDataRepositoryWithDB(db)
	sys := tenant.WithSystemScope(context.Background())

	expire := time.Now().Add(-2 * time.Hour).UTC().Truncate(time.Second)
	const passwordHash = "$2a$10$abcdefghijklmnopqrstuvABCDEFGHIJKLMNOPQRSTUVWXYZ0123"
	// 用 map 播种：model.ShortLink.Status 带 `default:1`，结构体 Create 会把显式 0
	// 当零值吞成默认 1 —— 那样测试根本造不出「已停用/过期链接」的现场。
	bdSeedMap(t, db, "short_links", map[string]any{
		"tenant_id":    bdTenantA,
		"short_code":   "bd-sec-1",
		"original_url": "https://example.com/gated",
		"title":        "gated link",
		"description":  "needs password",
		"domain_id":    77,
		"password":     passwordHash,
		"expire_time":  expire,
		"click_count":  42,
		"status":       0,
	})

	raw, err := repo.DumpShortLinks(sys)
	if err != nil {
		t.Fatalf("DumpShortLinks: %v", err)
	}
	rows := bdDecodeRows(t, raw)
	if len(rows) != 1 {
		t.Fatalf("DumpShortLinks 行数 = %d, want 1", len(rows))
	}
	row := rows[0]
	if row["password"] != passwordHash {
		t.Errorf("导出 password = %v, want 摘要原文", row["password"])
	}
	if row["expire_time"] == nil {
		t.Error("导出缺 expire_time")
	}
	if row["status"] != float64(0) {
		t.Errorf("导出 status = %v, want 0", row["status"])
	}
	if row["domain_id"] != float64(77) || row["click_count"] != float64(42) ||
		row["title"] != "gated link" || row["description"] != "needs password" {
		t.Errorf("导出字段不完整: %v", row)
	}

	if err := db.WithContext(sys).Where("short_code = ?", "bd-sec-1").Delete(&model.ShortLink{}).Error; err != nil {
		t.Fatalf("清空短链失败: %v", err)
	}
	for _, r := range rows {
		if err := repo.RestoreShortLink(sys, r); err != nil {
			t.Fatalf("RestoreShortLink: %v", err)
		}
	}

	var restored model.ShortLink
	if err := db.WithContext(sys).Where("short_code = ?", "bd-sec-1").First(&restored).Error; err != nil {
		t.Fatalf("回读恢复短链失败: %v", err)
	}
	if restored.Password != passwordHash {
		t.Errorf("恢复后 password 丢失: %q", restored.Password)
	}
	if restored.ExpireTime == nil || !restored.ExpireTime.UTC().Equal(expire) {
		t.Errorf("恢复后 expire_time = %v, want %v", restored.ExpireTime, expire)
	}
	if restored.Status != 0 {
		t.Errorf("恢复后 status = %d, want 0（不得回落默认 1 变永久公开）", restored.Status)
	}
	if restored.DomainID != 77 || restored.ClickCount != 42 ||
		restored.Title != "gated link" || restored.Description != "needs password" {
		t.Errorf("恢复后字段丢失: %+v", restored)
	}
	if err := bcrypt.CheckPassword(restored.Password, "wrong"); err == nil {
		t.Error("恢复后的短链密码校验被绕过")
	}
}
