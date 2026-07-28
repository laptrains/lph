package lphcache

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// 验证 1：缓存生效——同一 key 查两次，回源只该发生 1 次
func TestGroup_CacheHit(t *testing.T) {
	var dbCalls int32
	db := map[string]string{"user:1001": "Alice"} // 假装这是数据库

	getter := GetterFunc(func(ctx context.Context, key string) ([]byte, error) {
		atomic.AddInt32(&dbCalls, 1) // 记录回源次数
		if v, ok := db[key]; ok {
			return []byte(v), nil
		}
		return nil, errors.New("not found")
	})

	g := NewGroup("users", 1<<20, getter)
	ctx := context.Background()

	v, err := g.Get(ctx, "user:1001") // 第一次：miss → 回源
	if err != nil || v.String() != "Alice" {
		t.Fatalf("第一次 Get 失败: v=%q err=%v", v.String(), err)
	}
	v, err = g.Get(ctx, "user:1001") // 第二次：应命中本地缓存
	if err != nil || v.String() != "Alice" {
		t.Fatalf("第二次 Get 失败: v=%q err=%v", v.String(), err)
	}

	if got := atomic.LoadInt32(&dbCalls); got != 1 {
		t.Fatalf("回源被调用了 %d 次，期望 1 次（缓存没生效）", got)
	}
	t.Logf("✅ 缓存生效：查两次，回源只 1 次")
}

// 验证 2：防击穿——100 个并发查同一个新 key，回源只该发生 1 次
func TestGroup_SingleFlight(t *testing.T) {
	var dbCalls int32
	getter := GetterFunc(func(ctx context.Context, key string) ([]byte, error) {
		atomic.AddInt32(&dbCalls, 1)
		time.Sleep(50 * time.Millisecond) // 模拟慢查询，放大并发窗口
		return []byte("value"), nil
	})

	g := NewGroup("t", 1<<20, getter)
	ctx := context.Background()

	const N = 100
	var wg sync.WaitGroup
	wg.Add(N)
	for i := 0; i < N; i++ {
		go func() {
			defer wg.Done()
			g.Get(ctx, "hot-key")
		}()
	}
	wg.Wait()

	if got := atomic.LoadInt32(&dbCalls); got != 1 {
		t.Fatalf("回源被调用了 %d 次，期望 1 次（singleflight 没生效）", got)
	}
	t.Logf("✅ 防击穿生效：100 并发，回源只 1 次")
}

// 验证 3：不存在的 key 应返回错误
func TestGroup_NotFound(t *testing.T) {
	getter := GetterFunc(func(ctx context.Context, key string) ([]byte, error) {
		return nil, errors.New("not found")
	})
	g := NewGroup("t", 1<<20, getter)
	if _, err := g.Get(context.Background(), "no-such-key"); err == nil {
		t.Fatal("期望返回错误，但没有")
	}
	t.Logf("✅ 未找到的 key 正确返回错误")
}
