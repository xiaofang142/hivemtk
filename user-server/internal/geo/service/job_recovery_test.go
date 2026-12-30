package service

import (
	"context"
	"errors"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"hivemtk-user/internal/geo/model"
	"hivemtk-user/internal/geo/repository"
	"hivemtk-user/internal/pkg/db"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/testutil"

	"github.com/robfig/cron/v3"
	"gorm.io/gorm"
)

func recoveryTestManager(t *testing.T, mode tenant.Mode) (*JobManager, *gorm.DB) {
	t.Helper()
	oldMode := tenant.CurrentMode()
	tenant.SetMode(mode)
	t.Cleanup(func() { tenant.SetMode(oldMode) })
	database := testutil.NewTestDB(t, &model.GeoJobRun{}, &model.GeoConfig{})
	oldDB := testGlobalDBSwap(t, database)
	t.Cleanup(func() { db.SetTestDB(oldDB) })
	return &JobManager{
		runRepo:    repository.NewGeoJobRunRepositoryWithDB(database),
		cfgRepo:    repository.NewGeoConfigRepositoryWithDB(database),
		accessRepo: &fakeGeoAccessRepository{allowed: true},
		running:    map[jobKey]*atomic.Bool{},
		specs:      map[jobKey]string{},
		entryID:    map[jobKey]cron.EntryID{},
	}, database
}

func awaitRecoveryJob(t *testing.T, m *JobManager, name string, tid uint) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for m.runningState(jobKey{name: name, tenant: tid}) && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if m.runningState(jobKey{name: name, tenant: tid}) {
		t.Fatal("任务未在测试预算内结束")
	}
}

func TestSetupGeoJobs_PreservesAnotherInstanceRunningRecord(t *testing.T) {
	m, database := recoveryTestManager(t, tenant.ModeOff)
	ctx := tenant.ContextWithDefault(context.Background())
	run := &model.GeoJobRun{JobName: JobNegativeMonitor, Trigger: "cron", Status: "running", StartedAt: time.Now()}
	if err := m.runRepo.Create(ctx, run); err != nil {
		t.Fatal(err)
	}
	lock, acquired, err := repository.NewGeoJobLockRepositoryWithDB(database).Acquire(ctx, advisoryLockKey(lockKey(run.JobName, tenant.DefaultTenantID)))
	if err != nil || !acquired {
		t.Fatalf("预置另一实例任务锁失败: acquired=%v err=%v", acquired, err)
	}
	t.Cleanup(func() {
		if err := lock.Release(context.Background()); err != nil {
			t.Error(err)
		}
	})
	oldManager := GetGeoJobManager()
	jobManager = m
	t.Cleanup(func() { jobManager = oldManager })
	SetupGeoJobs(newFakeScheduler())
	actual, err := m.runRepo.Latest(ctx, run.JobName)
	if err != nil {
		t.Fatal(err)
	}
	if actual.Status != "running" || actual.FinishedAt != nil {
		t.Fatalf("新实例注册调度不能改写另一实例仍持锁的任务: %+v", actual)
	}
}

func TestStartJobForTenant_RecoversOnlyExpiredOwnedJobRecords(t *testing.T) {
	m, database := recoveryTestManager(t, tenant.ModeOn)
	m.lockRepo = repository.NewGeoJobLockRepositoryWithDB(database)
	ctx := tenant.WithTenantID(context.Background(), 43)
	old := time.Now().Add(-time.Hour)
	fixtures := []model.GeoJobRun{
		{TenantID: 43, JobName: "recovery_scope", Trigger: "cron", Status: "running", StartedAt: old},
		{TenantID: 44, JobName: "recovery_scope", Trigger: "cron", Status: "running", StartedAt: old},
		{TenantID: 43, JobName: "other_job", Trigger: "cron", Status: "running", StartedAt: old},
		{TenantID: 43, JobName: "recovery_scope", Trigger: "cron", Status: "running", StartedAt: time.Now()},
		{TenantID: 43, JobName: "recovery_scope", Trigger: "cron", Status: "success", StartedAt: old, Summary: "completed"},
	}
	for i := range fixtures {
		if err := m.runRepo.Create(tenant.WithTenantID(context.Background(), fixtures[i].TenantID), &fixtures[i]); err != nil {
			t.Fatal(err)
		}
	}
	def := geoJobDef{Name: "recovery_scope", Timeout: time.Minute, Fn: func(context.Context) (string, error) { return "ok", nil }}
	if !m.startJobForTenant(def, ctx, "manual", 43) {
		t.Fatal("取得任务锁后应能启动")
	}
	awaitRecoveryJob(t, m, def.Name, 43)
	for i, fixture := range fixtures {
		var actual model.GeoJobRun
		if err := database.WithContext(tenant.WithTenantID(context.Background(), fixture.TenantID)).First(&actual, fixture.ID).Error; err != nil {
			t.Fatal(err)
		}
		if i == 0 {
			if actual.Status != "failed" || actual.FinishedAt == nil || !strings.Contains(actual.Error, "结果未知") {
				t.Errorf("仅旧轮次应回收并保留执行结果未知的事实: %+v", actual)
			}
		} else if actual.Status != fixture.Status || actual.Summary != fixture.Summary || actual.FinishedAt != nil {
			t.Errorf("不应改写其他租户、任务、未超时或已终结记录: before=%+v after=%+v", fixture, actual)
		}
	}
}

func TestStartJobForTenant_NoRecoveryWithoutOwnedLock(t *testing.T) {
	for _, tc := range []struct {
		name    string
		lock    repository.GeoJobLockRepository
		started bool
	}{
		{name: "not_wired", started: true},
		{name: "lock_error", lock: &fakeJobLockRepo{err: errors.New("lock unavailable")}, started: true},
		{name: "held_by_other", lock: &fakeJobLockRepo{acquired: false}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m, _ := recoveryTestManager(t, tenant.ModeOn)
			m.lockRepo = tc.lock
			ctx := tenant.WithTenantID(context.Background(), 43)
			run := &model.GeoJobRun{JobName: "recovery_unowned", Trigger: "cron", Status: "running", StartedAt: time.Now().Add(-time.Hour)}
			if err := m.runRepo.Create(ctx, run); err != nil {
				t.Fatal(err)
			}
			def := geoJobDef{Name: run.JobName, Timeout: time.Minute, Fn: func(context.Context) (string, error) { return "ok", nil }}
			if started := m.startJobForTenant(def, ctx, "manual", 43); started != tc.started {
				t.Fatalf("started=%v want=%v", started, tc.started)
			}
			awaitRecoveryJob(t, m, def.Name, 43)
			rows, _, err := m.runRepo.List(ctx, run.JobName, 1, 10)
			if err != nil {
				t.Fatal(err)
			}
			for _, actual := range rows {
				if actual.ID == run.ID && (actual.Status != "running" || actual.FinishedAt != nil) {
					t.Fatalf("未持锁时不得推断旧轮次已停止: %+v", actual)
				}
			}
		})
	}
}

func TestStartJobForTenant_RecoveryFailureReleasesLockAndSkipsWork(t *testing.T) {
	m, database := recoveryTestManager(t, tenant.ModeOn)
	lock := &recordingLockRepo{acquired: true}
	m.lockRepo = lock
	if err := database.Callback().Update().Before("gorm:update").Register("test:reject_job_recovery", func(tx *gorm.DB) {
		_ = tx.AddError(errors.New("recovery write unavailable"))
	}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = database.Callback().Update().Remove("test:reject_job_recovery") })
	var calls atomic.Int32
	def := geoJobDef{Name: "recovery_failure", Timeout: time.Minute, Fn: func(context.Context) (string, error) {
		calls.Add(1)
		return "ok", nil
	}}
	ctx := tenant.WithTenantID(context.Background(), 43)
	started := m.startJobForTenant(def, ctx, "manual", 43)
	awaitRecoveryJob(t, m, def.Name, 43)
	if started || calls.Load() != 0 {
		t.Errorf("旧轮次回收失败时不应创建新执行: started=%v calls=%d", started, calls.Load())
	}
	if atomic.LoadInt32(&lock.releases) != 1 {
		t.Errorf("回收失败必须释放分布式锁，实际 %d", atomic.LoadInt32(&lock.releases))
	}
}
