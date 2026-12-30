package service

import (
	"context"
	"errors"
	"testing"
	"time"

	"hivemtk-user/internal/geo/repository"
	"hivemtk-user/internal/pkg/tenant"
)

type fakeGeoAccessRepository struct {
	allowed bool
	err     error
	tenants []uint
}

func (f *fakeGeoAccessRepository) HasExplicitAccess(ctx context.Context) (bool, error) {
	id, _ := tenant.FromContext(ctx)
	f.tenants = append(f.tenants, id)
	return f.allowed, f.err
}

func TestKeywordPipelineTenantGateDeniesWithoutExplicitAccess(t *testing.T) {
	m, _ := newTestJobManager(t)
	counter := &countingRunRepo{GeoJobRunRepository: m.runRepo}
	m.runRepo = counter
	access := &fakeGeoAccessRepository{allowed: false}
	m.accessRepo = access

	started, err := m.TriggerForTenant(tenant.WithTenantID(context.Background(), 18), JobKeywordPipeline)
	if err != nil || started {
		t.Fatalf("denied keyword pipeline must not start: started=%v err=%v", started, err)
	}
	if counter.creates != 0 {
		t.Fatalf("denied keyword pipeline must not create run record: creates=%d", counter.creates)
	}
	if len(access.tenants) != 1 || access.tenants[0] != 18 {
		t.Fatalf("gate must check requesting tenant 18: %v", access.tenants)
	}

	started, err = m.StartJob(JobKeywordPipeline, "manual")
	if err != nil || started {
		t.Fatalf("denied StartJob must not start: started=%v err=%v", started, err)
	}
	if counter.creates != 0 {
		t.Fatalf("denied StartJob must not create run record: creates=%d", counter.creates)
	}
}

func TestKeywordPipelineTenantGateFailsClosedOnLookupErrorOrNilRepo(t *testing.T) {
	m, _ := newTestJobManager(t)
	m.accessRepo = &fakeGeoAccessRepository{err: errors.New("lookup failed")}
	started, err := m.TriggerForTenant(tenant.WithTenantID(context.Background(), 18), JobKeywordPipeline)
	if err != nil || started {
		t.Fatalf("lookup error must deny keyword pipeline: started=%v err=%v", started, err)
	}
	m.accessRepo = nil
	started, err = m.TriggerForTenant(tenant.WithTenantID(context.Background(), 18), JobKeywordPipeline)
	if err != nil || started {
		t.Fatalf("nil access repo must deny keyword pipeline: started=%v err=%v", started, err)
	}
}

func TestKeywordPipelineTenantGateAllowsExplicitAccess(t *testing.T) {
	m, _ := newTestJobManager(t)
	m.accessRepo = &fakeGeoAccessRepository{allowed: true}
	def := geoJobDef{
		Name:    JobKeywordPipeline,
		Timeout: time.Second,
		Fn: func(context.Context) (string, error) {
			return "ok", nil
		},
	}
	ctx := tenant.WithTenantID(context.Background(), 18)
	if !m.startJobForTenant(def, ctx, "manual", 18) {
		t.Fatal("explicit GEO access should start keyword pipeline")
	}
	k := jobKey{name: JobKeywordPipeline, tenant: 18}
	deadline := time.Now().Add(2 * time.Second)
	for m.runningState(k) && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if m.runningState(k) {
		t.Fatal("keyword pipeline did not finish")
	}
	runs, total, err := m.runRepo.List(ctx, JobKeywordPipeline, 1, 10)
	if err != nil || total != 1 {
		t.Fatalf("allowed keyword pipeline should create run record: total=%d err=%v", total, err)
	}
	if runs[0].Status != "success" {
		t.Fatalf("run status=%s error=%s", runs[0].Status, runs[0].Error)
	}
}

func TestNonKeywordGeoJobDoesNotRequireTenantAccess(t *testing.T) {
	m, _ := newTestJobManager(t)
	m.accessRepo = &fakeGeoAccessRepository{allowed: false}
	def := geoJobDef{
		Name:    JobSOVRefresh,
		Timeout: time.Second,
		Fn: func(context.Context) (string, error) {
			return "ok", nil
		},
	}
	if !m.startJobForTenant(def, tenant.WithTenantID(context.Background(), 18), "manual", 18) {
		t.Fatal("non-keyword GEO job should not be blocked by keyword tenant gate")
	}
}

var _ repository.GeoAccessRepository = (*fakeGeoAccessRepository)(nil)
