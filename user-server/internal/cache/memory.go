package cache

import (
	"container/list"
	"context"
	"encoding/json"
	"errors"
	"sync"
	"time"
)

var ErrCacheMiss = errors.New("cache: key not found")

const DefaultMaxKeys = 10_000

var maxKeysProvider = func() int { return DefaultMaxKeys }

func MaxKeys() int {
	if n := maxKeysProvider(); n > 0 {
		return n
	}
	return DefaultMaxKeys
}

func SetMaxKeysProvider(fn func() int) {
	if fn != nil {
		maxKeysProvider = fn
	}
}

var (
	cacheRegistryMu sync.Mutex
	cacheRegistry   = make(map[*MemoryCache]struct{})
)

func registerCache(m *MemoryCache) {
	cacheRegistryMu.Lock()
	cacheRegistry[m] = struct{}{}
	cacheRegistryMu.Unlock()
}

func unregisterCache(m *MemoryCache) {
	cacheRegistryMu.Lock()
	delete(cacheRegistry, m)
	cacheRegistryMu.Unlock()
}

func ShutdownAll() {
	cacheRegistryMu.Lock()
	caches := make([]*MemoryCache, 0, len(cacheRegistry))
	for m := range cacheRegistry {
		caches = append(caches, m)
	}
	cacheRegistryMu.Unlock()
	for _, m := range caches {
		m.Close()
	}
}

type MemoryCache struct {
	data      map[string]*list.Element
	order     *list.List
	mu        sync.RWMutex
	done      chan struct{}
	closeOnce sync.Once
	maxKeys   int
}

type cacheItem struct {
	key        string
	value      any
	expiration time.Time
	listMode   bool
	listItems  []string
}

func NewMemoryCache() *MemoryCache {
	return NewMemoryCacheWithLimit(MaxKeys())
}

func NewMemoryCacheWithLimit(maxKeys int) *MemoryCache {
	if maxKeys <= 0 {
		maxKeys = MaxKeys()
	}
	cache := &MemoryCache{
		data:    make(map[string]*list.Element),
		order:   list.New(),
		done:    make(chan struct{}),
		maxKeys: maxKeys,
	}
	registerCache(cache)
	go cache.cleanup()
	return cache
}

func (m *MemoryCache) Close() {
	m.closeOnce.Do(func() {
		unregisterCache(m)
		close(m.done)
	})
}

func (m *MemoryCache) cleanup() {
	ticker := time.NewTicker(1 * time.Minute)
	defer ticker.Stop()
	for {
		select {
		case <-ticker.C:
			m.deleteExpired()
		case <-m.done:
			return
		}
	}
}

func (m *MemoryCache) deleteExpired() {
	m.mu.Lock()
	defer m.mu.Unlock()
	now := time.Now()
	for ele := m.order.Back(); ele != nil; {
		prev := ele.Prev()
		item, ok := ele.Value.(*cacheItem)
		if !ok {
			ele = prev
			continue
		}
		if !item.expiration.IsZero() && item.expiration.Before(now) {
			m.order.Remove(ele)
			delete(m.data, item.key)
		}
		ele = prev
	}
}

func (m *MemoryCache) touch(ele *list.Element) {
	m.order.MoveToFront(ele)
}

func (m *MemoryCache) evictIfNeeded() {
	for m.order.Len() > m.maxKeys {
		back := m.order.Back()
		if back == nil {
			return
		}
		item := back.Value.(*cacheItem)
		m.order.Remove(back)
		delete(m.data, item.key)
	}
}

func (m *MemoryCache) peekItem(key string) (*cacheItem, bool) {
	m.mu.RLock()
	ele, ok := m.data[key]
	if !ok {
		m.mu.RUnlock()
		return nil, false
	}
	item := ele.Value.(*cacheItem)
	m.mu.RUnlock()
	m.mu.Lock()
	if ele2, ok2 := m.data[key]; ok2 && ele2 == ele {
		m.touch(ele)
		m.mu.Unlock()
		return item, true
	}
	m.mu.Unlock()
	return nil, false
}

func (m *MemoryCache) Get(ctx context.Context, key string) (string, error) {
	key = scopedKey(ctx, key)
	item, ok := m.peekItem(key)
	if !ok || (!item.expiration.IsZero() && item.expiration.Before(time.Now())) {
		return "", ErrCacheMiss
	}
	switch v := item.value.(type) {
	case string:
		return v, nil
	default:
		data, err := json.Marshal(v)
		if err != nil {
			return "", err
		}
		return string(data), nil
	}
}

func (m *MemoryCache) Set(ctx context.Context, key string, value any, expiration time.Duration) error {
	key = scopedKey(ctx, key)
	m.mu.Lock()
	defer m.mu.Unlock()

	var exp time.Time
	if expiration > 0 {
		exp = time.Now().Add(expiration)
	}

	if ele, ok := m.data[key]; ok {
		ele.Value = &cacheItem{key: key, value: value, expiration: exp}
		m.touch(ele)
		return nil
	}
	ele := m.order.PushFront(&cacheItem{key: key, value: value, expiration: exp})
	m.data[key] = ele
	m.evictIfNeeded()
	return nil
}

func (m *MemoryCache) SetNX(ctx context.Context, key string, value any, expiration time.Duration) (bool, error) {
	key = scopedKey(ctx, key)
	m.mu.Lock()
	defer m.mu.Unlock()

	if ele, exists := m.data[key]; exists {
		item := ele.Value.(*cacheItem)
		if item.expiration.IsZero() || item.expiration.After(time.Now()) {
			return false, nil
		}
		m.order.Remove(ele)
		delete(m.data, key)
	}

	var exp time.Time
	if expiration > 0 {
		exp = time.Now().Add(expiration)
	}
	ele := m.order.PushFront(&cacheItem{key: key, value: value, expiration: exp})
	m.data[key] = ele
	m.evictIfNeeded()
	return true, nil
}

func (m *MemoryCache) ReleaseLock(ctx context.Context, key, token string) (bool, error) {
	key = scopedKey(ctx, key)
	m.mu.Lock()
	defer m.mu.Unlock()
	ele, ok := m.data[key]
	if !ok {
		return false, nil
	}
	item := ele.Value.(*cacheItem)
	if !item.expiration.IsZero() && item.expiration.Before(time.Now()) {
		return false, nil
	}
	if s, ok := item.value.(string); ok && s == token {
		m.order.Remove(ele)
		delete(m.data, key)
		return true, nil
	}
	return false, nil
}

func (m *MemoryCache) RefreshLock(ctx context.Context, key, token string, ttl time.Duration) (bool, error) {
	if ttl <= 0 {
		return false, errors.New("锁续期 TTL 必须大于 0")
	}
	key = scopedKey(ctx, key)
	m.mu.Lock()
	defer m.mu.Unlock()
	ele, ok := m.data[key]
	if !ok {
		return false, nil
	}
	item := ele.Value.(*cacheItem)
	now := time.Now()
	if !item.expiration.IsZero() && !item.expiration.After(now) {
		return false, nil
	}
	if s, ok := item.value.(string); !ok || s != token {
		return false, nil
	}
	item.expiration = now.Add(ttl)
	m.touch(ele)
	return true, nil
}

func (m *MemoryCache) LPush(ctx context.Context, key string, value any, expiration time.Duration) error {
	key = scopedKey(ctx, key)
	m.mu.Lock()
	defer m.mu.Unlock()

	s := stringifyValue(value)
	var item *cacheItem
	if ele, ok := m.data[key]; ok {
		item = ele.Value.(*cacheItem)
		if !item.expiration.IsZero() && item.expiration.Before(time.Now()) {
			item.listMode = false
			item.listItems = nil
			item.expiration = time.Time{}
		}
		m.touch(ele)
	}
	if item == nil || !item.listMode {
		if ele, ok := m.data[key]; ok {
			m.order.Remove(ele)
		}
		item = &cacheItem{key: key, listMode: true, listItems: []string{s}}
		ele := m.order.PushFront(item)
		m.data[key] = ele
	} else {
		item.listItems = append([]string{s}, item.listItems...)
	}
	if expiration > 0 {
		item.expiration = time.Now().Add(expiration)
	}
	m.evictIfNeeded()
	return nil
}

func (m *MemoryCache) RPush(ctx context.Context, key string, value any, expiration time.Duration) error {
	key = scopedKey(ctx, key)
	m.mu.Lock()
	defer m.mu.Unlock()

	s := stringifyValue(value)
	var item *cacheItem
	if ele, ok := m.data[key]; ok {
		item = ele.Value.(*cacheItem)
		if !item.expiration.IsZero() && item.expiration.Before(time.Now()) {
			item.listMode = false
			item.listItems = nil
			item.expiration = time.Time{}
		}
		m.touch(ele)
	}
	if item == nil || !item.listMode {
		if ele, ok := m.data[key]; ok {
			m.order.Remove(ele)
		}
		item = &cacheItem{key: key, listMode: true, listItems: []string{s}}
		ele := m.order.PushFront(item)
		m.data[key] = ele
	} else {
		item.listItems = append(item.listItems, s)
	}
	if expiration > 0 {
		item.expiration = time.Now().Add(expiration)
	}
	m.evictIfNeeded()
	return nil
}

func (m *MemoryCache) LPop(ctx context.Context, key string) (string, error) {
	key = scopedKey(ctx, key)
	m.mu.Lock()
	defer m.mu.Unlock()

	ele, ok := m.data[key]
	if !ok {
		return "", ErrCacheMiss
	}
	item := ele.Value.(*cacheItem)
	if !item.expiration.IsZero() && item.expiration.Before(time.Now()) {
		m.order.Remove(ele)
		delete(m.data, key)
		return "", ErrCacheMiss
	}
	if !item.listMode || len(item.listItems) == 0 {
		return "", ErrCacheMiss
	}
	v := item.listItems[0]
	item.listItems = item.listItems[1:]
	if len(item.listItems) == 0 {
		m.order.Remove(ele)
		delete(m.data, key)
	} else {
		m.touch(ele)
	}
	return v, nil
}

func (m *MemoryCache) PopAll(ctx context.Context, key string) ([]string, error) {
	key = scopedKey(ctx, key)
	m.mu.Lock()
	defer m.mu.Unlock()
	ele, ok := m.data[key]
	if !ok {
		return []string{}, nil
	}
	item := ele.Value.(*cacheItem)
	if !item.expiration.IsZero() && item.expiration.Before(time.Now()) {
		m.order.Remove(ele)
		delete(m.data, key)
		return []string{}, nil
	}
	if !item.listMode || len(item.listItems) == 0 {
		m.order.Remove(ele)
		delete(m.data, key)
		return []string{}, nil
	}
	items := item.listItems
	m.order.Remove(ele)
	delete(m.data, key)
	return items, nil
}

func (m *MemoryCache) LRange(ctx context.Context, key string, start, stop int64) ([]string, error) {
	key = scopedKey(ctx, key)
	m.mu.RLock()
	defer m.mu.RUnlock()

	ele, ok := m.data[key]
	if !ok {
		return []string{}, nil
	}
	item := ele.Value.(*cacheItem)
	if !item.expiration.IsZero() && item.expiration.Before(time.Now()) {
		return []string{}, nil
	}
	if !item.listMode || len(item.listItems) == 0 {
		return []string{}, nil
	}
	items := item.listItems
	n := int64(len(items))
	if start < 0 {
		start += n
	}
	if stop < 0 {
		stop += n
	}
	if start < 0 {
		start = 0
	}
	if stop >= n {
		stop = n - 1
	}
	if start > stop || start >= n {
		return []string{}, nil
	}
	return append([]string{}, items[start:stop+1]...), nil
}

func (m *MemoryCache) LLen(ctx context.Context, key string) (int64, error) {
	key = scopedKey(ctx, key)
	m.mu.RLock()
	defer m.mu.RUnlock()

	ele, ok := m.data[key]
	if !ok {
		return 0, nil
	}
	item := ele.Value.(*cacheItem)
	if !item.expiration.IsZero() && item.expiration.Before(time.Now()) {
		return 0, nil
	}
	if !item.listMode {
		return 0, nil
	}
	return int64(len(item.listItems)), nil
}

func stringifyValue(v any) string {
	switch x := v.(type) {
	case string:
		return x
	case []byte:
		return string(x)
	default:
		data, _ := json.Marshal(v)
		return string(data)
	}
}

func (m *MemoryCache) Delete(ctx context.Context, key string) error {
	key = scopedKey(ctx, key)
	m.mu.Lock()
	defer m.mu.Unlock()
	if ele, ok := m.data[key]; ok {
		m.order.Remove(ele)
		delete(m.data, key)
	}
	return nil
}

func (m *MemoryCache) Incr(ctx context.Context, key string, expiration time.Duration) (int64, error) {
	key = scopedKey(ctx, key)
	m.mu.Lock()
	defer m.mu.Unlock()
	var exp time.Time
	if expiration > 0 {
		exp = time.Now().Add(expiration)
	}
	if ele, ok := m.data[key]; ok {
		item := ele.Value.(*cacheItem)
		if item.expiration.IsZero() || item.expiration.After(time.Now()) {
			if n, ok := item.value.(int64); ok {
				n++
				item.value = n
				if expiration > 0 && n == 1 {
					item.expiration = exp
				}
				m.touch(ele)
				return n, nil
			}
		}
		m.order.Remove(ele)
		delete(m.data, key)
	}
	item := &cacheItem{key: key, value: int64(1), expiration: exp}
	ele := m.order.PushFront(item)
	m.data[key] = ele
	m.evictIfNeeded()
	return 1, nil
}

func (m *MemoryCache) Exists(ctx context.Context, key string) (bool, error) {
	key = scopedKey(ctx, key)
	item, ok := m.peekItem(key)
	if !ok {
		return false, nil
	}
	if !item.expiration.IsZero() && item.expiration.Before(time.Now()) {
		return false, nil
	}
	return true, nil
}

func (m *MemoryCache) GetJSON(ctx context.Context, key string, dest any) error {
	key = scopedKey(ctx, key)
	item, ok := m.peekItem(key)
	if !ok {
		return ErrCacheMiss
	}
	if !item.expiration.IsZero() && item.expiration.Before(time.Now()) {
		return ErrCacheMiss
	}
	switch v := item.value.(type) {
	case string:
		return json.Unmarshal([]byte(v), dest)
	case []byte:
		return json.Unmarshal(v, dest)
	default:
		data, err := json.Marshal(v)
		if err != nil {
			return err
		}
		return json.Unmarshal(data, dest)
	}
}

func (m *MemoryCache) SetJSON(ctx context.Context, key string, value any, expiration time.Duration) error {
	data, err := json.Marshal(value)
	if err != nil {
		return err
	}
	return m.Set(ctx, key, data, expiration)
}

func (m *MemoryCache) Clear(ctx context.Context) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.data = make(map[string]*list.Element)
	m.order = list.New()
	return nil
}
