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
)

func supplyChainNotificationTemplateTestDatabase(t *testing.T) repository.SupplyChainNotificationTemplateRepository {
	t.Helper()
	database := testutil.NewTestDB(t,
		&model.SupplyChainNotificationTemplateRevision{},
		&model.SupplyChainNotificationTemplateState{},
		&model.SupplyChainNotificationTemplateRelease{},
	)
	if err := migrations.NewSupplyChainMigration(database).Up(tenant.WithTenantID(context.Background(), 1)); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		tenant.ResetRegistryForTest()
		tenant.SetMode(tenant.ModeOff)
	})
	return repository.NewSupplyChainNotificationTemplateRepositoryWithDB(database)
}

func TestSupplyChainNotificationTemplateRepository_CreateRevisionIsTenantScopedAndUnique(t *testing.T) {
	tenant.SetMode(tenant.ModeOn)
	repositoryInstance := supplyChainNotificationTemplateTestDatabase(t)
	ctx := tenant.WithTenantID(context.Background(), 71)
	revision := model.SupplyChainNotificationTemplateRevision{
		TenantID: 71, TemplateKey: "wecom", Version: 1, Title: "合成标题", Body: "合成正文 {{customer_name}}",
		VariableSchemaJSON: `{"customer_name":"string"}`, SensitivityPolicy: "safe_task",
	}
	created, err := repositoryInstance.CreateRevision(ctx, 9, revision)
	if err != nil {
		t.Fatal(err)
	}
	if created.ID == "" || created.CreatedBy != 9 || created.Status != "draft" {
		t.Fatalf("unexpected created revision: %+v", created)
	}
	if _, err := repositoryInstance.CreateRevision(ctx, 9, revision); !errors.Is(err, repository.ErrSupplyChainNotificationTemplateConflict) {
		t.Fatalf("duplicate revision should conflict, got %v", err)
	}
	crossTenant := revision
	crossTenant.TenantID = 72
	if _, err := repositoryInstance.CreateRevision(ctx, 9, crossTenant); !errors.Is(err, repository.ErrSupplyChainNotificationTemplateUnavailable) {
		t.Fatalf("cross-tenant revision should be unavailable, got %v", err)
	}
	otherTenantCtx := tenant.WithTenantID(context.Background(), 72)
	if _, err := repositoryInstance.CreateRevision(otherTenantCtx, 9, crossTenant); err != nil {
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
}

func TestSupplyChainNotificationTemplateRepository_PublishRollbackAndDisableTrackReleases(t *testing.T) {
	tenant.SetMode(tenant.ModeOn)
	repositoryInstance := supplyChainNotificationTemplateTestDatabase(t)
	ctx := tenant.WithTenantID(context.Background(), 73)
	for _, version := range []uint{1, 2} {
		_, err := repositoryInstance.CreateRevision(ctx, 9, model.SupplyChainNotificationTemplateRevision{
			TenantID: 73, TemplateKey: "feishu", Version: version, Title: "合成标题",
			Body: "合成正文", VariableSchemaJSON: `{}`, SensitivityPolicy: "safe_task",
		})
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
	if err != nil || len(releases) != 4 {
		t.Fatalf("unexpected release history: %+v err=%v", releases, err)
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
	})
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
			created, err := repositoryInstance.CreateRevision(ctx, 9, revision)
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
}
