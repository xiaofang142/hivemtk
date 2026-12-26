package service

import (
	"context"
	"sync"
	"testing"
	"time"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/testutil"
	"hivemtk-user/internal/repository"

	"gorm.io/gorm"
)

type configParamLoadRaceCtxKey struct{}

func TestConfigParamGetStringConcurrentLoadReturnsSeedValue(t *testing.T) {
	gdb := testutil.NewTestDBOrSkip(t, &model.ConfigParam{})
	if gdb == nil {
		t.Skip("no DB")
	}
	const group, key, want = "test_config_param_race", "race_key", `{"enabled":true,"base_url":"http://172.21.0.1:8208/v1"}`
	if err := gdb.Where("param_group = ? AND key = ?", group, key).Delete(&model.ConfigParam{}).Error; err != nil {
		t.Fatalf("清理旧参数失败: %v", err)
	}
	row := &model.ConfigParam{Group: group, Key: key, Name: key, Value: want, ValueType: "string"}
	if err := gdb.Create(row).Error; err != nil {
		t.Fatalf("写入参数失败: %v", err)
	}
	t.Cleanup(func() {
		_ = gdb.Where("param_group = ? AND key = ?", group, key).Delete(&model.ConfigParam{}).Error
	})
	const cbName = "test:slow_config_param_load_race"
	entered := make(chan struct{})
	release := make(chan struct{})
	var enterOnce sync.Once
	if err := gdb.Callback().Query().Before("gorm:query").Register(cbName, func(tx *gorm.DB) {
		if tx.Statement == nil || tx.Statement.Context == nil {
			return
		}
		if tx.Statement.Context.Value(configParamLoadRaceCtxKey{}) == true {
			enterOnce.Do(func() { close(entered) })
			<-release
		}
	}); err != nil {
		t.Fatalf("注册同步回调失败: %v", err)
	}
	t.Cleanup(func() { _ = gdb.Callback().Query().Remove(cbName) })
	svc := &ConfigParamService{
		repo:       repository.NewConfigParamRepository(gdb),
		tenantRepo: repository.NewTenantConfigParamRepository(gdb),
		cache:      make(map[string]paramEntry),
		loaded:     make(map[string]bool),
	}
	var wg sync.WaitGroup
	firstResult := make(chan string, 1)
	wg.Add(1)
	go func() {
		defer wg.Done()
		firstCtx := context.WithValue(context.Background(), configParamLoadRaceCtxKey{}, true)
		firstResult <- svc.GetString(firstCtx, group, key, "fallback")
	}()
	select {
	case <-entered:
	case <-time.After(5 * time.Second):
		close(release)
		wg.Wait()
		t.Fatal("首次加载未进入数据库查询回调")
	}
	secondResult := svc.GetString(context.Background(), group, key, "fallback")
	close(release)
	wg.Wait()
	first := <-firstResult
	if first != want || secondResult != want {
		t.Fatalf("并发加载参数应返回 seed 值 %q，实际第一次=%q 第二次=%q", want, first, secondResult)
	}
}
