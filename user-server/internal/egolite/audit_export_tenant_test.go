package egolite

import (
	"context"
	"testing"

	"hivemtk-user/internal/browsercore"
	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/testutil"
)

func TestExportSessionMultiTenantSubqueries(t *testing.T) {
	db := testutil.NewTestDB(t, &model.EgoliteSession{}, &model.EgoliteRound{},
		&model.EgoliteExecution{}, &model.EgoEventLog{})
	sess := &model.EgoliteSession{UserID: 11, Engine: "ego", Mode: "ops", SpaceName: "s-exp-tenant",
		State: browsercore.SessionFailed}
	if err := db.Create(sess).Error; err != nil {
		t.Fatal(err)
	}
	exec := &model.EgoliteExecution{UserID: 11, Origin: "session", SpaceName: "s-exp-tenant",
		Round: 1, State: model.EgoExecFailed}
	if err := db.Create(exec).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&model.EgoliteRound{SessionID: sess.ID, ExecutionID: exec.ID, UserID: 11,
		RoundNo: 1, Ok: boolPtr(true)}).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&model.EgoEventLog{ExecutionID: exec.ID, Seq: 1, Type: "action"}).Error; err != nil {
		t.Fatal(err)
	}

	prev := tenant.CurrentMode()
	tenant.SetMode(tenant.ModeOn)
	t.Cleanup(func() { tenant.SetMode(prev) })

	exp, err := ExportSession(tenant.WithTenantID(context.Background(), 1), db, 11, sess.ID, true)
	if err != nil {
		t.Fatalf("多租户下导出失败: %v", err)
	}
	if len(exp.Rounds) != 1 || len(exp.Executions) != 1 || len(exp.Events) != 1 {
		t.Fatalf("导出链不完整: rounds=%d execs=%d events=%d",
			len(exp.Rounds), len(exp.Executions), len(exp.Events))
	}
}
