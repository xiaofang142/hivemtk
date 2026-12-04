package service

import (
	"context"
	"testing"

	"hivemtk-user/internal/cache"

	"github.com/redis/go-redis/v9"
)

type redisNilCache struct {
	cache.Cache
}

func (r *redisNilCache) Get(_ context.Context, _ string) (string, error) {
	return "", redis.Nil
}

func TestInboxIngress_HumanLock_RedisNilIsMiss(t *testing.T) {
	ctx := context.Background()
	svc := NewInboxIngressService()
	svc.cache = &redisNilCache{}

	locked, err := svc.IsSessionHumanLocked(ctx, "sess_nil_miss", "这个问题我要转人工处理")
	if err != nil {
		t.Fatalf("key 未命中不应返回错误，实际: %v", err)
	}
	if locked {
		t.Fatal("redis.Nil 是未命中不是故障，不该因关键词命中判定为人工接管")
	}
}

func TestInboxIngress_HumanLock_RealFailureStillFailClosed(t *testing.T) {
	ctx := context.Background()
	svc := NewInboxIngressService()
	svc.cache = &brokenCache{}

	locked, err := svc.IsSessionHumanLocked(ctx, "sess_broken_closed", "这个问题我要转人工处理")
	if err != nil {
		t.Fatalf("降级路径不应返回错误，实际: %v", err)
	}
	if !locked {
		t.Fatal("Redis 真故障且命中关键词应 fail-closed 返回 true")
	}
}

func TestInboxIngress_HumanLock_RealFailureNoKeywordFailOpen(t *testing.T) {
	ctx := context.Background()
	svc := NewInboxIngressService()
	svc.cache = &brokenCache{}

	locked, err := svc.IsSessionHumanLocked(ctx, "sess_broken_open", "你好，这个产品多少钱")
	if err != nil {
		t.Fatalf("降级路径不应返回错误，实际: %v", err)
	}
	if locked {
		t.Fatal("Redis 真故障但未命中关键词应放行 AI 返回 false")
	}
}

func TestInboxIngress_HumanLock_MemoryCacheMissIsMiss(t *testing.T) {
	ctx := context.Background()
	mc := cache.NewMemoryCache()
	defer mc.Close()
	svc := NewInboxIngressService()
	svc.cache = mc

	locked, err := svc.IsSessionHumanLocked(ctx, "sess_mem_miss", "这个问题我要转人工处理")
	if err != nil {
		t.Fatalf("未命中不应返回错误，实际: %v", err)
	}
	if locked {
		t.Fatal("cache.ErrCacheMiss 是未命中，不该判定为人工接管")
	}
}
