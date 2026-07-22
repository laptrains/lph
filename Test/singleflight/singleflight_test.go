package singleflight

import (
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestDoOnce(t *testing.T) {
	var g Group
	var calls int32 // fn 实际被调用的次数

	slowFn := func() (interface{}, error) {
		atomic.AddInt32(&calls, 1)         // 实战一次 atomic：并发安全地计数
		time.Sleep(100 * time.Millisecond) // 模拟慢查询，放大竞态窗口
		return "result", nil
	}

	const N = 100
	var wg sync.WaitGroup // 用 WaitGroup 等 100 个 goroutine 全部结束
	wg.Add(N)
	for i := 0; i < N; i++ {
		go func() {
			defer wg.Done()
			v, err := g.Do("same-key", slowFn)
			if err != nil || v.(string) != "result" {
				t.Errorf("结果不对: v=%v err=%v", v, err)
			}
		}()
	}
	wg.Wait()

	got := atomic.LoadInt32(&calls)
	if got != 1 {
		t.Fatalf("fn 被执行了 %d 次，期望 1 次（说明 singleflight 失效）", got)
	}
	t.Logf("✅ 100 个并发请求，fn 只执行了 %d 次", got)
}
