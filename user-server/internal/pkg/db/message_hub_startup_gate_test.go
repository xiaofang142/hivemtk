package db

import (
	"context"
	"errors"
	"fmt"
	"os"
	"reflect"
	"strings"
	"testing"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/testutil"
)

func TestMessageHubAccountIndex_StartupGate(t *testing.T) {
	for _, scenario := range []struct {
		name       string
		definition string
		concurrent bool
		wantPanic  bool
	}{
		{name: "ready"},
		{name: "missing_is_created", definition: "missing"},
		{name: "create_failure_preserves_rows", definition: "missing", concurrent: true, wantPanic: true},
		{name: "non_unique", definition: "CREATE INDEX uni_message_hub_platform_msg_conv ON message_hub (tenant_id,platform,account_id,msg_id,conversation_id,direction)", wantPanic: true},
		{name: "partial", definition: "CREATE UNIQUE INDEX uni_message_hub_platform_msg_conv ON message_hub (tenant_id,platform,account_id,msg_id,conversation_id,direction) WHERE deleted_at IS NULL", wantPanic: true},
		{name: "expression", definition: "CREATE UNIQUE INDEX uni_message_hub_platform_msg_conv ON message_hub (tenant_id,platform,lower(account_id),msg_id,conversation_id,direction)", wantPanic: true},
		{name: "included_column", definition: "CREATE UNIQUE INDEX uni_message_hub_platform_msg_conv ON message_hub (tenant_id,platform,account_id,msg_id,conversation_id,direction) INCLUDE (group_id)", wantPanic: true},
		{name: "legacy_without_tenant_is_upgraded", definition: "CREATE UNIQUE INDEX uni_message_hub_platform_msg_conv ON message_hub (platform,account_id,msg_id,conversation_id,direction)"},
		{name: "unknown_columns", definition: "CREATE UNIQUE INDEX uni_message_hub_platform_msg_conv ON message_hub (tenant_id,id)", wantPanic: true},
		{name: "deferred", definition: "ALTER TABLE message_hub ADD CONSTRAINT uni_message_hub_platform_msg_conv UNIQUE (tenant_id,platform,account_id,msg_id,conversation_id,direction) DEFERRABLE", wantPanic: true},
		{name: "invalid_concurrent_index", concurrent: true, definition: "CREATE UNIQUE INDEX CONCURRENTLY uni_message_hub_platform_msg_conv ON message_hub (tenant_id,platform,account_id,msg_id,conversation_id,direction)", wantPanic: true},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			database := testutil.NewTestDB(t, &model.MessageHub{})
			testutil.ResetSchema(t, database, &model.MessageHub{})
			t.Cleanup(func() { testutil.ResetSchema(t, database, &model.MessageHub{}) })
			database = database.WithContext(tenant.WithSystemScope(context.Background()))
			previous := DB
			DB = database
			t.Cleanup(func() { DB = previous })
			if scenario.definition != "" {
				if err := database.Exec("DROP INDEX " + batchM5HubIndexName).Error; err != nil {
					t.Fatal(err)
				}
			}
			first := batchM5HubRow("douyin", "startup-gate-event", "startup-gate-conversation")
			if err := database.Create(first).Error; err != nil {
				t.Fatal(err)
			}
			if scenario.concurrent {
				duplicate := batchM5HubRow(first.Platform, first.MsgID, first.ConversationID)
				if err := database.Create(duplicate).Error; err != nil {
					t.Fatal(err)
				}
			}
			if scenario.definition != "" && scenario.definition != "missing" {
				err := database.Exec(scenario.definition).Error
				if scenario.concurrent {
					if err == nil || !strings.Contains(err.Error(), "23505") {
						t.Fatalf("invalid-index fixture requires failed concurrent unique build: %v", err)
					}
				} else if err != nil {
					t.Fatal(err)
				}
			}
			if !scenario.concurrent {
				for _, statement := range []string{
					"ALTER TABLE message_hub ADD CONSTRAINT uni_message_hub_msg_id UNIQUE (msg_id)",
					"CREATE UNIQUE INDEX uni_message_hub_msg_id_conv ON message_hub (msg_id,conversation_id)",
				} {
					if err := database.Exec(statement).Error; err != nil {
						t.Fatal(err)
					}
				}
			}
			var before []model.MessageHub
			if err := database.Order("id").Find(&before).Error; err != nil {
				t.Fatal(err)
			}
			var startupFailure any
			func() {
				defer func() { startupFailure = recover() }()
				postMigrateMessageHubUniqueIndex()
			}()
			if scenario.wantPanic {
				if startupFailure == nil || !strings.Contains(fmt.Sprint(startupFailure), "message_hub") {
					t.Fatalf("incompatible index allowed startup: %v", startupFailure)
				}
				if !scenario.concurrent && !batchM5ConstraintPresent(t, database, batchM5LegacyConst) {
					t.Fatal("failed migration committed removal of the legacy constraint")
				}
			} else {
				if startupFailure != nil {
					t.Fatalf("compatible migration blocked startup: %v", startupFailure)
				}
				unique, partial, columns, exists := batchM5IndexShape(t, database, batchM5HubIndexName)
				if !exists || !unique || partial || columns != "tenant_id,platform,account_id,msg_id,conversation_id,direction" {
					t.Fatalf("migration returned without canonical identity: %v %v %v %s", exists, unique, partial, columns)
				}
				if batchM5ConstraintPresent(t, database, batchM5LegacyConst) {
					t.Fatal("successful migration retained the narrow legacy constraint")
				}
			}
			var after []model.MessageHub
			if err := database.Order("id").Find(&after).Error; err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(before, after) {
				t.Fatal("startup gate changed synthetic message rows")
			}
		})
	}
}

func TestMessageHubAccountIndex_CanceledMigrationRejectsStartup(t *testing.T) {
	database := testutil.NewTestDB(t, &model.MessageHub{})
	previous := DB
	contextWithCancellation, cancel := context.WithCancel(context.Background())
	cancel()
	DB = database.WithContext(contextWithCancellation)
	t.Cleanup(func() { DB = previous })
	var startupFailure any
	func() {
		defer func() { startupFailure = recover() }()
		postMigrateMessageHubUniqueIndex()
	}()
	startupError, ok := startupFailure.(error)
	if !ok || !errors.Is(startupError, context.Canceled) {
		t.Fatalf("transaction error did not prevent startup with original cause: %v", startupFailure)
	}
}

func TestMessageHubAccountIndex_AutoMigrateRejectsIncompatibleIndex(t *testing.T) {
	database := batchM4StartupDB(t)
	if startupFailure := batchM4RunStartup(t); startupFailure != nil {
		t.Fatalf("baseline startup failed: %v", startupFailure)
	}
	testutil.ResetSchema(t, database, &model.MessageHub{})
	t.Cleanup(func() { testutil.ResetSchema(t, database, &model.MessageHub{}) })
	for _, statement := range []string{
		"DROP INDEX uni_message_hub_platform_msg_conv",
		"CREATE INDEX uni_message_hub_platform_msg_conv ON message_hub (tenant_id,platform,account_id,msg_id,conversation_id,direction)",
	} {
		if err := database.Exec(statement).Error; err != nil {
			t.Fatal(err)
		}
	}
	startupFailure := batchM4RunStartup(t)
	if startupFailure == nil || !strings.Contains(fmt.Sprint(startupFailure), "message_hub") {
		t.Fatalf("AutoMigrate returned past an incompatible message identity index: %v", startupFailure)
	}
}

func TestMessageHubAccountIndex_DeploymentSchemaSnapshot(t *testing.T) {
	query, err := os.ReadFile("../../../../deploy/message_hub_schema.sql")
	if err != nil {
		t.Fatal(err)
	}
	database := testutil.NewTestDB(t, &model.MessageHub{})
	testutil.ResetSchema(t, database, &model.MessageHub{})
	t.Cleanup(func() { testutil.ResetSchema(t, database, &model.MessageHub{}) })
	readSnapshot := func() string {
		t.Helper()
		var identity string
		if err := database.Raw(string(query)).Row().Scan(&identity); err != nil {
			t.Fatal(err)
		}
		return identity
	}
	accountIdentity := readSnapshot()
	if !strings.Contains(accountIdentity, "|tenant_id,platform,account_id,msg_id,conversation_id,direction|") {
		t.Fatalf("snapshot did not recognize six-column identity: %s", accountIdentity)
	}
	for _, statement := range []string{
		"DROP INDEX uni_message_hub_platform_msg_conv",
		"CREATE UNIQUE INDEX uni_message_hub_platform_msg_conv ON message_hub (tenant_id,platform,msg_id,conversation_id,direction)",
	} {
		if err := database.Exec(statement).Error; err != nil {
			t.Fatal(err)
		}
	}
	legacyIdentity := readSnapshot()
	if legacyIdentity == accountIdentity || !strings.Contains(legacyIdentity, "|tenant_id,platform,msg_id,conversation_id,direction|") {
		t.Fatalf("snapshot did not distinguish legacy schema: %s", legacyIdentity)
	}
	for _, statement := range []string{
		"DROP INDEX uni_message_hub_platform_msg_conv",
		"CREATE INDEX uni_message_hub_platform_msg_conv ON message_hub (tenant_id,platform,msg_id,conversation_id,direction)",
	} {
		if err := database.Exec(statement).Error; err != nil {
			t.Fatal(err)
		}
	}
	var identity string
	if err := database.Raw(string(query)).Row().Scan(&identity); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(identity, "|false|true|true|true|") {
		t.Fatalf("schema snapshot lost the non-unique state: %s", identity)
	}
}
