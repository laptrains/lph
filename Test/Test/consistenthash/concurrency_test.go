package consistenthash

import (
	"fmt"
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
