package consistenthash

import (
	"fmt"
	"hash/crc32"
	"sync"
	"testing"
	"time"
)

// TestMapCloseStopsBalancer 验证 Map.Close 是幂等的（连续调用两次不 panic/不阻塞），
// 并且会停止后台的 rebalance balancer goroutine（balancerDone 被关闭）。
func TestMapCloseStopsBalancer(t *testing.T) {
	m := New()
	m.Close()
	m.Close()
	select {
	case <-m.balancerDone:
	case <-time.After(time.Second):
		t.Fatal("balancer did not stop after Close")
	}
}

// TestConcurrentNodeChanges 验证哈希环在并发场景下是线程安全的：
// 多个 goroutine 同时执行 Get/GetStats 读操作，另一个 goroutine 反复 Add/Remove 节点，
// 整个过程中不能出现数据竞争，且结束后哈希环仍保有可用节点。
func TestConcurrentNodeChanges(t *testing.T) {
	m := New()
	defer m.Close()
	if err := m.Add("node-a", "node-b"); err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	for worker := 0; worker < 4; worker++ {
		wg.Add(1)
		go func(worker int) {
			defer wg.Done()
			for i := 0; i < 500; i++ {
				m.Get(fmt.Sprintf("key-%d-%d", worker, i))
				m.GetStats()
			}
		}(worker)
	}
	wg.Add(1)
	go func() {
		defer wg.Done()
		for i := 0; i < 100; i++ {
			node := fmt.Sprintf("node-%d", i)
			if err := m.Add(node); err != nil {
				t.Error(err)
			}
			if err := m.Remove(node); err != nil {
				t.Error(err)
			}
		}
	}()
	wg.Wait()
	if got := m.Get("final"); got == "" {
		t.Fatal("ring lost all nodes")
	}
}

// TestCloseDuringNodeLookup 验证在 Get 持有环读锁、正处于查询过程中时调用 Close，
// 不会与该读锁产生死锁或长时间阻塞（Close 必须能在超时前完成），
// 同时保证这次在途查询仍能正确返回命中的节点。
func TestCloseDuringNodeLookup(t *testing.T) {
	m := New()
	if err := m.Add("node-a", "node-b"); err != nil {
		t.Fatal(err)
	}
	started := make(chan struct{})
	release := make(chan struct{})
	config := *m.config
	config.HashFunc = func(data []byte) uint32 {
		close(started)
		<-release
		return crc32.ChecksumIEEE(data)
	}
	m.config = &config
	lookupDone := make(chan string, 1)
	go func() { lookupDone <- m.Get("key") }()
	<-started // Get is inside the ring read-lock section.
	closed := make(chan struct{})
	go func() { m.Close(); close(closed) }()
	select {
	case <-closed:
	case <-time.After(time.Second):
		close(release)
		t.Fatal("Close did not finish while a lookup was in flight")
	}
	close(release)
	if node := <-lookupDone; node == "" {
		t.Fatal("in-flight lookup lost its node")
	}
}

// TestGetHoldsRingReadLockUntilAccounting 验证 Get 会持有哈希环读锁直到完成请求计数统计，
// 防止 rebalance 加写锁时在 Get 还没更新完 nodeCounts 的中间状态下介入，
// 即环写锁不能在 Get 完成计数前就可用。
func TestGetHoldsRingReadLockUntilAccounting(t *testing.T) {
	m := New()
	defer m.Close()
	if err := m.Add("node-a"); err != nil {
		t.Fatal(err)
	}
	hashed := make(chan struct{})
	config := *m.config
	config.HashFunc = func(data []byte) uint32 { close(hashed); return crc32.ChecksumIEEE(data) }
	m.config = &config
	m.countMu.Lock()
	done := make(chan struct{})
	go func() { m.Get("key"); close(done) }()
	<-hashed
	deadline := time.After(50 * time.Millisecond)
	for {
		if m.mu.TryLock() {
			m.mu.Unlock()
			m.countMu.Unlock()
			<-done
			t.Fatal("ring write lock became available before Get finished accounting")
		}
		select {
		case <-deadline:
			m.countMu.Unlock()
			<-done
			return
		default:
			time.Sleep(time.Millisecond)
		}
	}
}
