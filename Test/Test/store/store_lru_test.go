package store

import (
	"testing"
)

// 最简单的 Value 实现，用于测试
type testVal string

func (v testVal) Len() int {
	return len(v)
}

// 测试 1：基础存取
func TestSetAndGet(t *testing.T) {
	c := newLRUCache(Options{MaxBytes: 100})

	// 设置
	c.Set("a", testVal("hello"))

	// 获取
	v, ok := c.Get("a")
	if !ok {
		t.Fatal("key 'a' should exist")
	}
	if v != testVal("hello") {
		t.Fatalf("expected 'hello', got %v", v)
	}
}

// 测试 2：更新已有 key
func TestUpdate(t *testing.T) {
	c := newLRUCache(Options{MaxBytes: 100})

	c.Set("a", testVal("first"))
	c.Set("a", testVal("second"))

	v, ok := c.Get("a")
	if !ok || v != testVal("second") {
		t.Fatalf("expected 'second', got %v", v)
	}
}

// 测试 3：LRU 淘汰——存满后最早的被扔掉
func TestEviction(t *testing.T) {
	c := newLRUCache(Options{MaxBytes: 10}) // 只能装约 10 字节

	c.Set("a", testVal("aaa")) // 3 字节
	c.Set("b", testVal("bbb")) // 3 字节
	c.Set("c", testVal("ccc")) // 3 字节，usedBytes 约 9
	c.Set("d", testVal("ddd")) // 3 字节，超了，淘汰最早不用的（a）

	_, ok := c.Get("a")
	if ok {
		t.Fatal("key 'a' should be evicted, but still exists")
	}

	// 确保 d 还在
	_, ok = c.Get("d")
	if !ok {
		t.Fatal("key 'd' should exist")
	}

}

// 测试 4：访问后 key 变"热"，不会被淘汰
func TestAccessPreventsEviction(t *testing.T) {
	c := newLRUCache(Options{MaxBytes: 10})

	c.Set("a", testVal("aaa"))
	c.Set("b", testVal("bbb"))

	// 访问 a，让 a 变热
	c.Get("a")

	// 再塞 c，挤掉最冷的（b）
	c.Set("c", testVal("ccc"))

	_, ok := c.Get("a")
	if !ok {
		t.Fatal("key 'a' was recently accessed, should not be evicted")
	}
	_, ok = c.Get("b")
	if ok {
		t.Fatal("key 'b' should be evicted")
	}
}

// 测试 5：Delete 和 Clear
func TestDeleteAndClear(t *testing.T) {
	c := newLRUCache(Options{MaxBytes: 100})

	c.Set("a", testVal("aaa"))
	c.Set("b", testVal("bbb"))

	// Delete
	c.Delete("a")
	_, ok := c.Get("a")
	if ok {
		t.Fatal("key 'a' should be deleted")
	}

	// Clear
	c.Clear()
	if c.Len() != 0 {
		t.Fatalf("expected len 0, got %d", c.Len())
	}
}
