// 测试思路：
// 1. 先构造一个必然触发 rebalance 的负载：两个节点、总请求 1000 次、节点命中 900:100，
//    不均衡度 0.8 超过 0.25 阈值，checkAndRebalance 一定会走 rebalanceNodes。
// 2. 在独立 goroutine 中调用 checkAndRebalance，主 goroutine 用 500ms 超时等待。
//    当前实现中 rebalanceNodes 持有 mu.Lock 后调用 Remove，而 Remove 内部再次加锁，
//    Go 的 Mutex 不可重入，因此会自死锁，测试按预期失败并给出明确原因。
// 3. 如果修复后能正常返回，再尝试 Add 新节点验证锁已释放，避免"没死锁但锁泄漏"的假通过。
//
// 注意：这是故意留红的回归测试，修掉重复加锁后应自动转绿。
package consistenthash

import (
	"sync/atomic"
	"testing"
	"time"
)

// TestRebalanceDoesNotDeadlock 回归测试：构造必然触发 rebalance 的倾斜负载，
// 验证 checkAndRebalance 不会因“持锁后调用会再次加锁的 Remove”而自死锁（500ms 内应返回），
// 并且返回后锁确实被释放（能再加新节点），避免“没死锁但锁泄漏”的假通过。
func TestRebalanceDoesNotDeadlock(t *testing.T) {
	m := New()
	if err := m.Add("node-a", "node-b"); err != nil {
		t.Fatalf("Add failed: %v", err)
	}

	m.countMu.Lock()
	m.nodeCounts["node-a"] = 900
	m.nodeCounts["node-b"] = 100
	m.countMu.Unlock()
	atomic.StoreInt64(&m.totalRequests, 1000)

	done := make(chan struct{})
	go func() {
		m.checkAndRebalance()
		close(done)
	}()

	select {
	case <-done:
	case <-time.After(500 * time.Millisecond):
		t.Fatal("rebalance 未在 500ms 内返回：rebalanceNodes 持有 mu.Lock 后调用 Remove，Remove 再次加锁导致自死锁")
	}

	unlocked := make(chan struct{})
	go func() {
		_ = m.Add("node-c")
		close(unlocked)
	}()

	select {
	case <-unlocked:
	case <-time.After(500 * time.Millisecond):
		t.Fatal("rebalance 返回后锁仍未释放")
	}
}
