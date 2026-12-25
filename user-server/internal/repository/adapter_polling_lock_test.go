package repository

import (
	"context"
	"testing"
	"time"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/testutil"
)

// TestAdapterPollingLockRepository_BasicFlow 验证 repository 层
// Telegram Polling 分布式锁的基本流程（抢占/释放/心跳）
func TestAdapterPollingLockRepository_BasicFlow(t *testing.T) {
	db := testutil.NewTestDB(t, &model.AdapterAccount{})
	acc := &model.AdapterAccount{
		ID:          700,
		AccountName: "test-acc-700",
		BotToken:    "test-token-700",
		Status:      1,
	}
	if err := db.Create(acc).Error; err != nil {
		t.Fatalf("seed 失败: %v", err)
	}
	ctx := context.Background()
	repo := NewAdapterPollingLockRepositoryWithDB("telegram", db)

	workerA := "host-A:11111"
	workerB := "host-B:22222"

	acqA, _, err := repo.TryAcquirePollingLock(ctx, workerA, 700)
	if err != nil {
		t.Fatalf("Worker A 抢占失败: %v", err)
	}
	if !acqA {
		t.Fatalf("Worker A 抢占应成功（初始空闲）")
	}

	acqB, infoB, err := repo.TryAcquirePollingLock(ctx, workerB, 700)
	if err != nil {
		t.Fatalf("Worker B 抢占查询失败: %v", err)
	}
	if acqB {
		t.Errorf("Worker B 在活跃锁上抢占应失败")
	}
	if infoB.Owner != workerA {
		t.Errorf("失败时应返回当前 owner=%s, want %s", infoB.Owner, workerA)
	}
	if infoB.LastHeartbeat == nil {
		t.Errorf("失败时应返回 lastHeartbeat")
	}

	lockLost, err := repo.HeartbeatPollingLock(ctx, workerA, 700)
	if err != nil {
		t.Fatalf("Worker A 心跳失败: %v", err)
	}
	if lockLost {
		t.Errorf("Worker A 心跳不应检测到锁丢失")
	}

	lockLost, err = repo.HeartbeatPollingLock(ctx, workerB, 700)
	if err != nil {
		t.Fatalf("Worker B 心跳应不报错（仅返回 lockLost=true）: %v", err)
	}
	if !lockLost {
		t.Errorf("Worker B 心跳应检测到锁丢失（lockLost=true）")
	}

	if err := repo.ReleasePollingLock(ctx, workerA, 700); err != nil {
		t.Fatalf("Worker A 释放失败: %v", err)
	}
	if repo.IsPollingLockHeldByMe(ctx, workerA, 700) {
		t.Errorf("Release 后 IsPollingLockHeldByMe 应返回 false")
	}

	acqB, _, err = repo.TryAcquirePollingLock(ctx, workerB, 700)
	if err != nil {
		t.Fatalf("Worker A 释放后 Worker B 抢占失败: %v", err)
	}
	if !acqB {
		t.Errorf("Worker A 释放后 Worker B 应抢占成功")
	}

	_ = repo.ReleasePollingLock(ctx, workerB, 700)
}

// TestAdapterPollingLockRepository_StaleTakeover 验证僵尸锁可被抢占
func TestAdapterPollingLockRepository_StaleTakeover(t *testing.T) {
	db := testutil.NewTestDB(t, &model.AdapterAccount{})
	acc := &model.AdapterAccount{
		ID:          800,
		AccountName: "test-acc-800",
		BotToken:    "test-token-800",
		Status:      1,
	}
	if err := db.Create(acc).Error; err != nil {
		t.Fatalf("seed 失败: %v", err)
	}
	ctx := context.Background()
	repo := NewAdapterPollingLockRepositoryWithDB("telegram", db)

	workerA := "host-A:11111"
	workerB := "host-B:22222"

	acqA, _, err := repo.TryAcquirePollingLock(ctx, workerA, 800)
	if err != nil || !acqA {
		t.Fatalf("Worker A 抢占失败: %v acq=%v", err, acqA)
	}

	staleTime := time.Now().Add(-90 * time.Second)
	if err := db.Model(&model.AdapterAccount{}).
		Where("id = ?", 800).
		Update("polling_heartbeat_at", staleTime).Error; err != nil {
		t.Fatalf("设置心跳过期失败: %v", err)
	}

	acqB, _, err := repo.TryAcquirePollingLock(ctx, workerB, 800)
	if err != nil {
		t.Fatalf("Worker B 抢占僵尸锁失败: %v", err)
	}
	if !acqB {
		t.Errorf("Worker B 抢占僵尸锁应成功")
	}

	_ = repo.ReleasePollingLock(ctx, workerB, 800)
}

// TestAdapterPollingLockRepository_NilDB 验证 db=nil 时的保护性降级
func TestAdapterPollingLockRepository_NilDB(t *testing.T) {
	repo := NewAdapterPollingLockRepositoryWithDB("telegram", nil)
	ctx := context.Background()

	acq, _, err := repo.TryAcquirePollingLock(ctx, "worker", 999)
	if err == nil {
		t.Errorf("db=nil TryAcquire 应返回 error")
	}
	if acq {
		t.Errorf("db=nil TryAcquire 应返回 acq=false")
	}
	if err := repo.ReleasePollingLock(ctx, "worker", 999); err == nil {
		t.Errorf("db=nil ReleasePollingLock 应返回 error")
	}
	if repo.IsPollingLockHeldByMe(ctx, "worker", 999) {
		t.Errorf("db=nil IsPollingLockHeldByMe 应返回 false")
	}
	lockLost, err := repo.HeartbeatPollingLock(ctx, "worker", 999)
	if err == nil {
		t.Errorf("db=nil HeartbeatPollingLock 应返回 error")
	}
	if !lockLost {
		t.Errorf("db=nil HeartbeatPollingLock 应返回 lockLost=true")
	}
}
