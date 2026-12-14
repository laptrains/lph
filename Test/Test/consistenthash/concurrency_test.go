package consistenthash

import (
	"fmt"
	"hash/crc32"
	"sync"
	"testing"
	"time"
)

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
