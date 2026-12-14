package store

import (
	"fmt"
	"sync"
	"testing"
	"time"
)

func TestLRUCloseIsIdempotent(t *testing.T) {
	c := newLRUCache(Options{CleanupInterval: time.Millisecond})
	c.Close()
	c.Close()
}

func TestLRUGetWithExpirationUsesExclusiveLock(t *testing.T) {
	c := newLRUCache(Options{CleanupInterval: time.Hour})
	defer c.Close()
	if err := c.SetWithExpiration("key", testValue("value"), time.Hour); err != nil {
		t.Fatal(err)
	}
	c.mu.RLock()
	done := make(chan struct{})
	go func() {
		_, _, _ = c.GetWithExpiration("key")
		close(done)
	}()
	select {
	case <-done:
		c.mu.RUnlock()
		t.Fatal("GetWithExpiration mutated LRU order while another reader held RLock")
	case <-time.After(20 * time.Millisecond):
	}
	c.mu.RUnlock()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("GetWithExpiration did not finish after lock release")
	}
}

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
