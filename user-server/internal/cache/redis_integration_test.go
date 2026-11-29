package cache

import (
	"context"
	"os"
	"testing"
	"time"

	"github.com/redis/go-redis/v9"
)

// 集成测试：需要本机 Redis。走专用 DB 15，未配置 REDIS_TEST_ADDR 时跳过。
// 覆盖 F-S005-01（Clear 不得 FLUSHDB）与 F-S005-04（TTL 原子写入）。
func newRedisTestCache(t *testing.T) (*RedisCache, *redis.Client) {
	t.Helper()
	addr := os.Getenv("REDIS_TEST_ADDR")
	if addr == "" {
		t.Skip("REDIS_TEST_ADDR not set")
	}
	client := redis.NewClient(&redis.Options{
		Addr:     addr,
		Password: os.Getenv("REDIS_TEST_PASSWORD"),
		DB:       15,
	})
	ctx := context.Background()
	if err := client.Ping(ctx).Err(); err != nil {
		_ = client.Close()
		t.Skipf("redis unavailable: %v", err)
	}
	if err := client.FlushDB(ctx).Err(); err != nil {
		_ = client.Close()
		t.Fatalf("flush test db: %v", err)
	}
	t.Cleanup(func() {
		_ = client.FlushDB(context.Background()).Err()
		_ = client.Close()
	})
	return NewRedisCacheWithClient(client), client
}

func TestRedisClearOnlyTouchesCacheNamespace(t *testing.T) {
	c, client := newRedisTestCache(t)
	ctx := context.Background()

	if err := client.Set(ctx, "session:keep", "live", time.Minute).Err(); err != nil {
		t.Fatal(err)
	}
	if err := c.Set(ctx, "fewshot:zh", "cached", time.Minute); err != nil {
		t.Fatal(err)
	}

	if err := c.Clear(ctx); err != nil {
		t.Fatalf("Clear: %v", err)
	}

	if err := client.Get(ctx, "session:keep").Err(); err != nil {
		t.Fatalf("Clear wiped a non-cache key: %v", err)
	}
	if _, err := c.Get(ctx, "fewshot:zh"); err == nil {
		t.Fatal("Clear left the cache key behind")
	}
}

func TestRedisIncrAndPushSetTTLAtomically(t *testing.T) {
	c, client := newRedisTestCache(t)
	ctx := context.Background()

	if n, err := c.Incr(ctx, "rate:min", 2*time.Second); err != nil || n != 1 {
		t.Fatalf("Incr = (%d,%v)", n, err)
	}
	if ttl := client.TTL(ctx, cacheKeyPrefix+"rate:min").Val(); ttl <= 0 {
		t.Fatalf("Incr key has no TTL: %v", ttl)
	}

	if err := c.LPush(ctx, "queue:x", "v1", 2*time.Second); err != nil {
		t.Fatalf("LPush: %v", err)
	}
	if ttl := client.TTL(ctx, cacheKeyPrefix+"queue:x").Val(); ttl <= 0 {
		t.Fatalf("LPush key has no TTL: %v", ttl)
	}
	if err := c.RPush(ctx, "queue:y", "v1", 2*time.Second); err != nil {
		t.Fatalf("RPush: %v", err)
	}
	if ttl := client.TTL(ctx, cacheKeyPrefix+"queue:y").Val(); ttl <= 0 {
		t.Fatalf("RPush key has no TTL: %v", ttl)
	}
}
