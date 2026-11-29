package ragretrieval

import (
	"context"
	"time"

	redis "github.com/redis/go-redis/v9"
)

// RedisClient Redis 客户端接口
//
// 仅暴露 ragretrieval 包需要的方法（Get/Set/Delete/ScanKeys），避免全量
// redis.Cmdable 泄漏。Delete/ScanKeys 供缓存主动失效使用（翻译缓存 Invalidate）：
// 缓存键是查询哈希，无法由输入重算全量键，只能按前缀枚举后删除。
type RedisClient interface {
	Get(ctx context.Context, key string) (string, error)
	Set(ctx context.Context, key, value string, ttl time.Duration) error
	Delete(ctx context.Context, keys ...string) error
	ScanKeys(ctx context.Context, match string, count int64) ([]string, error)
}

// GoRedisAdapter 适配 github.com/redis/go-redis/v9 *redis.Client
type GoRedisAdapter struct {
	client *redis.Client
}

// NewGoRedisAdapter 创建适配器，client 为 nil 时返回 nil（表示禁用 Redis 缓存）。
func NewGoRedisAdapter(client *redis.Client) *GoRedisAdapter {
	if client == nil {
		return nil
	}
	return &GoRedisAdapter{client: client}
}

func (a *GoRedisAdapter) Get(ctx context.Context, key string) (string, error) {
	if a == nil || a.client == nil {
		return "", redis.Nil
	}
	return a.client.Get(ctx, key).Result()
}

func (a *GoRedisAdapter) Set(ctx context.Context, key, value string, ttl time.Duration) error {
	if a == nil || a.client == nil {
		return nil
	}
	return a.client.Set(ctx, key, value, ttl).Err()
}

// Delete 删除一个或多个键（不存在的键忽略）。
func (a *GoRedisAdapter) Delete(ctx context.Context, keys ...string) error {
	if a == nil || a.client == nil || len(keys) == 0 {
		return nil
	}
	return a.client.Del(ctx, keys...).Err()
}

// ScanKeys 用 SCAN 游标遍历匹配 match 的键（非 KEYS，不阻塞实例）。
func (a *GoRedisAdapter) ScanKeys(ctx context.Context, match string, count int64) ([]string, error) {
	if a == nil || a.client == nil {
		return nil, nil
	}
	if count <= 0 {
		count = 500
	}
	var out []string
	var cursor uint64
	for {
		batch, next, err := a.client.Scan(ctx, cursor, match, count).Result()
		if err != nil {
			return nil, err
		}
		out = append(out, batch...)
		cursor = next
		if cursor == 0 {
			return out, nil
		}
	}
}

// IsRedisNil 判断错误是否为 redis.Nil（key 不存在）
func IsRedisNil(err error) bool {
	return err == redis.Nil
}
