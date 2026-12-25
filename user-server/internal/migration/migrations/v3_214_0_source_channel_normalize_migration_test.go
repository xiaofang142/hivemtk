package migrations

import (
	"context"
	"testing"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/testutil"
)

type sourceChannelValueRow struct {
	ID            string
	SourceChannel *string
}

func TestSourceChannelNormalizeMigrationNormalizesLegacyValuesIdempotently(t *testing.T) {
	database := testutil.NewTestDB(t, &model.Customer{}, &model.Clue{})
	ctx := context.Background()
	customerValues := map[string]string{
		"cust-xhs":     "xhs",
		"cust-weixin":  "weixin",
		"cust-wecomcs": "wecom_cs",
		"cust-wechat":  "wechat",
		"cust-douyin":  " Douyin ",
		"cust-sagex":   "sagex",
		"cust-custom":  "custom",
		"cust-empty":   "",
		"cust-unknown": "Unknown_Raw",
	}
	for id, value := range customerValues {
		row := &model.Customer{TenantID: 1, ID: id, Name: id, Tags: "[]", ChurnRisk: "low"}
		if err := database.Create(row).Error; err != nil {
			t.Fatalf("seed customer %s: %v", id, err)
		}
		if err := database.Exec("UPDATE customers SET source_channel = ? WHERE id = ?", value, id).Error; err != nil {
			t.Fatalf("seed raw source_channel %s: %v", id, err)
		}
	}
	if err := database.Exec("UPDATE customers SET source_channel = NULL WHERE id = ?", "cust-empty").Error; err != nil {
		t.Fatalf("seed null source_channel: %v", err)
	}
	clueValues := map[string]string{
		"clue-xhs":     "xhs",
		"clue-weixin":  "weixin",
		"clue-wecomcs": "wecom_cs",
		"clue-custom":  "custom",
		"clue-empty":   "",
	}
	clueIDs := make(map[string]string, len(clueValues))
	for key, value := range clueValues {
		row := &model.Clue{TenantID: 1, SourceID: key, Name: key, SourceChannel: value}
		if err := database.Create(row).Error; err != nil {
			t.Fatalf("seed clue %s: %v", key, err)
		}
		clueIDs[key] = row.ID
		if err := database.Exec("UPDATE clues SET source_channel = ? WHERE id = ?", value, row.ID).Error; err != nil {
			t.Fatalf("seed raw clue source_channel %s: %v", key, err)
		}
	}
	if err := database.Exec("UPDATE clues SET source_channel = NULL WHERE id = ?", clueIDs["clue-empty"]).Error; err != nil {
		t.Fatalf("seed null clue source_channel: %v", err)
	}

	migration := NewSourceChannelNormalizeMigration(database)
	for run := 1; run <= 2; run++ {
		if err := migration.Up(ctx); err != nil {
			t.Fatalf("migration Up run %d: %v", run, err)
		}
	}

	wantCustomers := map[string]string{
		"cust-xhs":     "xiaohongshu",
		"cust-weixin":  "wechat",
		"cust-wecomcs": "wecom",
		"cust-wechat":  "wechat",
		"cust-douyin":  "douyin",
		"cust-sagex":   "sagex",
		"cust-custom":  "custom",
		"cust-unknown": "unknown_raw",
	}
	var customerRows []sourceChannelValueRow
	if err := database.Raw("SELECT id, source_channel FROM customers WHERE id LIKE 'cust-%' ORDER BY id").Scan(&customerRows).Error; err != nil {
		t.Fatalf("load customers: %v", err)
	}
	if len(customerRows) != len(customerValues) {
		t.Fatalf("customer rows=%d want %d", len(customerRows), len(customerValues))
	}
	for _, row := range customerRows {
		if row.ID == "cust-empty" {
			if row.SourceChannel != nil {
				t.Fatalf("null source_channel must remain null, got %q", *row.SourceChannel)
			}
			continue
		}
		if row.SourceChannel == nil || *row.SourceChannel != wantCustomers[row.ID] {
			t.Fatalf("customer %s source_channel=%v want %q", row.ID, row.SourceChannel, wantCustomers[row.ID])
		}
	}

	wantClues := map[string]string{
		"clue-xhs":     "xiaohongshu",
		"clue-weixin":  "wechat",
		"clue-wecomcs": "wecom",
		"clue-custom":  "custom",
	}
	var clueRows []sourceChannelValueRow
	if err := database.Raw("SELECT id, source_channel FROM clues WHERE id IN ? ORDER BY id", mapValues(clueIDs)).Scan(&clueRows).Error; err != nil {
		t.Fatalf("load clues: %v", err)
	}
	if len(clueRows) != len(clueValues) {
		t.Fatalf("clue rows=%d want %d", len(clueRows), len(clueValues))
	}
	bySQLID := make(map[string]string, len(clueIDs))
	for key, sqlID := range clueIDs {
		bySQLID[sqlID] = wantClues[key]
	}
	for _, row := range clueRows {
		if row.ID == clueIDs["clue-empty"] {
			if row.SourceChannel != nil {
				t.Fatalf("empty clue source_channel must remain unchanged, got %q", *row.SourceChannel)
			}
			continue
		}
		if row.SourceChannel == nil || *row.SourceChannel != bySQLID[row.ID] {
			t.Fatalf("clue %s source_channel=%v want %q", row.ID, row.SourceChannel, bySQLID[row.ID])
		}
	}
}

func mapValues(values map[string]string) []string {
	out := make([]string, 0, len(values))
	for _, value := range values {
		out = append(out, value)
	}
	return out
}

func TestSourceChannelNormalizeMigrationSkipsMissingColumnsAndRejectsMissingInputs(t *testing.T) {
	database := testutil.NewTestDB(t)
	migration := NewSourceChannelNormalizeMigration(database)
	ctx := context.Background()
	if err := migration.Up(ctx); err != nil {
		t.Fatalf("missing tables should be skipped: %v", err)
	}
	if migration.Version() != "v3.214.0" || migration.Name() == "" || migration.Description() == "" {
		t.Fatalf("migration metadata invalid: %s %s %s", migration.Version(), migration.Name(), migration.Description())
	}
	if err := (*SourceChannelNormalizeMigration)(nil).Up(ctx); err == nil {
		t.Fatal("nil migration must fail")
	}
	if err := NewSourceChannelNormalizeMigration(nil).Up(ctx); err == nil {
		t.Fatal("nil db must fail")
	}
	if err := NewSourceChannelNormalizeMigration(database).Up(nil); err == nil {
		t.Fatal("nil ctx must fail")
	}
	if err := migration.Down(ctx); err != nil {
		t.Fatalf("down must be no-op: %v", err)
	}
}
