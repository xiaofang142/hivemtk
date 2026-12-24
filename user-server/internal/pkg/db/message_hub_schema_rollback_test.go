package db

import (
	"context"
	"errors"
	"os"
	"reflect"
	"strings"
	"testing"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/testutil"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

func TestMessageHubAccountIndex_LegacyRollback(t *testing.T) {
	rollbackSQL, err := os.ReadFile("../../../../.specify/bugs/outbound-schema-compat-20261203/legacy-rollback.sql")
	if err != nil {
		t.Fatalf("read executable rollback: %v", err)
	}
	verificationSQL, err := os.ReadFile("../../../../.specify/bugs/outbound-schema-compat-20261203/verify-message-schema.sql")
	if err != nil {
		t.Fatalf("read schema verification: %v", err)
	}
	for _, scenario := range []struct {
		name            string
		legacyCollision bool
		unexpectedIndex bool
		deferrableIndex bool
		wantError       string
	}{
		{name: "without_legacy_collisions"},
		{name: "cross_account_collision", legacyCollision: true, wantError: "duplicate legacy message identities exist"},
		{name: "unexpected_index", unexpectedIndex: true, wantError: "unexpected message identity index"},
		{name: "deferrable_legacy_identity", deferrableIndex: true, wantError: "unexpected message identity index"},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			database := testutil.NewTestDB(t, &model.MessageHub{})
			t.Cleanup(func() { testutil.ResetSchema(t, database, &model.MessageHub{}) })
			testutil.ResetSchema(t, database, &model.MessageHub{})
			systemDatabase := database.WithContext(tenant.WithSystemScope(context.Background()))
			first := batchM5HubRow("douyin", "rollback-event-a", "rollback-conversation")
			first.AccountID = "rollback-account-a"
			second := batchM5HubRow("douyin", "rollback-event-b", "rollback-conversation")
			second.AccountID = "rollback-account-b"
			if scenario.legacyCollision {
				second.MsgID = first.MsgID
			}
			for _, message := range []*model.MessageHub{first, second} {
				if err := systemDatabase.Create(message).Error; err != nil {
					t.Fatalf("seed rollback message: %v", err)
				}
			}
			if scenario.unexpectedIndex {
				if err := systemDatabase.Exec("DROP INDEX uni_message_hub_platform_msg_conv").Error; err != nil {
					t.Fatalf("remove account index: %v", err)
				}
				if err := systemDatabase.Exec("CREATE UNIQUE INDEX uni_message_hub_platform_msg_conv ON message_hub (tenant_id, id)").Error; err != nil {
					t.Fatalf("install unexpected index: %v", err)
				}
			}
			if scenario.deferrableIndex {
				if err := systemDatabase.Exec("DROP INDEX uni_message_hub_platform_msg_conv").Error; err != nil {
					t.Fatalf("remove account index: %v", err)
				}
				if err := systemDatabase.Exec(`ALTER TABLE message_hub ADD CONSTRAINT uni_message_hub_platform_msg_conv
					UNIQUE (tenant_id, group_code, msg_id, conversation_id, direction) DEFERRABLE`).Error; err != nil {
					t.Fatalf("install deferrable legacy identity: %v", err)
				}
			}
			var before []model.MessageHub
			if err := systemDatabase.Order("id").Find(&before).Error; err != nil {
				t.Fatalf("snapshot synthetic rows: %v", err)
			}
			executeSchemaScript := func(schemaSQL []byte) error {
				return systemDatabase.Connection(func(connection *gorm.DB) error {
					_, executionError := connection.Statement.ConnPool.ExecContext(connection.Statement.Context, string(schemaSQL))
					if executionError != nil {
						_, rollbackError := connection.Statement.ConnPool.ExecContext(connection.Statement.Context, "ROLLBACK")
						return errors.Join(executionError, rollbackError)
					}
					return nil
				})
			}
			if err := executeSchemaScript(verificationSQL); err != nil {
				t.Fatalf("verify schema before rollback: %v", err)
			}
			err := executeSchemaScript(rollbackSQL)
			if scenario.wantError != "" {
				if err == nil || !strings.Contains(err.Error(), scenario.wantError) {
					t.Fatalf("unsafe rollback was not rejected: %v", err)
				}
			} else {
				if err != nil {
					t.Fatalf("rollback without legacy collision: %v", err)
				}
				if err := executeSchemaScript(rollbackSQL); err != nil {
					t.Fatalf("repeat completed rollback: %v", err)
				}
			}
			if err := executeSchemaScript(verificationSQL); err != nil {
				t.Fatalf("verify schema after rollback attempt: %v", err)
			}
			var after []model.MessageHub
			if err := systemDatabase.Order("id").Find(&after).Error; err != nil {
				t.Fatalf("read rows after rollback attempt: %v", err)
			}
			if !reflect.DeepEqual(before, after) {
				t.Fatal("rollback changed or removed a synthetic message")
			}
			unique, partial, columns, exists := batchM5IndexShape(t, systemDatabase, batchM5HubIndexName)
			wantColumns := "tenant_id,group_code,msg_id,conversation_id,direction"
			if scenario.legacyCollision {
				wantColumns = "tenant_id,group_code,account_id,msg_id,conversation_id,direction"
			} else if scenario.unexpectedIndex {
				wantColumns = "tenant_id,id"
			}
			if !exists || !unique || partial || columns != wantColumns {
				t.Fatalf("unexpected rollback index: exists=%v unique=%v partial=%v columns=%s", exists, unique, partial, columns)
			}
			if scenario.wantError == "" {
				duplicate := batchM5HubRow(first.GroupCode, first.MsgID, first.ConversationID)
				duplicate.AccountID = first.AccountID
				result := systemDatabase.Clauses(clause.OnConflict{
					Columns:   []clause.Column{{Name: "tenant_id"}, {Name: "group_code"}, {Name: "msg_id"}, {Name: "conversation_id"}, {Name: "direction"}},
					DoNothing: true,
				}).Create(duplicate)
				if result.Error != nil || result.RowsAffected != 0 {
					t.Fatalf("legacy conflict target not restored: affected=%d err=%v", result.RowsAffected, result.Error)
				}
			}
		})
	}
}
