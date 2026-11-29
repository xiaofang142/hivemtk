package ragretrieval

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/utils/logger"
)

// TranslationCacheTTLDefault 翻译缓存默认 TTL（1 小时）
const TranslationCacheTTLDefault = 1 * time.Hour

// TranslationCacheKeyPrefixDefault 默认 key 前缀
const TranslationCacheKeyPrefixDefault = "i18n:trans:"

// TranslationCacheMaxEntriesDefault 默认最大条目数
const TranslationCacheMaxEntriesDefault = 100000

// translationCacheInvalidateBatch 是 Invalidate 扫描键时的单批 count。
const translationCacheInvalidateBatch int64 = 1000

// TranslationCache 翻译缓存：
// key 为 tenant 作用域前缀 + internal_lang:target_lang + hash(query|kb_version|tenant)，
// value 为 LLM 生成的目标语言回复——可能含本租户的商品/价格/订单信息，必须按租户
// 分域（含租户进哈希 + 租户前缀双保险）。底层 RedisClient 自带并发保护。
type TranslationCache struct {
	redis      RedisClient
	ttl        time.Duration
	keyPrefix  string
	maxEntries int
}

// NewTranslationCache 构造翻译缓存。
// redisClient 为 nil 时所有方法为 no-op（缓存禁用模式），调用方无需 nil 检查；
// ttl <= 0 时使用默认 1h；keyPrefix 为空时使用默认 "i18n:trans:"。
func NewTranslationCache(redisClient RedisClient, ttl time.Duration, keyPrefix string) *TranslationCache {
	if ttl <= 0 {
		ttl = TranslationCacheTTLDefault
	}
	if strings.TrimSpace(keyPrefix) == "" {
		keyPrefix = TranslationCacheKeyPrefixDefault
	}
	return &TranslationCache{
		redis:      redisClient,
		ttl:        ttl,
		keyPrefix:  keyPrefix,
		maxEntries: TranslationCacheMaxEntries(),
	}
}

// Get 命中缓存返回目标语言回复，未命中返回 ("", nil)；
// Redis 不可用时降级返回 ("", nil)，不阻塞主流程。
func (c *TranslationCache) Get(ctx context.Context, internalLang, targetLang, query, kbVersion string) (string, error) {
	if c == nil || c.redis == nil {
		return "", nil
	}
	key, ok := c.buildKey(ctx, internalLang, targetLang, query, kbVersion)
	if !ok {
		return "", nil // 无租户归属：宁可不缓存，也绝不读写租户间共享的键
	}
	val, err := c.redis.Get(ctx, key)
	if err != nil {
		if IsRedisNil(err) {
			return "", nil
		}
		logger.Warnf("[TranslationCache] Get 失败，降级跳过缓存: %v", err)
		return "", nil
	}
	return val, nil
}

// Set 写入缓存，写入失败仅记录日志，不影响主流程。
func (c *TranslationCache) Set(ctx context.Context, internalLang, targetLang, query, kbVersion, reply string) error {
	if c == nil || c.redis == nil {
		return nil
	}
	if strings.TrimSpace(reply) == "" {
		return nil
	}
	key, ok := c.buildKey(ctx, internalLang, targetLang, query, kbVersion)
	if !ok {
		return nil
	}
	if err := c.redis.Set(ctx, key, reply, c.ttl); err != nil {
		logger.Warnf("[TranslationCache] Set 失败，跳过缓存: %v", err)
		return nil
	}
	return nil
}

// Invalidate 失效当前租户某语言对的所有缓存。lang 为空时清空本租户全部语言对；
// 非空时仅清空包含该语言（internalLang 或 targetLang 任一匹配）的键。
func (c *TranslationCache) Invalidate(ctx context.Context, lang string) error {
	if c == nil || c.redis == nil {
		return nil
	}
	base, ok := c.tenantPrefix(ctx)
	if !ok {
		// on 模式无租户绑定：拒绝执行（全前缀删除会跨租户清库）
		return errors.New("translation cache invalidate: 多租户模式下缺少租户上下文")
	}
	keys, err := c.redis.ScanKeys(ctx, base+"*", translationCacheInvalidateBatch)
	if err != nil {
		return fmt.Errorf("translation cache invalidate: scan: %w", err)
	}
	targets := make([]string, 0, len(keys))
	for _, k := range keys {
		if lang == "" || translationKeyMatchesLang(base, k, lang) {
			targets = append(targets, k)
		}
	}
	if len(targets) == 0 {
		return nil
	}
	if err := c.redis.Delete(ctx, targets...); err != nil {
		return fmt.Errorf("translation cache invalidate: delete: %w", err)
	}
	logger.Infof("[TranslationCache] 已失效 %d 条缓存 prefix=%s lang=%q", len(targets), base, lang)
	return nil
}

// CacheStats 缓存统计信息
type CacheStats struct {
	HitCount    int64   `json:"hit_count"`
	MissCount   int64   `json:"miss_count"`
	HitRate     float64 `json:"hit_rate"`
	TTLLSeconds int64   `json:"ttl_seconds"`
	KeyPrefix   string  `json:"key_prefix"`
	MaxEntries  int     `json:"max_entries"`
}

// Stats 缓存统计：当前仅返回静态配置信息（TTL/KeyPrefix/MaxEntries）。
func (c *TranslationCache) Stats(ctx context.Context) (*CacheStats, error) {
	if c == nil {
		return nil, errors.New("TranslationCache is nil")
	}
	return &CacheStats{
		HitCount:    0,
		MissCount:   0,
		HitRate:     0,
		TTLLSeconds: int64(c.ttl.Seconds()),
		KeyPrefix:   c.keyPrefix,
		MaxEntries:  c.maxEntries,
	}, nil
}

// buildKey 构造租户作用域缓存键。
//
// 键形：<tenant 前缀><keyPrefix><internal>:<target>:<hash16>
//   - 哈希原文包含租户 ID，即便前缀退化（off↔on 切换、RedisKey 直通）也不会跨租户撞键；
//   - internal/target 以明文进键段，Invalidate(lang) 才能按语言定位（查询内容仍不可逆）；
//   - on 模式 ctx 无租户绑定返回 ok=false：调用方跳过缓存（fail-closed）。
func (c *TranslationCache) buildKey(ctx context.Context, internalLang, targetLang, query, kbVersion string) (string, bool) {
	base, ok := c.tenantPrefix(ctx)
	if !ok {
		return "", false
	}
	tid := tenant.WriteTenantID(ctx)
	raw := internalLang + "|" + targetLang + "|" + query + "|" + kbVersion + "|t" + strconv.FormatUint(uint64(tid), 10)
	h := sha256.Sum256([]byte(raw))
	return base + internalLang + ":" + targetLang + ":" + hex.EncodeToString(h[:16]), true
}

// tenantPrefix 返回租户作用域的键前缀（off 模式 = keyPrefix，on 模式 = t<id>:keyPrefix）。
func (c *TranslationCache) tenantPrefix(ctx context.Context) (string, bool) {
	if tenant.WriteTenantID(ctx) == 0 {
		return "", false
	}
	return tenant.RedisKey(ctx, c.keyPrefix), true
}

// translationKeyMatchesLang 判断缓存键的语言段是否包含 lang。
func translationKeyMatchesLang(base, key, lang string) bool {
	rest := strings.TrimPrefix(key, base)
	parts := strings.SplitN(rest, ":", 3)
	if len(parts) < 2 {
		return false
	}
	return parts[0] == lang || parts[1] == lang
}

var translationCacheMaxEntriesProvider func() int

// SetTranslationCacheMaxEntriesProvider 注入翻译缓存最大条目；传 nil 视为不注入。
func SetTranslationCacheMaxEntriesProvider(fn func() int) {
	translationCacheMaxEntriesProvider = fn
}

// TranslationCacheMaxEntries 生效的最大条目数。非正值一律回落兜底——上限是 0
// 会让统计接口把缓存报成 0 条，掩盖"缓存其实一直在命中"这个事实。
func TranslationCacheMaxEntries() int {
	if p := translationCacheMaxEntriesProvider; p != nil {
		if n := p(); n > 0 {
			return n
		}
	}
	return TranslationCacheMaxEntriesDefault
}
