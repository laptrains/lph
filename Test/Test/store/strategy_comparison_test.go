// 测试思路：
// 1. 两份测试共用同一套场景：2 个热点 key 先写入并各读一次（让 LRU2 完成 L1→L2 晋升），
//    再写入 20 个"只写一次"的扫描 key，最后重复读取热点 key 200 次统计命中数。
// 2. 为保证容量可比：LRU 用 MaxBytes 限定为 4 条 entry 的字节数；
//    LRU2 用单桶 + L1 两条 + L2 两条，总量同样为 4 条。
// 3. TestCacheStrategyComparison 验证抗扫描污染能力：预期 LRU 热点被扫描数据冲光，
//    而 LRU2 的热点留在 L2 中，命中数应明显更高。
// 4. BenchmarkCacheComparisonLRU/LRU2 使用相同 key 集合、75% Get + 25% Set 的混合负载，
//    分别跑 serial 与 parallel 子基准，比较 ns/op 与 allocs/op。
//
// 注：lru2.go 热路径的调试输出已移除，benchmark 数字可直接参考。
package store

import (
	"fmt"
	"sync/atomic"
	"testing"
	"time"
)

// TestCacheStrategyComparison 对比 LRU 与 LRU2 抗扫描污染的能力：
// 在相同容量（4 条）下先写入并读热 key，再灌入 20 个只写一次的扫描 key，
// 断言 LRU2 的热点命中数明显高于 LRU，即 LRU2 的热点不易被扫描数据冲掉。
func TestCacheStrategyComparison(t *testing.T) {
	hotKeys := []string{"h0000", "h0001"}
	scanKey := func(i int) string { return fmt.Sprintf("s%04d", i) }
	value := testValue("v")
	perEntryBytes := int64(len(hotKeys[0]) + value.Len())

	run := func(s Store) int {
		hits := 0
		s.Set(hotKeys[0], value)
		s.Set(hotKeys[1], value)
		s.Get(hotKeys[0])
		s.Get(hotKeys[1])

		for i := 0; i < 20; i++ {
			s.Set(scanKey(i), value)
		}

		for i := 0; i < 100; i++ {
			for _, key := range hotKeys {
				if _, ok := s.Get(key); ok {
					hits++
				}
			}
		}
		return hits
	}

	var lruEvictions, lru2Evictions int64
	lru := newLRUCache(Options{
		MaxBytes:        perEntryBytes * 4,
		CleanupInterval: time.Hour,
		OnEvicted: func(string, Value) {
			atomic.AddInt64(&lruEvictions, 1)
		},
	})
	defer lru.Close()

	lru2 := newLRU2Cache(Options{
		BucketCount:     1,
		CapPerBucket:    2,
		Level2Cap:       2,
		CleanupInterval: time.Hour,
		OnEvicted: func(string, Value) {
			atomic.AddInt64(&lru2Evictions, 1)
		},
	})
	defer lru2.Close()

	lruHits := run(lru)
	lru2Hits := run(lru2)

	t.Logf("LRU : 热点命中 %d/%d, 淘汰 %d, 剩余条目 %d", lruHits, 200, atomic.LoadInt64(&lruEvictions), lru.Len())
	t.Logf("LRU2: 热点命中 %d/%d, 淘汰 %d, 剩余条目 %d", lru2Hits, 200, atomic.LoadInt64(&lru2Evictions), lru2.Len())

	if lru2Hits <= lruHits {
		t.Fatalf("LRU2 命中数应高于 LRU，实际 LRU=%d LRU2=%d", lruHits, lru2Hits)
	}
}

// BenchmarkCacheComparisonLRU 用统一的 benchCache 负载（1000 个 key，75% Get + 25% Set，
// 串行与并行两种模式）测量普通 LRU 缓存的读写性能，作为与 LRU2 对比的基准。
func BenchmarkCacheComparisonLRU(b *testing.B) {
	benchCache(b, func() Store {
		return newLRUCache(Options{
			MaxBytes:        24 * 1000,
			CleanupInterval: time.Hour,
		})
	})
}

// BenchmarkCacheComparisonLRU2 用与 BenchmarkCacheComparisonLRU 完全相同的负载测量 LRU2 的性能，
// 便于在 ns/op 和 allocs/op 上与 LRU 做同条件对比。
func BenchmarkCacheComparisonLRU2(b *testing.B) {
	benchCache(b, func() Store {
		return newLRU2Cache(Options{
			BucketCount:     16,
			CapPerBucket:    32,
			Level2Cap:       32,
			CleanupInterval: time.Hour,
		})
	})
}

func benchCache(b *testing.B, newStore func() Store) {
	keys := make([]string, 1000)
	for i := range keys {
		keys[i] = fmt.Sprintf("key-%04d", i)
	}

	setup := func() Store {
		s := newStore()
		for _, key := range keys {
			_ = s.Set(key, testValue("v"))
		}
		return s
	}

	b.Run("serial", func(b *testing.B) {
		s := setup()
		defer s.Close()
		b.ResetTimer()
		for i := 0; i < b.N; i++ {
			key := keys[i%len(keys)]
			if i%4 == 0 {
				_ = s.Set(key, testValue("v"))
			} else {
				s.Get(key)
			}
		}
	})

	b.Run("parallel", func(b *testing.B) {
		s := setup()
		defer s.Close()
		b.ResetTimer()
		b.RunParallel(func(pb *testing.PB) {
			i := 0
			for pb.Next() {
				key := keys[i%len(keys)]
				if i%4 == 0 {
					_ = s.Set(key, testValue("v"))
				} else {
					s.Get(key)
				}
				i++
			}
		})
	})
}
