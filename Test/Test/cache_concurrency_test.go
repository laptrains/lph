package kamacache

import (
	"context"
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/youngyangyang04/KamaCache-Go/store"
)

func TestCacheCloseWaitsForInFlightAdd(t *testing.T) {
	started := make(chan struct{})
	release := make(chan struct{})
	cache := NewCache(CacheOptions{
		CacheType: store.LRU, MaxBytes: 2, CleanupTime: time.Hour,
		OnEvicted: func(string, store.Value) { close(started); <-release },
	})
	cache.Add("a", ByteView{b: []byte("v")})
	addDone := make(chan struct{})
	go func() { cache.Add("b", ByteView{b: []byte("w")}); close(addDone) }()
	select {
	case <-started:
	case <-time.After(time.Second):
		close(release)
		cache.Close()
		t.Fatal("eviction callback did not run")
	}
	closeDone := make(chan struct{})
	go func() { cache.Close(); close(closeDone) }()
	select {
	case <-closeDone:
		close(release)
		t.Fatal("Close returned while Add was still using the store")
	case <-time.After(20 * time.Millisecond):
	}
	close(release)
	select {
	case <-addDone:
	case <-time.After(time.Second):
		t.Fatal("Add did not finish")
	}
	select {
	case <-closeDone:
	case <-time.After(time.Second):
		t.Fatal("Close did not finish")
	}
}

func TestCacheConcurrentOperationsAndClose(t *testing.T) {
	cache := NewCache(DefaultCacheOptions())
	ctx := context.Background()
	var wg sync.WaitGroup
	for worker := 0; worker < 8; worker++ {
		wg.Add(1)
		go func(worker int) {
			defer wg.Done()
			for i := 0; i < 100; i++ {
				key := fmt.Sprintf("key-%d", (worker+i)%32)
				cache.Add(key, ByteView{b: []byte("v")})
				cache.Get(ctx, key)
				cache.AddWithExpiration(key, ByteView{b: []byte("v")}, time.Now().Add(time.Minute))
				cache.Delete(key)
				cache.Len()
				cache.Stats()
			}
		}(worker)
	}
	cache.Close()
	wg.Wait()
	if _, ok := cache.Get(ctx, "key-0"); ok {
		t.Fatal("closed cache returned a value")
	}
}
