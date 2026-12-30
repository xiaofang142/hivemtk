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

func TestAllGeoJobsRequireTenantAccess(t *testing.T) {
	for _, def := range geoJobDefs {
		t.Run(def.Name, func(t *testing.T) {
			m, _ := newTestJobManager(t)
			counter := &countingRunRepo{GeoJobRunRepository: m.runRepo}
			m.runRepo = counter
			access := &fakeGeoAccessRepository{allowed: false}
			m.accessRepo = access
			outcome, err := m.TriggerForTenantOutcome(tenant.WithTenantID(context.Background(), 18), def.Name)
			if err != nil || outcome != GeoJobTriggerAccessDenied {
				t.Fatalf("denied job outcome=%q err=%v, want %q", outcome, err, GeoJobTriggerAccessDenied)
			}
			if counter.creates != 0 {
				t.Fatalf("denied job must not create run record: creates=%d", counter.creates)
			}
			if len(access.tenants) != 1 || access.tenants[0] != 18 {
				t.Fatalf("gate must check requesting tenant 18: %v", access.tenants)
			}
		})
	}
	def := geoJobDef{
		Name:    JobSOVRefresh,
		Timeout: time.Second,
		Fn: func(context.Context) (string, error) {
			return "ok", nil
		},
	}
	m, _ := newTestJobManager(t)
	m.accessRepo = &fakeGeoAccessRepository{allowed: true}
	if !m.startJobForTenant(def, tenant.WithTenantID(context.Background(), 18), "manual", 18) {
		t.Fatal("explicit GEO access should start non-keyword GEO job")
	}
	deadline := time.Now().Add(2 * time.Second)
	k := jobKey{name: JobSOVRefresh, tenant: 18}
	for m.runningState(k) && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if m.runningState(k) {
		t.Fatal("allowed non-keyword job did not finish")
	}
}

func TestTriggerOutcomeDistinguishesAccessAndRuntimeStates(t *testing.T) {
	m, _ := newTestJobManager(t)
	ctx := tenant.WithTenantID(context.Background(), 18)
	m.accessRepo = &fakeGeoAccessRepository{err: errors.New("lookup failed")}
	outcome, err := m.TriggerForTenantOutcome(ctx, JobNegativeMonitor)
	if err != nil || outcome != GeoJobTriggerAccessCheckFailed {
		t.Fatalf("lookup error outcome=%q err=%v", outcome, err)
	}
	m.accessRepo = nil
	outcome, err = m.TriggerForTenantOutcome(ctx, JobNegativeMonitor)
	if err != nil || outcome != GeoJobTriggerAccessCheckFailed {
		t.Fatalf("nil access repo outcome=%q err=%v", outcome, err)
	}
	m.accessRepo = &fakeGeoAccessRepository{allowed: true}
	k := jobKey{name: JobNegativeMonitor, tenant: 18}
	m.runningFor(k).Store(true)
	outcome, err = m.TriggerForTenantOutcome(ctx, JobNegativeMonitor)
	m.runningFor(k).Store(false)
	if err != nil || outcome != GeoJobTriggerAlreadyRunning {
		t.Fatalf("running job outcome=%q err=%v", outcome, err)
	}
	m.lockRepo = &recordingLockRepo{acquired: false}
	outcome, err = m.TriggerForTenantOutcome(ctx, JobNegativeMonitor)
	if err != nil || outcome != GeoJobTriggerLocked {
		t.Fatalf("locked job outcome=%q err=%v", outcome, err)
	}
	m.lockRepo = nil
	alreadyRunningKey := jobKey{name: JobSourceSync, tenant: 18}
	m.runningFor(alreadyRunningKey).Store(true)
	otherAccess := &fakeGeoAccessRepository{allowed: true}
	m.accessRepo = otherAccess
	outcome, err = m.TriggerForTenantOutcome(ctx, JobSourceSync)
	m.runningFor(alreadyRunningKey).Store(false)
	if err != nil || outcome != GeoJobTriggerAlreadyRunning {
		t.Fatalf("already running allowed job outcome=%q err=%v", outcome, err)
	}
}

var _ repository.GeoAccessRepository = (*fakeGeoAccessRepository)(nil)
