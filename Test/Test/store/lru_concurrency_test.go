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
	c.mu.Lock()
	c.expires["expired"] = time.Now().Add(-time.Second)
	c.mu.Unlock()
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
