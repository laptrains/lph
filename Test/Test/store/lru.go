package store

import (
	"container/list"
	"sync"
	"sync/atomic"
	"time"
)

const lruShardCountMax = 16

// lruEntry 表示缓存中的一个条目
type lruEntry struct {
	key   string
	value Value
}

// lruShard 是 LRU 缓存的一个分片，拥有独立的锁、链表与索引。
type lruShard struct {
	mu        sync.RWMutex
	list      *list.List
	items     map[string]*list.Element
	expires   map[string]time.Time
	usedBytes int64
	onEvicted func(key string, value Value)
	cache     *lruCache
}

// lruCache 是按 key 分片的 LRU 缓存，用多个分片锁替代单一全局锁以提高并发读性能。
// 容量由全局 usedBytes 统一计量，避免单个大对象因分片容量过小被误淘汰。
type lruCache struct {
	mu              sync.RWMutex // 仅保护 maxBytes 配置
	shards          []*lruShard
	mask            uint32
	maxBytes        int64
	usedBytes       atomic.Int64
	evictSchedMu    sync.Mutex   // 串行化跨分片容量淘汰，避免并发重复淘汰
	evictCursor     atomic.Uint32 // 跨分片淘汰轮询起点
	cleanupInterval time.Duration
	cleanupTicker   *time.Ticker
	closeCh         chan struct{}
	cleanupDone     chan struct{}
	closeOnce       sync.Once
}

func lruShardCount(maxBytes int64) int {
	// 未设置容量上限或小容量缓存保持单分片，兼容小容量行为。
	if maxBytes < 1<<20 {
		return 1
	}
	return lruShardCountMax
}

// newLRUCache 创建一个新的 LRU 缓存实例
func newLRUCache(opts Options) *lruCache {
	cleanupInterval := opts.CleanupInterval
	if cleanupInterval <= 0 {
		cleanupInterval = time.Minute
	}

	n := lruShardCount(opts.MaxBytes)
	// 所有分片共享同一把回调锁，保证 OnEvicted 串行执行，不会并发触发。
	var evictMu sync.Mutex
	notify := opts.OnEvicted
	if opts.OnEvicted != nil {
		cb := opts.OnEvicted
		notify = func(key string, value Value) {
			evictMu.Lock()
			defer evictMu.Unlock()
			cb(key, value)
		}
	}
	c := &lruCache{
		shards:          make([]*lruShard, n),
		mask:            uint32(n - 1),
		maxBytes:        opts.MaxBytes,
		cleanupInterval: cleanupInterval,
		closeCh:         make(chan struct{}),
		cleanupDone:     make(chan struct{}),
	}
	for i := range c.shards {
		c.shards[i] = &lruShard{
			list:      list.New(),
			items:     make(map[string]*list.Element),
			expires:   make(map[string]time.Time),
			onEvicted: notify,
			cache:     c,
		}
	}

	// 启动定期清理协程
	c.cleanupTicker = time.NewTicker(c.cleanupInterval)
	go c.cleanupLoop()

	return c
}

func (c *lruCache) shardFor(key string) *lruShard {
	return c.shards[uint32(hashBKRD(key))&c.mask]
}

func (c *lruCache) maxBytesValue() int64 {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.maxBytes
}

// Get 获取缓存项，如果存在且未过期则返回
func (c *lruCache) Get(key string) (Value, bool) {
	return c.shardFor(key).get(key)
}

func (s *lruShard) get(key string) (Value, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()

	elem, ok := s.items[key]
	if !ok {
		return nil, false
	}

	// 检查是否过期
	if expTime, hasExp := s.expires[key]; hasExp && time.Now().After(expTime) {
		s.removeElement(elem)
		return nil, false
	}

	s.list.MoveToBack(elem)
	return elem.Value.(*lruEntry).value, true
}

// Set 添加或更新缓存项
func (c *lruCache) Set(key string, value Value) error {
	return c.SetWithExpiration(key, value, 0)
}

// SetWithExpiration 添加或更新缓存项，并设置过期时间
func (c *lruCache) SetWithExpiration(key string, value Value, expiration time.Duration) error {
	if value == nil {
		c.Delete(key)
		return nil
	}
	shard := c.shardFor(key)
	elem := shard.setWithExpiration(key, value, expiration)
	c.evictIfNeeded(elem, shard)
	return nil
}

func (s *lruShard) setWithExpiration(key string, value Value, expiration time.Duration) *list.Element {
	s.mu.Lock()
	defer s.mu.Unlock()

	if expiration > 0 {
		s.expires[key] = time.Now().Add(expiration)
	} else {
		delete(s.expires, key)
	}

	// 如果键已存在，更新值
	if elem, ok := s.items[key]; ok {
		oldEntry := elem.Value.(*lruEntry)
		delta := int64(value.Len() - oldEntry.value.Len())
		s.usedBytes += delta
		s.cache.usedBytes.Add(delta)
		oldEntry.value = value
		s.list.MoveToBack(elem)
		return elem
	}

	// 添加新项
	entry := &lruEntry{key: key, value: value}
	elem := s.list.PushBack(entry)
	s.items[key] = elem
	size := int64(len(key) + value.Len())
	s.usedBytes += size
	s.cache.usedBytes.Add(size)
	return elem
}

// Delete 从缓存中删除指定键的项
func (c *lruCache) Delete(key string) bool {
	return c.shardFor(key).delete(key)
}

func (s *lruShard) delete(key string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()

	if elem, ok := s.items[key]; ok {
		s.removeElement(elem)
		return true
	}
	return false
}

// Clear 清空缓存
func (c *lruCache) Clear() {
	for _, shard := range c.shards {
		shard.mu.Lock()
		// 如果设置了回调函数，遍历所有项调用回调
		if shard.onEvicted != nil {
			for _, elem := range shard.items {
				entry := elem.Value.(*lruEntry)
				shard.onEvicted(entry.key, entry.value)
			}
		}
		shard.list.Init()
		shard.items = make(map[string]*list.Element)
		shard.expires = make(map[string]time.Time)
		size := shard.usedBytes
		shard.usedBytes = 0
		c.usedBytes.Add(-size)
		shard.mu.Unlock()
	}
}

// Len 返回缓存中的项数
func (c *lruCache) Len() int {
	n := 0
	for _, shard := range c.shards {
		shard.mu.RLock()
		n += shard.list.Len()
		shard.mu.RUnlock()
	}
	return n
}

// removeElement 从缓存中删除元素，调用此方法前必须持有分片锁
func (s *lruShard) removeElement(elem *list.Element) {
	entry := elem.Value.(*lruEntry)
	s.list.Remove(elem)
	delete(s.items, entry.key)
	delete(s.expires, entry.key)
	size := int64(len(entry.key) + entry.value.Len())
	s.usedBytes -= size
	s.cache.usedBytes.Add(-size)

	if s.onEvicted != nil {
		s.onEvicted(entry.key, entry.value)
	}
}

// evictExpired 清理过期项，调用此方法前必须持有分片锁
func (s *lruShard) evictExpired(now time.Time) {
	for key, expTime := range s.expires {
		if now.After(expTime) {
			if elem, ok := s.items[key]; ok {
				s.removeElement(elem)
			}
		}
	}
}

// evictIfNeeded 在全局已用字节超过 maxBytes 时逐个淘汰最久未使用的项。
// 优先从触发写入的分片淘汰，但避免立即淘汰刚写入的元素（protected）；
// 必要时轮询其他分片，只有其他分片都没有可淘汰项时才淘汰 protected 自身。
func (c *lruCache) evictIfNeeded(protected *list.Element, hint *lruShard) {
	maxBytes := c.maxBytesValue()
	if maxBytes <= 0 || c.usedBytes.Load() <= maxBytes {
		return
	}
	c.evictSchedMu.Lock()
	defer c.evictSchedMu.Unlock()
	for {
		maxBytes = c.maxBytesValue()
		if maxBytes <= 0 || c.usedBytes.Load() <= maxBytes {
			return
		}
		evicted := false
		if hint != nil {
			hint.mu.Lock()
			if c.usedBytes.Load() > maxBytes {
				if front := hint.list.Front(); front != nil && front != protected {
					hint.removeElement(front)
					evicted = true
				}
			}
			hint.mu.Unlock()
		}
		if evicted {
			continue
		}
		start := int(c.evictCursor.Add(1)-1) % len(c.shards)
		for i := 0; i < len(c.shards); i++ {
			shard := c.shards[(start+i)%len(c.shards)]
			if shard == hint {
				continue
			}
			shard.mu.Lock()
			if c.usedBytes.Load() > maxBytes {
				if front := shard.list.Front(); front != nil && front != protected {
					shard.removeElement(front)
					evicted = true
				}
			}
			shard.mu.Unlock()
			if evicted {
				break
			}
		}
		if evicted {
			continue
		}
		// 其他分片都没有可淘汰项时，才允许淘汰受保护的新元素本身。
		if hint != nil {
			hint.mu.Lock()
			if c.usedBytes.Load() > maxBytes {
				if front := hint.list.Front(); front != nil {
					hint.removeElement(front)
					evicted = true
				}
			}
			hint.mu.Unlock()
		}
		if !evicted {
			return
		}
	}
}

// cleanupLoop 定期清理过期缓存的协程
func (c *lruCache) cleanupLoop() {
	defer close(c.cleanupDone)
	for {
		select {
		case <-c.cleanupTicker.C:
			now := time.Now()
			for _, shard := range c.shards {
				shard.mu.Lock()
				shard.evictExpired(now)
				shard.mu.Unlock()
			}
		case <-c.closeCh:
			return
		}
	}
}

// Close 关闭缓存，停止清理协程
func (c *lruCache) Close() {
	c.closeOnce.Do(func() {
		if c.cleanupTicker != nil {
			c.cleanupTicker.Stop()
			close(c.closeCh)
		}
	})
	<-c.cleanupDone
}

// GetWithExpiration 获取缓存项及其剩余过期时间
func (c *lruCache) GetWithExpiration(key string) (Value, time.Duration, bool) {
	return c.shardFor(key).getWithExpiration(key)
}

func (s *lruShard) getWithExpiration(key string) (Value, time.Duration, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()

	elem, ok := s.items[key]
	if !ok {
		return nil, 0, false
	}

	// 检查是否过期
	now := time.Now()
	if expTime, hasExp := s.expires[key]; hasExp {
		if now.After(expTime) {
			// 已过期
			return nil, 0, false
		}

		// 计算剩余过期时间
		ttl := expTime.Sub(now)
		s.list.MoveToBack(elem)
		return elem.Value.(*lruEntry).value, ttl, true
	}

	// 无过期时间
	s.list.MoveToBack(elem)
	return elem.Value.(*lruEntry).value, 0, true
}

// GetExpiration 获取键的过期时间
func (c *lruCache) GetExpiration(key string) (time.Time, bool) {
	s := c.shardFor(key)
	s.mu.RLock()
	defer s.mu.RUnlock()

	expTime, ok := s.expires[key]
	return expTime, ok
}

// UpdateExpiration 更新过期时间
func (c *lruCache) UpdateExpiration(key string, expiration time.Duration) bool {
	s := c.shardFor(key)
	s.mu.Lock()
	defer s.mu.Unlock()

	if _, ok := s.items[key]; !ok {
		return false
	}

	if expiration > 0 {
		s.expires[key] = time.Now().Add(expiration)
	} else {
		delete(s.expires, key)
	}

	return true
}

// UsedBytes 返回当前使用的字节数
func (c *lruCache) UsedBytes() int64 {
	return c.usedBytes.Load()
}

// MaxBytes 返回最大允许字节数
func (c *lruCache) MaxBytes() int64 {
	return c.maxBytesValue()
}

// SetMaxBytes 设置最大允许字节数并触发淘汰
func (c *lruCache) SetMaxBytes(maxBytes int64) {
	c.mu.Lock()
	c.maxBytes = maxBytes
	c.mu.Unlock()
	c.evictIfNeeded(nil, nil)
}
