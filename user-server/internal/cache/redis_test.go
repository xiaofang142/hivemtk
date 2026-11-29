package cache

import (
	"context"
	"fmt"
	"net"
	"os"
	"strconv"
	"testing"
	"time"
)

// Redis 行为测试（F-S005-13）。
//
// 历史实现里 14 个测试有 12 个无条件 t.Skip，默认 `go test` 对 Redis 后端
// 零覆盖——包括 Clear 的键空间、Incr/Push 的 TTL 原子性这些出过事故的面。
// 现在统一走 REDIS_TEST_ADDR / REDIS_TEST_PASSWORD（专用 DB 15）：
//   - 未配置环境变量 ⇒ SKIP（说明原因，CI 配 service container 即执行）
//   - 配置了但连不上 ⇒ SKIP（带连接错误，便于定位）
//
// 绝不在默认路径上 t.Skip("requires Redis server")：那会让"没测"看起来像"测过"。

// newRedisUnitTestCache 按环境变量连接测试 Redis（DB 15），并清空缓存的
// hmcache: 命名空间。返回的 *RedisCache 由 t.Cleanup 关闭。
func newRedisUnitTestCache(t *testing.T) *RedisCache {
	t.Helper()
	addr := os.Getenv("REDIS_TEST_ADDR")
	if addr == "" {
		t.Skip("REDIS_TEST_ADDR not set：Redis 行为测试未执行（设置后补跑，如 127.0.0.1:8203）")
	}
	host, portStr, err := net.SplitHostPort(addr)
	if err != nil {
		t.Skipf("REDIS_TEST_ADDR=%q 不是 host:port：%v", addr, err)
	}
	port, err := strconv.Atoi(portStr)
	if err != nil || port <= 0 || port > 65535 {
		t.Skipf("REDIS_TEST_ADDR=%q 端口非法", addr)
	}
	c, err := NewRedisCache(RedisConfig{
		Host:     host,
		Port:     port,
		Password: os.Getenv("REDIS_TEST_PASSWORD"),
		DB:       15,
	})
	if err != nil {
		t.Skipf("redis unavailable at %s: %v", addr, err)
	}
	t.Cleanup(func() { _ = c.Close() })
	// 只清缓存命名空间（不是 FLUSHDB）：共享测试 Redis 可能还有别的东西。
	if err := c.Clear(context.Background()); err != nil {
		t.Fatalf("清理测试库缓存命名空间失败: %v", err)
	}
	return c
}

// uniqueKey 逐运行唯一，避免 DB 15 跨轮残留（分钟级 TTL）毒化断言。
func uniqueKey(name string) string {
	return fmt.Sprintf("ut-%d-%s", time.Now().UnixNano(), name)
}

// TestRedisCache_New 测试创建 Redis 缓存
func TestRedisCache_New(t *testing.T) {
	c := newRedisUnitTestCache(t)
	if c == nil {
		t.Fatal("NewRedisCache() 返回 nil")
	}
	if c.client == nil {
		t.Error("NewRedisCache() client 未初始化")
	}
}

// TestRedisCache_New_ConnectionFailure 测试连接失败
func TestRedisCache_New_ConnectionFailure(t *testing.T) {
	config := RedisConfig{
		Host: "nonexistent_host",
		Port: 6379,
	}

	_, err := NewRedisCache(config)
	if err == nil {
		t.Error("NewRedisCache() 连接不存在的 host 应该返回错误")
	}
}

// TestRedisCache_Get 测试获取 Redis 缓存
func TestRedisCache_Get(t *testing.T) {
	c := newRedisUnitTestCache(t)
	ctx := context.Background()
	key := uniqueKey("get")

	if err := c.Set(ctx, key, "test_value", time.Minute); err != nil {
		t.Fatalf("Set() 返回错误：%v", err)
	}

	result, err := c.Get(ctx, key)
	if err != nil {
		t.Fatalf("Get() 返回错误：%v", err)
	}
	if result != "test_value" {
		t.Errorf("Get() = %v, 期望 test_value", result)
	}
}

// TestRedisCache_GetNonExistent 测试获取不存在的 Redis 缓存
func TestRedisCache_GetNonExistent(t *testing.T) {
	c := newRedisUnitTestCache(t)
	ctx := context.Background()
	result, err := c.Get(ctx, uniqueKey("missing"))
	if err == nil {
		t.Error("Get() 非existent key 应该返回错误")
	}
	if result != "" {
		t.Errorf("Get() 非existent key 应该返回空字符串，得到：%v", result)
	}
}

// TestRedisCache_Set 测试设置 Redis 缓存
func TestRedisCache_Set(t *testing.T) {
	c := newRedisUnitTestCache(t)
	ctx := context.Background()
	key := uniqueKey("set")

	if err := c.Set(ctx, key, "value1", 5*time.Minute); err != nil {
		t.Fatalf("Set() 返回错误：%v", err)
	}

	result, err := c.Get(ctx, key)
	if err != nil {
		t.Fatalf("Get() 返回错误：%v", err)
	}
	if result != "value1" {
		t.Errorf("Set() 后 Get() = %v, 期望 value1", result)
	}
}

// TestRedisCache_Delete 测试删除 Redis 缓存
func TestRedisCache_Delete(t *testing.T) {
	c := newRedisUnitTestCache(t)
	ctx := context.Background()
	key := uniqueKey("delete")

	if err := c.Set(ctx, key, "delete_value", time.Minute); err != nil {
		t.Fatalf("Set() 返回错误：%v", err)
	}

	if err := c.Delete(ctx, key); err != nil {
		t.Fatalf("Delete() 返回错误：%v", err)
	}

	if _, err := c.Get(ctx, key); err == nil {
		t.Error("Delete() 后 Get() 应该返回错误")
	}
}

// TestRedisCache_Exists 测试检查 Redis 缓存是否存在
func TestRedisCache_Exists(t *testing.T) {
	c := newRedisUnitTestCache(t)
	ctx := context.Background()
	key := uniqueKey("exists")

	if err := c.Set(ctx, key, "exists_value", time.Minute); err != nil {
		t.Fatalf("Set() 返回错误：%v", err)
	}

	exists, err := c.Exists(ctx, key)
	if err != nil {
		t.Fatalf("Exists() 返回错误：%v", err)
	}
	if !exists {
		t.Error("Exists() 应该返回 true")
	}

	exists, err = c.Exists(ctx, uniqueKey("non_existent"))
	if err != nil {
		t.Fatalf("Exists() 返回错误：%v", err)
	}
	if exists {
		t.Error("Exists() 非existent key 应该返回 false")
	}
}

// TestRedisCache_GetJSON 测试获取 Redis JSON 缓存
func TestRedisCache_GetJSON(t *testing.T) {
	c := newRedisUnitTestCache(t)
	ctx := context.Background()
	key := uniqueKey("json")
	value := map[string]any{
		"name": "test",
		"age":  25,
	}

	if err := c.SetJSON(ctx, key, value, time.Minute); err != nil {
		t.Fatalf("SetJSON() 返回错误：%v", err)
	}

	var result map[string]any
	if err := c.GetJSON(ctx, key, &result); err != nil {
		t.Fatalf("GetJSON() 返回错误：%v", err)
	}

	if result["name"] != "test" {
		t.Errorf("GetJSON() name = %v, 期望 test", result["name"])
	}
	if result["age"].(float64) != 25 {
		t.Errorf("GetJSON() age = %v, 期望 25", result["age"])
	}
}

// TestRedisCache_SetJSON 测试设置 Redis JSON 缓存
func TestRedisCache_SetJSON(t *testing.T) {
	c := newRedisUnitTestCache(t)
	ctx := context.Background()
	key := uniqueKey("struct")

	type testStruct struct {
		Name  string `json:"name"`
		Value int    `json:"value"`
	}

	value := testStruct{Name: "test_struct", Value: 42}

	if err := c.SetJSON(ctx, key, value, time.Minute); err != nil {
		t.Fatalf("SetJSON() 返回错误：%v", err)
	}

	var result testStruct
	if err := c.GetJSON(ctx, key, &result); err != nil {
		t.Fatalf("GetJSON() 返回错误：%v", err)
	}

	if result.Name != "test_struct" {
		t.Errorf("GetJSON() Name = %v, 期望 test_struct", result.Name)
	}
	if result.Value != 42 {
		t.Errorf("GetJSON() Value = %v, 期望 42", result.Value)
	}
}

// TestRedisCache_Clear 测试清空 Redis 缓存。
//
// F-S005-01 之后 Clear 只清 hmcache: 命名空间，本用例同时钉住"命名空间外的
// 键不受影响"（Clear 不得再是 FLUSHDB）。
func TestRedisCache_Clear(t *testing.T) {
	c := newRedisUnitTestCache(t)
	ctx := context.Background()
	key1 := uniqueKey("clear1")
	key2 := uniqueKey("clear2")
	sentinel := uniqueKey("session:keep")

	if err := c.Set(ctx, key1, "value1", time.Minute); err != nil {
		t.Fatalf("Set() 返回错误：%v", err)
	}
	if err := c.Set(ctx, key2, "value2", time.Minute); err != nil {
		t.Fatalf("Set() 返回错误：%v", err)
	}
	// 非缓存命名空间的键（模拟共享 Redis 里的会话/锁）：Clear 必须放过。
	if err := c.client.Set(ctx, sentinel, "live", time.Minute).Err(); err != nil {
		t.Fatalf("写入哨兵键失败: %v", err)
	}

	if err := c.Clear(ctx); err != nil {
		t.Fatalf("Clear() 返回错误：%v", err)
	}

	for _, key := range []string{key1, key2} {
		if exists, _ := c.Exists(ctx, key); exists {
			t.Errorf("Clear() 后 %q 应该不存在", key)
		}
	}
	if err := c.client.Get(ctx, sentinel).Err(); err != nil {
		t.Fatalf("Clear() 误删了缓存命名空间之外的键: %v", err)
	}
	_ = c.client.Del(ctx, sentinel).Err()
}

// TestRedisCache_Close 测试关闭 Redis 连接
func TestRedisCache_Close(t *testing.T) {
	c := newRedisUnitTestCache(t)
	// newRedisUnitTestCache 的 Cleanup 还会再 Close 一次；Close 必须幂等。
	if err := c.Close(); err != nil {
		t.Errorf("Close() 返回错误：%v", err)
	}
}

// TestRedisCache_StructConversion 测试 struct 转换
func TestRedisCache_StructConversion(t *testing.T) {
	c := newRedisUnitTestCache(t)
	ctx := context.Background()
	key := uniqueKey("user")

	type user struct {
		ID   int    `json:"id"`
		Name string `json:"name"`
	}

	if err := c.SetJSON(ctx, key, user{ID: 1, Name: "test_user"}, time.Minute); err != nil {
		t.Fatalf("SetJSON() 返回错误：%v", err)
	}

	var result user
	if err := c.GetJSON(ctx, key, &result); err != nil {
		t.Fatalf("GetJSON() 返回错误：%v", err)
	}

	if result.ID != 1 {
		t.Errorf("GetJSON() ID = %v, 期望 1", result.ID)
	}
	if result.Name != "test_user" {
		t.Errorf("GetJSON() Name = %v, 期望 test_user", result.Name)
	}
}

// TestRedisCache_WithExpiration 测试带过期时间的缓存。
//
// TTL 取 1100ms：go-redis v9 把 <1s 的 TTL 静默截成 1s（commands.go:41），
// 历史用例的 100ms 在 Redis 腿永远等不到过期。
func TestRedisCache_WithExpiration(t *testing.T) {
	if testing.Short() {
		t.Skip("需要真实 TTL 等待")
	}
	c := newRedisUnitTestCache(t)
	ctx := context.Background()
	key := uniqueKey("expiring")

	if err := c.Set(ctx, key, "expiring_value", 1100*time.Millisecond); err != nil {
		t.Fatalf("Set() 返回错误：%v", err)
	}

	result, err := c.Get(ctx, key)
	if err != nil {
		t.Fatalf("Get() 返回错误：%v", err)
	}
	if result != "expiring_value" {
		t.Errorf("Get() = %v, 期望 expiring_value", result)
	}

	time.Sleep(1400 * time.Millisecond)

	if _, err := c.Get(ctx, key); err == nil {
		t.Error("Get() 过期后应该返回错误")
	}
}
