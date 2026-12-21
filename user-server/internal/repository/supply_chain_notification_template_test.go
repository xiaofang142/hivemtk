package repository_test

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"

	"hivemtk-user/internal/migration/migrations"
	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/testutil"
	"hivemtk-user/internal/repository"

	"gorm.io/gorm"
)

func supplyChainNotificationTemplateTestDatabaseWithDB(t *testing.T) (*gorm.DB, repository.SupplyChainNotificationTemplateRepository) {
	t.Helper()
	database := testutil.NewTestDB(t,
		&model.SupplyChainNotificationTemplateRevision{},
		&model.SupplyChainNotificationTemplateState{},
		&model.SupplyChainNotificationTemplateRelease{},
	)
	migrationContext := tenant.WithTenantID(context.Background(), 1)
	if err := migrations.NewSupplyChainMigration(database).Up(migrationContext); err != nil {
		t.Fatal(err)
	}
	if err := migrations.NewSupplyChainNotificationTemplateCreateActionMigration(database).Up(migrationContext); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		tenant.ResetRegistryForTest()
		tenant.SetMode(tenant.ModeOff)
	})
	return database, repository.NewSupplyChainNotificationTemplateRepositoryWithDB(database)
}

func supplyChainNotificationTemplateTestDatabase(t *testing.T) repository.SupplyChainNotificationTemplateRepository {
	t.Helper()
	_, templateRepository := supplyChainNotificationTemplateTestDatabaseWithDB(t)
	return templateRepository
}

func TestSupplyChainNotificationTemplateRepository_CreateRevisionIsTenantScopedAndUnique(t *testing.T) {
	tenant.SetMode(tenant.ModeOn)
	repositoryInstance := supplyChainNotificationTemplateTestDatabase(t)
	ctx := tenant.WithTenantID(context.Background(), 71)
	revision := model.SupplyChainNotificationTemplateRevision{
		TenantID: 71, TemplateKey: "wecom", Version: 1, Title: "合成标题", Body: "合成正文 {{customer_name}}",
		VariableSchemaJSON: `{"customer_name":"string"}`, SensitivityPolicy: "safe_task",
	}
	created, err := repositoryInstance.CreateRevision(ctx, 9, revision, "initial draft")
	if err != nil {
		t.Fatal(err)
	}
	if created.ID == "" || created.CreatedBy != 9 || created.Status != "draft" {
		t.Fatalf("unexpected created revision: %+v", created)
	}
	releases, err := repositoryInstance.ListReleases(ctx, 71, "wecom")
	if err != nil || len(releases) != 1 || releases[0].Action != "create" || releases[0].TenantID != 71 ||
		releases[0].TemplateKey != "wecom" || releases[0].FromVersion != 0 || releases[0].ToVersion != 1 ||
		releases[0].ActorUserID != 9 || releases[0].Reason != "initial draft" {
		t.Fatalf("unexpected create release: %+v err=%v", releases, err)
	}
	if _, err := repositoryInstance.CreateRevision(ctx, 9, revision, "duplicate draft"); !errors.Is(err, repository.ErrSupplyChainNotificationTemplateConflict) {
		t.Fatalf("duplicate revision should conflict, got %v", err)
	}
	releases, err = repositoryInstance.ListReleases(ctx, 71, "wecom")
	if err != nil || len(releases) != 1 || releases[0].Action != "create" {
		t.Fatalf("duplicate revision must not add release: %+v err=%v", releases, err)
	}
	crossTenant := revision
	crossTenant.TenantID = 72
	if _, err := repositoryInstance.CreateRevision(ctx, 9, crossTenant, "cross tenant draft"); !errors.Is(err, repository.ErrSupplyChainNotificationTemplateUnavailable) {
		t.Fatalf("cross-tenant revision should be unavailable, got %v", err)
	}
	otherTenantCtx := tenant.WithTenantID(context.Background(), 72)
	if _, err := repositoryInstance.CreateRevision(otherTenantCtx, 9, crossTenant, "cross tenant draft"); err != nil {
		t.Fatal(err)
	}
	revisions, err := repositoryInstance.ListRevisions(ctx, 71, "wecom")
	if err != nil || len(revisions) != 1 || revisions[0].ID != created.ID {
		t.Fatalf("unexpected tenant revisions: %+v err=%v", revisions, err)
	}
	otherRevisions, err := repositoryInstance.ListRevisions(otherTenantCtx, 72, "wecom")
	if err != nil || len(otherRevisions) != 1 || otherRevisions[0].TenantID != 72 {
		t.Fatalf("unexpected other-tenant revisions: %+v err=%v", otherRevisions, err)
	}
	otherReleases, err := repositoryInstance.ListReleases(otherTenantCtx, 72, "wecom")
	if err != nil || len(otherReleases) != 1 || otherReleases[0].Action != "create" || otherReleases[0].TenantID != 72 ||
		otherReleases[0].Reason != "cross tenant draft" {
		t.Fatalf("unexpected other-tenant releases: %+v err=%v", otherReleases, err)
	}
}

func TestSupplyChainNotificationTemplateRepository_PublishRollbackAndDisableTrackReleases(t *testing.T) {
	tenant.SetMode(tenant.ModeOn)
	repositoryInstance := supplyChainNotificationTemplateTestDatabase(t)
	ctx := tenant.WithTenantID(context.Background(), 73)
	for _, draft := range []struct {
		version uint
		reason  string
	}{{version: 1, reason: "draft v1"}, {version: 2, reason: "draft v2"}} {
		_, err := repositoryInstance.CreateRevision(ctx, 9, model.SupplyChainNotificationTemplateRevision{
			TenantID: 73, TemplateKey: "feishu", Version: draft.version, Title: "合成标题",
			Body: "合成正文", VariableSchemaJSON: `{}`, SensitivityPolicy: "safe_task",
		}, draft.reason)
		if err != nil {
			t.Fatal(err)
		}
	}
	if _, err := repositoryInstance.FindActiveRevision(ctx, 73, "feishu"); !errors.Is(err, repository.ErrSupplyChainNotificationTemplateNotFound) {
		t.Fatalf("unpublished template should not be active, got %v", err)
	}
	release, err := repositoryInstance.PublishRevision(ctx, 73, 9, "feishu", 1, "initial release")
	if err != nil || release.Action != "publish" || release.FromVersion != 0 || release.ToVersion != 1 || release.Reason != "initial release" {
		t.Fatalf("unexpected first publish: %+v err=%v", release, err)
	}
	nextRelease, err := repositoryInstance.PublishRevision(ctx, 73, 9, "feishu", 2, "next release")
	if err != nil || nextRelease.Reason != "next release" {
		t.Fatal(err)
	}
	active, err := repositoryInstance.FindActiveRevision(ctx, 73, "feishu")
	if err != nil || active.Version != 2 || active.Status != "active" {
		t.Fatalf("unexpected active revision: %+v err=%v", active, err)
	}
	rollback, err := repositoryInstance.RollbackRevision(ctx, 73, 9, "feishu", 1, "restore stable")
	if err != nil || rollback.Action != "rollback" || rollback.FromVersion != 2 || rollback.ToVersion != 1 || rollback.Reason != "restore stable" {
		t.Fatalf("unexpected rollback: %+v err=%v", rollback, err)
	}
	active, err = repositoryInstance.FindActiveRevision(ctx, 73, "feishu")
	if err != nil || active.Version != 1 {
		t.Fatalf("rollback should restore version 1: %+v err=%v", active, err)
	}
	if _, err := repositoryInstance.RollbackRevision(ctx, 73, 9, "feishu", 99, "missing"); !errors.Is(err, repository.ErrSupplyChainNotificationTemplateNotFound) {
		t.Fatalf("unknown rollback version should be not found, got %v", err)
	}
	disabled, err := repositoryInstance.DisableTemplate(ctx, 73, 9, "feishu", "pause rollout")
	if err != nil || disabled.Action != "disable" || disabled.FromVersion != 1 || disabled.ToVersion != 0 || disabled.Reason != "pause rollout" {
		t.Fatalf("unexpected disable: %+v err=%v", disabled, err)
	}
	if _, err := repositoryInstance.RollbackRevision(ctx, 73, 9, "feishu", 1, " "); !errors.Is(err, repository.ErrSupplyChainNotificationTemplateInvalid) {
		t.Fatalf("blank release reason should be rejected, got %v", err)
	}
	if _, err := repositoryInstance.FindActiveRevision(ctx, 73, "feishu"); !errors.Is(err, repository.ErrSupplyChainNotificationTemplateDisabled) {
		t.Fatalf("disabled template should be rejected, got %v", err)
	}
	if _, err := repositoryInstance.PublishRevision(ctx, 73, 9, "feishu", 2, "retry"); !errors.Is(err, repository.ErrSupplyChainNotificationTemplateDisabled) {
		t.Fatalf("publish on disabled template should be rejected, got %v", err)
	}
	if _, err := repositoryInstance.ListReleases(ctx, 73, "feishu"); err != nil {
		t.Fatal(err)
	}
	releases, err := repositoryInstance.ListReleases(ctx, 73, "feishu")
	if err != nil || len(releases) != 6 {
		t.Fatalf("unexpected release history: %+v err=%v", releases, err)
	}
	createReasons := map[string]bool{}
	for _, release := range releases {
		if release.Action == "create" {
			createReasons[release.Reason] = true
		}
	}
	if !createReasons["draft v1"] || !createReasons["draft v2"] || len(createReasons) != 2 {
		t.Fatalf("create releases must persist draft reasons: %+v", releases)
	}
}

func TestSupplyChainNotificationTemplateRepository_ListRevisionsRejectsInvalidTemplateKey(t *testing.T) {
	tenant.SetMode(tenant.ModeOn)
	repositoryInstance := supplyChainNotificationTemplateTestDatabase(t)
	ctx := tenant.WithTenantID(context.Background(), 71)
	for _, templateKey := range []string{"", " ", "sms", "WeCom"} {
		if _, err := repositoryInstance.ListRevisions(ctx, 71, templateKey); !errors.Is(err, repository.ErrSupplyChainNotificationTemplateInvalid) {
			t.Fatalf("invalid template key %q must map to invalid, got %v", templateKey, err)
		}
	}
}

func TestSupplyChainNotificationTemplateRepository_GetRevisionIsTenantScoped(t *testing.T) {
	tenant.SetMode(tenant.ModeOn)
	repositoryInstance := supplyChainNotificationTemplateTestDatabase(t)
	ctx := tenant.WithTenantID(context.Background(), 71)
	created, err := repositoryInstance.CreateRevision(ctx, 9, model.SupplyChainNotificationTemplateRevision{
		TenantID: 71, TemplateKey: "wecom", Version: 1, Title: "合成标题", Body: "合成正文 {{detail_url}}",
		VariableSchemaJSON: `[{"name":"detail_url","type":"link","required":true,"sensitivity":"internal","min_length":1,"max_length":256}]`,
		SensitivityPolicy:  "safe_task",
	}, "draft with link")
	if err != nil {
		t.Fatal(err)
	}
	loaded, err := repositoryInstance.GetRevision(ctx, 71, "wecom", 1)
	if err != nil || loaded == nil || loaded.ID != created.ID || loaded.TenantID != 71 || loaded.TemplateKey != "wecom" ||
		loaded.Version != 1 || loaded.SensitivityPolicy != "safe_task" || !strings.Contains(loaded.VariableSchemaJSON, `"detail_url"`) {
		t.Fatalf("unexpected loaded revision: %+v err=%v", loaded, err)
	}
	if _, err := repositoryInstance.GetRevision(ctx, 71, "wecom", 2); !errors.Is(err, repository.ErrSupplyChainNotificationTemplateNotFound) {
		t.Fatalf("missing revision must map to not found, got %v", err)
	}
	if _, err := repositoryInstance.GetRevision(ctx, 71, "sms", 1); !errors.Is(err, repository.ErrSupplyChainNotificationTemplateInvalid) {
		t.Fatalf("invalid template key must map to invalid, got %v", err)
	}
	otherTenantCtx := tenant.WithTenantID(context.Background(), 72)
	if _, err := repositoryInstance.GetRevision(otherTenantCtx, 72, "wecom", 1); !errors.Is(err, repository.ErrSupplyChainNotificationTemplateNotFound) {
		t.Fatalf("cross-tenant revision read must be not found, got %v", err)
	}
}

func TestSupplyChainNotificationTemplateRepository_CreateRevisionConcurrentUniqueConflict(t *testing.T) {
	tenant.SetMode(tenant.ModeOn)
	repositoryInstance := supplyChainNotificationTemplateTestDatabase(t)
	ctx := tenant.WithTenantID(context.Background(), 71)
	revision := model.SupplyChainNotificationTemplateRevision{
		TenantID: 71, TemplateKey: "wecom", Version: 1, Title: "合成标题", Body: "合成正文 {{detail_url}}",
		VariableSchemaJSON: `[{"name":"detail_url","type":"link","required":true,"sensitivity":"internal","min_length":1,"max_length":256}]`,
		SensitivityPolicy:  "safe_task",
	}
	const workers = 8
	start := make(chan struct{})
	results := make(chan error, workers)
	successes := make(chan struct{}, workers)
	var waitGroup sync.WaitGroup
	for index := 0; index < workers; index++ {
		waitGroup.Add(1)
		go func() {
			defer waitGroup.Done()
			<-start
			created, err := repositoryInstance.CreateRevision(ctx, 9, revision, "concurrent draft")
			if err == nil {
				if created == nil || created.ID == "" {
					results <- errors.New("created revision missing identity")
					return
				}
				successes <- struct{}{}
				return
			}
			results <- err
		}()
	}
	close(start)
	waitGroup.Wait()
	close(results)
	close(successes)
	if len(successes) != 1 {
		t.Fatalf("concurrent create must persist exactly one revision, got %d successes", len(successes))
	}
	for err := range results {
		if !errors.Is(err, repository.ErrSupplyChainNotificationTemplateConflict) {
			t.Fatalf("losing concurrent create must map to conflict, got %v", err)
		}
	}
	releases, err := repositoryInstance.ListReleases(ctx, 71, "wecom")
	if err != nil || len(releases) != 1 || releases[0].Action != "create" || releases[0].ActorUserID != 9 ||
		releases[0].Reason != "concurrent draft" || releases[0].FromVersion != 0 || releases[0].ToVersion != 1 {
		t.Fatalf("concurrent create must persist exactly one create release: %+v err=%v", releases, err)
	}
}

func TestSupplyChainNotificationTemplateRepository_CreateRevisionRejectsInvalidReason(t *testing.T) {
	tenant.SetMode(tenant.ModeOn)
	repositoryInstance := supplyChainNotificationTemplateTestDatabase(t)
	ctx := tenant.WithTenantID(context.Background(), 75)
	revision := model.SupplyChainNotificationTemplateRevision{
		TenantID: 75, TemplateKey: "wecom", Version: 1, Title: "合成标题", Body: "合成正文",
		VariableSchemaJSON: `{}`, SensitivityPolicy: "safe_task",
	}
	for _, reason := range []string{"", "   ", "\t\n", strings.Repeat("a", 501), strings.Repeat("长", 167)} {
		if _, err := repositoryInstance.CreateRevision(ctx, 9, revision, reason); !errors.Is(err, repository.ErrSupplyChainNotificationTemplateInvalid) {
			t.Fatalf("invalid reason %q must map to invalid, got %v", reason, err)
		}
	}
	revisions, err := repositoryInstance.ListRevisions(ctx, 75, "wecom")
	if err != nil || len(revisions) != 0 {
		t.Fatalf("invalid reason must not persist revision: %+v err=%v", revisions, err)
	}
	releases, err := repositoryInstance.ListReleases(ctx, 75, "wecom")
	if err != nil || len(releases) != 0 {
		t.Fatalf("invalid reason must not persist release: %+v err=%v", releases, err)
	}
}

func TestSupplyChainNotificationTemplateRepository_CreateRevisionRollsBackWhenReleaseInsertFails(t *testing.T) {
	tenant.SetMode(tenant.ModeOn)
	database, repositoryInstance := supplyChainNotificationTemplateTestDatabaseWithDB(t)
	callbackName := "test:fail_supply_chain_template_release_insert"
	if err := database.Callback().Create().Before("gorm:create").Register(callbackName, func(tx *gorm.DB) {
		if tx.Statement == nil {
			return
		}
		if _, ok := tx.Statement.Dest.(*model.SupplyChainNotificationTemplateRelease); ok {
			tx.AddError(errors.New("injected release insert failure"))
		}
	}); err != nil {
		t.Fatal(err)
	}
	defer database.Callback().Create().Remove(callbackName)
	ctx := tenant.WithTenantID(context.Background(), 76)
	revision := model.SupplyChainNotificationTemplateRevision{
		TenantID: 76, TemplateKey: "wecom", Version: 1, Title: "合成标题", Body: "合成正文",
		VariableSchemaJSON: `{}`, SensitivityPolicy: "safe_task",
	}
	if _, err := repositoryInstance.CreateRevision(ctx, 9, revision, "rollback draft"); !errors.Is(err, repository.ErrSupplyChainNotificationTemplateUnavailable) {
		t.Fatalf("release insert failure must map to unavailable, got %v", err)
	}
	if _, err := repositoryInstance.GetRevision(ctx, 76, "wecom", 1); !errors.Is(err, repository.ErrSupplyChainNotificationTemplateNotFound) {
		t.Fatalf("failed release insert must roll back revision, got %v", err)
	}
	releases, err := repositoryInstance.ListReleases(ctx, 76, "wecom")
	if err != nil || len(releases) != 0 {
		t.Fatalf("failed release insert must not persist release: %+v err=%v", releases, err)
	}
}
