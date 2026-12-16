package store

import (
	"fmt"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// TestLRUCloseIsIdempotent 验证 LRU 缓存的 Close 是幂等的：
// 连续调用两次不会 panic、不会重复释放资源而阻塞或出错。
func TestLRUCloseIsIdempotent(t *testing.T) {
	c := newLRUCache(Options{CleanupInterval: time.Millisecond})
	c.Close()
	c.Close()
}

// TestLRUCloseWaitsForCleanup 验证 Close 会等待正在执行的过期清理回调结束后才返回，
// 而不是在清理 goroutine 仍在使用缓存时提前关闭，避免关闭与清理并发导致的竞态。
func TestLRUCloseWaitsForCleanup(t *testing.T) {
	started := make(chan struct{})
	release := make(chan struct{})
	c := newLRUCache(Options{
		CleanupInterval: time.Millisecond,
		OnEvicted:       func(string, Value) { close(started); <-release },
	})
	if err := c.Set("expired", testValue("v")); err != nil {
		t.Fatal(err)
	}
	shard := c.shardFor("expired")
	shard.mu.Lock()
	shard.expires["expired"] = time.Now().Add(-time.Second)
	shard.mu.Unlock()
	select {
	case <-started:
	case <-time.After(time.Second):
		close(release)
		c.Close()
		t.Fatal("cleanup callback did not run")
	}
	closed := make(chan struct{})
	go func() { c.Close(); close(closed) }()
	select {
	case <-closed:
		close(release)
		t.Fatal("Close returned before cleanup finished")
	case <-time.After(20 * time.Millisecond):
	}
	close(release)
	select {
	case <-closed:
	case <-time.After(time.Second):
		t.Fatal("Close did not return after cleanup finished")
	}
}

// TestLRUGetWithExpirationUsesExclusiveLock 验证 GetWithExpiration 使用分片写锁而非读锁：
// 因为它会调整 LRU 顺序（写操作），当同一分片有读者持有 RLock 时该调用必须等待，
// 不能在共享读锁下修改链表。
func TestLRUGetWithExpirationUsesExclusiveLock(t *testing.T) {
	c := newLRUCache(Options{CleanupInterval: time.Hour})
	defer c.Close()
	if err := c.SetWithExpiration("key", testValue("value"), time.Hour); err != nil {
		t.Fatal(err)
	}
	shard := c.shardFor("key")
	shard.mu.RLock()
	done := make(chan struct{})
	go func() {
		_, _, _ = c.GetWithExpiration("key")
		close(done)
	}()
	select {
	case <-done:
		shard.mu.RUnlock()
		t.Fatal("GetWithExpiration mutated LRU order while another reader held RLock")
	case <-time.After(20 * time.Millisecond):
	}
	shard.mu.RUnlock()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("GetWithExpiration did not finish after lock release")
	}
}

// TestLRUConcurrentReadsWritesAndExpiration 验证 LRU 缓存在过期清理循环运行的同时，
// 承受多个 goroutine 并发的 SetWithExpiration/Get/GetWithExpiration/Delete 混合操作时是线程安全的。
func TestLRUConcurrentReadsWritesAndExpiration(t *testing.T) {
	c := newLRUCache(Options{MaxBytes: 4096, CleanupInterval: time.Millisecond})
	defer c.Close()
	var wg sync.WaitGroup
	for worker := 0; worker < 8; worker++ {
		wg.Add(1)
		go func(worker int) {
			defer wg.Done()
			for i := 0; i < 200; i++ {
				key := fmt.Sprintf("key-%d", (worker+i)%16)
				switch i % 4 {
				case 0:
					_ = c.SetWithExpiration(key, testValue("value"), time.Millisecond)
				case 1:
					_, _ = c.Get(key)
				case 2:
					_, _, _ = c.GetWithExpiration(key)
				default:
					c.Delete(key)
				}
			}
		}(worker)
	}
	wg.Wait()
}

// TestLRUExpiredReadThenRefreshKeepsNewValue 验证“读到过期值后重新写入”的路径：
// 过期项读取应miss，随后用 Set 写入的新值必须保留，
// 不被之前的过期条目或回源逻辑覆盖成旧值。
func TestLRUExpiredReadThenRefreshKeepsNewValue(t *testing.T) {
	c := newLRUCache(Options{CleanupInterval: time.Hour})
	defer c.Close()
	if err := c.SetWithExpiration("key", testValue("old"), time.Millisecond); err != nil {
		t.Fatal(err)
	}
	time.Sleep(2 * time.Millisecond)
	if _, ok := c.Get("key"); ok {
		t.Fatal("expired value was returned")
	}
	if err := c.Set("key", testValue("new")); err != nil {
		t.Fatal(err)
	}
	if value, ok := c.Get("key"); !ok || value != testValue("new") {
		t.Fatalf("refreshed value = %v, found=%v; want new", value, ok)
	}
}

// TestLRUShardedConcurrentOperations 验证大容量 LRU 启用多分片后，
// 跨分片的并发读写、删除以及 Len/Clear 统计仍然正确且线程安全。
func TestLRUShardedConcurrentOperations(t *testing.T) {
	c := newLRUCache(Options{MaxBytes: 8 << 20, CleanupInterval: time.Hour})
	defer c.Close()
	if len(c.shards) < 2 {
		t.Fatalf("expected multiple shards, got %d", len(c.shards))
	}
	var wg sync.WaitGroup
	for w := 0; w < 8; w++ {
		wg.Add(1)
		go func(w int) {
			defer wg.Done()
			for i := 0; i < 500; i++ {
				key := fmt.Sprintf("k-%d-%d", w, i)
				if err := c.Set(key, testValue("v")); err != nil {
					t.Errorf("Set(%s): %v", key, err)
					return
				}
				if v, ok := c.Get(key); !ok || v != testValue("v") {
					t.Errorf("Get(%s) = %v, %v", key, v, ok)
				}
				if i%2 == 0 {
					c.Delete(key)
				}
			}
		}(w)
	}
	wg.Wait()
	if got := c.Len(); got != 8*250 {
		t.Fatalf("Len = %d; want %d", got, 8*250)
	}
	c.Clear()
	if got := c.Len(); got != 0 {
		t.Fatalf("Len after Clear = %d; want 0", got)
	}
}

// sizedTestValue 是固定大小的测试 Value，用于在有限容量下快速触发淘汰。
type sizedTestValue int

func (v sizedTestValue) Len() int { return int(v) }

// TestLRUOnEvictedSerialized 验证多分片 LRU 的 OnEvicted 回调不会跨分片并发执行。
func TestLRUOnEvictedSerialized(t *testing.T) {
	var inFlight, overlapped, calls int32
	c := newLRUCache(Options{
		MaxBytes:        1 << 20, // 1MB，启用多分片
		CleanupInterval: time.Hour,
		OnEvicted: func(string, Value) {
			if atomic.AddInt32(&inFlight, 1) != 1 {
				atomic.StoreInt32(&overlapped, 1)
			}
			atomic.AddInt32(&calls, 1)
			time.Sleep(time.Millisecond)
			atomic.AddInt32(&inFlight, -1)
		},
	})
	defer c.Close()

	var wg sync.WaitGroup
	for w := 0; w < 8; w++ {
		wg.Add(1)
		go func(w int) {
			defer wg.Done()
			for i := 0; i < 32; i++ {
				_ = c.Set(fmt.Sprintf("key-%d-%d", w, i), sizedTestValue(16<<10))
			}
		}(w)
	}
	wg.Wait()

	if atomic.LoadInt32(&overlapped) != 0 {
		t.Fatal("OnEvicted callback ran concurrently across shards")
	}
	if atomic.LoadInt32(&calls) == 0 {
		t.Fatal("expected evictions to occur")
	}
}

// TestLRULargeEntryNotEvictedByShardCap 验证分片后单个条目大于分片均分容量时不会被误淘汰，
// 容量仍按全局 MaxBytes 预算执行，且 SetMaxBytes 对极小值也能正确触发淘汰。
func TestLRULargeEntryNotEvictedByShardCap(t *testing.T) {
	c := newLRUCache(Options{MaxBytes: 8 << 20, CleanupInterval: time.Hour})
	defer c.Close()
	if len(c.shards) < 2 {
		t.Fatalf("expected multiple shards, got %d", len(c.shards))
	}
	key := "large-key"
	value := sizedTestValue(6 << 20) // 6MB，大于单分片均分容量 512KB
	if err := c.Set(key, value); err != nil {
		t.Fatal(err)
	}
	if got, ok := c.Get(key); !ok || got != value {
		t.Fatalf("large entry not retained: got=%v ok=%v", got, ok)
	}
	if used := c.UsedBytes(); used > 8<<20 {
		t.Fatalf("UsedBytes = %d; want <= %d", used, 8<<20)
	}

	// 再写入一个 4MB，总占用超过 8MB，应按全局容量淘汰
	if err := c.Set("large-key-2", sizedTestValue(4<<20)); err != nil {
		t.Fatal(err)
	}
	if used := c.UsedBytes(); used > 8<<20 {
		t.Fatalf("UsedBytes after overflow = %d; want <= %d", used, 8<<20)
	}
	if got, ok := c.Get("large-key-2"); !ok || got != sizedTestValue(4<<20) {
		t.Fatalf("newest entry should be retained: got=%v ok=%v", got, ok)
	}
	if _, ok := c.Get(key); ok {
		t.Fatal("oldest large entry should be evicted under global capacity")
	}

	// 极小容量设置不应因“分片容量为 0 被当作无限制”而失效
	c.SetMaxBytes(8)
	if used := c.UsedBytes(); used > 8 {
		t.Fatalf("UsedBytes after SetMaxBytes(8) = %d; want <= 8", used)
	}
}
